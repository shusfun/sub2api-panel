package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

type memStore struct {
	mu          sync.Mutex
	nextTplID   int64
	templates   map[int64]TemplateRecord
	bindings    map[string]BindingRecord
	drifts      map[string]DriftRecord
	driftWrites int
	jobs        map[string]JobRecord
	items       map[string]JobItemRecord
	sites       map[int64]SiteTarget
	driftCounts map[string]int
}

func newMemStore() *memStore {
	return &memStore{
		nextTplID:   1,
		templates:   map[int64]TemplateRecord{},
		bindings:    map[string]BindingRecord{},
		drifts:      map[string]DriftRecord{},
		jobs:        map[string]JobRecord{},
		items:       map[string]JobItemRecord{},
		sites:       map[int64]SiteTarget{},
		driftCounts: map[string]int{},
	}
}

func (m *memStore) driftKey(siteID int64, field string) string {
	return fmt.Sprintf("%d:%s", siteID, field)
}

func (m *memStore) itemKey(jobID string, siteID int64) string {
	return fmt.Sprintf("%s:%d", jobID, siteID)
}

func (m *memStore) ListTemplates(context.Context) ([]TemplateRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]TemplateRecord, 0, len(m.templates))
	for _, t := range m.templates {
		out = append(out, t)
	}
	return out, nil
}

func (m *memStore) GetTemplate(_ context.Context, id int64) (*TemplateRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.templates[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := t
	cp.Config = cloneMap(t.Config)
	return &cp, nil
}

func (m *memStore) CreateTemplate(_ context.Context, rec TemplateRecord) (*TemplateRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.templates {
		if existing.Name == rec.Name {
			return nil, ErrConflict
		}
	}
	rec.ID = m.nextTplID
	m.nextTplID++
	rec.Version = 1
	rec.Config = cloneMap(rec.Config)
	m.templates[rec.ID] = rec
	cp := rec
	return &cp, nil
}

func (m *memStore) UpdateTemplateCAS(_ context.Context, id int64, expectedVersion int, name, description string, cfg map[string]any, updatedAt int64) (*TemplateRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.templates[id]
	if !ok {
		return nil, ErrNotFound
	}
	if cur.Version != expectedVersion {
		return nil, ErrConflict
	}
	cur.Name = name
	cur.Description = description
	cur.Config = cloneMap(cfg)
	cur.Version++
	cur.UpdatedAt = updatedAt
	m.templates[id] = cur
	cp := cur
	return &cp, nil
}

func (m *memStore) ListBindings(context.Context) ([]BindingRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]BindingRecord, 0, len(m.bindings))
	for _, b := range m.bindings {
		out = append(out, b)
	}
	return out, nil
}

func (m *memStore) GetBinding(_ context.Context, siteKey string) (*BindingRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bindings[siteKey]
	if !ok {
		return nil, ErrNotFound
	}
	return &b, nil
}

func (m *memStore) UpsertBinding(_ context.Context, rec BindingRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bindings[rec.SiteKey] = rec
	return nil
}

