package testkit

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/router"
)

func previewVite(static http.Handler, mode string, isDocRoute func(string) bool) (http.Handler, error) {
	host := "127.0.0.1"
	switch mode {
	case "":
		return static, nil
	case "docker":
		host = "host.docker.internal"
	case "local":
	default:
		return nil, fmt.Errorf("PANEL_TEST_BROWSER_VITE must be local or docker")
	}
	target := url.URL{Scheme: "http", Host: net.JoinHostPort(host, "28742")}
	return previewViteForTarget(static, &target, isDocRoute), nil
}

func previewViteForTarget(static http.Handler, target *url.URL, isDocRoute ...func(string) bool) http.Handler {
	matchDoc := router.IsPanelDocumentRoute
	if len(isDocRoute) > 0 && isDocRoute[0] != nil {
		matchDoc = isDocRoute[0]
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{Timeout: time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 20 * time.Second
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.Out.Host = browserFixtureAddr
			request.Out.Header.Del("Cookie")
			request.Out.Header.Del("Authorization")
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Set-Cookie")
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		document := matchDoc(path)
		development := path == "/__vite_hmr" || strings.HasPrefix(path, "/src/") || strings.HasPrefix(path, "/@vite/") ||
			strings.HasPrefix(path, "/@id/") || strings.HasPrefix(path, "/@fs/") || strings.HasPrefix(path, "/node_modules/") || path == "/@react-refresh"
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !document && !development {
			static.ServeHTTP(w, r)
			return
		}
		if r.Host != browserFixtureAddr || r.URL.Path == "/__vite_hmr" && r.Header.Get("Origin") != "http://"+browserFixtureAddr {
			http.Error(w, "Invalid preview origin", http.StatusForbidden)
			return
		}
		policy := w.Header().Get("Content-Security-Policy")
		if document {
			devPolicy := strings.Replace(policy, "script-src 'self'", "script-src 'self' 'unsafe-inline'", 1)
			devPolicy = strings.Replace(devPolicy, "connect-src 'self'", "connect-src 'self' ws://"+browserFixtureAddr, 1)
			w.Header().Set("Content-Security-Policy", devPolicy)
		}
		requestProxy := *proxy
		requestProxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, _ error) {
			w.Header().Set("Content-Security-Policy", policy)
			static.ServeHTTP(w, r)
		}
		requestProxy.ServeHTTP(w, r)
	})
}

