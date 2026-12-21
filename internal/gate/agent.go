package gate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const switchCenterCooldown = 10 * time.Minute

// SnapshotProvider supplies the current site/host state for heartbeats.
// Later tasks plug in read-only Sub2API collectors and health checks here.
type SnapshotProvider func(ctx context.Context) fleetproto.Heartbeat

// ReportCollector produces incremental reports using two-phase prepare/commit so
// Gate cursors advance only after the center acknowledges the heartbeat.
// *collect.Service satisfies this interface directly.
type ReportCollector interface {
	Prepare(ctx context.Context) (fleetproto.Report, uint64, error)
	Commit(token uint64) error
	Abort(token uint64)
}

// Agent runs the site-side Gate transport lifecycle.
type Agent struct {
	paths    Paths
	cfg      Config
	version  string
	center   *CenterClient
	registry *ExecutorRegistry
	hbState  HeartbeatState
	up       updater

	mu          sync.Mutex
	st          State
	switchTried time.Time

	HeartbeatEvery     time.Duration
	HeartbeatFullEvery time.Duration
	HostSampleEvery    time.Duration
	Concurrency        int
	SnapshotFn         SnapshotProvider
	Collector          ReportCollector
	ReplaceFn          func(ctx context.Context, version, sha256, binPath string) error
	ExternalHTTP       *http.Client
	CenterClientFn     func(cfg Config) (*CenterClient, error)
	nowFn              func() time.Time
}

// NewAgent loads persisted Gate identity & state from paths and initializes the agent.
func NewAgent(paths Paths, version string) (*Agent, error) {
	cfg, err := LoadConfig(paths.Config)
	if err != nil {
		return nil, err
	}
	cc, err := NewCenterClient(cfg)
	if err != nil {
		return nil, err
	}
	return newAgentWithClient(paths, cfg, version, cc), nil
}

// NewAgentWithClient constructs an Agent using a caller-supplied CenterClient
// (for example, for in-process testing or preview fixtures without opening a port).
func NewAgentWithClient(paths Paths, cfg Config, version string, cc *CenterClient) *Agent {
	return newAgentWithClient(paths, cfg, version, cc)
}

func newAgentWithClient(paths Paths, cfg Config, version string, cc *CenterClient) *Agent {
	if version == "" {
		version = "dev"
	}
	st := loadState(paths.State)
	if isRevokedMarkerPresent(paths.Revoked) {
		st.Revoked = true
	}
	return &Agent{
		paths:              paths,
		cfg:                cfg,
		version:            version,
		center:             cc,
		registry:           newExecutorRegistry(),
		st:                 st,
		HeartbeatEvery:     fleetproto.HeartbeatInterval,
		HeartbeatFullEvery: fleetproto.HeartbeatFullEvery,
		HostSampleEvery:    fleetproto.HostSampleEvery,
		Concurrency:        4,
		CenterClientFn:     NewCenterClient,
		nowFn:              time.Now,
	}
}

// RegisterExecutor registers a handler for the given command kind.
// Concrete business executors are registered by subsequent tasks.
func (a *Agent) RegisterExecutor(kind fleetproto.CommandKind, fn ExecutorFunc) {
	a.registry.Register(kind, fn)
}

// Registry returns the Agent's command executor registry.
func (a *Agent) Registry() *ExecutorRegistry {
	return a.registry
}

// CenterOrigin returns the currently configured center URL.
func (a *Agent) CenterOrigin() string {
	return a.center.Origin()
}

// DeviceID returns this Gate's opaque device ID.
func (a *Agent) DeviceID() string {
	return a.cfg.DeviceID
}

// SiteKey returns this Gate's opaque site key.
func (a *Agent) SiteKey() string {
	return a.cfg.SiteKey
}

// DownloadPluginStage fetches a one-time staged .s2plugin archive from the center
// bound to (stageID, opID), enforcing size limits and SHA-256 verification.
func (a *Agent) DownloadPluginStage(ctx context.Context, stageID, opID string, maxBytes int64) (string, []byte, string, error) {
	if a.center == nil {
		return "", nil, "", errors.New("gate center client unavailable")
	}
	return a.center.DownloadPluginStage(ctx, stageID, opID, maxBytes)
}

func (a *Agent) isRevoked() bool {
	if a.center.Revoked() {
		return true
	}
	a.mu.Lock()
	rev := a.st.Revoked
	a.mu.Unlock()
	if rev {
		return true
	}
	return isRevokedMarkerPresent(a.paths.Revoked)
}

func (a *Agent) persistRevocation() error {
	a.mu.Lock()
	a.st.Revoked = true
	err1 := a.st.save(a.paths.State)
	a.mu.Unlock()
	err2 := writeRevokedMarker(a.paths.Revoked)
	return errors.Join(err1, err2)
}

