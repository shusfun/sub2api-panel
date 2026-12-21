package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
)

func assertProblem(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Problem(%d, %q), got nil", wantStatus, wantCode)
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus {
		t.Fatalf("expected HTTP status %d, got %d (code=%q, fields=%v)", wantStatus, prob.Status, prob.Code, prob.Fields)
	}
	if wantCode != "" && prob.Code != wantCode {
		t.Fatalf("expected code %q, got %q (status=%d)", wantCode, prob.Code, prob.Status)
	}
}

type fakeSiteDriver struct {
	sites    map[string]int64
	queryErr error
}

func (d *fakeSiteDriver) Close() error                                 { return nil }
func (d *fakeSiteDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeSiteDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeSiteDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeSiteDriver) Query(_ context.Context, query string, args, v any) error {
	if d.queryErr != nil {
		return d.queryErr
	}
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if strings.Contains(query, `"sites"`) {
		argSlice, _ := args.([]any)
		var rows [][]any
		if len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, exists := d.sites[key]; exists {
					rows = append(rows, []any{id})
				}
			}
		}
		*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: []string{site.FieldID}, data: rows}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: []string{site.FieldID}, data: nil}}
	return nil
}

func newFakeSiteServer(sites map[string]int64) *Server {
	db := ent.NewClient(ent.Driver(&fakeSiteDriver{sites: sites}))
	return &Server{Database: db}
}