func (m *memStore) ListDrifts(_ context.Context, siteIDs []int64, onlyOpen bool) ([]DriftRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	allow := map[int64]bool{}
	for _, id := range siteIDs {
		allow[id] = true
	}
	var out []DriftRecord
	for _, d := range m.drifts {
		if len(allow) > 0 && !allow[d.SiteID] {
			continue
		}
		if onlyOpen && d.Status != "open" {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

func (m *memStore) UpsertDrift(_ context.Context, rec DriftRecord) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.driftKey(rec.SiteID, rec.Field)
	if cur, ok := m.drifts[k]; ok {
		if cur.Status == "open" && cur.TemplateID == rec.TemplateID &&
			jsonEqual(cur.TemplateValue, rec.TemplateValue) &&
			jsonEqual(cur.ActualValue, rec.ActualValue) {
			return false, nil
		}
	}
	rec.Status = "open"
	m.drifts[k] = rec
	m.driftWrites++
	return true, nil
}

func (m *memStore) ResolveDrift(_ context.Context, siteID int64, field string, resolvedAt int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.driftKey(siteID, field)
	cur, ok := m.drifts[k]
	if !ok || cur.Status != "open" {
		return false, nil
	}
	cur.Status = "resolved"
	cur.ResolvedAt = resolvedAt
	m.drifts[k] = cur
	m.driftWrites++
	return true, nil
}

func (m *memStore) CreateJobWithItems(_ context.Context, job JobRecord, items []JobItemRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[job.JobID] = job
	for _, it := range items {
		m.items[m.itemKey(it.JobID, it.SiteID)] = it
	}
	return nil
}

func (m *memStore) GetJob(_ context.Context, jobID string) (*JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	if !ok {
		return nil, ErrNotFound
	}
	return &j, nil
}

func (m *memStore) ListJobs(context.Context, int) ([]JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobRecord
	for _, j := range m.jobs {
		out = append(out, j)
	}
	return out, nil
}

func (m *memStore) UpdateJob(_ context.Context, job JobRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[job.JobID] = job
	return nil
}

func (m *memStore) ListJobItems(_ context.Context, jobID string) ([]JobItemRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobItemRecord
	for _, it := range m.items {
		if it.JobID == jobID {
			out = append(out, it)
		}
	}
	return out, nil
}

func (m *memStore) GetJobItem(_ context.Context, jobID string, siteID int64) (*JobItemRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[m.itemKey(jobID, siteID)]
	if !ok {
		return nil, ErrNotFound
	}
	return &it, nil
}

func (m *memStore) ListItemsByStatus(_ context.Context, statuses []string, _ int) ([]JobItemRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	for _, s := range statuses {
		want[s] = true
	}
	var out []JobItemRecord
	for _, it := range m.items {
		if want[it.Status] {
			out = append(out, it)
		}
	}
	return out, nil
}

func (m *memStore) ListWaitingGateItemsBySite(_ context.Context, siteKey string, _ int) ([]JobItemRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobItemRecord
	for _, it := range m.items {
		if it.SiteKey == siteKey && it.Status == "waiting_gate" {
			out = append(out, it)
		}
	}
	return out, nil
}

func (m *memStore) UpdateJobItem(_ context.Context, item JobItemRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[m.itemKey(item.JobID, item.SiteID)] = item
	return nil
}

func (m *memStore) GetSitesByIDs(_ context.Context, siteIDs []int64, _ int64) ([]SiteTarget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SiteTarget
	for _, id := range siteIDs {
		if s, ok := m.sites[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memStore) GetSitesByKeys(_ context.Context, siteKeys []string, _ int64) ([]SiteTarget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SiteTarget
	for _, key := range siteKeys {
		for _, s := range m.sites {
			if s.SiteKey == key {
				out = append(out, s)
				break
			}
		}
	}
	return out, nil
}

func (m *memStore) UpdateSiteDriftCount(_ context.Context, siteKey string, count int, _ int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.driftCounts[siteKey] = count
	return nil
}

type fakeDispatcher struct {
	mu       sync.Mutex
	byOpID   map[string]*gatehub.CommandRecord
	byCmdID  map[string]*gatehub.CommandRecord
	enqueued int
	seq      int
}

func newFakeDispatcher() *fakeDispatcher {
	return &fakeDispatcher{
		byOpID:  map[string]*gatehub.CommandRecord{},
		byCmdID: map[string]*gatehub.CommandRecord{},
	}
}

func (d *fakeDispatcher) EnqueueCommand(_ context.Context, deviceID, opID string, kind fleetproto.CommandKind, payload any, _ time.Duration) (*gatehub.CommandRecord, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if existing, ok := d.byOpID[opID]; ok {
		return existing, false, nil
	}
	d.seq++
	d.enqueued++
	raw, _ := json.Marshal(payload)
	sha, _ := fleetproto.PayloadSHA256(raw)
	rec := &gatehub.CommandRecord{
		CommandID:     fmt.Sprintf("cmd_%08d", d.seq),
		OpID:          opID,
		DeviceID:      deviceID,
		Kind:          kind,
		PayloadSHA256: sha,
		Status:        fleetproto.CommandStatusPending,
	}
	d.byOpID[opID] = rec
	d.byCmdID[rec.CommandID] = rec
	return rec, true, nil
}

func (d *fakeDispatcher) GetCommand(_ context.Context, commandID string) (*gatehub.CommandRecord, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rec, ok := d.byCmdID[commandID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *rec
	return &cp, nil
}

type fakeSnapshots struct {
	configs  map[int64]map[string]any
	accounts map[int64][]AccountSnapshotView
}

func (s fakeSnapshots) ListAccountsForSite(_ context.Context, siteID int64) ([]AccountSnapshotView, error) {
	return s.accounts[siteID], nil
}
func (s fakeSnapshots) GetSiteConfigSnapshot(_ context.Context, siteID int64) (map[string]any, error) {
	return s.configs[siteID], nil
}

func ownerPrincipal() platform.OperatorPrincipal {
	return platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@example.com",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
}

func TestBatchPlanTOTPFailClosedOfflineReplayAndRetry(t *testing.T) {
	store := newMemStore()
	store.sites[1] = SiteTarget{SiteID: 1, SiteKey: "s1", SiteName: "Site-1", DeviceID: "dev1", GateOnline: true}
	store.sites[2] = SiteTarget{SiteID: 2, SiteKey: "s2", SiteName: "Site-2", DeviceID: "dev2", GateOnline: false}

	disp := newFakeDispatcher()
	upRate := int64(1_200_000)
	snaps := fakeSnapshots{
		accounts: map[int64][]AccountSnapshotView{
			1: {{AccountID: 10, Name: "acc-a", RateMicros: 1_000_000, UpstreamRateMicros: &upRate, Schedulable: true, UpstreamHost: "relay.example.com"}},
			2: {{AccountID: 20, Name: "acc-b", RateMicros: 1_000_000, UpstreamRateMicros: &upRate, Schedulable: true, UpstreamHost: "relay.example.com"}},
		},
	}

	var audits []platform.AuditEntry
	var auditMu sync.Mutex
	now := time.Unix(1_760_000_000, 0)

	svc, err := NewService(Options{
		Store:      store,
		Dispatcher: disp,
		Snapshots:  snaps,
		VerifyTOTP: func(_ context.Context, _ int64, code string, _ time.Time) error {
			if code != "123456" {
				return errors.New("bad totp")
			}
			return nil
		},
		AuditFn: func(_ context.Context, e platform.AuditEntry) error {
			auditMu.Lock()
			audits = append(audits, e)
			auditMu.Unlock()
			return nil
		},
		NowFn: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	// Plan does not dispatch any command.
	plan, err := svc.PlanJob(context.Background(), ownerPrincipal(), PlanRequest{
		Operation:   OpSyncRate,
		Sites:       []string{"s1", "s2"},
		Concurrency: 2,
	})
	if err != nil {
		t.Fatalf("plan job: %v", err)
	}
	if len(plan.Items) != 2 || disp.enqueued != 0 {
		t.Fatalf("expected 2 planned items and 0 enqueued commands, got items=%d enqueued=%d", len(plan.Items), disp.enqueued)
	}

	// TOTP fail-closed.
	if _, err := svc.ExecuteJob(context.Background(), ownerPrincipal(), plan.PlanID, "000000"); err == nil {
		t.Fatal("expected bad TOTP to be rejected")
	}
	if disp.enqueued != 0 {
		t.Fatal("expected 0 commands dispatched on TOTP failure")
	}

	// Execute with valid TOTP: site s1 queued, site s2 waiting_gate.
	jobID, err := svc.ExecuteJob(context.Background(), ownerPrincipal(), plan.PlanID, "123456")
	if err != nil {
		t.Fatalf("execute job: %v", err)
	}
	detail, _ := svc.GetJob(context.Background(), ownerPrincipal(), jobID)
	statusBySite := map[string]string{}
	for _, it := range detail.Items {
		statusBySite[it.SiteKey] = it.Status
	}
	if statusBySite["s1"] != "queued" || statusBySite["s2"] != "waiting_gate" {
		t.Fatalf("unexpected statuses: %+v", statusBySite)
	}

	// Simulate site s1 command failure -> SyncJobResults -> RetryItem gets new op_id.
	it1, _ := store.GetJobItem(context.Background(), jobID, 1)
	origOpID := it1.OpID
	disp.byCmdID[it1.CommandID].Status = fleetproto.CommandStatusFailed
	disp.byCmdID[it1.CommandID].ErrorMessage = "upstream timeout"
	if n, err := svc.SyncJobResults(context.Background()); err != nil || n != 1 {
		t.Fatalf("expected 1 synced result, got n=%d err=%v", n, err)
	}
	if err := svc.RetryItem(context.Background(), ownerPrincipal(), jobID, "s1"); err != nil {
		t.Fatalf("retry item: %v", err)
	}
	it1After, _ := store.GetJobItem(context.Background(), jobID, 1)
	if it1After.OpID == origOpID || it1After.Status != "queued" {
		t.Fatalf("expected fresh op_id and queued status after retry, got %+v", it1After)
	}

	// Gate 2 comes online -> FlushWaitingGate replays automatically.
	flushed, err := svc.FlushWaitingGate(context.Background(), "s2", "dev2")
	if err != nil || flushed != 1 {
		t.Fatalf("expected 1 flushed waiting_gate item, got flushed=%d err=%v", flushed, err)
	}
	if len(audits) < 4 {
		t.Fatalf("expected audit entries for plan/deny/execute/retry, got %d", len(audits))
	}
}

func TestTemplateOptimisticLock409AndDriftZeroWrite(t *testing.T) {
	store := newMemStore()
	svc, err := NewService(Options{Store: store})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	mux := http.NewServeMux()
	viewer := platform.OperatorPrincipal{
		ID:       2,
		Email:    "viewer@example.com",
		RoleCode: platform.RoleViewer,
		Status:   platform.OperatorStatusActive,
		Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 0}},
	}
	current := ownerPrincipal()
	RegisterRoutes(mux, svc, func(*http.Request) (platform.OperatorPrincipal, error) {
		return current, nil
	})

	tpl, err := svc.CreateTemplate(context.Background(), ownerPrincipal(), CreateTemplateInput{
		Name:   "default-prod",
		Config: map[string]any{"registration_enabled": false},
	})
	if err != nil || tpl.Version != 1 {
		t.Fatalf("create template failed: %+v err=%v", tpl, err)
	}
	if got := string(tpl.Config["registration_enabled"]); got != "false" {
		t.Fatalf("expected registration_enabled=false in template view, got %q", got)
	}

	if tpl.ID != "1" {
		t.Fatalf("expected string template id \"1\", got %q", tpl.ID)
	}
	// Stale version via HTTP returns 409 conflict.
	body, _ := json.Marshal(UpdateTemplateInput{
		Name:    "default-prod",
		Version: 99,
		Config:  map[string]any{"registration_enabled": true},
	})
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/fleet/templates/%s", tpl.ID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict on stale template version, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Invalid template ID returns 400.
	reqBad := httptest.NewRequest(http.MethodPut, "/api/fleet/templates/abc", bytes.NewReader(body))
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	mux.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid template id, got %d", recBad.Code)
	}

	// RBAC: viewer calling PUT returns exact 403.
	current = viewer
	req403 := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/fleet/templates/%s", tpl.ID), bytes.NewReader(body))
	req403.Header.Set("Content-Type", "application/json")
	rec403 := httptest.NewRecorder()
	mux.ServeHTTP(rec403, req403)
	if rec403.Code != http.StatusForbidden {
		t.Fatalf("expected 403 forbidden for viewer, got %d", rec403.Code)
	}

	// Drift report is idempotent: second identical report causes zero extra writes.
	drifts := []DriftItem{{
		Field:         "registration_enabled",
		TemplateValue: json.RawMessage(`false`),
		ActualValue:   json.RawMessage(`true`),
	}}
	if err := svc.RecordDriftReport(context.Background(), 1, "s1", 1, drifts); err != nil {
		t.Fatalf("record drift 1: %v", err)
	}
	writesAfterFirst := store.driftWrites
	if err := svc.RecordDriftReport(context.Background(), 1, "s1", 1, drifts); err != nil {
		t.Fatalf("record drift 2: %v", err)
	}
	if store.driftWrites != writesAfterFirst {
		t.Fatalf("expected zero drift writes on identical report, got %d -> %d", writesAfterFirst, store.driftWrites)
	}
	// Drift HTTP query checks: empty/invalid -> 400, unknown -> 404, unauthorized -> 403.
	store.sites[1] = SiteTarget{SiteID: 1, SiteKey: "s1", SiteName: "Site-1"}
	store.sites[2] = SiteTarget{SiteID: 2, SiteKey: "s2", SiteName: "Site-2"}
	for _, tc := range []struct {
		url  string
		want int
	}{
		{"/api/fleet/templates/drift?site=", http.StatusBadRequest},
		{"/api/fleet/templates/drift?site=bad!", http.StatusBadRequest},
		{"/api/fleet/templates/drift?site=missing", http.StatusNotFound},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s: expected %d, got %d (%s)", tc.url, tc.want, w.Code, w.Body.String())
		}
	}
	current = platform.OperatorPrincipal{
		ID: 3, Email: "v2@example.com", RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
	}
	r403Drift := httptest.NewRequest(http.MethodGet, "/api/fleet/templates/drift?site=s2", nil)
	w403Drift := httptest.NewRecorder()
	mux.ServeHTTP(w403Drift, r403Drift)
	if w403Drift.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized drift site, got %d", w403Drift.Code)
	}
	rOKDrift := httptest.NewRequest(http.MethodGet, "/api/fleet/templates/drift?site=s1", nil)
	wOKDrift := httptest.NewRecorder()
	mux.ServeHTTP(wOKDrift, rOKDrift)
	if wOKDrift.Code != http.StatusOK || bytes.Contains(wOKDrift.Body.Bytes(), []byte(`"site_id"`)) {
		t.Fatalf("expected 200 without site_id in drift JSON, got %d (%s)", wOKDrift.Code, wOKDrift.Body.String())
	}
}