// Run starts heartbeat, revocation monitor, and long-poll command loops until ctx
// is cancelled or the device is revoked by the center.
func (a *Agent) Run(ctx context.Context) error {
	if a.isRevoked() {
		_ = a.persistRevocation()
		return ErrGateRevoked
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	w := newWorkerRunner(a.Concurrency)
	defer func() {
		cancel()
		w.stop()
		wg.Wait()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		hbEvery := a.HeartbeatEvery
		if hbEvery <= 0 {
			hbEvery = fleetproto.HeartbeatInterval
		}
		for {
			if err := a.HeartbeatOnce(ctx); err != nil {
				if errors.Is(err, ErrGateRevoked) {
					_ = a.persistRevocation()
					cancel()
					return
				}
				if ctx.Err() == nil {
					slog.Warn("gate heartbeat failed", "error", err)
				}
			}
			if !sleepCtx(ctx, hbEvery) {
				return
			}
		}
	}()

	for ctx.Err() == nil {
		if err := a.pollOnce(ctx, w); err != nil {
			if errors.Is(err, ErrGateRevoked) {
				_ = a.persistRevocation()
				return ErrGateRevoked
			}
			if ctx.Err() == nil {
				slog.Warn("gate poll failed", "error", err)
				sleepCtx(ctx, 5*time.Second)
			}
		}
	}
	if a.center.Revoked() {
		_ = a.persistRevocation()
		return ErrGateRevoked
	}
	return ctx.Err()
}

// HeartbeatOnce builds and sends one incremental or full calibration heartbeat.
// When Collector is configured, any pending report is attached and committed only
// after the center confirms receipt (matching digest and NeedFull == false).
func (a *Agent) HeartbeatOnce(ctx context.Context) error {
	if a.isRevoked() {
		return ErrGateRevoked
	}
	var snap fleetproto.Heartbeat
	if a.SnapshotFn != nil {
		snap = a.SnapshotFn(ctx)
	}
	var reportToken uint64
	if a.Collector != nil {
		report, tok, err := a.Collector.Prepare(ctx)
		if err != nil {
			slog.Warn("gate collector prepare failed", "error", err)
			if report.Status != nil {
				repCopy := report
				snap.Report = &repCopy
			}
		} else if tok != 0 && report.HasChanges() {
			repCopy := report
			snap.Report = &repCopy
			reportToken = tok
		} else if tok != 0 {
			a.Collector.Abort(tok)
		}
	}
	if snap.Version == "" {
		snap.Version = a.version
	}
	if snap.Arch == "" {
		snap.Arch = runtime.GOARCH
	}
	if snap.Hostname == "" {
		snap.Hostname, _ = os.Hostname()
	}
	snap.CenterURL = a.center.Origin()
	snap.SelfUpdate = a.updateStatus()

	now := a.nowFn()
	wire, err := a.hbState.Prepare(snap, now, a.HeartbeatFullEvery, a.HostSampleEvery)
	if err != nil {
		return err
	}
	var reply fleetproto.HeartbeatReply
	if _, err := a.center.Call(ctx, http.MethodPost, "/gate/heartbeat", wire, &reply); err != nil {
		return err
	}
	if reply.Protocol != fleetproto.HeartbeatProtocol {
		return errors.New("unsupported heartbeat reply protocol")
	}
	a.hbState.Acknowledge(wire, reply, now)
	if reportToken != 0 && !reply.NeedFull && reply.Digest == wire.Digest {
		if err := a.Collector.Commit(reportToken); err != nil {
			return fmt.Errorf("commit report cursor: %w", err)
		}
	}
	if reply.CommandPublicKey != "" && reply.CommandKeyID != "" {
		if a.center.UpdateCommandKey(reply.CommandPublicKey, reply.CommandKeyID) {
			a.mu.Lock()
			a.cfg.CommandPublicKey = reply.CommandPublicKey
			a.cfg.CommandKeyID = reply.CommandKeyID
			cfg := a.cfg
			a.mu.Unlock()
			if a.paths.Config != "" {
				_ = SaveConfig(a.paths.Config, cfg)
			}
		}
	}
	a.followCenterRelease(ctx, reply.Release)
	wantCenter := strings.TrimRight(strings.TrimSpace(reply.CenterURL), "/")
	if wantCenter != "" && wantCenter != snap.CenterURL && !fleetproto.IsLoopbackURL(snap.CenterURL) {
		if err := a.SwitchCenter(ctx, wantCenter); err != nil {
			slog.Warn("center switch rejected", "target", wantCenter, "error", err)
		}
	}
	return nil
}

// SwitchCenter authenticates against targetCenter using this device's existing
// keypair before atomically updating the persisted config and active client.
func (a *Agent) SwitchCenter(ctx context.Context, targetCenter string) error {
	targetCenter = strings.TrimRight(strings.TrimSpace(targetCenter), "/")
	if err := fleetproto.ValidateCenterURL(targetCenter); err != nil {
		return err
	}
	a.mu.Lock()
	if !a.switchTried.IsZero() && a.nowFn().Sub(a.switchTried) < switchCenterCooldown {
		a.mu.Unlock()
		return nil
	}
	a.switchTried = a.nowFn()
	probeCfg := a.cfg
	probeCfg.Center = targetCenter
	a.mu.Unlock()

	factory := a.CenterClientFn
	if factory == nil {
		factory = NewCenterClient
	}
	probe, err := factory(probeCfg)
	if err != nil {
		return err
	}
	if _, err := probe.bearer(ctx); err != nil {
		return fmt.Errorf("center switch auth failed: %w", err)
	}
	a.mu.Lock()
	a.cfg.Center = targetCenter
	cfg := a.cfg
	a.mu.Unlock()
	if a.paths.Config != "" {
		if err := SaveConfig(a.paths.Config, cfg); err != nil {
			return err
		}
	}
	if err := a.center.SetOrigin(targetCenter); err != nil {
		return err
	}
	a.hbState.Reset()
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