func RunBrowserFixture(t *testing.T) {
	configured := os.Getenv("PANEL_TEST_BROWSER_ADDR")
	if configured == "" {
		t.Skip("set PANEL_TEST_BROWSER_ADDR to enable the fixed-port browser fixture")
	}
	if configured != browserFixtureAddr {
		t.Fatalf("the browser fixture is fixed at %s", browserFixtureAddr)
	}
	address := browserFixtureAddr
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("the browser fixture must bind to IPv4 loopback")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	distDir := "web/dist"
	if info, err := os.Stat(distDir + "/index.html"); err != nil || !info.Mode().IsRegular() {
		if info2, err2 := os.Stat("../../web/dist/index.html"); err2 == nil && info2.Mode().IsRegular() {
			distDir = "../../web/dist"
		} else {
			t.Fatal("build the web bundle first")
		}
	}
	previewMode := strings.ToLower(strings.TrimSpace(os.Getenv("PANEL_PREVIEW_MODE")))
	if previewMode == "" {
		previewMode = "center"
	}
	if previewMode != "center" && previewMode != "standalone" {
		t.Fatalf("PANEL_PREVIEW_MODE must be center or standalone, got %q", previewMode)
	}
	standaloneMode := previewMode == "standalone"
	upstreamMode, err := resolvePreviewUpstreamMode()
	if err != nil {
		t.Fatal(err)
	}
	snapshotMode := upstreamMode == "snapshot"
	var snapshotEnv *snapshotPreviewEnv
	if snapshotMode {
		snapshotEnv, err = loadSnapshotPreviewEnv(t)
		if err != nil {
			t.Fatalf("snapshot upstream unavailable: %v", err)
		}
		t.Logf("snapshot upstream verified (official=%s ro_role=%s runtime_dir=%s)",
			snapshotEnv.cfg.officialURL, snapshotEnv.cfg.roRole, snapshotEnv.cfg.runtimeDir)
	}

	files := router.SPAFileServer(os.DirFS(distDir))
	isDocRoute := router.IsPanelDocumentRoute
	if standaloneMode {
		files = router.SPAFileServerForStandalone(os.DirFS(distDir))
		isDocRoute = router.IsStandaloneDocumentRoute
	}
	previewFiles := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isDocRoute(r.URL.Path) || strings.HasSuffix(r.URL.Path, ".html") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
	frontend, err := previewVite(previewFiles, os.Getenv("PANEL_TEST_BROWSER_VITE"), isDocRoute)
	if err != nil {
		t.Fatal(err)
	}
	var previewKV platform.KV
	if rawRedis := strings.TrimSpace(os.Getenv("PANEL_TEST_REDIS_URL")); rawRedis != "" {
		kv, err := platform.OpenRedis(context.Background(), rawRedis)
		if err != nil {
			t.Fatalf("connect preview redis: %v", err)
		}
		t.Cleanup(func() { _ = kv.Close() })
		previewKV = kv
	}
	var f *fixture
	if snapshotMode {
		scopedURL, schemaName := pgtest.IsolatedSchema(t, "preview_snapshot")
		f = setupFixtureWithURL(t, frontend, previewKV, scopedURL, "http://"+listener.Addr().String())
		t.Logf("snapshot preview using isolated panel schema %s", schemaName)
	} else {
		f = setupFixtureWithKV(t, frontend, previewKV, "http://"+listener.Addr().String())
	}
	devSecret := strings.TrimSpace(os.Getenv("PANEL_TEST_SESSION_SECRET"))
	if devSecret == "" {
		devSecret = "sub2api-panel-dev-browser-fixture-session-secret-v1"
	}
	f.panel.Secret = devSecret
	f.panel.SecretBox = nil
	f.panel.Sessions = platform.NewSessionsWithStores(f.panel.Database, previewKV, devSecret)
	t.Logf("preview mode=%s sessions and gatehub initialized (redis=%v prefix=%s)", previewMode, previewKV != nil, platform.RedisPrefix)
	if os.Getenv("PANEL_TEST_BROWSER_UPDATE") == "1" {
		setupUpdateFixture(t, f)
	}
	if path := os.Getenv("PANEL_TEST_BROWSER_USAGE_FILE"); path != "" {
		if err := f.loadPreviewUsage(path); err != nil {
			t.Fatal(err)
		}
		f.panel.UsageHub.Build = f.buildPreviewUsageSnapshot
		f.panel.UsageSampleVersion = previewSampleVersion
		t.Logf("loaded %d anonymized usage records (%s)", len(f.usageRows), previewSampleVersion)
	}
	if path := os.Getenv("PANEL_TEST_BROWSER_CATALOG_FILE"); path != "" {
		if err := f.loadPreviewCatalog(path); err != nil {
			t.Fatal(err)
		}
		t.Logf("loaded anonymized preview catalog")
	} else if !(snapshotMode && standaloneMode) {
		f.applyDefaultPreviewSeed(os.Getenv("PANEL_TEST_BROWSER_USAGE_FILE") == "")
		t.Logf("loaded default preview catalog")
	}
	var standaloneMock *standaloneOfficialMock
	if standaloneMode {
		if snapshotMode {
			if err := configureSnapshotStandalonePreview(t, f, snapshotEnv, frontend, previewKV, "http://"+listener.Addr().String(), devSecret); err != nil {
				t.Fatalf("configure snapshot standalone preview: %v", err)
			}
			t.Logf("configured snapshot standalone preview official=%s site=%s", f.panel.Official, previewSnapshotSiteKey)
		} else {
			standaloneMock, err = configureStandalonePreview(t, f, frontend, previewKV, "http://"+listener.Addr().String(), devSecret)
			if err != nil {
				t.Fatalf("configure standalone preview: %v", err)
			}
			t.Logf("configured standalone preview official mock at %s (site=%s)", f.panel.Official, previewSingleSiteKey)
		}
	} else if f.panel != nil && f.panel.Database != nil {
		if err := seedFleetPreview(context.Background(), f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
			t.Fatalf("seed fleet preview: %v", err)
		}
		if snapshotMode {
			if err := seedSnapshotSite(context.Background(), f.panel.Database, "gate"); err != nil {
				t.Fatalf("seed snapshot site: %v", err)
			}
			t.Logf("seeded multi-site fleet preview data + snapshot site %s", previewSnapshotSiteKey)
		} else {
			t.Logf("seeded multi-site fleet preview data")
		}
		f.panel.DevAccounts = previewOperatorDevAccounts()
	}
	if !(snapshotMode && standaloneMode) {
		seedPreviewPatrol(t, f.panel)
		seedPreviewLedger(t, f)
	}
	var (
		onlineCount  int
		offlineCount int
	)
	if standaloneMode && !snapshotMode {
		onlineCount, offlineCount, err = f.startPreviewGateSpecs(t, context.Background(), previewSiteSpecs()[:1])
	} else if !standaloneMode {
		onlineCount, offlineCount, err = f.startPreviewGates(t, context.Background())
	}
	if err != nil {
		t.Fatalf("start preview gates: %v", err)
	}
	if snapshotMode {
		deployMode := "gate"
		if standaloneMode {
			deployMode = "standalone"
		}
		if err := startSnapshotPreviewGate(t, context.Background(), f, snapshotEnv, deployMode); err != nil {
			t.Fatalf("start snapshot preview gate: %v", err)
		}
		onlineCount++
	}
	t.Logf("started %d in-process preview gate agents (%d intentionally offline: %s)", onlineCount, offlineCount, previewOfflineSiteKey)
	previewMux := newPreviewMux(f, standaloneMock)
	if snapshotMode && standaloneMode {
		usageProxy, err := newSnapshotUsageProxy(snapshotEnv.cfg.officialURL)
		if err != nil {
			t.Fatalf("init snapshot usage proxy: %v", err)
		}
		previewMux = http.NewServeMux()
		previewMux.Handle("/", f.app)
		previewMux.Handle("GET /v1/usage", usageProxy)
	}
	server := &http.Server{Handler: previewMux, ReadHeaderTimeout: 5 * time.Second}
	t.Logf("browser fixture ready at http://%s (mode=%s upstream=%s)", listener.Addr(), previewMode, upstreamMode)
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		t.Fatal(err)
	}
}

