package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
)

type memKV struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemKV() *memKV { return &memKV{data: map[string]string{}} }
func (k *memKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.data[key]
	return v, ok, nil
}
func (k *memKV) Set(_ context.Context, key, val string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.data[key] = val
	return nil
}
func (k *memKV) SetNX(_ context.Context, key, val string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, exists := k.data[key]; exists {
		return false, nil
	}
	k.data[key] = val
	return true, nil
}
func (k *memKV) SetXX(_ context.Context, key, val string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, exists := k.data[key]; !exists {
		return false, nil
	}
	k.data[key] = val
	return true, nil
}

func (k *memKV) GetDel(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.data[key]
	delete(k.data, key)
	return v, ok, nil
}
func (k *memKV) Del(_ context.Context, keys ...string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, key := range keys {
		delete(k.data, key)
	}
	return nil
}
func (k *memKV) Ping(context.Context) error { return nil }
func (k *memKV) Close() error               { return nil }

type memUpgradeStore struct {
	mu    sync.Mutex
	plans map[string]PlanRecord
	waves map[string][]WaveRecord
	sites map[int64]SiteSnapshot
}

func newMemUpgradeStore() *memUpgradeStore {
	return &memUpgradeStore{
		plans: map[string]PlanRecord{},
		waves: map[string][]WaveRecord{},
		sites: map[int64]SiteSnapshot{},
	}
}

func (s *memUpgradeStore) CreatePlanWithWaves(_ context.Context, p PlanRecord, waves []WaveRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans[p.PlanID] = p
	cp := make([]WaveRecord, len(waves))
	copy(cp, waves)
	s.waves[p.PlanID] = cp
	return nil
}
func (s *memUpgradeStore) GetPlan(_ context.Context, id string) (*PlanRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plans[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &p, nil
}
func (s *memUpgradeStore) ListPlans(context.Context, int) ([]PlanRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PlanRecord
	for _, p := range s.plans {
		out = append(out, p)
	}
	return out, nil
}
func (s *memUpgradeStore) ListRunningPlans(context.Context, int) ([]PlanRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PlanRecord
	for _, p := range s.plans {
		if p.Status == "running" {
			out = append(out, p)
		}
	}
	return out, nil
}
func (s *memUpgradeStore) UpdatePlan(_ context.Context, p PlanRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans[p.PlanID] = p
	return nil
}
func (s *memUpgradeStore) ListWaves(_ context.Context, planID string) ([]WaveRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ws := s.waves[planID]
	out := make([]WaveRecord, len(ws))
	for i, w := range ws {
		sites := make([]WaveSiteState, len(w.Sites))
		copy(sites, w.Sites)
		w.Sites = sites
		out[i] = w
	}
	return out, nil
}
func (s *memUpgradeStore) GetWave(_ context.Context, planID string, idx int) (*WaveRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ws := s.waves[planID]
	if idx < 0 || idx >= len(ws) {
		return nil, ErrNotFound
	}
	w := ws[idx]
	return &w, nil
}
func (s *memUpgradeStore) UpdateWave(_ context.Context, w WaveRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ws := s.waves[w.PlanID]
	for i := range ws {
		if ws[i].WaveIndex == w.WaveIndex {
			ws[i] = w
			return nil
		}
	}
	return ErrNotFound
}
func (s *memUpgradeStore) ListSitesByIDs(_ context.Context, ids []int64) ([]SiteSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SiteSnapshot
	for _, id := range ids {
		if sn, ok := s.sites[id]; ok {
			out = append(out, sn)
		}
	}
	return out, nil
}
func (s *memUpgradeStore) ListSitesByKeys(_ context.Context, keys []string) ([]SiteSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SiteSnapshot
	for _, key := range keys {
		for _, sn := range s.sites {
			if sn.SiteKey == key {
				out = append(out, sn)
				break
			}
		}
	}
	return out, nil
}
func (s *memUpgradeStore) ListAllSiteVersions(context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, sn := range s.sites {
		out = append(out, sn.Version)
	}
	return out, nil
}

type fakeReleases struct {
	releases []ghrelease.Release
}

func (r fakeReleases) List(context.Context, string, int) ([]ghrelease.Release, error) {
	return r.releases, nil
}
func (r fakeReleases) Tag(_ context.Context, _, tag string) (ghrelease.Release, error) {
	for _, rel := range r.releases {
		if rel.Tag == tag {
			return rel, nil
		}
	}
	return ghrelease.Release{}, ErrNotFound
}
func (r fakeReleases) URLs(raw string) ([]string, error) { return []string{raw}, nil }

type fakeCmdDisp struct {
	mu       sync.Mutex
	cmds     map[string]*gatehub.CommandRecord
	seq      int
	kinds    []fleetproto.CommandKind
	ttls     []time.Duration
	payloads []json.RawMessage
}

func (d *fakeCmdDisp) EnqueueCommand(_ context.Context, dev, opID string, kind fleetproto.CommandKind, payload any, ttl time.Duration) (*gatehub.CommandRecord, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	raw, _ := json.Marshal(payload)
	sha, _ := fleetproto.PayloadSHA256(raw)
	rec := &gatehub.CommandRecord{
		CommandID:     fmt.Sprintf("cmd_%08d", d.seq),
		OpID:          opID,
		DeviceID:      dev,
		Kind:          kind,
		PayloadSHA256: sha,
		Status:        fleetproto.CommandStatusPending,
	}
	d.cmds[rec.CommandID] = rec
	d.kinds = append(d.kinds, kind)
	d.ttls = append(d.ttls, ttl)
	d.payloads = append(d.payloads, append(json.RawMessage(nil), raw...))
	return rec, true, nil
}
func (d *fakeCmdDisp) GetCommand(_ context.Context, id string) (*gatehub.CommandRecord, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.cmds[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func TestUpgradeRejectsUnsupportedAndMissingDigest(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", SiteName: "Canary", Version: "0.2.22", DeviceID: "d1", GateOnline: true}
	rel := fakeReleases{releases: []ghrelease.Release{
		{Tag: "v0.2.23", Published: time.Now(), Assets: []ghrelease.Asset{{Name: "sub2api-linux-amd64.tar.gz", URL: "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.23/app.tar.gz"}}},
	}}
	svc, err := NewService(Options{Store: store, Releases: rel})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}

	if _, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.21", Waves: [][]string{{"s1"}}}); err == nil {
		t.Fatal("expected unsupported version (< 0.2.22) to be rejected")
	}
	if _, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.23", Waves: [][]string{{"s1"}}}); err == nil {
		t.Fatal("expected missing sha256 digest asset to be rejected")
	}
}

