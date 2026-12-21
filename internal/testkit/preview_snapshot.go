package testkit

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/gate/collect"
	gateexec "sub2api-panel/internal/gate/exec"
	"sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
	officialent "sub2api-panel/official"
)

const (
	previewSnapshotSiteKey     = "site-snapshot"
	previewSnapshotSiteName    = "local-snapshot"
	previewSnapshotDeviceID    = "gate-snapshot-01"
	previewSnapshotHostname    = "snapshot-local-01"
	previewSnapshotOfficialURL = "http://127.0.0.1:28747"
	previewSnapshotPGHost      = "127.0.0.1"
	previewSnapshotPGPort      = "28745"
	previewSnapshotPGDB        = "sub2api"
	previewSnapshotRORole      = "panel_official_ro"
	snapshotCatchupBatchSize   = 1000
	snapshotCatchupMaxBatches  = 5
	snapshotCatchupMaxRounds   = 500
)

type snapshotPreviewConfig struct {
	runtimeDir    string
	officialURL   string
	officialDBURL gate.SecretString
	roRole        string
	adminAPIKey   gate.SecretString
}

type snapshotPreviewEnv struct {
	cfg        snapshotPreviewConfig
	officialDB *officialent.Client
}

func resolvePreviewUpstreamMode() (string, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("PANEL_PREVIEW_UPSTREAM")))
	if mode == "" {
		return "mock", nil
	}
	if mode != "mock" && mode != "snapshot" {
		return "", fmt.Errorf("PANEL_PREVIEW_UPSTREAM must be mock or snapshot, got %q", mode)
	}
	return mode, nil
}

func resolveSnapshotRuntimeDir() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("PANEL_PREVIEW_SNAPSHOT_DIR")); explicit != "" {
		info, err := os.Stat(explicit)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("PANEL_PREVIEW_SNAPSHOT_DIR is not an accessible directory: %s", explicit)
		}
		return explicit, nil
	}
	candidates := []string{
		filepath.Join("deploy", "dev-snapshot", ".runtime"),
		filepath.Join("..", "..", "deploy", "dev-snapshot", ".runtime"),
	}
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", errors.New("snapshot runtime directory not found; run deploy/dev-snapshot/restore.sh or set PANEL_PREVIEW_SNAPSHOT_DIR")
}

func parseSnapshotEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open snapshot env file %s: %w (run deploy/dev-snapshot/restore.sh first)", path, err)
	}
	defer func() { _ = f.Close() }()
	out := make(map[string]string)
	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("malformed line %d in snapshot env file %s", lineNo, path)
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" {
			out[key] = val
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read snapshot env file %s: %w", path, err)
	}
	return out, nil
}

