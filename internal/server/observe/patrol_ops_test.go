package observe

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type fakeObsRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeObsRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeObsRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeObsRows) NextResultSet() bool                     { return false }
func (r *fakeObsRows) Close() error                            { return nil }
func (r *fakeObsRows) Err() error                              { return nil }
func (r *fakeObsRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeObsRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(row[i]); err != nil {
				return err
			}
			continue
		}
		target := reflect.ValueOf(dest[i]).Elem()
		rv := reflect.ValueOf(row[i])
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeObsSiteDriver struct{ sites map[string]int64 }

func (d *fakeObsSiteDriver) Close() error                                 { return nil }
func (d *fakeObsSiteDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeObsSiteDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeObsSiteDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeObsSiteDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if strings.Contains(query, `"sites"`) {
		var rows [][]any
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, exists := d.sites[key]; exists {
					rows = append(rows, []any{id})
				}
			}
		}
		*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{site.FieldID}, data: rows}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{"id"}, data: nil}}
	return nil
}

func assertObserveProblem(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Problem(%d, %q), got nil", wantStatus, wantCode)
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus {
		t.Fatalf("expected HTTP status %d, got %d (code=%q)", wantStatus, prob.Status, prob.Code)
	}
	if wantCode != "" && prob.Code != wantCode {
		t.Fatalf("expected code %q, got %q", wantCode, prob.Code)
	}
}

func TestPatrolAccountBreakdownAndPrivacyProjection(t *testing.T) {
	runs := []*ent.PatrolRun{
		{ID: 1, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "ok"},
		{ID: 2, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "degraded"},
		{ID: 3, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "failed"},
		{ID: 4, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "skipped_idle"},
		{ID: 5, GroupName: "Prod", AccountID: 20, AccountName: "Site-B", Verdict: "ok"},
	}
	bd := buildPatrolAccountBreakdown(runs)
	if len(bd) != 2 {
		t.Fatalf("expected 2 account breakdowns, got %d", len(bd))
	}
	if bd[0].AccountID != 10 || bd[0].TotalRuns != 3 || bd[0].OkRuns != 1 || bd[0].DegradedRuns != 1 || bd[0].FailedRuns != 1 {
		t.Fatalf("unexpected breakdown[0]: %+v", bd[0])
	}
	if bd[0].HealthyRate == nil || *bd[0].HealthyRate != 50 {
		t.Fatalf("expected healthy_rate 50, got %v", bd[0].HealthyRate)
	}

	pubRaw, _ := json.Marshal(projectPatrolRunDetail(runs[0], "site-alpha", "Alpha", false))
	if strings.Contains(string(pubRaw), "routed_account_id") || strings.Contains(string(pubRaw), "routed_account_name") || strings.Contains(string(pubRaw), "Site-A") {
		t.Fatalf("non-admin patrol run detail leaked upstream account: %s", pubRaw)
	}
	admRaw, _ := json.Marshal(projectPatrolRunDetail(runs[0], "site-alpha", "Alpha", true))
	if !strings.Contains(string(admRaw), `"routed_account_id":10`) || !strings.Contains(string(admRaw), `"routed_account_name":"Site-A"`) || !strings.Contains(string(admRaw), `"site_key":"site-alpha"`) {
		t.Fatalf("admin patrol run detail missing routed account or site_key: %s", admRaw)
	}
}

