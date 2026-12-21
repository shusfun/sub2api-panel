package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

type cliMemStore struct {
	mu      sync.Mutex
	sites   map[string]gatehub.SiteRecord
	devices map[string]gatehub.DeviceRecord
	cmds    map[string]gatehub.CommandRecord
	ops     map[string]string
}

func newCLIMemStore() *cliMemStore {
	return &cliMemStore{
		sites:   map[string]gatehub.SiteRecord{},
		devices: map[string]gatehub.DeviceRecord{},
		cmds:    map[string]gatehub.CommandRecord{},
		ops:     map[string]string{},
	}
}

func (m *cliMemStore) CreateSiteAndDevice(_ context.Context, s gatehub.SiteRecord, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sites[s.SiteKey] = s
	m.devices[d.DeviceID] = d
	return nil
}

func (m *cliMemStore) GetSite(_ context.Context, siteKey string) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sites[siteKey]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	return &s, nil
}

func (m *cliMemStore) UpdateSiteSnapshot(_ context.Context, s gatehub.SiteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sites[s.SiteKey] = s
	return nil
}

func (m *cliMemStore) GetDevice(_ context.Context, deviceID string) (*gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	return &d, nil
}

func (m *cliMemStore) ListActiveDevices(context.Context) ([]gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.DeviceRecord
	for _, d := range m.devices {
		if d.Status == "active" {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *cliMemStore) UpdateDeviceSnapshot(_ context.Context, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[d.DeviceID] = d
	return nil
}

func (m *cliMemStore) UpdateDeviceLastSeenIfOlder(_ context.Context, deviceID string, seenAt int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok || d.LastSeenAt >= seenAt {
		return false, nil
	}
	d.LastSeenAt = seenAt
	m.devices[deviceID] = d
	return true, nil
}

func (m *cliMemStore) RevokeDevice(_ context.Context, deviceID string, revokedAt int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return gatehub.ErrNotFound
	}
	d.Status = "revoked"
	d.RevokedAt = revokedAt
	m.devices[deviceID] = d
	return nil
}

func (m *cliMemStore) CreateCommand(_ context.Context, cmd gatehub.CommandRecord) (*gatehub.CommandRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.ops[cmd.OpID]; ok {
		existing := m.cmds[id]
		return &existing, false, nil
	}
	m.cmds[cmd.CommandID] = cmd
	m.ops[cmd.OpID] = cmd.CommandID
	cp := cmd
	return &cp, true, nil
}

func (m *cliMemStore) GetCommand(_ context.Context, commandID string) (*gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cmds[commandID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	return &c, nil
}

func (m *cliMemStore) ListLeaseableCommands(_ context.Context, deviceID string, nowUnix int64, limit int) ([]gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.CommandRecord
	for _, c := range m.cmds {
		if c.DeviceID == deviceID && c.ExpiresAt > nowUnix && c.Status == fleetproto.CommandStatusPending {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *cliMemStore) UpdateCommand(_ context.Context, cmd gatehub.CommandRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cmds[cmd.CommandID] = cmd
	return nil
}

func TestHandleSubcommandRoles(t *testing.T) {
	for _, role := range []string{"center", "gate", "standalone", "migrate"} {
		handled, code := handleSubcommand([]string{role}, "1.0.0", "abc")
		if handled || code != 0 {
			t.Errorf("role %q should pass through: handled=%v code=%d", role, handled, code)
		}
	}
	for _, legacy := range []string{"serve", "issuer"} {
		if handled, code := handleSubcommand([]string{legacy}, "1.0.0", "abc"); !handled || code != 2 {
			t.Fatalf("legacy %q must be rejected: handled=%v code=%d", legacy, handled, code)
		}
	}
}

func TestStandaloneLocalGateAutoPair(t *testing.T) {
	dir := t.TempDir()
	gateDir := filepath.Join(dir, "gate")
	localPairFile := filepath.Join(gateDir, "local-pair.sha256")
	store := newCLIMemStore()
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:         store,
		DataDir:       dir,
		Version:       "1.0.0",
		LocalPairFile: localPairFile,
		PollWait:      150 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	pairedCh := make(chan string, 1)
	go func() {
		done <- StartStandaloneLocalGate(ctx, hub, srv.Listener.Addr().String(), gateDir, "1.0.0", func(siteKey string) {
			pairedCh <- siteKey
		})
	}()

	paths := gate.DefaultPaths(gateDir)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(paths.Config); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cfg, err := gate.LoadConfig(paths.Config)
	if err != nil {
		t.Fatalf("expected standalone gate config written: %v", err)
	}
	if cfg.DeviceID == "" || cfg.SiteKey == "" || cfg.CommandPublicKey == "" {
		t.Fatalf("incomplete standalone gate config: %+v", cfg)
	}
	select {
	case gotKey := <-pairedCh:
		if gotKey != cfg.SiteKey {
			t.Fatalf("onPaired got %q, want %q", gotKey, cfg.SiteKey)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected onPaired callback with site_key")
	}
	if _, err := os.Stat(localPairFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected local pair hash file removed after auto-pair")
	}
	if _, err := os.Stat(filepath.Join(gateDir, "local-pair.token")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected local pair token file removed after auto-pair")
	}

	// Ensure center sees the paired device and can enqueue a command.
	dev, err := store.GetDevice(context.Background(), cfg.DeviceID)
	if err != nil || dev.Status != "active" {
		t.Fatalf("expected active paired device in store: dev=%+v err=%v", dev, err)
	}
	cmd, created, err := hub.EnqueueCommand(context.Background(), cfg.DeviceID, "op-standalone-check", fleetproto.CommandSiteHealthCheck, json.RawMessage(`{}`), time.Minute)
	if err != nil || !created {
		t.Fatalf("enqueue failed: created=%v err=%v", created, err)
	}
	// Gate has no executor registered for health check yet, so it should report unsupported_command cleanly.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := store.GetCommand(context.Background(), cmd.CommandID)
		if err == nil && cur.Status == fleetproto.CommandStatusFailed && cur.ErrorCode == "unsupported_command" {
			cancel()
			<-done
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	<-done
	cur, _ := store.GetCommand(context.Background(), cmd.CommandID)
	t.Fatalf("expected standalone gate to process and report unsupported_command, got status=%s code=%s", cur.Status, cur.ErrorCode)
}

func TestAttachGateLocalServicesSetsCollectorAndReportsUnconfigured(t *testing.T) {
	t.Setenv("GATE_OFFICIAL_DATABASE_URL", "")
	t.Setenv("GATE_OFFICIAL_DATABASE_URL_FILE", "")
	t.Setenv("GATE_SITE_OFFICIAL_URL", "")

	dir := t.TempDir()
	paths := gate.DefaultPaths(dir)
	cfg := gate.Config{
		Center:     "http://127.0.0.1:19999",
		DeviceID:   "gate_test_01",
		SiteKey:    "site-test",
		PrivateKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA==",
	}
	// Generate a real Ed25519 keypair via Pair-less config save.
	if err := gate.SaveConfig(paths.Config, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := gate.LoadConfig(paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := gate.NewCenterClientWithHTTP(loaded, &http.Client{}, &http.Client{})
	if err != nil {
		t.Fatal(err)
	}
	agent := gate.NewAgentWithClient(paths, loaded, "1.0.0", cc)
	status, cleanup := attachGateLocalServices(context.Background(), agent, paths, "gate")
	defer cleanup()

	if agent.Collector == nil {
		t.Fatal("expected production wiring to attach agent.Collector")
	}
	if status.State != fleetproto.CollectorStateUnconfigured {
		t.Fatalf("expected collector state unconfigured, got %+v", status)
	}
	rep, tok, err := agent.Collector.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if tok == 0 || rep.Status == nil || rep.Status.CollectorState != fleetproto.CollectorStateUnconfigured || rep.Status.RejectReason == "" {
		t.Fatalf("expected unconfigured status report with reason, got tok=%d status=%+v", tok, rep.Status)
	}
	if err := agent.Collector.Commit(tok); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	idleRep, idleTok, err := agent.Collector.Prepare(context.Background())
	if err != nil {
		t.Fatalf("idle Prepare failed: %v", err)
	}
	if idleTok != 0 || idleRep.HasChanges() {
		t.Fatalf("expected idle zero changes after unconfigured status committed, got tok=%d rep=%+v", idleTok, idleRep)
	}
}
