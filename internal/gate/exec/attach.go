package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/gate/collect"
	"sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/selfupdate"
	officialent "sub2api-panel/official"
)

const (
	errCodeCapabilityUnavailable = "capability_unavailable"

	capabilityOfficialURL  = "official_url"
	capabilityAdminAPIKey  = "admin_api_key"
	capabilityConfigCheck  = string(fleetproto.CommandSiteConfigCheck)
	capabilityConfigApply  = string(fleetproto.CommandSiteConfigApply)
	capabilitySiteUpgrade  = string(fleetproto.CommandSiteUpgrade)
	capabilitySiteRollback = string(fleetproto.CommandSiteRollback)
	capabilityPatrolRun    = string(fleetproto.CommandPatrolRun)
	capabilityUninstall    = string(fleetproto.CommandUninstall)
)

// LocalServiceOptions configures AttachLocalServices so production roles and
// testkit previews share one unified Gate wiring path while injecting only
// transports, databases, or optional host adapters.
type LocalServiceOptions struct {
	DeployMode           string
	OfficialDB           *officialent.Client
	OfficialHTTPClient   *http.Client
	PublicHTTPClient     *http.Client
	PublicDialer         *platform.PublicDialer
	IdempotencyStore     IdempotencyStore
	SiteCallRegistry     *sitecall.Registry
	FetchPluginStage     sitecall.PluginStageFetcher
	Settings             AdminSettingsClient
	UpgradeRunner        UpgradeRunner
	UpgradeFS            UpgradeFS
	UpgradeCmd           CommandExecutor
	DeployFS             DeploymentFS
	DetectOptions        *DetectOptions
	CurrentVersion       func() string
	BatchSize            int
	MaxBatchesPerCollect int
	MaxOpenHours         int
	WrapCollector        func(*collect.Service) gate.ReportCollector
	SnapshotFn           gate.SnapshotProvider
	DisableOpsSampler    bool
	Logger               *slog.Logger
	Now                  func() time.Time
}

// LocalServicesResult reports collector attach outcome, missing host
// capabilities, and the cleanup hook for any opened local resources.
type LocalServicesResult struct {
	Collector           gate.CollectorStatus
	CollectorErr        error
	MissingCapabilities []string
	Cleanup             func()
}