func TestResolveSiteID(t *testing.T) {
	s := newFakeSiteServer(map[string]int64{
		"site-alpha": 1,
		"site-beta":  2,
	})
	owner := platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@example.com",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
	opSite1 := platform.OperatorPrincipal{
		ID:       2,
		Email:    "op1@example.com",
		RoleCode: platform.RoleOperator,
		Status:   platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{
			{RoleCode: platform.RoleOperator, SiteID: 1},
		},
	}
	opSite1And2 := platform.OperatorPrincipal{
		ID:       3,
		Email:    "op12@example.com",
		RoleCode: platform.RoleOperator,
		Status:   platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{
			{RoleCode: platform.RoleOperator, SiteID: 1},
			{RoleCode: platform.RoleOperator, SiteID: 2},
		},
	}
	opAll := platform.OperatorPrincipal{
		ID:       4,
		Email:    "opall@example.com",
		RoleCode: platform.RoleOperator,
		Status:   platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{
			{RoleCode: platform.RoleOperator, SiteID: 0},
		},
	}
	opNone := platform.OperatorPrincipal{
		ID:       5,
		Email:    "none@example.com",
		RoleCode: platform.RoleViewer,
		Status:   platform.OperatorStatusActive,
	}
	opDisabled := platform.OperatorPrincipal{
		ID:       6,
		Email:    "dis@example.com",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusDisabled,
	}

	t.Run("valid site_key returns internal id", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/api/test?site_key=site-beta", nil)
		id, err := s.ResolveSiteID(context.Background(), r, owner)
		if err != nil || id != 2 {
			t.Fatalf("expected (2, nil), got (%d, %v)", id, err)
		}

		id, err = s.ResolveSiteID(context.Background(), r, opAll)
		if err != nil || id != 2 {
			t.Fatalf("expected (2, nil) for all-sites grant, got (%d, %v)", id, err)
		}

		id, err = s.ResolveSiteID(context.Background(), r, opSite1And2)
		if err != nil || id != 2 {
			t.Fatalf("expected (2, nil) for multi-site grant, got (%d, %v)", id, err)
		}

		r1 := httptest.NewRequest(http.MethodGet, "/api/test?site_key=%20site-alpha%20", nil)
		id, err = s.ResolveSiteID(context.Background(), r1, opSite1)
		if err != nil || id != 1 {
			t.Fatalf("expected (1, nil) for granted trimmed site_key, got (%d, %v)", id, err)
		}
	})

	t.Run("empty invalid and overlong site_key return 400", func(t *testing.T) {
		overlong := strings.Repeat("a", 129)
		for _, target := range []string{
			"/api/test?site_key=",
			"/api/test?site_key=%20%20",
			"/api/test?site_key=bad!key",
			"/api/test?site_key=bad%20key",
			"/api/test?site_key=-leading",
			"/api/test?site_key=.leading",
			"/api/test?site_key=a/b",
			"/api/test?site_key=" + overlong,
		} {
			r := httptest.NewRequest(http.MethodGet, target, nil)
			_, err := s.ResolveSiteID(context.Background(), r, owner)
			assertProblem(t, err, http.StatusBadRequest, "invalid_input")
		}
	})

	t.Run("missing site_key including max-length 128 returns 404", func(t *testing.T) {
		maxLen := strings.Repeat("a", 128)
		for _, target := range []string{
			"/api/test?site_key=site-missing",
			"/api/test?site_key=" + maxLen,
		} {
			r := httptest.NewRequest(http.MethodGet, target, nil)
			_, err := s.ResolveSiteID(context.Background(), r, owner)
			assertProblem(t, err, http.StatusNotFound, "not_found")
		}
	})

	t.Run("unauthorized site_key returns 403 forbidden", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/api/test?site_key=site-beta", nil)
		_, err := s.ResolveSiteID(context.Background(), r, opSite1)
		assertProblem(t, err, http.StatusForbidden, "forbidden")

		_, err = s.ResolveSiteID(context.Background(), r, opNone)
		assertProblem(t, err, http.StatusForbidden, "forbidden")

		_, err = s.ResolveSiteID(context.Background(), r, opDisabled)
		assertProblem(t, err, http.StatusForbidden, "forbidden")

		rNoParam := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		_, err = s.ResolveSiteID(context.Background(), rNoParam, opNone)
		assertProblem(t, err, http.StatusForbidden, "forbidden")

		_, err = s.ResolveSiteID(context.Background(), rNoParam, opDisabled)
		assertProblem(t, err, http.StatusForbidden, "forbidden")
	})

	t.Run("legacy numeric site and site_id params are rejected with 400", func(t *testing.T) {
		for _, target := range []string{
			"/api/test?site=1",
			"/api/test?site=2",
			"/api/test?site=0",
			"/api/test?site=-1",
			"/api/test?site=null",
			"/api/test?site=abc",
			"/api/test?site=",
			"/api/test?site_id=1",
			"/api/test?site_id=2",
			"/api/test?site_id=0",
			"/api/test?site_id=notanumber",
			"/api/test?site_id=",
			"/api/test?site_key=site-alpha&site=1",
			"/api/test?site_key=site-alpha&site_id=1",
		} {
			r := httptest.NewRequest(http.MethodGet, target, nil)
			_, err := s.ResolveSiteID(context.Background(), r, owner)
			assertProblem(t, err, http.StatusBadRequest, "invalid_input")
		}

		rPath := httptest.NewRequest(http.MethodGet, "/api/sites/2/settings", nil)
		rPath.SetPathValue("site_id", "2")
		_, err := s.ResolveSiteID(context.Background(), rPath, owner)
		assertProblem(t, err, http.StatusBadRequest, "invalid_input")
	})

	t.Run("omitted site_key does not auto-select and returns 400", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		_, err := s.ResolveSiteID(context.Background(), r, opSite1)
		assertProblem(t, err, http.StatusBadRequest, "invalid_input")

		_, err = s.ResolveSiteID(context.Background(), r, opSite1And2)
		assertProblem(t, err, http.StatusBadRequest, "invalid_input")

		_, err = s.ResolveSiteID(context.Background(), r, owner)
		assertProblem(t, err, http.StatusBadRequest, "invalid_input")

		_, err = s.ResolveSiteID(context.Background(), nil, owner)
		assertProblem(t, err, http.StatusBadRequest, "invalid_input")
	})

	t.Run("nil database returns 503 for valid site_key", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/api/test?site_key=site-alpha", nil)
		_, err := (&Server{}).ResolveSiteID(context.Background(), r, owner)
		assertProblem(t, err, http.StatusServiceUnavailable, "service_unavailable")
	})
}