func TestObserveAuthorizationAndBoundaries(t *testing.T) {
	s := &core.Server{}
	viewerSite1 := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       10,
			Email:    "viewer@example.com",
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}
	opSite1 := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       20,
			Email:    "op@example.com",
			RoleCode: platform.RoleOperator,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
		},
	}

	t.Run("unauthorized site_key returns 403 on overview and ops", func(t *testing.T) {
		sWithDB := &core.Server{
			Database: ent.NewClient(ent.Driver(&fakeObsSiteDriver{sites: map[string]int64{"site-alpha": 1, "site-other": 99}})),
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/overview?site_key=site-other", nil)
		assertObserveProblem(t, adminOverview(sWithDB)(rec, req, viewerSite1), http.StatusForbidden, "forbidden")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/admin/ops/overview?site_key=site-other", nil)
		assertObserveProblem(t, opsOverview(sWithDB)(rec, req, viewerSite1), http.StatusForbidden, "forbidden")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/admin/overview?site_id=99", nil)
		assertObserveProblem(t, adminOverview(sWithDB)(rec, req, viewerSite1), http.StatusBadRequest, "invalid_input")
	})

	t.Run("viewer denied on pool write and probe routes", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies/1/mint-key", nil)
		req.SetPathValue("id", "1")
		assertObserveProblem(t, adminMintPatrolPolicyKey(s)(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/admin/groups/1/probe-pass", nil)
		req.SetPathValue("id", "1")
		assertObserveProblem(t, adminMintGroupProbePass(s)(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
	})

	t.Run("operator probe mint returns 501 moved to gate", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/groups/1/probe-pass", nil)
		req.SetPathValue("id", "1")
		assertObserveProblem(t, adminMintGroupProbePass(s)(rec, req, opSite1), http.StatusNotImplemented, "not_implemented")
	})

	t.Run("stream snapshots reject missing principal", func(t *testing.T) {
		assertObserveProblem(t, func() error {
			_, err := BuildUsageStreamSnapshot(s)(context.Background(), "period=7d&actor=0")
			return err
		}(), http.StatusUnauthorized, "sign_in_required")
		assertObserveProblem(t, func() error {
			_, err := BuildOpsStreamSnapshot(s)(context.Background(), "time_range=1h")
			return err
		}(), http.StatusUnauthorized, "sign_in_required")
	})

	t.Run("empty center DB returns zeroed overview without mock calls", func(t *testing.T) {
		sWithDB := &core.Server{
			Database: ent.NewClient(ent.Driver(&fakeObsSiteDriver{sites: map[string]int64{"site-alpha": 1}})),
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/overview?site_key=site-alpha", nil)
		if err := adminOverview(sWithDB)(rec, req, viewerSite1); err != nil {
			t.Fatalf("adminOverview error: %v", err)
		}
		var out adminOverviewView
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Codes.Total != 0 || out.Users.Total != 0 || out.Traffic.TotalRequests != 0 {
			t.Fatalf("unexpected overview with empty DB: %+v", out)
		}
		for _, pt := range out.Trend {
			if pt.Requests != 0 || pt.CostMicros != 0 {
				t.Fatalf("unexpected non-zero trend bucket with empty DB: %+v", pt)
			}
		}
	})

	t.Run("ops overview and concurrency with nil DB return empty views", func(t *testing.T) {
		ov, err := fetchOpsOverview(s, context.Background(), true, nil, url.Values{"time_range": {"1h"}})
		if err != nil {
			t.Fatalf("fetchOpsOverview error: %v", err)
		}
		if ov.Overview.RequestCountTotal != 0 {
			t.Fatalf("expected 0 requests, got %d", ov.Overview.RequestCountTotal)
		}
		conc, err := fetchOpsConcurrency(s, context.Background(), true, nil, url.Values{"time_range": {"1h"}})
		if err != nil {
			t.Fatalf("fetchOpsConcurrency error: %v", err)
		}
		if conc.Enabled || len(conc.Accounts) != 0 {
			t.Fatalf("unexpected concurrency view with nil DB: %+v", conc)
		}
	})
}

type fakePatrolGateStore struct {
	sites   map[int64]*gatehub.SiteRecord
	devices map[string]*gatehub.DeviceRecord
}

func (s *fakePatrolGateStore) CreateSiteAndDevice(context.Context, gatehub.SiteRecord, gatehub.DeviceRecord) error {
	return nil
}
func (s *fakePatrolGateStore) GetSite(_ context.Context, siteKey string) (*gatehub.SiteRecord, error) {
	for _, rec := range s.sites {
		if rec.SiteKey == siteKey {
			cp := *rec
			return &cp, nil
		}
	}
	return nil, gatehub.ErrNotFound
}
func (s *fakePatrolGateStore) GetSiteByID(_ context.Context, siteID int64) (*gatehub.SiteRecord, error) {
	rec, ok := s.sites[siteID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := *rec
	return &cp, nil
}
func (s *fakePatrolGateStore) ListActiveDevicesBySiteKey(_ context.Context, siteKey string) ([]gatehub.DeviceRecord, error) {
	var out []gatehub.DeviceRecord
	for _, d := range s.devices {
		if d.SiteKey == siteKey && d.Status == string(gatedevice.StatusActive) {
			out = append(out, *d)
		}
	}
	return out, nil
}
func (s *fakePatrolGateStore) UpdateSiteSnapshot(context.Context, gatehub.SiteRecord) error {
	return nil
}
func (s *fakePatrolGateStore) GetDevice(_ context.Context, id string) (*gatehub.DeviceRecord, error) {
	d, ok := s.devices[id]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := *d
	return &cp, nil
}
func (s *fakePatrolGateStore) ListActiveDevices(context.Context) ([]gatehub.DeviceRecord, error) {
	return nil, nil
}
func (s *fakePatrolGateStore) UpdateDeviceSnapshot(context.Context, gatehub.DeviceRecord) error {
	return nil
}
func (s *fakePatrolGateStore) UpdateDeviceLastSeenIfOlder(context.Context, string, int64) (bool, error) {
	return false, nil
}
func (s *fakePatrolGateStore) RevokeDevice(context.Context, string, int64) error { return nil }
func (s *fakePatrolGateStore) CreateCommand(context.Context, gatehub.CommandRecord) (*gatehub.CommandRecord, bool, error) {
	return nil, false, nil
}
func (s *fakePatrolGateStore) GetCommand(context.Context, string) (*gatehub.CommandRecord, error) {
	return nil, gatehub.ErrNotFound
}
func (s *fakePatrolGateStore) ListLeaseableCommands(context.Context, string, int64, int) ([]gatehub.CommandRecord, error) {
	return nil, nil
}
func (s *fakePatrolGateStore) UpdateCommand(context.Context, gatehub.CommandRecord) error { return nil }

func TestPatrolBoardOfflineSiteReturnsGateOffline(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	store := &fakePatrolGateStore{
		sites: map[int64]*gatehub.SiteRecord{
			1: {ID: 1, SiteKey: "site-online", Name: "Online"},
			2: {ID: 2, SiteKey: "site-jp-03", Name: "JP-03"},
		},
		devices: map[string]*gatehub.DeviceRecord{
			"dev-on":  {DeviceID: "dev-on", SiteKey: "site-online", PublicKey: base64.StdEncoding.EncodeToString(pub), Status: string(gatedevice.StatusActive)},
			"dev-off": {DeviceID: "dev-off", SiteKey: "site-jp-03", PublicKey: base64.StdEncoding.EncodeToString(pub), Status: string(gatedevice.StatusActive), LastSeenAt: now.Unix()},
		},
	}
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:   store,
		DataDir: t.TempDir(),
		Version: "test",
		NowFn:   func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	// Authenticate and send a real heartbeat only for dev-on.
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	gateSrv := httptest.NewServer(mux)
	defer gateSrv.Close()

	chRec := httptest.NewRecorder()
	mux.ServeHTTP(chRec, httptest.NewRequest(http.MethodPost, "/api/v1/gate/challenge", strings.NewReader(`{"device_id":"dev-on"}`)))
	var ch fleetproto.ChallengeResponse
	_ = json.Unmarshal(chRec.Body.Bytes(), &ch)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge)))
	authRec := httptest.NewRecorder()
	authReq := httptest.NewRequest(http.MethodPost, "/api/v1/gate/auth", strings.NewReader(`{"device_id":"dev-on","challenge":"`+ch.Challenge+`","signature":"`+sig+`"}`))
	mux.ServeHTTP(authRec, authReq)
	var authReply fleetproto.AuthResponse
	_ = json.Unmarshal(authRec.Body.Bytes(), &authReply)
	hb := fleetproto.Heartbeat{
		Protocol: fleetproto.HeartbeatProtocol, Full: true, Version: "0.9.0", Arch: "amd64",
		Hostname: "on", DeployMode: "gate", Sub2APIVersion: "0.2.25",
		Health: &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now},
	}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	hbRaw, _ := json.Marshal(hb)
	hbReq := httptest.NewRequest(http.MethodPost, "/api/v1/gate/heartbeat", strings.NewReader(string(hbRaw)))
	hbReq.Header.Set("Authorization", "Bearer "+authReply.Token)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d %s", hbRec.Code, hbRec.Body.String())
	}

	s := &core.Server{
		Database: ent.NewClient(ent.Driver(&fakeObsSiteDriver{sites: map[string]int64{"site-online": 1, "site-jp-03": 2}})),
		GateHub:  hub,
	}
	owner := core.SessionAuth{
		Operator: platform.OperatorPrincipal{ID: 1, Email: "owner@example.test", RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive},
	}

	// Offline site must return 503 gate_offline even though DB LastSeenAt is fresh.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/patrol?site_key=site-jp-03", nil)
	assertObserveProblem(t, adminPatrolBoard(s)(rec, req, owner), http.StatusServiceUnavailable, "gate_offline")

	// Online site returns 200.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol?site_key=site-online", nil)
	if err := adminPatrolBoard(s)(rec, req, owner); err != nil {
		t.Fatalf("online site patrol expected 200, got %v", err)
	}

	// Unauthorized site returns 403 forbidden.
	opOnlyOnline := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID: 2, Email: "op@example.test", RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
			Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
		},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol?site_key=site-jp-03", nil)
	assertObserveProblem(t, adminPatrolBoard(s)(rec, req, opOnlyOnline), http.StatusForbidden, "forbidden")
}