// AttachLocalServices is the single authoritative entry point that wires all
// Gate local services onto agent: read-only DB collector, OpsSampler,
// built-in business command executors, sitecall executors, site config/upgrade
// executors, gate.self_update, and controlled capability-unavailable handlers
// for unimplemented protocol commands.
func AttachLocalServices(ctx context.Context, agent *gate.Agent, paths gate.Paths, localCfg gate.LocalConfig, opts LocalServiceOptions) LocalServicesResult {
	noop := func() {}
	if agent == nil {
		return LocalServicesResult{Cleanup: noop}
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}

	officialURL := strings.TrimRight(strings.TrimSpace(localCfg.SiteOfficialURL), "/")
	adminKey := localCfg.AdminKey.Reveal()

	// 1. Attach read-only official DB collector (explicitly reports unconfigured/incompatible/error).
	colStatus, cleanupCol, colErr := gate.AttachCollector(ctx, agent, gate.CollectorAttachOptions{
		OfficialDB:           opts.OfficialDB,
		OfficialDatabaseURL:  localCfg.OfficialDatabaseURL,
		OfficialURL:          officialURL,
		HTTPClient:           opts.OfficialHTTPClient,
		DataDir:              paths.DataDir,
		DeployMode:           opts.DeployMode,
		BatchSize:            opts.BatchSize,
		MaxBatchesPerCollect: opts.MaxBatchesPerCollect,
		MaxOpenHours:         opts.MaxOpenHours,
		WrapCollector:        opts.WrapCollector,
		Now:                  opts.Now,
	})
	if colErr != nil {
		log.Warn("gate collector attach completed with warning", "state", colStatus.State, "reason", colStatus.Reason)
	}
	if cleanupCol == nil {
		cleanupCol = noop
	}

	var detectedVer atomic.Value
	if colStatus.OfficialVersion != "" {
		detectedVer.Store(colStatus.OfficialVersion)
	}

	// 2. Determine site settings client, host upgrade runner, and capability gaps honestly.
	settingsClient := opts.Settings
	if settingsClient == nil && officialURL != "" && adminKey != "" {
		cli, err := NewHTTPAdminSettingsClient(officialURL, adminKey)
		if err != nil {
			log.Warn("gate admin settings client disabled", "error", err)
		} else {
			if opts.OfficialHTTPClient != nil {
				cli.HTTPClient = opts.OfficialHTTPClient
			}
			settingsClient = cli
		}
	}

	detectOpts := DetectOptions{
		OnePanelDBPath:   localCfg.SiteOnePanelDB,
		OnePanelAppsDir:  localCfg.SiteOnePanelAppsDir,
		ComposeDirs:      append([]string(nil), localCfg.SiteComposeDirs...),
		SystemdUnitPaths: append([]string(nil), localCfg.SiteSystemdUnits...),
	}
	if opts.DetectOptions != nil {
		detectOpts = *opts.DetectOptions
	}

	upgradeRunner := opts.UpgradeRunner
	var upgradeReasons []string
	if upgradeRunner == nil {
		pubHTTP := opts.PublicHTTPClient
		if pubHTTP == nil && opts.PublicDialer != nil {
			dialer := *opts.PublicDialer
			tr := &http.Transport{
				Proxy:                 nil,
				DialContext:           dialer.DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
				IdleConnTimeout:       30 * time.Second,
				MaxIdleConnsPerHost:   4,
			}
			pubHTTP = &http.Client{
				Timeout:   2 * time.Minute,
				Transport: tr,
				CheckRedirect: func(req *http.Request, via []*http.Request) error {
					if len(via) >= 5 {
						return platform.ErrPublicRedirectLimit
					}
					_, err := platform.ValidatePublicURL(req.URL.String(), false)
					return err
				},
			}
		}
		runnerOpts := HostUpgradeRunnerOptions{
			DataDir:             paths.DataDir,
			OfficialURL:         officialURL,
			OfficialDatabaseURL: localCfg.OfficialDatabaseURL.Reveal(),
			OfficialDB:          opts.OfficialDB,
			OfficialHTTPClient:  opts.OfficialHTTPClient,
			PublicHTTPClient:    pubHTTP,
			DeployFS:            opts.DeployFS,
			UpgradeFS:           opts.UpgradeFS,
			Cmd:                 opts.UpgradeCmd,
			DetectOptions:       detectOpts,
			Now:                 opts.Now,
			Logger:              log,
		}
		_, upgradeReasons = ProbeUpgradeCapabilities(ctx, runnerOpts)
		if len(upgradeReasons) == 0 {
			upgradeRunner = NewHostUpgradeRunner(runnerOpts)
		} else {
			log.Info("gate host upgrade runner disabled; reporting missing capabilities", "reasons", upgradeReasons)
		}
	}

	missing := computeMissingCapabilities(officialURL, adminKey, settingsClient, upgradeRunner, upgradeReasons)

	// 3. Wire heartbeat snapshot provider (OpsSampler + missing capabilities).
	var sampler *gate.OpsSampler
	if !opts.DisableOpsSampler && officialURL != "" && adminKey != "" {
		sampler = &gate.OpsSampler{
			BaseURL:     officialURL,
			AdminAPIKey: adminKey,
			HTTPClient:  opts.OfficialHTTPClient,
		}
	}
	baseSnap := opts.SnapshotFn
	if baseSnap == nil {
		baseSnap = agent.SnapshotFn
	}
	agent.SnapshotFn = func(sctx context.Context) fleetproto.Heartbeat {
		var hb fleetproto.Heartbeat
		if baseSnap != nil {
			hb = baseSnap(sctx)
		}
		if sampler != nil && hb.Ops == nil {
			hb.Ops = sampler.Sample(sctx)
		}
		if len(missing) > 0 && len(hb.MissingCapabilities) == 0 {
			hb.MissingCapabilities = append([]string(nil), missing...)
		}
		return hb
	}

	// 4. Register built-in business executors (site.health_check, account.*, user.action, redeem.issue, exit.probe).
	Register(agent.Registry(), Deps{
		OfficialBaseURL:  officialURL,
		AdminKey:         adminKey,
		OfficialClient:   opts.OfficialHTTPClient,
		PublicHTTPClient: opts.PublicHTTPClient,
		PublicDialer:     opts.PublicDialer,
		IdempotencyStore: opts.IdempotencyStore,
		Logger:           log,
		Now:              opts.Now,
	})

	// 5. Register allowlisted sitecall executors (site.query, site.mutate).
	fetchStage := opts.FetchPluginStage
	if fetchStage == nil {
		fetchStage = func(fctx context.Context, stageID, opID string) (sitecall.PluginStageBlob, error) {
			name, data, sum, err := agent.DownloadPluginStage(fctx, stageID, opID, sitecall.MaxPluginUploadBytes)
			if err != nil {
				return sitecall.PluginStageBlob{}, err
			}
			return sitecall.PluginStageBlob{Filename: name, Data: data, SHA256: sum}, nil
		}
	}
	RegisterSiteCall(agent.Registry(), SiteCallDeps{
		OfficialBaseURL:  officialURL,
		AdminAPIKey:      adminKey,
		HTTPClient:       opts.OfficialHTTPClient,
		Registry:         opts.SiteCallRegistry,
		Logger:           log,
		FetchPluginStage: fetchStage,
	})

	// 6. Register site config/upgrade/rollback executors (site.config_check, site.config_apply, site.upgrade, site.rollback).
	currentVer := opts.CurrentVersion
	if currentVer == nil {
		currentVer = func() string {
			v, _ := detectedVer.Load().(string)
			return v
		}
	}
	RegisterSiteExecutors(agent, SiteExecutorDeps{
		Settings:       settingsClient,
		UpgradeRunner:  upgradeRunner,
		DeployFS:       opts.DeployFS,
		DetectOptions:  detectOpts,
		CurrentVersion: currentVer,
	})

	// 7. Register gate.self_update wired to the agent's existing verified self-update pipeline.
	agent.RegisterExecutor(fleetproto.CommandSelfUpdate, newSelfUpdateExecutor(agent, ctx))

	// 8. Register explicit capability_unavailable executors for protocol commands without a local implementation yet.
	agent.RegisterExecutor(fleetproto.CommandPatrolRun, newUnavailableExecutor(fleetproto.CommandPatrolRun, "patrol execution is not enabled on this gate"))
	agent.RegisterExecutor(fleetproto.CommandUninstall, newUnavailableExecutor(fleetproto.CommandUninstall, "remote gate uninstall is not enabled on this gate"))

	return LocalServicesResult{
		Collector:           colStatus,
		CollectorErr:        colErr,
		MissingCapabilities: missing,
		Cleanup:             cleanupCol,
	}
}