func loadSnapshotPreviewEnv(t testing.TB) (*snapshotPreviewEnv, error) {
	t.Helper()
	runtimeDir, err := resolveSnapshotRuntimeDir()
	if err != nil {
		return nil, err
	}
	envPath := filepath.Join(runtimeDir, "snapshot.env")
	kv, err := parseSnapshotEnvFile(envPath)
	if err != nil {
		return nil, err
	}
	roPass := strings.TrimSpace(kv["SNAPSHOT_RO_PASSWORD"])
	if roPass == "" {
		return nil, fmt.Errorf("SNAPSHOT_RO_PASSWORD is missing in %s; run deploy/dev-snapshot/restore.sh or apply deploy/dev-snapshot/grants-ro.sql", envPath)
	}
	roRole := strings.TrimSpace(kv["SNAPSHOT_RO_ROLE"])
	if roRole == "" {
		roRole = previewSnapshotRORole
	}
	pgDB := strings.TrimSpace(kv["SNAPSHOT_PG_DB"])
	if pgDB == "" {
		pgDB = previewSnapshotPGDB
	}
	keyPath := filepath.Join(runtimeDir, "admin-api-key.txt")
	adminKey, err := gate.ReadAdminKeyFile(keyPath, false)
	if err != nil {
		return nil, fmt.Errorf("read snapshot admin api key %s: %w", keyPath, err)
	}

	healthClient := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	healthReq, err := http.NewRequestWithContext(context.Background(), http.MethodGet, previewSnapshotOfficialURL+"/health", nil)
	if err != nil {
		return nil, fmt.Errorf("build snapshot health request: %w", err)
	}
	healthResp, err := healthClient.Do(healthReq)
	if err != nil {
		return nil, fmt.Errorf("snapshot official HTTP unreachable at %s: %w", previewSnapshotOfficialURL, err)
	}
	_ = healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("snapshot official HTTP health returned status %d at %s", healthResp.StatusCode, previewSnapshotOfficialURL)
	}

	dsnURL := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(roRole, roPass),
		Host:     previewSnapshotPGHost + ":" + previewSnapshotPGPort,
		Path:     pgDB,
		RawQuery: "sslmode=disable",
	}
	rawDrv, err := entsql.Open("pgx", dsnURL.String())
	if err != nil {
		return nil, fmt.Errorf("open snapshot read-only db at %s:%s/%s as %s: %w", previewSnapshotPGHost, previewSnapshotPGPort, pgDB, roRole, err)
	}
	drv := entsql.OpenDB(dialect.Postgres, rawDrv.DB())
	officialDB := officialent.NewClient(officialent.Driver(drv))
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pingCancel()
	if _, err := officialDB.SchemaMigration.Query().Limit(1).Exist(pingCtx); err != nil {
		_ = officialDB.Close()
		return nil, fmt.Errorf("query snapshot read-only db at %s:%s/%s as %s failed: %w", previewSnapshotPGHost, previewSnapshotPGPort, pgDB, roRole, err)
	}
	t.Cleanup(func() { _ = officialDB.Close() })

	return &snapshotPreviewEnv{
		cfg: snapshotPreviewConfig{
			runtimeDir:    runtimeDir,
			officialURL:   previewSnapshotOfficialURL,
			officialDBURL: gate.NewSecretString(dsnURL.String()),
			roRole:        roRole,
			adminAPIKey:   adminKey,
		},
		officialDB: officialDB,
	}, nil
}