func TestHealthGateAutoPauseAndLeaseLock(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", SiteName: "Canary", Version: "0.2.22", DeviceID: "d1", GateOnline: true, GatewayErrorRatePPM: 1_000, GatewayLatencyMS: 100, HealthStatus: "healthy"}
	store.sites[2] = SiteSnapshot{SiteID: 2, SiteKey: "s2", SiteName: "Wave2", Version: "0.2.22", DeviceID: "d2", GateOnline: true, GatewayErrorRatePPM: 1_000, GatewayLatencyMS: 100, HealthStatus: "healthy"}

	rel := fakeReleases{releases: []ghrelease.Release{{
		Tag:       "v0.2.23",
		Published: time.Unix(1_760_000_000, 0),
		Assets: []ghrelease.Asset{{
			Name:   "sub2api-linux-amd64.tar.gz",
			URL:    "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.23/app.tar.gz",
			Digest: "sha256:" + strings.Repeat("c", 64),
		}},
	}}}
	disp := &fakeCmdDisp{cmds: map[string]*gatehub.CommandRecord{}}
	kv := newMemKV()
	now := time.Unix(1_760_000_000, 0)
	probeOK := true

	svc, err := NewService(Options{
		Store:      store,
		Releases:   rel,
		Dispatcher: disp,
		KV:         kv,
		GateWindow: 10 * time.Minute,
		VerifyTOTP: func(_ context.Context, _ int64, code string, _ time.Time) error {
			if code != "654321" {
				return errors.New("bad")
			}
			return nil
		},
		ProbeFn: func(context.Context, int64, int64) (*bool, error) {
			return &probeOK, nil
		},
		NowFn: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}

	// Canary must have exactly 1 site.
	if _, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.23", Waves: [][]string{{"s1", "s2"}}}); err == nil {
		t.Fatal("expected canary wave with >1 site to be rejected")
	}

	if _, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.23", Waves: [][]string{{"bad!"}}}); err == nil {
		t.Fatal("expected invalid site_key to be rejected")
	}
	if _, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.23", Waves: [][]string{{"missing"}}}); err == nil {
		t.Fatal("expected unknown site_key to be rejected with 404")
	}

	planID, err := svc.CreatePlan(context.Background(), owner, PlanRequest{Version: "0.2.23", Waves: [][]string{{"s1"}, {"s2"}}})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	if err := svc.Start(context.Background(), owner, planID, "bad"); err == nil {
		t.Fatal("expected bad TOTP to fail closed")
	}
	if err := svc.Start(context.Background(), owner, planID, "654321"); err != nil {
		t.Fatalf("start plan: %v", err)
	}

	// Lease lock blocks concurrent orchestrator tick.
	_, _ = kv.SetNX(context.Background(), leaseKey, "other-instance", time.Minute)
	if ran, _ := svc.AdvanceOnce(context.Background()); ran {
		t.Fatal("expected lease contention to skip orchestration tick")
	}
	_ = kv.Del(context.Background(), leaseKey)

	// Tick 1: dispatches wave 0 (canary).
	if _, err := svc.AdvanceOnce(context.Background()); err != nil {
		t.Fatalf("tick 1: %v", err)
	}
	ws, _ := store.ListWaves(context.Background(), planID)
	cmdID := ws[0].Sites[0].CommandID
	disp.cmds[cmdID].Status = fleetproto.CommandStatusSucceeded
	disp.cmds[cmdID].Result = json.RawMessage(`{"backup_ref":"bak-canary-01"}`)

	// Tick 2: transitions wave 0 to gate_waiting.
	if _, err := svc.AdvanceOnce(context.Background()); err != nil {
		t.Fatalf("tick 2: %v", err)
	}
	// Inject error rate spike (+2% > +1% limit) -> must auto-pause & enqueue rollback.
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", SiteName: "Canary", Version: "0.2.23", DeviceID: "d1", GateOnline: true, GatewayErrorRatePPM: 25_000, GatewayLatencyMS: 100, HealthStatus: "degraded"}
	now = now.Add(2 * time.Minute)
	if _, err := svc.AdvanceOnce(context.Background()); err != nil {
		t.Fatalf("tick 3: %v", err)
	}
	view, _ := svc.GetPlan(context.Background(), owner, planID)
	if view.Status != "paused" || view.Waves[0].Health != "failed" || view.Waves[0].Sites[0].SiteKey != "s1" {
		t.Fatalf("expected auto-paused plan with failed canary health and site_key=s1, got %+v", view)
	}
	foundRollback := false
	for i, k := range disp.kinds {
		if k == fleetproto.CommandSiteUpgrade && disp.ttls[i] != fleetproto.UpgradeCommandTTL(fleetproto.DefaultMaxDBRollbackTimeout) {
			t.Fatalf("unexpected upgrade command TTL: got %v want %v", disp.ttls[i], fleetproto.UpgradeCommandTTL(fleetproto.DefaultMaxDBRollbackTimeout))
		}
		if k == fleetproto.CommandSiteRollback {
			foundRollback = true
			if disp.ttls[i] != fleetproto.RollbackCommandTTL(fleetproto.DefaultMaxDBRollbackTimeout) {
				t.Fatalf("unexpected rollback command TTL: got %v want %v", disp.ttls[i], fleetproto.RollbackCommandTTL(fleetproto.DefaultMaxDBRollbackTimeout))
			}
		}
	}
	if !foundRollback {
		t.Fatalf("expected rollback command to be enqueued, got kinds=%v", disp.kinds)
	}

	// Verify pure EvaluateHealthGate latency +20% threshold.
	deadline := now.Add(10 * time.Minute)
	res := EvaluateHealthGate(
		[]WaveSiteState{{SiteID: 1, SiteName: "Canary", BaselineErrorPPM: 1000, BaselineLatencyMS: 100}},
		map[int64]GateSample{1: {SiteID: 1, SiteName: "Canary", ErrorPPM: 2000, LatencyMS: 121, ProbeOK: &probeOK, HealthState: "healthy"}},
		now, deadline,
	)
	if res.Status != "failed" {
		t.Fatalf("expected latency > +20%% to fail gate, got %+v", res)
	}
}