func TestInferAuditTargetUsesSiteKeyOnly(t *testing.T) {
	s := newFakeSiteServer(map[string]int64{"site-alpha": 1})

	reqKey := httptest.NewRequest(http.MethodPut, "/api/admin/settings/site?site_key=site-alpha", nil)
	target := s.inferAuditTarget(reqKey, "PUT /api/admin/settings/{section}", "", nil)
	if target.SiteID != 1 {
		t.Fatalf("expected SiteID=1 from site_key, got %d", target.SiteID)
	}

	reqLegacy := httptest.NewRequest(http.MethodPut, "/api/admin/settings/site?site=1&site_id=1", nil)
	reqLegacy.SetPathValue("site_id", "1")
	targetLegacy := s.inferAuditTarget(reqLegacy, "PUT /api/admin/settings/{section}", "", nil)
	if targetLegacy.SiteID != 0 {
		t.Fatalf("expected legacy site/site_id to be ignored (SiteID=0), got %d", targetLegacy.SiteID)
	}
}

func TestMapSiteCallError(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"site not found", gatehub.ErrSiteNotFound, http.StatusNotFound, "not_found"},
		{"gate offline", gatehub.ErrGateOffline, http.StatusServiceUnavailable, "gate_offline"},
		{"gate timeout", gatehub.ErrGateTimeout, http.StatusGatewayTimeout, "gate_timeout"},
		{"too many calls", gatehub.ErrTooManyCalls, http.StatusTooManyRequests, "rate_limited"},
		{"no mapper", sitecall.ErrNoMapper, http.StatusNotImplemented, "not_implemented"},
		{"invalid payload", sitecall.ErrInvalidPayload, http.StatusBadGateway, "invalid_upstream"},
		{"upstream envelope", sitecall.ErrUpstreamEnvelope, http.StatusBadGateway, "invalid_upstream"},
		{"call site_step_up_required", &gatehub.CallError{Code: "command_failed", Message: "site_step_up_required"}, http.StatusConflict, "site_step_up_required"},
		{"call upstream_forbidden", &gatehub.CallError{Code: "command_failed", Message: "upstream_forbidden"}, http.StatusForbidden, "not_allowed"},
		{"call upstream_not_found", &gatehub.CallError{Code: "command_failed", Message: "upstream_not_found"}, http.StatusNotFound, "not_found"},
		{"call upstream_bad_request", &gatehub.CallError{Code: "command_failed", Message: "upstream_bad_request"}, http.StatusBadRequest, "operation_rejected"},
		{"call upstream_conflict", &gatehub.CallError{Code: "command_failed", Message: "upstream_conflict"}, http.StatusConflict, "conflict"},
		{"call upstream_rate_limited", &gatehub.CallError{Code: "command_failed", Message: "upstream_rate_limited"}, http.StatusTooManyRequests, "rate_limited"},
		{"call upstream_timeout", &gatehub.CallError{Code: "command_failed", Message: "upstream_timeout"}, http.StatusGatewayTimeout, "gate_timeout"},
		{"call command_expired", &gatehub.CallError{Code: fleetproto.ErrCodeCommandExpired}, http.StatusGatewayTimeout, "gate_timeout"},
		{"call upstream_unavailable", &gatehub.CallError{Code: "command_failed", Message: "upstream_unavailable"}, http.StatusServiceUnavailable, "upstream_unavailable"},
		{"call unknown_endpoint", &gatehub.CallError{Code: "command_failed", Message: "sitecall_unknown_endpoint"}, http.StatusNotImplemented, "not_implemented"},
		{"call invalid_response", &gatehub.CallError{Code: "command_failed", Message: "sitecall_invalid_response"}, http.StatusBadGateway, "invalid_upstream"},
		{"call raw secret never leaked", &gatehub.CallError{Code: "command_failed", Message: "pq: password=supersecret"}, http.StatusBadGateway, "upstream_unavailable"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mapSiteCallError(tc.err)
			assertProblem(t, got, tc.wantStatus, tc.wantCode)
			if strings.Contains(got.Error(), "supersecret") {
				t.Fatalf("raw upstream error leaked in %q", got.Error())
			}
		})
	}
}

