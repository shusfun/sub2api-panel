package cli

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

func resolveGateDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("GATE_DATA_DIR")); dir != "" {
		return dir
	}
	if panelDir := strings.TrimSpace(os.Getenv("PANEL_DATA_DIR")); panelDir != "" {
		return filepath.Join(panelDir, "gate")
	}
	slog.Error("missing configuration", "name", "GATE_DATA_DIR")
	os.Exit(2)
	return ""
}

func runGateRole(ctx context.Context, version string) {
	dataDir := resolveGateDataDir()
	paths := gate.DefaultPaths(dataDir)
	if _, err := os.Stat(paths.Config); errors.Is(err, os.ErrNotExist) {
		centerURL := strings.TrimSpace(os.Getenv("GATE_CENTER_URL"))
		pairToken := strings.TrimSpace(os.Getenv("GATE_PAIR_TOKEN"))
		if centerURL == "" || pairToken == "" {
			slog.Error("gate is not paired; set GATE_CENTER_URL and GATE_PAIR_TOKEN for initial pairing")
			os.Exit(2)
		}
		opts := gate.PairOptions{
			Name:           os.Getenv("GATE_NAME"),
			SiteName:       os.Getenv("GATE_SITE_NAME"),
			Domain:         os.Getenv("GATE_SITE_DOMAIN"),
			Region:         os.Getenv("GATE_SITE_REGION"),
			DeployMode:     os.Getenv("GATE_DEPLOY_MODE"),
			Sub2APIVersion: os.Getenv("GATE_SUB2API_VERSION"),
			Version:        version,
			CAFile:         os.Getenv("GATE_CA_FILE"),
		}
		if err := gate.Pair(ctx, paths, centerURL, pairToken, opts); err != nil {
			slog.Error("gate pairing failed", "error", err)
			os.Exit(2)
		}
		slog.Info("gate paired successfully", "data_dir", dataDir)
	} else if err != nil {
		slog.Error("cannot inspect gate config", "error", err)
		os.Exit(2)
	}

	agent, err := gate.NewAgent(paths, version)
	if err != nil {
		slog.Error("cannot initialize gate agent", "error", err)
		os.Exit(2)
	}
	status, cleanupCollector := attachGateLocalServices(ctx, agent, paths, strings.TrimSpace(os.Getenv("GATE_DEPLOY_MODE")))
	defer cleanupCollector()
	slog.Info("gate agent starting", "device_id", agent.DeviceID(), "site_key", agent.SiteKey(), "center", agent.CenterOrigin(), "collector_state", status.State)
	if err := agent.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("gate agent stopped", "error", err)
		os.Exit(1)
	}
}

// StartStandaloneLocalGate auto-pairs a co-located Gate against the local center
// over loopback without manual pairing tokens, invokes onPaired with the paired
// site_key once initialized, then runs the Gate agent until ctx ends.
func StartStandaloneLocalGate(ctx context.Context, hub *gatehub.Hub, boundAddr, gateDataDir, version string, onPaired func(siteKey string)) error {
	paths := gate.DefaultPaths(gateDataDir)
	centerURL := "http://" + boundAddr
	if _, err := os.Stat(paths.Config); errors.Is(err, os.ErrNotExist) {
		tokenFile := filepath.Join(gateDataDir, "local-pair.token")
		if _, err := hub.EnsureLocalPairToken(tokenFile); err != nil {
			return err
		}
		hostname, _ := os.Hostname()
		if err := gate.LocalPair(ctx, paths, centerURL, tokenFile, gate.PairOptions{
			Name:     "local",
			SiteName: firstNonEmptyStr(os.Getenv("GATE_SITE_NAME"), hostname, "Local"),
			Domain:   os.Getenv("GATE_SITE_DOMAIN"),
			Region:   os.Getenv("GATE_SITE_REGION"),
			Version:  version,
		}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	agent, err := gate.NewAgent(paths, version)
	if err != nil {
		return err
	}
	status, cleanupCollector := attachGateLocalServices(ctx, agent, paths, "standalone")
	defer cleanupCollector()
	if onPaired != nil {
		onPaired(agent.SiteKey())
	}
	slog.Info("standalone local gate started", "device_id", agent.DeviceID(), "site_key", agent.SiteKey(), "center", centerURL, "collector_state", status.State)
	return agent.Run(ctx)
}

func attachGateLocalServices(ctx context.Context, agent *gate.Agent, paths gate.Paths, deployMode string) (gate.CollectorStatus, func()) {
	if agent == nil {
		return gate.CollectorStatus{}, func() {}
	}
	cfg, err := gate.LoadConfig(paths.Config)
	if err != nil {
		return gate.CollectorStatus{}, func() {}
	}
	localCfg, err := gate.LoadLocalConfig(cfg)
	if err != nil {
		slog.Warn("gate local config load failed", "error", err)
		status, cleanup, _ := gate.AttachCollector(ctx, agent, gate.CollectorAttachOptions{
			DataDir:    paths.DataDir,
			DeployMode: deployMode,
		})
		return status, cleanup
	}
	if localCfg.SiteOfficialURL != "" && !localCfg.AdminKey.IsEmpty() {
		sampler := &gate.OpsSampler{
			BaseURL:     localCfg.SiteOfficialURL,
			AdminAPIKey: localCfg.AdminKey.Reveal(),
		}
		prev := agent.SnapshotFn
		agent.SnapshotFn = func(sctx context.Context) fleetproto.Heartbeat {
			var hb fleetproto.Heartbeat
			if prev != nil {
				hb = prev(sctx)
			}
			hb.Ops = sampler.Sample(sctx)
			return hb
		}
	}
	status, cleanup, colErr := gate.AttachCollector(ctx, agent, gate.CollectorAttachOptions{
		OfficialDatabaseURL: localCfg.OfficialDatabaseURL,
		OfficialURL:         localCfg.SiteOfficialURL,
		DataDir:             paths.DataDir,
		DeployMode:          deployMode,
	})
	if colErr != nil {
		slog.Warn("gate collector attach completed with warning", "state", status.State, "reason", status.Reason)
	}
	return status, cleanup
}

func listenAndServeRole(ctx context.Context, address, role string, handler http.Handler, onReady func(boundAddr string)) {
	ln, err := net.Listen("tcp", address)
	if err != nil {
		slog.Error("cannot bind listener", "address", address, "error", err)
		os.Exit(2)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      85 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	result := make(chan error, 1)
	go func() { result <- server.Serve(ln) }()
	boundAddr := ln.Addr().String()
	slog.Info("panel listening", "address", boundAddr, "service", role)
	if onReady != nil {
		onReady(boundAddr)
	}
	select {
	case err := <-result:
		if !errors.Is(err, http.ErrServerClosed) {
			slog.Error("listener stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 85*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			slog.Error("graceful shutdown timed out", "error", err)
			_ = server.Close()
		}
	}
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