func seedSnapshotSite(ctx context.Context, db *ent.Client, deployMode string) error {
	if db == nil {
		return errors.New("database is required to seed snapshot site")
	}
	if deployMode != "gate" && deployMode != "standalone" {
		return fmt.Errorf("invalid snapshot deploy mode %q", deployMode)
	}
	nowUnix := time.Now().UTC().Unix()
	existing, err := db.Site.Query().Where(site.SiteKeyEQ(previewSnapshotSiteKey)).Only(ctx)
	if ent.IsNotFound(err) {
		if _, err := db.Site.Create().
			SetSiteKey(previewSnapshotSiteKey).
			SetName(previewSnapshotSiteName).
			SetDomain("127.0.0.1:28747").
			SetRegion("local").
			SetTags([]string{"快照", "本地"}).
			SetDeployMode(deployMode).
			SetSub2apiVersion("").
			SetHealthStatus("ok").
			SetLastHealthAt(nowUnix).
			SetCreatedAt(nowUnix).
			SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			return fmt.Errorf("seed snapshot site: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("query snapshot site: %w", err)
	} else if existing.DeployMode != deployMode {
		if err := db.Site.UpdateOneID(existing.ID).SetDeployMode(deployMode).SetUpdatedAt(nowUnix).Exec(ctx); err != nil {
			return fmt.Errorf("update snapshot site deploy mode: %w", err)
		}
	}

	wantPub := previewDevicePublicKey(previewSnapshotDeviceID)
	dev, err := db.GateDevice.Query().Where(gatedevice.DeviceIDEQ(previewSnapshotDeviceID)).Only(ctx)
	if ent.IsNotFound(err) {
		if _, err := db.GateDevice.Create().
			SetDeviceID(previewSnapshotDeviceID).
			SetSiteKey(previewSnapshotSiteKey).
			SetName(previewSnapshotSiteName).
			SetPublicKey(wantPub).
			SetStatus(gatedevice.StatusActive).
			SetVersion(previewGateVersion).
			SetArch(previewGateArch).
			SetHostname(previewSnapshotHostname).
			SetCenterURL("http://" + browserFixtureAddr).
			SetDeployMode(deployMode).
			SetLastSeenAt(nowUnix).
			SetCreatedAt(nowUnix).
			SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			return fmt.Errorf("seed snapshot gate device: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("query snapshot gate device: %w", err)
	}
	return db.GateDevice.UpdateOneID(dev.ID).
		SetPublicKey(wantPub).
		SetStatus(gatedevice.StatusActive).
		SetDeployMode(deployMode).
		SetUpdatedAt(nowUnix).
		Exec(ctx)
}

func configureSnapshotStandalonePreview(t testing.TB, f *fixture, env *snapshotPreviewEnv, frontend http.Handler, previewKV platform.KV, origin, secret string) error {
	t.Helper()
	officialClient, err := official.NewClient(env.cfg.officialURL)
	if err != nil {
		return fmt.Errorf("init snapshot official client: %w", err)
	}
	f.upstreamURL = env.cfg.officialURL
	f.panel.Role = core.DeployRoleStandalone
	f.panel.Origin = origin
	f.panel.Official = env.cfg.officialURL
	f.panel.OfficialClient = officialClient
	f.panel.KV = previewKV
	f.panel.DevAccounts = nil
	f.panel.Setup = false
	f.panel.StandaloneSessions = standalone.NewSessionManager(f.panel.Database, platform.NewSecretBox(secret), officialClient)
	f.panel.SetStandaloneSiteKey(previewSnapshotSiteKey)
	if err := seedSnapshotSite(context.Background(), f.panel.Database, "standalone"); err != nil {
		return err
	}
	f.app = router.NewHandlerWithGateHub(f.panel, frontend, f.panel.GateHub)
	return nil
}

func newSnapshotUsageProxy(targetRaw string) (http.Handler, error) {
	target, err := url.Parse(targetRaw)
	if err != nil {
		return nil, err
	}
	return httputil.NewSingleHostReverseProxy(target), nil
}

type trackingCollector struct {
	inner     *collect.Service
	mu        sync.Mutex
	lastHad   bool
	lastRep   fleetproto.Report
	committed atomic.Int64
}

func (c *trackingCollector) Prepare(ctx context.Context) (fleetproto.Report, uint64, error) {
	rep, tok, err := c.inner.Prepare(ctx)
	c.mu.Lock()
	c.lastRep = rep
	c.lastHad = tok != 0 && rep.HasChanges()
	c.mu.Unlock()
	return rep, tok, err
}

func (c *trackingCollector) Commit(token uint64) error {
	if err := c.inner.Commit(token); err != nil {
		return err
	}
	c.committed.Add(1)
	return nil
}

func (c *trackingCollector) Abort(token uint64) {
	c.inner.Abort(token)
}

func (c *trackingCollector) snapshotLast() (bool, fleetproto.Report) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastHad, c.lastRep
}

func startSnapshotPreviewGate(t testing.TB, parent context.Context, f *fixture, env *snapshotPreviewEnv, deployMode string) error {
	t.Helper()
	if f.panel == nil || f.panel.GateHub == nil {
		return errors.New("preview gate hub is not initialized")
	}
	cmdPub, cmdKeyID := f.panel.GateHub.CommandPublicKey()
	centerOrigin := "http://" + browserFixtureAddr
	gateDir := filepath.Join(t.TempDir(), previewSnapshotDeviceID)
	paths := gate.DefaultPaths(gateDir)
	_, priv := previewDeviceKeyPair(previewSnapshotDeviceID)
	cfg := gate.Config{
		Center:           centerOrigin,
		DeviceID:         previewSnapshotDeviceID,
		SiteKey:          previewSnapshotSiteKey,
		PrivateKey:       base64.StdEncoding.EncodeToString(priv),
		CommandPublicKey: cmdPub,
		CommandKeyID:     cmdKeyID,
		SiteOfficialURL:  env.cfg.officialURL,
	}
	if err := gate.SaveConfig(paths.Config, cfg); err != nil {
		return fmt.Errorf("save snapshot gate config: %w", err)
	}
	loaded, err := gate.LoadConfig(paths.Config)
	if err != nil {
		return fmt.Errorf("load snapshot gate config: %w", err)
	}
	shortClient := &http.Client{
		Timeout:   60 * time.Second,
		Transport: previewCenterTransport{handler: f.app},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	longClient := &http.Client{
		Timeout:   2 * time.Minute,
		Transport: previewCenterTransport{handler: f.app},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	cc, err := gate.NewCenterClientWithHTTP(loaded, shortClient, longClient)
	if err != nil {
		return fmt.Errorf("create snapshot gate client: %w", err)
	}
	var tracker *trackingCollector
	agent := gate.NewAgentWithClient(paths, loaded, previewGateVersion, cc)
	agent.HeartbeatEvery = 5 * time.Second
	agent.HeartbeatFullEvery = fleetproto.HeartbeatFullEvery

	siteHTTP := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	colStatus, cleanupCollector, err := gate.AttachCollector(parent, agent, gate.CollectorAttachOptions{
		OfficialDB:           env.officialDB,
		OfficialURL:          env.cfg.officialURL,
		HTTPClient:           siteHTTP,
		DataDir:              gateDir,
		DeployMode:           deployMode,
		BatchSize:            snapshotCatchupBatchSize,
		MaxBatchesPerCollect: snapshotCatchupMaxBatches,
		WrapCollector: func(inner *collect.Service) gate.ReportCollector {
			tracker = &trackingCollector{inner: inner}
			return tracker
		},
	})
	if err != nil {
		cleanupCollector()
		return fmt.Errorf("init snapshot collector (state=%s): %w", colStatus.State, err)
	}
	t.Cleanup(cleanupCollector)
	sampler := &gate.OpsSampler{
		BaseURL:     env.cfg.officialURL,
		AdminAPIKey: env.cfg.adminAPIKey.Reveal(),
		HTTPClient:  siteHTTP,
	}
	agent.SnapshotFn = func(sctx context.Context) fleetproto.Heartbeat {
		return fleetproto.Heartbeat{
			Version:    previewGateVersion,
			Arch:       previewGateArch,
			Hostname:   previewSnapshotHostname,
			DeployMode: deployMode,
			Ops:        sampler.Sample(sctx),
		}
	}
	gateexec.RegisterSiteCall(agent.Registry(), gateexec.SiteCallDeps{
		OfficialBaseURL: env.cfg.officialURL,
		AdminAPIKey:     env.cfg.adminAPIKey.Reveal(),
		HTTPClient:      siteHTTP,
		FetchPluginStage: func(fctx context.Context, stageID, opID string) (sitecall.PluginStageBlob, error) {
			name, data, sum, err := cc.DownloadPluginStage(fctx, stageID, opID, sitecall.MaxPluginUploadBytes)
			if err != nil {
				return sitecall.PluginStageBlob{}, err
			}
			return sitecall.PluginStageBlob{Filename: name, Data: data, SHA256: sum}, nil
		},
	})

	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})

	// Run initial catch-up synchronously so real usage/catalog snapshots are ready
	// and we can report exact catch-up duration, memory bounds, and idle zero-write status.
	var memBefore, memPeak, memAfter runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memBefore)
	start := time.Now()
	var (
		rounds          int
		detectedVersion string
		lastUsageCursor int64
		totalUsageBkt   int
		totalKeyBkt     int
		totalUsers      int
		totalKeys       int
		totalAccounts   int
		totalGroups     int
	)
	for rounds < snapshotCatchupMaxRounds {
		rounds++
		if err := agent.HeartbeatOnce(ctx); err != nil {
			cancel()
			return fmt.Errorf("snapshot gate catchup round %d: %w", rounds, err)
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if m.HeapAlloc > memPeak.HeapAlloc {
			memPeak.HeapAlloc = m.HeapAlloc
		}
		if m.HeapInuse > memPeak.HeapInuse {
			memPeak.HeapInuse = m.HeapInuse
		}
		if m.Sys > memPeak.Sys {
			memPeak.Sys = m.Sys
		}
		had, rep := tracker.snapshotLast()
		if rep.Status != nil && rep.Status.OfficialVersion != "" {
			detectedVersion = rep.Status.OfficialVersion
		}
		totalUsageBkt += len(rep.UsageBuckets)
		totalKeyBkt += len(rep.KeyUsageBuckets)
		if rep.Catalog != nil {
			totalUsers += len(rep.Catalog.Users)
			totalKeys += len(rep.Catalog.APIKeys)
			totalAccounts += len(rep.Catalog.Accounts)
			totalGroups += len(rep.Catalog.Groups)
		}
		if rep.Cursor != nil {
			lastUsageCursor = rep.Cursor.UsageLogID
		}
		if !had {
			break
		}
		if rounds == 1 || rounds%10 == 0 {
			t.Logf("snapshot gate catchup round=%d usage_cursor=%d usage_bkt=%d key_bkt=%d heap_alloc_mb=%.1f elapsed=%s",
				rounds, lastUsageCursor, totalUsageBkt, totalKeyBkt, float64(m.HeapAlloc)/(1024*1024), time.Since(start).Round(time.Millisecond))
		}
	}
	catchupElapsed := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&memAfter)

	// Confirm idle heartbeat emits zero changes / zero writes.
	beforeIdleCommits := tracker.committed.Load()
	if err := agent.HeartbeatOnce(ctx); err != nil {
		cancel()
		return fmt.Errorf("snapshot gate idle check: %w", err)
	}
	idleHad, _ := tracker.snapshotLast()
	idleWrites := tracker.committed.Load() - beforeIdleCommits

	// Also read persisted site version from center DB.
	persistedVer := detectedVersion
	if st, qErr := f.panel.Database.Site.Query().Where(site.SiteKeyEQ(previewSnapshotSiteKey)).Only(ctx); qErr == nil && st.Sub2apiVersion != "" {
		persistedVer = st.Sub2apiVersion
	}
	t.Logf("snapshot gate online site=%s deploy_mode=%s official_version=%s persisted_version=%s catchup_rounds=%d usage_cursor=%d elapsed=%s usage_bkt=%d key_bkt=%d catalog=(users=%d keys=%d accounts=%d groups=%d) mem_mb=(before=%.1f peak_alloc=%.1f peak_inuse=%.1f after=%.1f sys_peak=%.1f) idle_has_changes=%v idle_commits=%d",
		previewSnapshotSiteKey, deployMode, detectedVersion, persistedVer, rounds, lastUsageCursor, catchupElapsed.Round(time.Millisecond),
		totalUsageBkt, totalKeyBkt, totalUsers, totalKeys, totalAccounts, totalGroups,
		float64(memBefore.HeapAlloc)/(1024*1024),
		float64(memPeak.HeapAlloc)/(1024*1024),
		float64(memPeak.HeapInuse)/(1024*1024),
		float64(memAfter.HeapAlloc)/(1024*1024),
		float64(memPeak.Sys)/(1024*1024),
		idleHad, idleWrites)

	wg.Add(1)
	go func(a *gate.Agent) {
		defer wg.Done()
		_ = a.Run(ctx)
	}(agent)
	return nil
}
