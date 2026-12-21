package fleetapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type fakeRepo struct {
	sites         []SiteRow
	devices       []GateDeviceRow
	commands      map[string]CommandRow
	accounts      []fleetstore.SiteAccountRecord
	groups        []fleetstore.SiteGroupRecord
	accountGroups []fleetstore.SiteAccountGroupRecord
	users         []fleetstore.SiteUserRecord
	apiKeys       []fleetstore.SiteAPIKeyRecord
	purposes      []fleetstore.KeyPurposeRecord
	suppliers     []fleetstore.SupplierRecord
	usageDays     []fleetstore.UsageDayRecord
	usageHours    []fleetstore.UsageHourRecord
	usageKeyHours []fleetstore.UsageKeyHourRecord
	runway        map[string]int
}

func (f *fakeRepo) SupplierRunwayDays() map[string]int { return f.runway }

func (f *fakeRepo) ListSites(context.Context) ([]SiteRow, error) { return f.sites, nil }
func (f *fakeRepo) GetSite(_ context.Context, id int64) (*SiteRow, error) {
	for _, s := range f.sites {
		if s.ID == id {
			cp := s
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) GetSiteByKey(_ context.Context, key string) (*SiteRow, error) {
	for _, s := range f.sites {
		if s.SiteKey == key {
			cp := s
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) UpdateSiteMeta(_ context.Context, id int64, patch SiteMetaPatch, nowUnix int64) (*SiteRow, error) {
	for i := range f.sites {
		if f.sites[i].ID == id {
			if patch.Name != nil {
				f.sites[i].Name = *patch.Name
			}
			if patch.Region != nil {
				f.sites[i].Region = *patch.Region
			}
			if patch.Tags != nil {
				f.sites[i].Tags = *patch.Tags
			}
			f.sites[i].UpdatedAt = nowUnix
			cp := f.sites[i]
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) ListGateDevices(_ context.Context, siteKeys []string) ([]GateDeviceRow, error) {
	var out []GateDeviceRow
	for _, d := range f.devices {
		if siteKeys == nil || containsStr(siteKeys, d.SiteKey) {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeRepo) GetCommand(_ context.Context, id string) (*CommandRow, error) {
	c, ok := f.commands[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &c, nil
}
func (f *fakeRepo) ListAccounts(_ context.Context, siteIDs []int64) ([]fleetstore.SiteAccountRecord, error) {
	var out []fleetstore.SiteAccountRecord
	for _, a := range f.accounts {
		if a.Status != "deleted" && (siteIDs == nil || containsInt64(siteIDs, a.SiteID)) {
			out = append(out, a)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListAccountsIncludingDeleted(_ context.Context, siteIDs []int64) ([]fleetstore.SiteAccountRecord, error) {
	var out []fleetstore.SiteAccountRecord
	for _, a := range f.accounts {
		if siteIDs == nil || containsInt64(siteIDs, a.SiteID) {
			out = append(out, a)
		}
	}
	return out, nil
}
func (f *fakeRepo) GetAccount(_ context.Context, siteID, accountID int64) (*fleetstore.SiteAccountRecord, error) {
	for _, a := range f.accounts {
		if a.SiteID == siteID && a.AccountID == accountID {
			cp := a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) ListGroups(_ context.Context, siteIDs []int64) ([]fleetstore.SiteGroupRecord, error) {
	var out []fleetstore.SiteGroupRecord
	for _, g := range f.groups {
		if g.Status != "deleted" && (siteIDs == nil || containsInt64(siteIDs, g.SiteID)) {
			out = append(out, g)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListAccountGroups(_ context.Context, siteIDs []int64) ([]fleetstore.SiteAccountGroupRecord, error) {
	var out []fleetstore.SiteAccountGroupRecord
	for _, ag := range f.accountGroups {
		if siteIDs == nil || containsInt64(siteIDs, ag.SiteID) {
			out = append(out, ag)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListUsers(_ context.Context, siteIDs []int64) ([]fleetstore.SiteUserRecord, error) {
	var out []fleetstore.SiteUserRecord
	for _, u := range f.users {
		if !u.Deleted && (siteIDs == nil || containsInt64(siteIDs, u.SiteID)) {
			out = append(out, u)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListUsersIncludingDeleted(_ context.Context, siteIDs []int64) ([]fleetstore.SiteUserRecord, error) {
	var out []fleetstore.SiteUserRecord
	for _, u := range f.users {
		if siteIDs == nil || containsInt64(siteIDs, u.SiteID) {
			out = append(out, u)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListAPIKeys(_ context.Context, siteIDs []int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	var out []fleetstore.SiteAPIKeyRecord
	for _, k := range f.apiKeys {
		if k.Status != "deleted" && (siteIDs == nil || containsInt64(siteIDs, k.SiteID)) {
			out = append(out, k)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListAPIKeysIncludingDeleted(_ context.Context, siteIDs []int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	var out []fleetstore.SiteAPIKeyRecord
	for _, k := range f.apiKeys {
		if siteIDs == nil || containsInt64(siteIDs, k.SiteID) {
			out = append(out, k)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListUserAPIKeys(_ context.Context, siteID, userID int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	var out []fleetstore.SiteAPIKeyRecord
	for _, k := range f.apiKeys {
		if k.SiteID == siteID && k.UserID == userID && k.Status != "deleted" {
			out = append(out, k)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListKeyPurposeRecords(_ context.Context, siteIDs []int64) ([]fleetstore.KeyPurposeRecord, error) {
	var out []fleetstore.KeyPurposeRecord
	for _, p := range f.purposes {
		if siteIDs == nil || containsInt64(siteIDs, p.SiteID) {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakeRepo) UpsertKeyPurpose(_ context.Context, rec fleetstore.KeyPurposeRecord, nowUnix int64) error {
	rec.UpdatedAt = nowUnix
	for i := range f.purposes {
		if f.purposes[i].SiteID == rec.SiteID && f.purposes[i].KeyID == rec.KeyID {
			f.purposes[i] = rec
			return nil
		}
	}
	f.purposes = append(f.purposes, rec)
	return nil
}
func (f *fakeRepo) ListSuppliers(context.Context) ([]fleetstore.SupplierRecord, error) {
	return f.suppliers, nil
}
func (f *fakeRepo) ListUsageDays(_ context.Context, siteIDs []int64, startDay, endDay, dim string) ([]fleetstore.UsageDayRecord, error) {
	var out []fleetstore.UsageDayRecord
	for _, d := range f.usageDays {
		if d.Dimension == dim && d.Day >= startDay && d.Day <= endDay && (siteIDs == nil || containsInt64(siteIDs, d.SiteID)) {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListUsageHours(_ context.Context, siteIDs []int64, startHour, endHour int64) ([]fleetstore.UsageHourRecord, error) {
	var out []fleetstore.UsageHourRecord
	for _, h := range f.usageHours {
		if h.Hour >= startHour && h.Hour < endHour && (siteIDs == nil || containsInt64(siteIDs, h.SiteID)) {
			out = append(out, h)
		}
	}
	return out, nil
}
func (f *fakeRepo) ListUsageKeyHours(_ context.Context, siteIDs []int64, startHour, endHour int64) ([]fleetstore.UsageKeyHourRecord, error) {
	var out []fleetstore.UsageKeyHourRecord
	for _, h := range f.usageKeyHours {
		if h.Hour >= startHour && h.Hour < endHour && (siteIDs == nil || containsInt64(siteIDs, h.SiteID)) {
			out = append(out, h)
		}
	}
	return out, nil
}

type enqueuedCmd struct {
	deviceID string
	opID     string
	kind     fleetproto.CommandKind
}

type fakeCommands struct {
	pairToken string
	enqueued  []enqueuedCmd
}

func (c *fakeCommands) CreatePairToken(context.Context, string, string, string, []string) (string, error) {
	if c.pairToken == "" {
		return "tok_test_1234567890", nil
	}
	return c.pairToken, nil
}

func (c *fakeCommands) EnqueueCommand(_ context.Context, deviceID, opID string, kind fleetproto.CommandKind, _ any, _ time.Duration) (*gatehub.CommandRecord, bool, error) {
	c.enqueued = append(c.enqueued, enqueuedCmd{deviceID: deviceID, opID: opID, kind: kind})
	return &gatehub.CommandRecord{CommandID: "cmd_" + opID, DeviceID: deviceID, Kind: kind, Status: fleetproto.CommandStatusPending}, true, nil
}

type auditCall struct {
	target core.AuditTarget
	err    error
}

type fakePresence struct {
	states map[string]GatePresence
}

func (p *fakePresence) Presence(_ context.Context, deviceIDs []string) map[string]GatePresence {
	out := make(map[string]GatePresence, len(deviceIDs))
	for _, id := range deviceIDs {
		if st, ok := p.states[id]; ok {
			out[id] = st
		}
	}
	return out
}

type testEnv struct {
	mux      *http.ServeMux
	repo     *fakeRepo
	cmds     *fakeCommands
	presence *fakePresence
	audits   []auditCall
	now      time.Time
	op       platform.OperatorPrincipal
	totpErr  error
}

func newTestEnv(repo *fakeRepo) *testEnv {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC) // 2026-12-20 12:00 Asia/Shanghai
	env := &testEnv{
		mux:      http.NewServeMux(),
		repo:     repo,
		cmds:     &fakeCommands{},
		presence: &fakePresence{states: map[string]GatePresence{}},
		now:      now,
		op: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@panel.test",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}
	srv := &core.Server{Origin: "https://panel.test"}
	RegisterRoutes(env.mux, Config{
		Server:          srv,
		Repo:            repo,
		Commands:        env.cmds,
		Presence:        env.presence,
		LatestReleaseFn: func() (string, bool) { return "0.2.25", true },
		NowFn:           func() time.Time { return env.now },
		AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
			return core.SessionAuth{Operator: env.op}, nil
		},
		VerifyTOTP: func(_ context.Context, _ int64, code string, _ time.Time) error {
			if env.totpErr != nil {
				return env.totpErr
			}
			if code != "123456" {
				return errors.New("bad totp")
			}
			return nil
		},
		RecordAudit: func(_ *http.Request, _ platform.OperatorPrincipal, target core.AuditTarget, reqErr error) {
			env.audits = append(env.audits, auditCall{target: target, err: reqErr})
		},
	})
	return env
}

func (e *testEnv) do(method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if method != http.MethodGet {
		req.Header.Set("Origin", "https://panel.test")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func i64p(v int64) *int64   { return &v }
func strp(v string) *string { return &v }
func containsStr(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
func containsInt64(list []int64, v int64) bool {
	for _, n := range list {
		if n == v {
			return true
		}
	}
	return false
}

func TestOverviewProfitSelfCostAndInflatedCost(t *testing.T) {
	today := "2026-12-20"
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s1", Name: "Alpha", Sub2APIVersion: "0.2.25", HealthStatus: "healthy", LastHealthAt: 1797739180},
			{ID: 2, SiteKey: "s2", Name: "Beta", Sub2APIVersion: "0.2.25", HealthStatus: "healthy", LastHealthAt: 1797739180},
		},
		devices: []GateDeviceRow{
			{DeviceID: "d1", SiteKey: "s1", Status: "active", LastSeenAt: time.Date(2026, 12, 20, 3, 59, 30, 0, time.UTC).Unix()},
			{DeviceID: "d2", SiteKey: "s2", Status: "active", LastSeenAt: time.Date(2026, 12, 20, 3, 59, 30, 0, time.UTC).Unix()},
		},
		accounts: []fleetstore.SiteAccountRecord{
			{SiteID: 1, AccountID: 10, Name: "Rel", RateMicros: 1_500_000, UpstreamRateMicros: i64p(1_000_000), Status: "active", Schedulable: true},
			{SiteID: 1, AccountID: 11, Name: "DefaultUnsynced", RateMicros: 1_000_000, UpstreamRateMicros: nil, Status: "active", Schedulable: true},
			{SiteID: 1, AccountID: 12, Name: "Synced1x", RateMicros: 1_000_000, UpstreamRateMicros: i64p(1_000_000), Status: "active", Schedulable: true},
			{SiteID: 1, AccountID: 13, Name: "CustomUnsynced", RateMicros: 300_000, UpstreamRateMicros: nil, Status: "active", Schedulable: true},
			{SiteID: 2, AccountID: 20, Name: "Other", RateMicros: 1_000_000, Status: "active", Schedulable: true},
		},
		apiKeys: []fleetstore.SiteAPIKeyRecord{
			{SiteID: 1, KeyID: 1, UserID: 101},
			{SiteID: 1, KeyID: 2, UserID: 101},
			{SiteID: 1, KeyID: 3, UserID: 102},
		},
		purposes: []fleetstore.KeyPurposeRecord{
			{SiteID: 1, KeyID: 2, Purpose: "downstream", DownstreamName: "ResellerA"},
			{SiteID: 1, KeyID: 3, Purpose: "self"},
		},
		users: []fleetstore.SiteUserRecord{
			{SiteID: 1, UserID: 101, Email: "buyer@example.com", Status: "active"},
		},
		usageDays: []fleetstore.UsageDayRecord{
			{SiteID: 1, Day: today, Dimension: "key", RefID: 1, ActualMicros: 5_000_000, AccountCostMicros: 2_000_000, Requests: 10},
			{SiteID: 1, Day: today, Dimension: "key", RefID: 2, ActualMicros: 4_000_000, AccountCostMicros: 1_000_000, Requests: 8},
			{SiteID: 1, Day: today, Dimension: "key", RefID: 3, ActualMicros: 999_000, AccountCostMicros: 500_000, Requests: 2},
			{SiteID: 1, Day: today, Dimension: "account", RefID: 10, AccountCostMicros: 3_000_000},
			// Site 2 data must never leak to site 1 scoped operator
			{SiteID: 2, Day: today, Dimension: "key", RefID: 99, ActualMicros: 50_000_000, AccountCostMicros: 1_000_000, Requests: 100},
		},
	}
	env := newTestEnv(repo)
	env.presence.states["d1"] = GatePresence{Online: true, LastSeenAt: env.now.Add(-10 * time.Second).Unix()}
	env.presence.states["d2"] = GatePresence{Online: true, LastSeenAt: env.now.Add(-10 * time.Second).Unix()}
	env.op = platform.OperatorPrincipal{
		ID: 2, Email: "viewer@panel.test", RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
	}

	// Default self_cost=1: revenue = 5M + 4M = 9M, cost = 3M, self_cost = 0.5M, profit = 5.5M
	rec := env.do(http.MethodGet, "/api/fleet/overview?period=today", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ov OverviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if ov.Sites.Total != 1 || ov.Revenue.UsersMicros != 5_000_000 || ov.Revenue.DownstreamMicros != 4_000_000 || ov.Revenue.SelfMicros != 999_000 {
		t.Fatalf("unexpected overview scope/revenue: %+v", ov)
	}
	if ov.ProfitMicros != 5_500_000 || ov.SelfCostMicros != 500_000 || ov.InflatedCostMicros != 1_000_000 || ov.MismatchAccounts != 1 || ov.UnsyncedAccounts != 1 {
		t.Fatalf("unexpected profit/inflated_cost/unsynced: %+v", ov)
	}
	if ov.DeltaPct != nil {
		t.Fatalf("expected delta_pct=null without previous period data, got %v", *ov.DeltaPct)
	}

	// self_cost=0: profit = 9M - 3M = 6M
	rec = env.do(http.MethodGet, "/api/fleet/overview?period=today&self_cost=0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if ov.ProfitMicros != 6_000_000 {
		t.Fatalf("expected profit 6_000_000 with self_cost=0, got %d", ov.ProfitMicros)
	}

	// Unauthorized site query must return 403
	if r := env.do(http.MethodGet, "/api/fleet/overview?site=s2", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized site, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/sites/s2", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for site s2 detail, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/accounts/s2/20", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for site s2 account detail, got %d", r.Code)
	}
	// Unknown site returns 404; empty / invalid / too-long site_key return 400.
	if r := env.do(http.MethodGet, "/api/fleet/overview?site=missing-site", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown site, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/overview?site=", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty site query, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/overview?site=bad%20key!", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for illegal site_key chars, got %d", r.Code)
	}
	longKey := string(bytes.Repeat([]byte("a"), 129))
	if r := env.do(http.MethodGet, "/api/fleet/overview?site="+longKey, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >128 char site_key, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/sites/missing-site", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown site detail, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/sites/bad!key", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for illegal site detail key, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/sites/"+longKey, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for too-long site detail key, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/accounts/s1/abc", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-decimal account_id, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/accounts/s1/0", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for zero account_id, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/accounts/s1/999", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing account_id, got %d", r.Code)
	}
	// Verify overview JSON exposes site_key string and never site_id.
	if bytes.Contains(rec.Body.Bytes(), []byte(`"site_id"`)) {
		t.Fatalf("overview JSON must not expose site_id: %s", rec.Body.String())
	}
	if len(ov.Payers) == 0 {
		t.Fatalf("expected payers in overview")
	}
	for _, p := range ov.Payers {
		if p.Kind == "user" && (p.SiteKey == nil || *p.SiteKey != "s1") {
			t.Fatalf("expected user payer site_key=s1, got %+v", p)
		}
		if p.Kind == "downstream" && p.SiteKey != nil {
			t.Fatalf("expected downstream payer site_key=nil, got %+v", p)
		}
	}
}

func TestTodosAllEightRulesAndCleanState(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s1", Name: "S1", Sub2APIVersion: "0.2.23", HealthStatus: "error", ConfigDriftCount: 2},
		},
		devices: []GateDeviceRow{
			{DeviceID: "d1", SiteKey: "s1", Status: "active", LastSeenAt: now.Add(-120 * time.Second).Unix()},
		},
		accounts: []fleetstore.SiteAccountRecord{
			{SiteID: 1, AccountID: 1, Name: "Mismatch", Official: false, Status: "active", Schedulable: false, RateMicros: 1_500_000, UpstreamRateMicros: i64p(1_000_000), UpstreamHost: strp("relay.low")},
			{SiteID: 1, AccountID: 2, Name: "OfficialSub", Official: true, Status: "active", Schedulable: false, RateMicros: 1_000_000, UpstreamHost: strp("api.anthropic.com")},
		},
		groups: []fleetstore.SiteGroupRecord{
			{SiteID: 1, GroupID: 10, Name: "EmptyGroup", Status: "active"},
		},
		suppliers: []fleetstore.SupplierRecord{
			{Host: "api.anthropic.com", Kind: "official", MonthlyFeeMicros: i64p(200_000_000)},
			{Host: "relay.low", Kind: "relay"},
		},
		usageDays: []fleetstore.UsageDayRecord{
			// effective = 200M / 100M = 2.0 (deviates >20% from 1.0)
			{SiteID: 1, Day: "2026-12-20", Dimension: "account", RefID: 2, StdMicros: 100_000_000},
		},
		runway: map[string]int{"relay.low": 5},
	}
	env := newTestEnv(repo)
	rec := env.do(http.MethodGet, "/api/fleet/todos", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var tv TodosView
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{
		"gate_offline",
		"site_health_bad",
		"group_no_usable_account",
		"account_rate_mismatch",
		"official_effective_rate_deviation",
		"supplier_low_runway",
		"config_drift",
		"upgrade_available",
	}
	if len(tv.Items) != len(wantIDs) {
		t.Fatalf("expected %d todos, got %d: %+v", len(wantIDs), len(tv.Items), tv.Items)
	}
	for i, id := range wantIDs {
		if tv.Items[i].ID != id {
			t.Fatalf("todo[%d] = %q, want %q", i, tv.Items[i].ID, id)
		}
		if len(tv.Items[i].Sites) != 1 || tv.Items[i].Sites[0].SiteKey != "s1" {
			t.Fatalf("todo[%d] expected site_key=s1, got %+v", i, tv.Items[i].Sites)
		}
		if tv.Items[i].Action.Params["site_key"] != "s1" {
			t.Fatalf("todo[%d] expected action.params.site_key=s1, got %+v", i, tv.Items[i].Action.Params)
		}
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"site_id"`)) {
		t.Fatalf("todos JSON must not expose site_id: %s", rec.Body.String())
	}

	// Clean healthy state triggers zero todos.
	cleanRepo := &fakeRepo{
		sites:   []SiteRow{{ID: 1, SiteKey: "s1", Name: "S1", Sub2APIVersion: "0.2.25", HealthStatus: "healthy", ConfigDriftCount: 0}},
		devices: []GateDeviceRow{{DeviceID: "d1", SiteKey: "s1", Status: "active", LastSeenAt: now.Add(-10 * time.Second).Unix()}},
		accounts: []fleetstore.SiteAccountRecord{
			{SiteID: 1, AccountID: 1, Name: "OK", Official: true, Status: "active", Schedulable: true, RateMicros: 1_000_000, UpstreamHost: strp("api.anthropic.com")},
		},
		groups:        []fleetstore.SiteGroupRecord{{SiteID: 1, GroupID: 10, Name: "Healthy", Status: "active"}},
		accountGroups: []fleetstore.SiteAccountGroupRecord{{SiteID: 1, AccountID: 1, GroupID: 10}},
		suppliers:     []fleetstore.SupplierRecord{{Host: "api.anthropic.com", Kind: "official", MonthlyFeeMicros: i64p(100_000_000)}},
		usageDays:     []fleetstore.UsageDayRecord{{SiteID: 1, Day: "2026-12-20", Dimension: "account", RefID: 1, StdMicros: 100_000_000}},
		runway:        map[string]int{"relay.ok": 30},
	}
	cleanEnv := newTestEnv(cleanRepo)
	cleanEnv.presence.states["d1"] = GatePresence{Online: true, LastSeenAt: now.Add(-10 * time.Second).Unix()}
	rec = cleanEnv.do(http.MethodGet, "/api/fleet/todos", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatal(err)
	}
	if len(tv.Items) != 0 {
		t.Fatalf("expected 0 todos for healthy state, got %+v", tv.Items)
	}
}

func TestUsersMergeAndNullVsZero(t *testing.T) {
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s1", Name: "Alpha"},
			{ID: 2, SiteKey: "s2", Name: "Beta"},
		},
		users: []fleetstore.SiteUserRecord{
			{SiteID: 1, UserID: 1, Email: "Alice@Example.com", BalanceMicros: 100, Status: "active", SiteUpdatedAt: 1797739000},
			{SiteID: 2, UserID: 9, Email: "alice@example.com", BalanceMicros: 250, Status: "active", SiteUpdatedAt: 1797739100},
			{SiteID: 1, UserID: 2, Email: "idle@example.com", BalanceMicros: 0, Status: "active"},
		},
		apiKeys: []fleetstore.SiteAPIKeyRecord{
			{SiteID: 1, KeyID: 11, UserID: 1},
			{SiteID: 2, KeyID: 22, UserID: 9},
		},
		purposes: []fleetstore.KeyPurposeRecord{
			{SiteID: 2, KeyID: 22, Purpose: "downstream"},
		},
		usageDays: []fleetstore.UsageDayRecord{
			{SiteID: 1, Day: "2026-12-20", Dimension: "key", RefID: 11, ActualMicros: 500, AccountCostMicros: 200},
			{SiteID: 2, Day: "2026-12-19", Dimension: "key", RefID: 22, ActualMicros: 800, AccountCostMicros: 300},
		},
	}
	env := newTestEnv(repo)
	rec := env.do(http.MethodGet, "/api/fleet/users?merge=1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var uv UsersListView
	if err := json.Unmarshal(rec.Body.Bytes(), &uv); err != nil {
		t.Fatal(err)
	}
	if uv.Total != 2 || len(uv.Items) != 2 {
		t.Fatalf("expected 2 merged users, got %+v", uv)
	}
	alice := uv.Items[0]
	if alice.SiteKey != nil || alice.UserID != nil || alice.SiteCount != 2 || alice.BalanceMicros != 350 || alice.Spend7dMicros != 1300 || alice.Profit7dMicros == nil || *alice.Profit7dMicros != 800 || alice.Purpose != "downstream" {
		t.Fatalf("unexpected merged alice: %+v", alice)
	}
	idle := uv.Items[1]
	if idle.Profit7dMicros != nil || idle.Spend7dMicros != 0 {
		t.Fatalf("idle user must have profit_7d_micros=null and spend_7d_micros=0, got %+v", idle)
	}
	// Non-merged users return string site_key and string user_id.
	rec = env.do(http.MethodGet, "/api/fleet/users", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"site_id"`)) {
		t.Fatalf("users JSON must not expose site_id: %s", rec.Body.String())
	}
	var uvFlat UsersListView
	if err := json.Unmarshal(rec.Body.Bytes(), &uvFlat); err != nil {
		t.Fatal(err)
	}
	if len(uvFlat.Items) != 3 || uvFlat.Total != 3 || uvFlat.More || uvFlat.Pages != 1 || uvFlat.Items[0].SiteKey == nil || uvFlat.Items[0].UserID == nil {
		t.Fatalf("expected non-merged users with site_key & string user_id, got %+v", uvFlat)
	}
	// Pagination & purpose filtering & validation.
	rec = env.do(http.MethodGet, "/api/fleet/users?page=1&page_size=2", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for page=1&page_size=2, got %d: %s", rec.Code, rec.Body.String())
	}
	var uvP1 UsersListView
	if err := json.Unmarshal(rec.Body.Bytes(), &uvP1); err != nil {
		t.Fatal(err)
	}
	if len(uvP1.Items) != 2 || uvP1.Total != 3 || !uvP1.More || uvP1.Pages != 2 {
		t.Fatalf("unexpected page 1 result: %+v", uvP1)
	}
	rec = env.do(http.MethodGet, "/api/fleet/users?page=2&page_size=2", nil)
	var uvP2 UsersListView
	if err := json.Unmarshal(rec.Body.Bytes(), &uvP2); err != nil {
		t.Fatal(err)
	}
	if len(uvP2.Items) != 1 || uvP2.Total != 3 || uvP2.More || uvP2.Pages != 2 {
		t.Fatalf("unexpected page 2 result: %+v", uvP2)
	}
	rec = env.do(http.MethodGet, "/api/fleet/users?purpose=downstream", nil)
	var uvDown UsersListView
	if err := json.Unmarshal(rec.Body.Bytes(), &uvDown); err != nil {
		t.Fatal(err)
	}
	if uvDown.Total != 1 || len(uvDown.Items) != 1 || uvDown.Items[0].Purpose != "downstream" {
		t.Fatalf("expected 1 downstream user, got %+v", uvDown)
	}
	if r := env.do(http.MethodGet, "/api/fleet/users?page_size=0", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for page_size=0, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/users?purpose=bogus", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid purpose, got %d", r.Code)
	}
}

func TestWriteHandlersTOTPFailClosedAndAudit(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		sites:    []SiteRow{{ID: 1, SiteKey: "s1", Name: "Alpha"}, {ID: 2, SiteKey: "s2", Name: "Beta"}},
		devices:  []GateDeviceRow{{DeviceID: "d1", SiteKey: "s1", Status: "active", LastSeenAt: now.Unix()}},
		commands: map[string]CommandRow{"cmd_12345678": {CommandID: "cmd_12345678", SiteKey: "s2", Kind: "account.action", Status: "succeeded", UpdatedAt: now.Unix()}},
	}
	env := newTestEnv(repo)

	// Missing TOTP on sensitive account action fails closed (403) with audit and zero enqueue.
	rec := env.do(http.MethodPost, "/api/fleet/accounts/s1/10/actions", map[string]any{"action": "disable"})
	if rec.Code != http.StatusForbidden || len(env.cmds.enqueued) != 0 {
		t.Fatalf("expected 403 and no enqueue without TOTP, got %d enqueued=%d", rec.Code, len(env.cmds.enqueued))
	}
	// Wrong TOTP fails closed.
	rec = env.do(http.MethodPost, "/api/fleet/accounts/s1/10/actions", map[string]any{"action": "disable", "totp": "000000"})
	if rec.Code != http.StatusForbidden || len(env.cmds.enqueued) != 0 {
		t.Fatalf("expected 403 on wrong TOTP, got %d", rec.Code)
	}
	// Valid TOTP succeeds, enqueues command, and records audit.
	rec = env.do(http.MethodPost, "/api/fleet/accounts/s1/10/actions", map[string]any{"action": "disable", "totp": "123456"})
	if rec.Code != http.StatusAccepted || len(env.cmds.enqueued) != 1 || env.cmds.enqueued[0].kind != fleetproto.CommandAccountAction {
		t.Fatalf("expected 202 and account.action enqueue, got %d body=%s", rec.Code, rec.Body.String())
	}
	// sync_rate maps to account.probe_sync without requiring TOTP.
	rec = env.do(http.MethodPost, "/api/fleet/accounts/s1/10/actions", map[string]any{"action": "sync_rate"})
	if rec.Code != http.StatusAccepted || env.cmds.enqueued[1].kind != fleetproto.CommandAccountProbeSync {
		t.Fatalf("expected 202 and account.probe_sync, got %d", rec.Code)
	}
	// Invalid/unknown site_key on account action -> 400 / 404.
	if r := env.do(http.MethodPost, "/api/fleet/accounts/bad!key/10/actions", map[string]any{"action": "sync_rate"}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid site_key, got %d", r.Code)
	}
	if r := env.do(http.MethodPost, "/api/fleet/accounts/nope/10/actions", map[string]any{"action": "sync_rate"}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown site_key, got %d", r.Code)
	}

	// User action requires TOTP and rejects unauthorized target site cleanly.
	env.op = platform.OperatorPrincipal{
		ID: 3, Email: "op@panel.test", RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
	}
	rec = env.do(http.MethodPost, "/api/fleet/users/actions", map[string]any{
		"targets": []map[string]string{{"site_key": "s1", "user_id": "1"}, {"site_key": "s2", "user_id": "2"}},
		"action":  "disable",
		"totp":    "123456",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when target includes unauthorized site, got %d", rec.Code)
	}
	if r := env.do(http.MethodPost, "/api/fleet/users/actions", map[string]any{
		"targets": []map[string]string{{"site_key": "missing", "user_id": "1"}},
		"action":  "disable",
		"totp":    "123456",
	}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown target site_key, got %d", r.Code)
	}
	if r := env.do(http.MethodPost, "/api/fleet/users/actions", map[string]any{
		"targets": []map[string]string{{"site_key": "", "user_id": "1"}},
		"action":  "disable",
		"totp":    "123456",
	}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty target site_key, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/commands/cmd_12345678", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized command site, got %d", r.Code)
	}
	if r := env.do(http.MethodPost, "/api/fleet/sites/pairing", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator calling gate.pair, got %d", r.Code)
	}

	// Authorized user action succeeds and returns job_id.
	beforeEnq := len(env.cmds.enqueued)
	rec = env.do(http.MethodPost, "/api/fleet/users/actions", map[string]any{
		"targets": []map[string]string{{"site_key": "s1", "user_id": "1"}},
		"action":  "disable",
		"totp":    "123456",
	})
	if rec.Code != http.StatusAccepted || len(env.cmds.enqueued) != beforeEnq+1 {
		t.Fatalf("expected 202 for authorized user action, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Key purpose upsert and site patch.
	if r := env.do(http.MethodPut, "/api/fleet/keys/s1/100/purpose", map[string]any{"purpose": "bogus"}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid purpose, got %d", r.Code)
	}
	if r := env.do(http.MethodPut, "/api/fleet/keys/s1/bad/purpose", map[string]any{"purpose": "self"}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid key_id, got %d", r.Code)
	}
	if r := env.do(http.MethodPut, "/api/fleet/keys/s2/100/purpose", map[string]any{"purpose": "self"}); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on unauthorized site key purpose, got %d", r.Code)
	}
	rPurpose := env.do(http.MethodPut, "/api/fleet/keys/s1/100/purpose", map[string]any{"purpose": "downstream", "downstream_name": "PartnerX"})
	if rPurpose.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid purpose, got %d: %s", rPurpose.Code, rPurpose.Body.String())
	}
	var kp KeyPurposeView
	if err := json.Unmarshal(rPurpose.Body.Bytes(), &kp); err != nil || kp.SiteKey != "s1" || kp.KeyID != "100" {
		t.Fatalf("unexpected key purpose view: %+v err=%v", kp, err)
	}
	rPatch := env.do(http.MethodPatch, "/api/fleet/sites/s1", map[string]any{"name": "Alpha-2", "region": "sg"})
	if rPatch.Code != http.StatusOK {
		t.Fatalf("expected 200 on patch site, got %d: %s", rPatch.Code, rPatch.Body.String())
	}
	if bytes.Contains(rPatch.Body.Bytes(), []byte(`"site_id"`)) {
		t.Fatalf("patch site response must not expose site_id: %s", rPatch.Body.String())
	}

	// Owner can create pairing token.
	env.op = platform.OperatorPrincipal{ID: 1, Email: "owner@panel.test", RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
	rec = env.do(http.MethodPost, "/api/fleet/sites/pairing", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner pairing, got %d: %s", rec.Code, rec.Body.String())
	}
	var pv PairingResultView
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil || pv.Command == "" || pv.ExpiresAt == "" {
		t.Fatalf("unexpected pairing result: %+v err=%v", pv, err)
	}
	if len(env.audits) == 0 {
		t.Fatalf("expected audit events recorded for write operations")
	}
}

func TestGetUserKeysPermissionsValidationAndMasking(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s1", Name: "Alpha"},
			{ID: 2, SiteKey: "s2", Name: "Beta"},
		},
		apiKeys: []fleetstore.SiteAPIKeyRecord{
			{SiteID: 1, KeyID: 12, UserID: 10, Name: "Key-B", Prefix: "sk-s1", Mask: "sk-s1••••b2", Status: "active", UpdatedAt: now.Unix()},
			{SiteID: 1, KeyID: 11, UserID: 10, Name: "Key-A", Prefix: "sk-s1", Mask: "sk-s1••••a1", Status: "active", UpdatedAt: now.Unix()},
			{SiteID: 1, KeyID: 13, UserID: 99, Name: "OtherUser", Prefix: "sk-s1", Mask: "sk-s1••••c3", Status: "active", UpdatedAt: now.Unix()},
			{SiteID: 2, KeyID: 21, UserID: 10, Name: "OtherSite", Prefix: "sk-s2", Mask: "sk-s2••••d4", Status: "active", UpdatedAt: now.Unix()},
		},
		purposes: []fleetstore.KeyPurposeRecord{
			{SiteID: 1, KeyID: 12, Purpose: fleetstore.PurposeDownstream, DownstreamName: "PartnerA"},
		},
	}
	env := newTestEnv(repo)

	// Viewer has pool.read but NOT pool.write -> exact 403 not_allowed.
	env.op = platform.OperatorPrincipal{
		ID: 5, Email: "viewer@panel.test", RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
	}
	if r := env.do(http.MethodGet, "/api/fleet/users/s1/10/keys", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer lacking pool.write, got %d: %s", r.Code, r.Body.String())
	}

	// Operator granted site 1 requesting site 2 -> exact 403 not_allowed.
	env.op = platform.OperatorPrincipal{
		ID: 6, Email: "ops@panel.test", RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
	}
	if r := env.do(http.MethodGet, "/api/fleet/users/s2/10/keys", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized site, got %d: %s", r.Code, r.Body.String())
	}

	// Invalid site_key / user_id -> 400; unknown site_key -> 404.
	if r := env.do(http.MethodGet, "/api/fleet/users/bad!key/10/keys", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid site_key, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/users/s1/0/keys", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for zero user_id, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/users/s1/abc/keys", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-decimal user_id, got %d", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/fleet/users/missing/10/keys", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown site_key, got %d", r.Code)
	}

	// Valid request returns sorted masked keys only for (s1, 10), no site_id or plaintext key field.
	rec := env.do(http.MethodGet, "/api/fleet/users/s1/10/keys", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"site_id"`)) || bytes.Contains(rec.Body.Bytes(), []byte(`"key"`)) {
		t.Fatalf("user keys response leaked forbidden field: %s", rec.Body.String())
	}
	var res UserKeysListView
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("expected 2 keys for (s1, 10), got %+v", res.Items)
	}
	if res.Items[0].KeyID != "11" || res.Items[0].Purpose != fleetstore.PurposeUser || res.Items[0].DownstreamName != "" {
		t.Fatalf("unexpected first key: %+v", res.Items[0])
	}
	if res.Items[1].KeyID != "12" || res.Items[1].Purpose != fleetstore.PurposeDownstream || res.Items[1].DownstreamName != "PartnerA" {
		t.Fatalf("unexpected second key: %+v", res.Items[1])
	}

	// User with zero keys returns empty JSON array (never null).
	emptyRec := env.do(http.MethodGet, "/api/fleet/users/s1/777/keys", nil)
	if emptyRec.Code != http.StatusOK || !bytes.Contains(emptyRec.Body.Bytes(), []byte(`"items":[]`)) {
		t.Fatalf("expected 200 with items:[], got %d body=%s", emptyRec.Code, emptyRec.Body.String())
	}
}

func TestSuppliersAccountsGroupsSitesFiltersAndNulls(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s1", Name: "Alpha", Tags: []string{"prod"}, Sub2APIVersion: "0.2.23", HealthStatus: "healthy", ConfigDriftCount: 1, LastHealthAt: now.Unix(), GatewayErrorRatePPM: 15000},
			{ID: 2, SiteKey: "s2", Name: "Beta", Tags: []string{"staging"}, Sub2APIVersion: "0.2.25", HealthStatus: "healthy"},
		},
		devices: []GateDeviceRow{
			{DeviceID: "d1", SiteKey: "s1", Status: "active", LastSeenAt: now.Add(-10 * time.Second).Unix()},
			{DeviceID: "d2", SiteKey: "s2", Status: "active", LastSeenAt: now.Add(-10 * time.Second).Unix()},
		},
		accounts: []fleetstore.SiteAccountRecord{
			{SiteID: 1, AccountID: 10, Name: "Rel1", Platform: "openai", Official: false, Status: "active", Schedulable: true, Priority: 1, Concurrency: 5, RateMicros: 1_500_000, UpstreamRateMicros: i64p(1_000_000), UpstreamHost: strp("relay-a.test")},
			{SiteID: 2, AccountID: 20, Name: "Rel2", Platform: "openai", Official: false, Status: "active", Schedulable: true, Priority: 1, Concurrency: 5, RateMicros: 1_000_000, UpstreamHost: strp("secret-b.test")},
		},
		groups: []fleetstore.SiteGroupRecord{
			{SiteID: 1, GroupID: 100, Name: "GPT", Platform: "openai", RateMicros: 1_200_000, Status: "active"},
		},
		accountGroups: []fleetstore.SiteAccountGroupRecord{
			{SiteID: 1, AccountID: 10, GroupID: 100},
		},
		suppliers: []fleetstore.SupplierRecord{
			{Host: "relay-a.test", DisplayName: "Relay A", Kind: "relay"},
			{Host: "secret-b.test", DisplayName: "Secret B", Kind: "relay"},
		},
		usageDays: []fleetstore.UsageDayRecord{
			{SiteID: 1, Day: "2026-12-20", Dimension: "account", RefID: 10, AccountCostMicros: 6_000_000},
			{SiteID: 2, Day: "2026-12-20", Dimension: "account", RefID: 20, AccountCostMicros: 9_000_000},
		},
		usageHours: []fleetstore.UsageHourRecord{
			{SiteID: 1, Hour: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC).Unix(), GroupID: 100, AccountID: 10, Requests: 7, ActualMicros: 8_000_000, AccountCostMicros: 6_000_000},
		},
	}
	env := newTestEnv(repo)
	env.presence.states["d1"] = GatePresence{Online: true, LastSeenAt: env.now.Add(-10 * time.Second).Unix()}
	env.presence.states["d2"] = GatePresence{Online: true, LastSeenAt: env.now.Add(-10 * time.Second).Unix()}
	env.op = platform.OperatorPrincipal{
		ID: 4, Email: "scoped@panel.test", RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
	}

	// Suppliers must not leak secret-b.test owned only by unauthorized site 2.
	rec := env.do(http.MethodGet, "/api/fleet/suppliers", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("suppliers status %d", rec.Code)
	}
	var sv SuppliersListView
	if err := json.Unmarshal(rec.Body.Bytes(), &sv); err != nil {
		t.Fatal(err)
	}
	if len(sv.Items) != 1 || sv.Items[0].Host != "relay-a.test" || sv.Items[0].BalanceMicros != nil || sv.Items[0].PatrolOKPct != nil || sv.Items[0].Window5hPct != nil || sv.Items[0].RunwayDays != nil {
		t.Fatalf("unexpected suppliers view: %+v", sv.Items)
	}

	// Accounts filter returns only site 1 and computes synced cost.
	rec = env.do(http.MethodGet, "/api/fleet/accounts?status=warn", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("accounts status %d", rec.Code)
	}
	var av AccountsListView
	if err := json.Unmarshal(rec.Body.Bytes(), &av); err != nil {
		t.Fatal(err)
	}
	if len(av.Items) != 1 || av.Items[0].SiteKey != "s1" || av.Items[0].AccountID != "10" || av.Items[0].TodayCostSyncedMicros != 4_000_000 || av.Items[0].HourlyRequests[10] != 7 {
		t.Fatalf("unexpected accounts view: %+v", av.Items)
	}

	// Groups view reports capacity and today revenue.
	rec = env.do(http.MethodGet, "/api/fleet/groups?tag=prod", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("groups status %d", rec.Code)
	}
	var gv GroupsListView
	if err := json.Unmarshal(rec.Body.Bytes(), &gv); err != nil {
		t.Fatal(err)
	}
	if len(gv.Items) != 1 || gv.Items[0].SiteKey != "s1" || gv.Items[0].GroupID != "100" || gv.Items[0].Health != "ok" || gv.Items[0].ConcurrencyCap != 5 || gv.Items[0].TodayRevenueMicros == nil || *gv.Items[0].TodayRevenueMicros != 8_000_000 {
		t.Fatalf("unexpected groups view: %+v", gv.Items)
	}

	// Sites filters: drift and upgradable match site 1; offline returns empty.
	rec = env.do(http.MethodGet, "/api/fleet/sites?filter=upgradable", nil)
	var sl SitesListView
	if err := json.Unmarshal(rec.Body.Bytes(), &sl); err != nil || len(sl.Items) != 1 || sl.Items[0].SiteKey != "s1" || sl.Items[0].TodayRevenueMicros != nil {
		t.Fatalf("expected site s1 upgradable with null today_revenue_micros, got %+v err=%v", sl.Items, err)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"site_id"`)) || bytes.Contains(rec.Body.Bytes(), []byte(`"id":`)) {
		t.Fatalf("sites JSON must expose site_key, not id/site_id: %s", rec.Body.String())
	}
	// Site detail nested accounts_summary carries paired site_key and string account_id.
	rec = env.do(http.MethodGet, "/api/fleet/sites/s1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("site detail status %d: %s", rec.Code, rec.Body.String())
	}
	var sd SiteDetailView
	if err := json.Unmarshal(rec.Body.Bytes(), &sd); err != nil {
		t.Fatal(err)
	}
	if sd.SiteKey != "s1" || len(sd.AccountsSummary) != 1 || sd.AccountsSummary[0].SiteKey != "s1" || sd.AccountsSummary[0].AccountID != "10" {
		t.Fatalf("unexpected site detail view: %+v", sd)
	}
	rec = env.do(http.MethodGet, "/api/fleet/sites?filter=offline", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &sl); err != nil || len(sl.Items) != 0 {
		t.Fatalf("expected 0 offline sites, got %+v", sl.Items)
	}
}

func TestUpgradeAvailabilityThreeStates(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s-old", Name: "Old", Sub2APIVersion: "0.2.23", HealthStatus: "healthy"},
			{ID: 2, SiteKey: "s-cur", Name: "Current", Sub2APIVersion: "0.2.25", HealthStatus: "healthy"},
			{ID: 3, SiteKey: "s-bad", Name: "Unparseable", Sub2APIVersion: "dev-local", HealthStatus: "healthy"},
		},
		devices: []GateDeviceRow{
			{DeviceID: "d1", SiteKey: "s-old", Status: "active", LastSeenAt: now.Add(-10 * time.Second).Unix()},
			{DeviceID: "d2", SiteKey: "s-cur", Status: "active", LastSeenAt: now.Add(-10 * time.Second).Unix()},
			{DeviceID: "d3", SiteKey: "s-bad", Status: "active", LastSeenAt: now.Add(-10 * time.Second).Unix()},
		},
	}

	makeEnv := func(fn func() (string, bool)) *testEnv {
		env := newTestEnv(repo)
		env.mux = http.NewServeMux()
		srv := &core.Server{Origin: "https://panel.test"}
		RegisterRoutes(env.mux, Config{
			Server:          srv,
			Repo:            repo,
			Commands:        env.cmds,
			LatestReleaseFn: fn,
			NowFn:           func() time.Time { return env.now },
			AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
				return core.SessionAuth{Operator: env.op}, nil
			},
		})
		return env
	}

	// Known latest 0.2.25: s-old=true, s-cur=false, s-bad=null.
	knownEnv := makeEnv(func() (string, bool) { return "0.2.25", true })
	rec := knownEnv.do(http.MethodGet, "/api/fleet/sites?filter=all", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var sl SitesListView
	if err := json.Unmarshal(rec.Body.Bytes(), &sl); err != nil {
		t.Fatal(err)
	}
	if len(sl.Items) != 3 {
		t.Fatalf("expected 3 sites, got %d", len(sl.Items))
	}
	if sl.Items[0].UpgradeAvailable == nil || !*sl.Items[0].UpgradeAvailable {
		t.Fatalf("expected s-old upgrade_available=true, got %v", sl.Items[0].UpgradeAvailable)
	}
	if sl.Items[1].UpgradeAvailable == nil || *sl.Items[1].UpgradeAvailable {
		t.Fatalf("expected s-cur upgrade_available=false, got %v", sl.Items[1].UpgradeAvailable)
	}
	if sl.Items[2].UpgradeAvailable != nil {
		t.Fatalf("expected s-bad upgrade_available=null, got %v", *sl.Items[2].UpgradeAvailable)
	}
	// filter=upgradable returns only s-old.
	rec = knownEnv.do(http.MethodGet, "/api/fleet/sites?filter=upgradable", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &sl); err != nil || len(sl.Items) != 1 || sl.Items[0].SiteKey != "s-old" {
		t.Fatalf("expected only s-old in upgradable filter, got %+v err=%v", sl.Items, err)
	}
	// Todos include upgrade_available only for s-old.
	rec = knownEnv.do(http.MethodGet, "/api/fleet/todos", nil)
	var tv TodosView
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatal(err)
	}
	var foundUpgrade bool
	for _, item := range tv.Items {
		if item.ID == "upgrade_available" {
			foundUpgrade = true
			if len(item.Sites) != 1 || item.Sites[0].SiteKey != "s-old" {
				t.Fatalf("unexpected upgrade_available todo sites: %+v", item.Sites)
			}
		}
	}
	if !foundUpgrade {
		t.Fatalf("expected upgrade_available todo when latest is known, got %+v", tv.Items)
	}

	// Unknown latest (both fn returning false and nil fn): all sites return explicit null,
	// upgradable filter is empty, and upgrade_available todo is omitted.
	for name, fn := range map[string]func() (string, bool){
		"returns_false": func() (string, bool) { return "", false },
		"nil_fn":        nil,
	} {
		t.Run(name, func(t *testing.T) {
			unkEnv := makeEnv(fn)
			rec := unkEnv.do(http.MethodGet, "/api/fleet/sites?filter=all", nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			var raw struct {
				Items []map[string]any `json:"items"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			for _, item := range raw.Items {
				val, exists := item["upgrade_available"]
				if !exists || val != nil {
					t.Fatalf("site %v expected explicit upgrade_available=null, got exists=%v val=%v", item["site_key"], exists, val)
				}
			}

			rec = unkEnv.do(http.MethodGet, "/api/fleet/sites/s-old", nil)
			var detailRaw map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &detailRaw); err != nil {
				t.Fatal(err)
			}
			if val, exists := detailRaw["upgrade_available"]; !exists || val != nil {
				t.Fatalf("detail expected explicit upgrade_available=null, got exists=%v val=%v", exists, val)
			}

			rec = unkEnv.do(http.MethodGet, "/api/fleet/sites?filter=upgradable", nil)
			var filtered SitesListView
			if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil || len(filtered.Items) != 0 {
				t.Fatalf("expected 0 upgradable sites when latest unknown, got %+v err=%v", filtered.Items, err)
			}

			rec = unkEnv.do(http.MethodGet, "/api/fleet/todos", nil)
			var unkTodos TodosView
			if err := json.Unmarshal(rec.Body.Bytes(), &unkTodos); err != nil {
				t.Fatal(err)
			}
			for _, item := range unkTodos.Items {
				if item.ID == "upgrade_available" {
					t.Fatalf("upgrade_available todo must not appear when latest unknown: %+v", item)
				}
			}
		})
	}
}

func TestFleetPresenceThreeStates(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	staleDB := now.Add(-5 * time.Hour).Unix()
	freshDB := now.Add(-10 * time.Second).Unix()
	liveSeen := now.Add(-5 * time.Second).Unix()

	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s-online", Name: "Online", Sub2APIVersion: "0.2.25", HealthStatus: "ok", LastHealthAt: now.Unix()},
			{ID: 2, SiteKey: "s-offline", Name: "Offline", Sub2APIVersion: "0.2.25", HealthStatus: "ok", LastHealthAt: staleDB},
			{ID: 3, SiteKey: "s-never", Name: "Never", Sub2APIVersion: "0.2.25", HealthStatus: "ok"},
		},
		devices: []GateDeviceRow{
			// Online site has stale DB last_seen_at (zero idle DB writes!), must still be online via presence.
			{DeviceID: "d-online", SiteKey: "s-online", Status: "active", Version: "0.9.0", LastSeenAt: staleDB},
			// Offline site has fresh DB last_seen_at, must still be offline because presence says offline.
			{DeviceID: "d-offline", SiteKey: "s-offline", Status: "active", Version: "0.9.0", LastSeenAt: freshDB},
			// Never-online site has no presence observation and DB last_seen_at == 0.
			{DeviceID: "d-never", SiteKey: "s-never", Status: "active", Version: "0.9.0", LastSeenAt: 0},
		},
	}

	env := newTestEnv(repo)
	env.presence.states["d-online"] = GatePresence{Online: true, LastSeenAt: liveSeen}
	env.presence.states["d-offline"] = GatePresence{Online: false, LastSeenAt: staleDB}

	// Overview counts strictly 1/3 online.
	rec := env.do(http.MethodGet, "/api/fleet/overview?period=today", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ov OverviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if ov.Sites.Total != 3 || ov.Sites.GateOnline != 1 || ov.Sites.Attention != 2 {
		t.Fatalf("unexpected overview site counts: %+v", ov.Sites)
	}

	// Sites list checks all 3 states.
	rec = env.do(http.MethodGet, "/api/fleet/sites?filter=all", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("sites status=%d body=%s", rec.Code, rec.Body.String())
	}
	var list SitesListView
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	byKey := map[string]SiteSummaryView{}
	for _, s := range list.Items {
		byKey[s.SiteKey] = s
	}
	if !byKey["s-online"].Gate.Online || byKey["s-online"].Health != "ok" {
		t.Fatalf("expected s-online online/ok, got %+v", byKey["s-online"])
	}
	if byKey["s-online"].Gate.LastSeen == nil || *byKey["s-online"].Gate.LastSeen != time.Unix(liveSeen, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("expected s-online last_seen=%d, got %v", liveSeen, byKey["s-online"].Gate.LastSeen)
	}
	if byKey["s-offline"].Gate.Online || byKey["s-offline"].Health != "offline" {
		t.Fatalf("expected s-offline offline/offline even with fresh DB last_seen_at, got %+v", byKey["s-offline"])
	}
	if byKey["s-offline"].Gate.LastSeen == nil {
		t.Fatalf("expected s-offline to retain last_seen display timestamp, got nil")
	}
	if byKey["s-never"].Gate.Online || byKey["s-never"].Health != "offline" || byKey["s-never"].Gate.LastSeen != nil {
		t.Fatalf("expected s-never offline with nil last_seen, got %+v", byKey["s-never"])
	}

	// Todos flags strictly s-offline and s-never.
	rec = env.do(http.MethodGet, "/api/fleet/todos", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("todos status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tv TodosView
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatal(err)
	}
	var offlineKeys []string
	for _, item := range tv.Items {
		if item.ID == "gate_offline" {
			for _, ref := range item.Sites {
				offlineKeys = append(offlineKeys, ref.SiteKey)
			}
		}
	}
	if len(offlineKeys) != 2 || !containsStr(offlineKeys, "s-offline") || !containsStr(offlineKeys, "s-never") {
		t.Fatalf("expected gate_offline todos for [s-offline s-never], got %v", offlineKeys)
	}

	// Nil presence reader fails closed: all sites offline despite fresh DB timestamps.
	nilMux := http.NewServeMux()
	RegisterRoutes(nilMux, Config{
		Server: &core.Server{Origin: "https://panel.test"},
		Repo:   repo,
		NowFn:  func() time.Time { return now },
		AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
			return core.SessionAuth{Operator: env.op}, nil
		},
	})
	nilRec := httptest.NewRecorder()
	nilMux.ServeHTTP(nilRec, httptest.NewRequest(http.MethodGet, "/api/fleet/overview?period=today", nil))
	if nilRec.Code != http.StatusOK {
		t.Fatalf("nil presence overview status=%d body=%s", nilRec.Code, nilRec.Body.String())
	}
	var nilOv OverviewView
	if err := json.Unmarshal(nilRec.Body.Bytes(), &nilOv); err != nil {
		t.Fatal(err)
	}
	if nilOv.Sites.GateOnline != 0 {
		t.Fatalf("expected 0 online when presence reader is nil, got %d", nilOv.Sites.GateOnline)
	}
}

func TestTodayRevenueZeroVsUnknownConsistency(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	repo := &fakeRepo{
		sites: []SiteRow{
			{ID: 1, SiteKey: "s-active-zero", Name: "ActiveZero", Sub2APIVersion: "0.2.30", HealthStatus: "healthy", CollectorState: fleetproto.CollectorStateActive},
			{ID: 2, SiteKey: "s-unready", Name: "Unready", Sub2APIVersion: "0.2.30", HealthStatus: "healthy", CollectorState: fleetproto.CollectorStateUnconfigured},
			{ID: 3, SiteKey: "s-offline", Name: "Offline", Sub2APIVersion: "0.2.30", HealthStatus: "healthy", CollectorState: fleetproto.CollectorStateActive},
		},
		devices: []GateDeviceRow{
			{DeviceID: "d1", SiteKey: "s-active-zero", Status: "active", LastSeenAt: now.Add(-5 * time.Second).Unix()},
			{DeviceID: "d2", SiteKey: "s-unready", Status: "active", LastSeenAt: now.Add(-5 * time.Second).Unix()},
			{DeviceID: "d3", SiteKey: "s-offline", Status: "active", LastSeenAt: now.Add(-10 * time.Minute).Unix()},
		},
		groups: []fleetstore.SiteGroupRecord{
			{SiteID: 1, GroupID: 10, Name: "G-ActiveZero", Platform: "openai", RateMicros: 1_000_000, Status: "active"},
			{SiteID: 2, GroupID: 20, Name: "G-Unready", Platform: "openai", RateMicros: 1_000_000, Status: "active"},
			{SiteID: 3, GroupID: 30, Name: "G-Offline", Platform: "openai", RateMicros: 1_000_000, Status: "active"},
		},
	}
	env := newTestEnv(repo)
	env.now = now
	env.presence.states["d1"] = GatePresence{Online: true, LastSeenAt: now.Add(-5 * time.Second).Unix()}
	env.presence.states["d2"] = GatePresence{Online: true, LastSeenAt: now.Add(-5 * time.Second).Unix()}
	env.presence.states["d3"] = GatePresence{Online: false, LastSeenAt: now.Add(-10 * time.Minute).Unix()}

	sRec := env.do(http.MethodGet, "/api/fleet/sites", nil)
	if sRec.Code != http.StatusOK {
		t.Fatalf("sites status=%d body=%s", sRec.Code, sRec.Body.String())
	}
	var sl SitesListView
	if err := json.Unmarshal(sRec.Body.Bytes(), &sl); err != nil {
		t.Fatal(err)
	}
	siteRev := map[string]*int64{}
	for _, s := range sl.Items {
		siteRev[s.SiteKey] = s.TodayRevenueMicros
	}

	gRec := env.do(http.MethodGet, "/api/fleet/groups", nil)
	if gRec.Code != http.StatusOK {
		t.Fatalf("groups status=%d body=%s", gRec.Code, gRec.Body.String())
	}
	var gl GroupsListView
	if err := json.Unmarshal(gRec.Body.Bytes(), &gl); err != nil {
		t.Fatal(err)
	}
	groupRev := map[string]*int64{}
	for _, g := range gl.Items {
		groupRev[g.SiteKey] = g.TodayRevenueMicros
	}

	// Online + active collector + zero traffic => $0.00 (0) on both endpoints.
	if siteRev["s-active-zero"] == nil || *siteRev["s-active-zero"] != 0 {
		t.Fatalf("sites s-active-zero expected 0, got %v", siteRev["s-active-zero"])
	}
	if groupRev["s-active-zero"] == nil || *groupRev["s-active-zero"] != 0 {
		t.Fatalf("groups s-active-zero expected 0, got %v", groupRev["s-active-zero"])
	}
	// Collector not ready or Gate offline => null ("未知") on both endpoints.
	for _, key := range []string{"s-unready", "s-offline"} {
		if siteRev[key] != nil {
			t.Fatalf("sites %s expected nil, got %v", key, *siteRev[key])
		}
		if groupRev[key] != nil {
			t.Fatalf("groups %s expected nil, got %v", key, *groupRev[key])
		}
	}
}