func newPreviewMux(f *fixture, standaloneMock *standaloneOfficialMock) *http.ServeMux {
	previewMux := http.NewServeMux()
	previewMux.Handle("/", f.app)
	if standaloneMock != nil {
		previewMux.HandleFunc("GET /v1/usage", standaloneMock.servePublicKeyUsage)
		previewMux.HandleFunc("GET /api/v1/plugin-ui/", standaloneMock.ServeHTTP)
	} else {
		previewMux.HandleFunc("GET /v1/usage", f.previewPublicKeyUsage)
	}
	return previewMux
}

func defaultProtocolForPlatform(plat string) string {
	switch plat {
	case "anthropic":
		return "anthropic-messages"
	case "gemini":
		return "gemini"
	default:
		return "openai-chat"
	}
}

func seedPreviewPatrol(t *testing.T, app *core.Server) {
	t.Helper()
	if app.Database == nil {
		return
	}
	ctx := context.Background()
	sites, err := app.Database.Site.Query().Order(site.ByID()).All(ctx)
	if err != nil || len(sites) == 0 {
		return
	}
	siteByKey := make(map[string]int64, len(sites))
	for _, st := range sites {
		siteByKey[st.SiteKey] = int64(st.ID)
	}
	fallbackSiteID := int64(sites[0].ID)
	siteIDFor := func(key string) int64 {
		if id, ok := siteByKey[key]; ok {
			return id
		}
		return fallbackSiteID
	}

	now := time.Now()
	// Intentionally include the same group_id (8) across two different sites to verify isolation.
	specs := []struct {
		siteKey  string
		id       int64
		name     string
		platform string
		rate     float64
		engine   string
		model    string
		effort   string
		minUsers int
	}{
		{previewSingleSiteKey, 8, "Example", "openai", 1.0, "lmfpd", "gpt-5.4", "low", 3},
		{previewSingleSiteKey, 9, "Anthropic 编码直连池", "anthropic", 0.25, "lmfpd", "claude-sonnet-4-6", "medium", 3},
		{"site-hk-01", 8, "HK-01 主力 OpenAI", "openai", 0.85, "lmfpd", "gpt-5.4", "low", 3},
		{"site-sg-02", 10, "Gemini 轻量弹性组", "gemini", 0.12, "custom", "gemini-2.5-flash", "low", 5},
	}
	if n, err := app.Database.PatrolPolicy.Query().Count(ctx); err != nil {
		return
	} else if n > 0 {
		for _, g := range specs {
			sid := siteIDFor(g.siteKey)
			if stale, _ := app.Database.PatrolPolicy.Query().Where(patrolpolicy.SiteIDEQ(sid), patrolpolicy.GroupIDEQ(g.id), patrolpolicy.GroupNameEQ("旗舰满血高并发主力通道 · 生产级粘性会话保障组")).Exist(ctx); stale {
				_, _ = app.Database.PatrolPolicy.Update().Where(patrolpolicy.SiteIDEQ(sid), patrolpolicy.GroupIDEQ(g.id)).SetGroupName(g.name).Save(ctx)
				_, _ = app.Database.PatrolRun.Update().Where(patrolrun.SiteIDEQ(sid), patrolrun.GroupIDEQ(g.id)).SetGroupName(g.name).Save(ctx)
			}
		}
		return
	}
	seenKeys := make(map[string]bool)
	for _, g := range specs {
		sid := siteIDFor(g.siteKey)
		// In single-site standalone mode, avoid duplicating two policies with the same group_id on one site.
		dedupKey := fmt.Sprintf("%d:%d", sid, g.id)
		if seenKeys[dedupKey] {
			continue
		}
		seenKeys[dedupKey] = true

		pol, pErr := app.Database.PatrolPolicy.Create().
			SetSiteID(sid).
			SetGroupID(g.id).
			SetGroupName(g.name).
			SetPlatform(g.platform).
			SetRateMultiplier(g.rate).
			SetEnabled(true).
			SetPublicVisible(true).
			SetEngine(g.engine).
			SetModel(g.model).
			SetProtocol(defaultProtocolForPlatform(g.platform)).
			SetEffort(g.effort).
			SetWindowMinutes(15).
			SetMinActiveUsers(g.minUsers).
			SetMinWindowRequests(15).
			SetPeakActiveUsers(15).
			SetIntervalMinutes(30).
			SetPeakIntervalMinutes(15).
			SetRecheckMinutes(5).
			SetDailyTokenLimit(300000).
			SetDailyBudgetCents(200).
			SetNextCheckAt(now.Add(18 * time.Minute).Unix()).
			SetUpdatedAt(now.Unix()).
			Save(ctx)
		if pErr != nil {
			continue
		}

		for i := 59; i >= 0; i-- {
			ts := now.Add(-time.Duration(i*30) * time.Minute)
			verdict := "ok"
			trigger := "scheduled"
			inTok, outTok, reasonTok, cacheTok, durMs, ttftMs := int64(4280), int64(192), int64(148), int64(3840), int64(14200+(i%7)*950), int64(320+(i%5)*45)
			summary := "数字分布特征与目标模型家族一致，回答命中独立数字 14"
			reply := "Comparing lemon and strawberry candy counts after replacement...\n\n14"
			conf := 0.96
			if i%13 == 5 {
				verdict = "skipped_idle"
				trigger = "idle_skip"
				inTok, outTok, reasonTok, cacheTok, durMs, ttftMs = 0, 0, 0, 0, 0, 0
				summary = "近 15 分钟仅 1 名活跃用户（阈值 3），自动静默免检省 Token"
				reply = ""
			} else if g.id == 10 && (i == 11 || i == 1) {
				verdict = "degraded"
				conf = 0.41
				summary = "流式输出特征疑似跨档降级，已触发短周期复检"
			}
			create := app.Database.PatrolRun.Create().
				SetSiteID(sid).
				SetPolicyID(pol.ID).
				SetGroupID(g.id).
				SetGroupName(g.name).
				SetTrigger(trigger).
				SetVerdict(verdict).
				SetEngine(g.engine).
				SetModel(g.model).
				SetEffort(g.effort).
				SetActiveUsers(max(1, (i%8)+1)).
				SetWindowRequests(int64((i % 19) + 4)).
				SetDurationMs(durMs).
				SetTtftMs(ttftMs).
				SetInputTokens(inTok).
				SetOutputTokens(outTok).
				SetReasoningTokens(reasonTok).
				SetCachedTokens(cacheTok).
				SetEstimatedMicros(inTok*3 + outTok*15).
				SetSummary(summary).
				SetReplyExcerpt(reply).
				SetCreatedAt(ts)
			if verdict != "skipped_idle" {
				create.SetConfidence(conf).SetPredictedModel(g.model)
			}
			_, _ = create.Save(ctx)
		}
	}
}