func TestSiteQueryAndMutateViaGateHub(t *testing.T) {
	hub, store, nowFn, srv := newTestGateHub(t)
	defer srv.Close()

	siteID, bearer := pairAndOnlineSite(t, hub, store, nowFn(), srv.URL)
	reg := sitecall.NewRegistry()
	sitecall.RegisterCore(reg)
	reg.MustRegister("demo.update", func(raw json.RawMessage) (any, error) {
		var out struct {
			Updated bool `json:"updated"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, sitecall.ErrInvalidPayload
		}
		return out, nil
	})
	s := &Server{GateHub: hub, SiteCalls: reg}

	// Nil hub and bad inputs fail cleanly.
	_, err := (&Server{}).SiteQuery(context.Background(), siteID, "settings.get", nil, nil, time.Second)
	assertProblem(t, err, http.StatusServiceUnavailable, "service_unavailable")

	_, err = s.SiteQuery(context.Background(), 0, "settings.get", nil, nil, time.Second)
	assertProblem(t, err, http.StatusBadRequest, "invalid_input")

	_, err = s.SiteQuery(context.Background(), siteID, "/evil", nil, nil, time.Second)
	assertProblem(t, err, http.StatusBadRequest, "invalid_input")

	_, err = s.SiteMutate(context.Background(), siteID, "demo.update", nil, nil, map[string]any{"x": 1}, "short", time.Second)
	assertProblem(t, err, http.StatusBadRequest, "invalid_input")

	// Normal SiteQuery returns whitelisted SiteSettingsView and flattens query params.
	done := make(chan struct {
		val any
		err error
	}, 1)
	go func() {
		v, qerr := s.SiteQuery(context.Background(), siteID, "settings.get", nil, map[string][]string{"fields": {"a", "b"}}, 2*time.Second)
		done <- struct {
			val any
			err error
		}{val: v, err: qerr}
	}()
	cmd := pollOneCommand(t, srv.URL, bearer)
	var params fleetproto.SiteCallParams
	if err := json.Unmarshal(cmd.Payload, &params); err != nil {
		t.Fatal(err)
	}
	if params.EndpointID != "settings.get" || params.Query["fields"] != "a,b" {
		t.Fatalf("unexpected site.query payload: %+v", params)
	}
	replyCommand(t, srv.URL, bearer, cmd, true, json.RawMessage(`{"code":0,"data":{"site_name":"Demo","smtp_password":"leak"}}`), nil, nowFn().Unix())
	res := <-done
	if res.err != nil {
		t.Fatalf("expected SiteQuery success, got %v", res.err)
	}
	view, ok := res.val.(sitecall.SiteSettingsView)
	if !ok || view.SiteName != "Demo" {
		t.Fatalf("unexpected SiteQuery view: %#v", res.val)
	}

	// Normal SiteMutate forwards opID, body, and decodes via allowlisted mapper.
	go func() {
		v, merr := s.SiteMutate(context.Background(), siteID, "demo.update", nil, nil, map[string]any{"flag": true}, "op-mutate-123456", 2*time.Second)
		done <- struct {
			val any
			err error
		}{val: v, err: merr}
	}()
	cmd = pollOneCommand(t, srv.URL, bearer)
	if cmd.Kind != fleetproto.CommandSiteMutate || cmd.OpID != "op-mutate-123456" {
		t.Fatalf("unexpected site.mutate command: %+v", cmd)
	}
	replyCommand(t, srv.URL, bearer, cmd, true, json.RawMessage(`{"updated":true,"extra":"drop"}`), nil, nowFn().Unix())
	res = <-done
	if res.err != nil {
		t.Fatalf("expected SiteMutate success, got %v", res.err)
	}
	out, ok := res.val.(struct {
		Updated bool `json:"updated"`
	})
	if !ok || !out.Updated {
		t.Fatalf("unexpected SiteMutate result: %#v", res.val)
	}

	// Unregistered mapper fails closed with 501.
	go func() {
		v, qerr := s.SiteQuery(context.Background(), siteID, "unmapped.endpoint", nil, nil, 2*time.Second)
		done <- struct {
			val any
			err error
		}{val: v, err: qerr}
	}()
	cmd = pollOneCommand(t, srv.URL, bearer)
	replyCommand(t, srv.URL, bearer, cmd, true, json.RawMessage(`{"ok":true}`), nil, nowFn().Unix())
	res = <-done
	assertProblem(t, res.err, http.StatusNotImplemented, "not_implemented")

	// Timeout returns 504 gate_timeout.
	_, err = s.SiteQuery(context.Background(), siteID, "settings.get", nil, nil, 60*time.Millisecond)
	assertProblem(t, err, http.StatusGatewayTimeout, "gate_timeout")

	// Offline site returns 503 gate_offline.
	store.mu.Lock()
	for id, dev := range store.devices {
		dev.LastSeenAt = nowFn().Add(-fleetproto.OfflineAfter - time.Minute).Unix()
		store.devices[id] = dev
	}
	store.mu.Unlock()
	offlineHub, err := gatehub.NewHub(gatehub.Options{
		Store:            store,
		DataDir:          t.TempDir(),
		Version:          "test",
		CallPollInterval: 15 * time.Millisecond,
		NowFn:            nowFn,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = (&Server{GateHub: offlineHub, SiteCalls: reg}).SiteQuery(context.Background(), siteID, "settings.get", nil, nil, time.Second)
	assertProblem(t, err, http.StatusServiceUnavailable, "gate_offline")
}

// --- minimal in-memory gatehub.Store + gatehub.SiteResolver for core unit tests ---

type fakeGateStore struct {
	mu       sync.Mutex
	nextID   int64
	sites    map[string]gatehub.SiteRecord
	siteByID map[int64]string
	devices  map[string]gatehub.DeviceRecord
	commands map[string]gatehub.CommandRecord
	opIndex  map[string]string
}

func newFakeGateStore() *fakeGateStore {
	return &fakeGateStore{
		nextID:   1,
		sites:    map[string]gatehub.SiteRecord{},
		siteByID: map[int64]string{},
		devices:  map[string]gatehub.DeviceRecord{},
		commands: map[string]gatehub.CommandRecord{},
		opIndex:  map[string]string{},
	}
}

func (m *fakeGateStore) CreateSiteAndDevice(_ context.Context, s gatehub.SiteRecord, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.ID == 0 {
		s.ID = m.nextID
		m.nextID++
	}
	m.sites[s.SiteKey] = s
	m.siteByID[s.ID] = s.SiteKey
	m.devices[d.DeviceID] = d
	return nil
}

func (m *fakeGateStore) GetSite(_ context.Context, siteKey string) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sites[siteKey]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := s
	return &cp, nil
}

func (m *fakeGateStore) GetSiteByID(_ context.Context, siteID int64) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, ok := m.siteByID[siteID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	s := m.sites[key]
	cp := s
	return &cp, nil
}

func (m *fakeGateStore) UpdateSiteSnapshot(_ context.Context, s gatehub.SiteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sites[s.SiteKey] = s
	return nil
}

func (m *fakeGateStore) GetDevice(_ context.Context, deviceID string) (*gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := d
	return &cp, nil
}

func (m *fakeGateStore) ListActiveDevicesBySiteKey(_ context.Context, siteKey string) ([]gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.DeviceRecord
	for _, d := range m.devices {
		if d.SiteKey == siteKey && d.Status == "active" {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *fakeGateStore) ListActiveDevices(_ context.Context) ([]gatehub.DeviceRecord, error) {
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

func (m *fakeGateStore) UpdateDeviceSnapshot(_ context.Context, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[d.DeviceID] = d
	return nil
}

func (m *fakeGateStore) UpdateDeviceLastSeenIfOlder(_ context.Context, deviceID string, seenAt int64) (bool, error) {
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

func (m *fakeGateStore) RevokeDevice(_ context.Context, deviceID string, revokedAt int64) error {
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

func (m *fakeGateStore) CreateCommand(_ context.Context, cmd gatehub.CommandRecord) (*gatehub.CommandRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.opIndex[cmd.OpID]; ok {
		ex := m.commands[id]
		return &ex, false, nil
	}
	m.commands[cmd.CommandID] = cmd
	m.opIndex[cmd.OpID] = cmd.CommandID
	cp := cmd
	return &cp, true, nil
}

func (m *fakeGateStore) GetCommand(_ context.Context, commandID string) (*gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.commands[commandID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := c
	return &cp, nil
}

func (m *fakeGateStore) ListLeaseableCommands(_ context.Context, deviceID string, nowUnix int64, limit int) ([]gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.CommandRecord
	for _, c := range m.commands {
		if c.DeviceID != deviceID || c.ExpiresAt <= nowUnix {
			continue
		}
		if c.Status == fleetproto.CommandStatusPending {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *fakeGateStore) UpdateCommand(_ context.Context, cmd gatehub.CommandRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commands[cmd.CommandID] = cmd
	return nil
}

func newTestGateHub(t *testing.T) (*gatehub.Hub, *fakeGateStore, func() time.Time, *httptest.Server) {
	t.Helper()
	store := newFakeGateStore()
	now := time.Now().UTC().Truncate(time.Second)
	nowFn := func() time.Time { return now }
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:            store,
		DataDir:          t.TempDir(),
		Version:          "test",
		PollWait:         2 * time.Second,
		CallPollInterval: 15 * time.Millisecond,
		NowFn:            nowFn,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	return hub, store, nowFn, httptest.NewServer(mux)
}

func postJSONTest(t *testing.T, url, bearer string, body any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func pairAndOnlineSite(t *testing.T, hub *gatehub.Hub, store *fakeGateStore, now time.Time, srvURL string) (int64, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := hub.CreatePairToken(context.Background(), "Demo", "demo.example.com", "us", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSONTest(t, srvURL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     tok,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	resp = postJSONTest(t, srvURL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()
	resp = postJSONTest(t, srvURL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	var authRes fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&authRes)
	resp.Body.Close()

	hb := fleetproto.Heartbeat{
		Protocol: fleetproto.HeartbeatProtocol,
		Full:     true,
		Version:  "1.0.0",
		Arch:     "amd64",
		Health:   &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now},
	}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	postJSONTest(t, srvURL+"/api/v1/gate/heartbeat", authRes.Token, hb).Body.Close()

	sr, err := store.GetSite(context.Background(), pr.SiteKey)
	if err != nil {
		t.Fatal(err)
	}
	return sr.ID, authRes.Token
}

func pollOneCommand(t *testing.T, srvURL, bearer string) fleetproto.CommandEnvelope {
	t.Helper()
	resp := postJSONTest(t, srvURL+"/api/v1/gate/poll", bearer, fleetproto.PollRequest{
		Protocol:    fleetproto.ProtocolVersion,
		Concurrency: 2,
	})
	defer resp.Body.Close()
	var pollResp fleetproto.PollResponse
	if err := json.NewDecoder(resp.Body).Decode(&pollResp); err != nil {
		t.Fatal(err)
	}
	if len(pollResp.Commands) != 1 {
		t.Fatalf("expected 1 leased command, got %d", len(pollResp.Commands))
	}
	return pollResp.Commands[0]
}

func replyCommand(t *testing.T, srvURL, bearer string, cmd fleetproto.CommandEnvelope, ok bool, result json.RawMessage, cmdErr *fleetproto.CommandError, finishedAt int64) {
	t.Helper()
	resp := postJSONTest(t, srvURL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", bearer, fleetproto.CommandResultRequest{
		Attempt:    cmd.Attempt,
		LeaseToken: cmd.LeaseToken,
		OK:         ok,
		Result:     result,
		Error:      cmdErr,
		FinishedAt: finishedAt,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected result HTTP 200, got %d", resp.StatusCode)
	}
}