func computeMissingCapabilities(officialURL, adminKey string, settings AdminSettingsClient, upgradeRunner UpgradeRunner, upgradeReasons []string) []string {
	var out []string
	if officialURL == "" {
		out = append(out, capabilityOfficialURL)
	}
	if adminKey == "" {
		out = append(out, capabilityAdminAPIKey)
	}
	if settings == nil {
		out = append(out, capabilityConfigCheck, capabilityConfigApply)
	}
	if upgradeRunner == nil {
		out = append(out, capabilitySiteUpgrade, capabilitySiteRollback)
		out = append(out, upgradeReasons...)
	}
	out = append(out, capabilityPatrolRun, capabilityUninstall)
	seen := make(map[string]struct{}, len(out))
	dedup := make([]string, 0, len(out))
	for _, item := range out {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, dup := seen[item]; dup {
			continue
		}
		seen[item] = struct{}{}
		dedup = append(dedup, item)
	}
	sort.Strings(dedup)
	return dedup
}

func newUnavailableExecutor(kind fleetproto.CommandKind, msg string) gate.ExecutorFunc {
	return func(context.Context, fleetproto.CommandEnvelope) (json.RawMessage, error) {
		return nil, newCmdError(errCodeCapabilityUnavailable, fmt.Sprintf("%s: %s", kind, msg), false)
	}
}

func newSelfUpdateExecutor(agent *gate.Agent, rootCtx context.Context) gate.ExecutorFunc {
	return func(_ context.Context, cmd fleetproto.CommandEnvelope) (json.RawMessage, error) {
		var rel fleetproto.ReleaseTarget
		if err := decodeStrict(cmd.Payload, &rel); err != nil {
			return nil, err
		}
		if !selfupdate.SafeVersion(rel.Version) {
			return nil, newCmdError(errCodeInvalidInput, "invalid release version", false)
		}
		hasMirror := len(rel.URLs) > 0 && isLowerHexSHA256(strings.ToLower(rel.SHA256))
		hasCenter := isLowerHexSHA256(strings.ToLower(rel.CenterSHA256)) && rel.CenterSize >= 0
		if !hasMirror && !hasCenter {
			return nil, newCmdError(errCodeInvalidInput, "valid mirror or center sha256 digest is required", false)
		}
		if rootCtx == nil {
			rootCtx = context.Background()
		}
		if err := agent.TriggerSelfUpdate(rootCtx, rel); err != nil {
			return nil, newCmdError(errCodeConflict, err.Error(), true)
		}
		return marshalJSON(struct {
			Version string `json:"version"`
			State   string `json:"state"`
		}{
			Version: rel.Version,
			State:   "started",
		})
	}
}
