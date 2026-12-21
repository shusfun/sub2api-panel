package pool

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	stdsql "database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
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
	gatesitecall "sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type fakeRows struct {
	cols []string
	data [][]any
	idx  int
}

func (f *fakeRows) Close() error                               { return nil }
func (f *fakeRows) ColumnTypes() ([]*stdsql.ColumnType, error) { return nil, nil }
func (f *fakeRows) Columns() ([]string, error)                 { return f.cols, nil }
func (f *fakeRows) Err() error                                 { return nil }
func (f *fakeRows) NextResultSet() bool                        { return false }
func (f *fakeRows) Next() bool {
	if f.idx >= len(f.data) {
		return false
	}
	f.idx++
	return true
}

func (f *fakeRows) Scan(dest ...any) error {
	row := f.data[f.idx-1]
	for i := range dest {
		val := row[i]
		if scanner, ok := dest[i].(stdsql.Scanner); ok {
			if err := scanner.Scan(val); err != nil {
				return err
			}
			continue
		}
		if val == nil {
			continue
		}
		dv := reflect.ValueOf(dest[i])
		if dv.Kind() != reflect.Ptr {
			continue
		}
		target := dv.Elem()
		rv := reflect.ValueOf(val)
		if target.Kind() == reflect.Ptr {
			ptr := reflect.New(target.Type().Elem())
			if rv.Type().AssignableTo(target.Type().Elem()) {
				ptr.Elem().Set(rv)
			} else if rv.Type().ConvertibleTo(target.Type().Elem()) {
				ptr.Elem().Set(rv.Convert(target.Type().Elem()))
			}
			target.Set(ptr)
			continue
		}
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else if rv.Type().ConvertibleTo(target.Type()) {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeEntDriver struct {
	queryFn func(query string, args any) (cols []string, rows [][]any, err error)
}

func (d *fakeEntDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeEntDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeEntDriver) Close() error                                 { return nil }
func (d *fakeEntDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeEntDriver) Query(_ context.Context, query string, args, v any) error {
	cols, rows, err := d.queryFn(query, args)
	if err != nil {
		return err
	}
	if out, ok := v.(*entsql.Rows); ok {
		*out = entsql.Rows{ColumnScanner: &fakeRows{cols: cols, data: rows}}
	}
	return nil
}

// --- minimal in-memory gatehub.Store for pool unit tests ---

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

func startFakeGate(t *testing.T, handlerFn func(params fleetproto.SiteCallParams) (json.RawMessage, error)) (*gatehub.Hub, int64, func()) {
	t.Helper()
	store := newFakeGateStore()
	now := time.Now().UTC().Truncate(time.Second)
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:            store,
		DataDir:          t.TempDir(),
		Version:          "test",
		PollWait:         2 * time.Second,
		CallPollInterval: 10 * time.Millisecond,
		NowFn:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := hub.CreatePairToken(context.Background(), "SiteA", "sitea.example.com", "us", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSONTest(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     tok,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	resp = postJSONTest(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()

	resp = postJSONTest(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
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
	postJSONTest(t, srv.URL+"/api/v1/gate/heartbeat", authRes.Token, hb).Body.Close()

	sr, err := store.GetSite(context.Background(), pr.SiteKey)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/gate/poll", bytes.NewReader([]byte(`{"protocol":1,"concurrency":4}`)))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+authRes.Token)
			pResp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			var pollResp fleetproto.PollResponse
			_ = json.NewDecoder(pResp.Body).Decode(&pollResp)
			pResp.Body.Close()
			for _, cmd := range pollResp.Commands {
				var params fleetproto.SiteCallParams
				_ = json.Unmarshal(cmd.Payload, &params)
				res, callErr := handlerFn(params)
				ok := callErr == nil
				var cmdErr *fleetproto.CommandError
				if callErr != nil {
					cmdErr = &fleetproto.CommandError{Code: "command_failed", Message: callErr.Error()}
				}
				postJSONTest(t, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", authRes.Token, fleetproto.CommandResultRequest{
					Attempt:    cmd.Attempt,
					LeaseToken: cmd.LeaseToken,
					OK:         ok,
					Result:     res,
					Error:      cmdErr,
					FinishedAt: now.Unix(),
				}).Body.Close()
			}
		}
	}()

	cleanup := func() {
		cancel()
		srv.Close()
		<-done
	}
	return hub, sr.ID, cleanup
}

func ownerAuth() core.SessionAuth {
	return core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@example.com",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}
}

func assertProblemStatus(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Problem(%d, %q), got nil", wantStatus, wantCode)
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus {
		t.Fatalf("expected status %d, got %d (code=%q)", wantStatus, prob.Status, prob.Code)
	}
	if wantCode != "" && prob.Code != wantCode {
		t.Fatalf("expected code %q, got %q", wantCode, prob.Code)
	}
}

func TestAdminGroupStatsUsesCenterDBWithoutMockOrOfficialDB(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"sites"`):
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
					if key, ok := argSlice[0].(string); ok && key == "site-alpha" {
						return []string{site.FieldID}, [][]any{{int64(1)}}, nil
					}
				}
				return []string{site.FieldID}, nil, nil
			case strings.Contains(query, "COUNT") && strings.Contains(query, "site_api_keys"):
				// Both counts exclude deleted keys; only the active count also matches status = 'active'.
				if argSlice, ok := args.([]any); ok {
					for _, a := range argSlice {
						if v, ok := a.(string); ok && v == "active" {
							return []string{"count"}, [][]any{{int64(2)}}, nil
						}
					}
				}
				return []string{"count"}, [][]any{{int64(3)}}, nil
			case strings.Contains(query, "usage_hours"):
				return []string{"requests", "actual_micros"}, [][]any{
					{int64(100), int64(2_500_000)},
					{int64(56), int64(1_250_000)},
				}, nil
			default:
				return nil, nil, nil
			}
		},
	}))

	h := &handler{s: &core.Server{Database: db}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/groups/8/stats?site_key=site-alpha", nil)
	req.SetPathValue("id", "8")
	rec := httptest.NewRecorder()
	if err := h.adminGroupStats(rec, req, ownerAuth()); err != nil {
		t.Fatalf("adminGroupStats error: %v", err)
	}
	var got adminGroupStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.TotalKeys != 3 || got.ActiveKeys != 2 || got.TotalRequests != 156 || got.TotalCostMicros != 3_750_000 {
		t.Fatalf("unexpected center DB stats: %+v", got)
	}
}

func TestAdminGroupStatsPermissionAndDirtySiteBoundaries(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			if strings.Contains(query, `"sites"`) {
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
					switch argSlice[0] {
					case "site-alpha":
						return []string{site.FieldID}, [][]any{{int64(1)}}, nil
					case "site-beta":
						return []string{site.FieldID}, [][]any{{int64(2)}}, nil
					}
				}
			}
			return []string{site.FieldID}, nil, nil
		},
	}))
	h := &handler{s: &core.Server{Database: db}}
	viewer := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       2,
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}

	// Viewer cannot write pool (must be exact 403).
	wReq := httptest.NewRequest(http.MethodDelete, "/api/admin/accounts/5?site_key=site-alpha", nil)
	wReq.SetPathValue("id", "5")
	assertProblemStatus(t, h.deleteAdminAccount(httptest.NewRecorder(), wReq, viewer), http.StatusForbidden, "not_allowed")

	// Viewer granted site 1 cannot read site 2 (must be exact 403).
	rReq := httptest.NewRequest(http.MethodGet, "/api/admin/groups/8/stats?site_key=site-beta", nil)
	rReq.SetPathValue("id", "8")
	assertProblemStatus(t, h.adminGroupStats(httptest.NewRecorder(), rReq, viewer), http.StatusForbidden, "forbidden")

	// Dirty site_key and legacy site_id parameters return 400.
	for _, target := range []string{
		"/api/admin/groups/8/stats?site_key=",
		"/api/admin/groups/8/stats?site_key=bad!key",
		"/api/admin/groups/8/stats?site_id=1",
		"/api/admin/groups/8/stats?site_id=0",
		"/api/admin/groups/8/stats?site_id=null",
		"/api/admin/groups/8/stats?site_id=",
	} {
		badReq := httptest.NewRequest(http.MethodGet, target, nil)
		badReq.SetPathValue("id", "8")
		assertProblemStatus(t, h.adminGroupStats(httptest.NewRecorder(), badReq, ownerAuth()), http.StatusBadRequest, "invalid_input")
	}

	// OpenAI OAuth complete requires state (returns 400 invalid_input).
	oReq := httptest.NewRequest(http.MethodPost, "/api/admin/accounts/oauth/complete?site_key=site-alpha", strings.NewReader(`{"platform":"openai","session_id":"s1","code":"c1","name":"n1"}`))
	oReq.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.oauthComplete(httptest.NewRecorder(), oReq, ownerAuth()), http.StatusBadRequest, "invalid_input")

	// Live SSE account test remains 501 over site.mutate.
	tReq := httptest.NewRequest(http.MethodPost, "/api/admin/accounts/5/test?site_key=site-alpha", strings.NewReader(`{}`))
	tReq.Header.Set("Content-Type", "application/json")
	tReq.SetPathValue("id", "5")
	assertProblemStatus(t, h.testAccount(httptest.NewRecorder(), tReq, ownerAuth()), http.StatusNotImplemented, "not_implemented")
}

func TestChannelMonitorDisabledAndV1UsesAdminRules(t *testing.T) {
	newMonHandler := func(hub *gatehub.Hub, siteID int64) *handler {
		db := ent.NewClient(ent.Driver(&fakeEntDriver{
			queryFn: func(query string, _ any) ([]string, [][]any, error) {
				if strings.Contains(query, `"sites"`) {
					return []string{site.FieldID}, [][]any{{siteID}}, nil
				}
				return []string{site.FieldID}, nil, nil
			},
		}))
		return &handler{s: &core.Server{Database: db, GateHub: hub, SiteCalls: sitecall.DefaultRegistry()}}
	}
	// 1. Feature disabled in public settings returns 200 enabled=false without querying matrix/rules.
	hubOff, siteIDOff, cleanupOff := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.settings.public":
			return json.RawMessage(`{"code":0,"data":{"channel_monitor_enabled":false,"channel_monitor_mode":"v2"}}`), nil
		default:
			t.Errorf("unexpected endpoint when monitor disabled: %s", params.EndpointID)
			return nil, errors.New("unexpected")
		}
	})
	defer cleanupOff()
	hOff := newMonHandler(hubOff, siteIDOff)
	recOff := httptest.NewRecorder()
	if err := hOff.channelMonitor(recOff, httptest.NewRequest(http.MethodGet, "/api/channel-monitor?site_key=site-alpha", nil), ownerAuth()); err != nil {
		t.Fatalf("expected nil err when monitor disabled, got %v", err)
	}
	var gotOff struct {
		Enabled bool   `json:"enabled"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(recOff.Body.Bytes(), &gotOff); err != nil || gotOff.Enabled || gotOff.Mode != "v2" {
		t.Fatalf("unexpected disabled monitor payload: %s (err=%v)", recOff.Body.String(), err)
	}

	// 2. Race: settings says enabled, matrix returns channel_monitor_disabled -> 200 enabled=false.
	hubRace, siteIDRace, cleanupRace := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.settings.public":
			return json.RawMessage(`{"code":0,"data":{"channel_monitor_enabled":true,"channel_monitor_mode":"v2"}}`), nil
		case "pool.monitor.matrix":
			return nil, errors.New("channel_monitor_disabled")
		default:
			return nil, errors.New("unexpected")
		}
	})
	defer cleanupRace()
	hRace := newMonHandler(hubRace, siteIDRace)
	recRace := httptest.NewRecorder()
	if err := hRace.channelMonitor(recRace, httptest.NewRequest(http.MethodGet, "/api/channel-monitor?site_key=site-alpha", nil), ownerAuth()); err != nil {
		t.Fatalf("expected nil err on disabled race, got %v", err)
	}
	if err := json.Unmarshal(recRace.Body.Bytes(), &gotOff); err != nil || gotOff.Enabled {
		t.Fatalf("expected enabled=false on disabled race, got %s", recRace.Body.String())
	}

	// 3. v1 mode uses pool.monitor.rules.list (admin API key auth) instead of user-JWT pool.monitor.public.
	var calledRules bool
	hubV1, siteIDV1, cleanupV1 := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.settings.public":
			return json.RawMessage(`{"code":0,"data":{"channel_monitor_enabled":true,"channel_monitor_mode":"v1"}}`), nil
		case "pool.monitor.rules.list":
			calledRules = true
			return json.RawMessage(`{"code":0,"data":{"items":[{"id":7,"name":"R1","provider":"openai","group_name":"g","primary_model":"m","primary_status":"healthy","primary_latency_ms":120,"availability_7d":99.5}],"pages":1,"total":1}}`), nil
		default:
			t.Errorf("unexpected endpoint in v1 mode: %s", params.EndpointID)
			return nil, errors.New("unexpected")
		}
	})
	defer cleanupV1()
	hV1 := newMonHandler(hubV1, siteIDV1)
	recV1 := httptest.NewRecorder()
	if err := hV1.channelMonitor(recV1, httptest.NewRequest(http.MethodGet, "/api/channel-monitor?site_key=site-alpha", nil), ownerAuth()); err != nil {
		t.Fatalf("v1 channelMonitor failed: %v", err)
	}
	if !calledRules {
		t.Fatal("expected v1 channelMonitor to call pool.monitor.rules.list")
	}
	var gotV1 struct {
		Enabled bool  `json:"enabled"`
		Active  []any `json:"active"`
	}
	if err := json.Unmarshal(recV1.Body.Bytes(), &gotV1); err != nil || !gotV1.Enabled || len(gotV1.Active) != 1 {
		t.Fatalf("unexpected v1 payload: %s (err=%v)", recV1.Body.String(), err)
	}
}

func TestEnrichAdminGroupsHealthFallbackViaGateAndPatrol(t *testing.T) {
	hub, siteID, cleanup := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.groups.capacity":
			return json.RawMessage(`{"code":0,"data":[]}`), nil
		case "pool.groups.usage_summary":
			return json.RawMessage(`{"code":0,"data":[]}`), nil
		case "pool.settings.public":
			return json.RawMessage(`{"code":0,"data":{"channel_monitor_enabled":true,"channel_monitor_mode":"v2"}}`), nil
		case "pool.monitor.matrix":
			return json.RawMessage(`{"code":0,"data":{"items":[{"group_id":1,"health":{"overall":"healthy","score":97}},{"group_id":2,"health":{"overall":"unavailable","score":null}}]}}`), nil
		default:
			return nil, errors.New("sitecall_unknown_endpoint")
		}
	})
	defer cleanup()

	now := time.Now().UTC()
	panelDB := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			if strings.Contains(query, "patrol_runs") {
				return []string{"id", "site_id", "policy_id", "group_id", "group_name", "account_id", "account_name", "trigger", "verdict", "engine", "model", "effort", "active_users", "window_requests", "duration_ms", "ttft_ms", "input_tokens", "output_tokens", "reasoning_tokens", "cached_tokens", "estimated_micros", "confidence", "predicted_model", "summary", "reply_excerpt", "created_at"},
					[][]any{
						{1, siteID, nil, int64(2), "G2", int64(0), "", "scheduled", "ok", "lmfpd", "m", "", 0, int64(0), int64(100), int64(50), int64(1), int64(1), int64(0), int64(0), int64(0), nil, "", "", "", now},
						{2, siteID, nil, int64(2), "G2", int64(0), "", "scheduled", "degraded", "lmfpd", "m", "", 0, int64(0), int64(100), int64(50), int64(1), int64(1), int64(0), int64(0), int64(0), nil, "", "", "", now},
						{3, siteID, nil, int64(3), "G3", int64(0), "", "scheduled", "failed", "lmfpd", "m", "", 0, int64(0), int64(100), int64(50), int64(1), int64(1), int64(0), int64(0), int64(0), nil, "", "", "", now},
					}, nil
			}
			return nil, nil, nil
		},
	}))

	h := &handler{s: &core.Server{GateHub: hub, Database: panelDB}}
	items := []adminGroupView{
		{ID: 1, Name: "G1", Health: "unavailable"},
		{ID: 2, Name: "G2", Health: "unavailable"},
		{ID: 3, Name: "G3", Health: "unavailable"},
	}
	got := h.enrichAdminGroups(httptest.NewRequest(http.MethodGet, "/api/admin/groups", nil), siteID, items)
	if got[0].Health != "healthy" || got[0].HealthScore == nil || *got[0].HealthScore != 97 {
		t.Fatalf("group 1 should keep monitor-v2 score: %+v", got[0])
	}
	// Group 2: PatrolRun = (100+60)/2 = 80.0 -> warning
	if got[1].Health != "warning" || got[1].HealthScore == nil || *got[1].HealthScore != 80 {
		t.Fatalf("group 2 expected warning/80, got: %+v", got[1])
	}
	// Group 3: PatrolRun failed = 0 -> critical
	if got[2].Health != "critical" || got[2].HealthScore == nil || *got[2].HealthScore != 0 {
		t.Fatalf("group 3 expected critical/0, got: %+v", got[2])
	}
}

func TestEnrichAdminGroupsAndChannelRulesSkipWhenMonitorDisabled(t *testing.T) {
	var settingsCalls int
	hub, siteID, cleanup := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.settings.public":
			settingsCalls++
			return json.RawMessage(`{"code":0,"data":{"channel_monitor_enabled":false,"channel_monitor_mode":"v2"}}`), nil
		case "pool.groups.capacity":
			return json.RawMessage(`{"code":0,"data":[]}`), nil
		case "pool.groups.usage_summary":
			return json.RawMessage(`{"code":0,"data":[]}`), nil
		case "pool.monitor.matrix", "pool.monitor.rules.list", "pool.monitor.rule.get":
			t.Errorf("unexpected monitor call %s when monitor disabled", params.EndpointID)
			return nil, errors.New("channel_monitor_disabled")
		default:
			return nil, errors.New("sitecall_unknown_endpoint")
		}
	})
	defer cleanup()

	db := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			if strings.Contains(query, "patrol_runs") {
				return []string{"id"}, nil, nil
			}
			return []string{site.FieldID}, [][]any{{siteID}}, nil
		},
	}))
	h := &handler{s: &core.Server{GateHub: hub, Database: db, SiteCalls: sitecall.DefaultRegistry()}}

	// enrichAdminGroups skips pool.monitor.matrix when disabled and caches settings.
	items := []adminGroupView{{ID: 1, Name: "G1", Health: "unavailable"}}
	_ = h.enrichAdminGroups(httptest.NewRequest(http.MethodGet, "/api/admin/groups", nil), siteID, items)
	if settingsCalls != 1 {
		t.Fatalf("expected 1 settings call, got %d", settingsCalls)
	}

	// channelRules returns 200 empty page without calling pool.monitor.rules.list or re-fetching settings.
	recList := httptest.NewRecorder()
	if err := h.channelRules(recList, httptest.NewRequest(http.MethodGet, "/api/admin/channel-monitors?site_key=site-alpha", nil), ownerAuth()); err != nil {
		t.Fatalf("channelRules failed: %v", err)
	}
	if settingsCalls != 1 {
		t.Fatalf("expected cached settings (1 call), got %d", settingsCalls)
	}
	var page struct {
		Items []any `json:"items"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &page); err != nil || len(page.Items) != 0 || page.Total != 0 {
		t.Fatalf("unexpected empty rules page: %s (err=%v)", recList.Body.String(), err)
	}

	// channelRuleRead returns 403 channel_monitor_disabled without calling pool.monitor.rule.get.
	reqRead := httptest.NewRequest(http.MethodGet, "/api/admin/channel-monitors/5?site_key=site-alpha", nil)
	reqRead.SetPathValue("id", "5")
	err := h.channelRuleRead(httptest.NewRecorder(), reqRead, ownerAuth())
	var prob *platform.Problem
	if !errors.As(err, &prob) || prob.Status != http.StatusForbidden || prob.Code != "channel_monitor_disabled" {
		t.Fatalf("expected 403 channel_monitor_disabled, got %v", err)
	}

	// v1 mode enabled also skips pool.monitor.matrix in enrichAdminGroups.
	hubV1, siteIDV1, cleanupV1 := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.settings.public":
			return json.RawMessage(`{"code":0,"data":{"channel_monitor_enabled":true,"channel_monitor_mode":"v1"}}`), nil
		case "pool.groups.capacity", "pool.groups.usage_summary":
			return json.RawMessage(`{"code":0,"data":[]}`), nil
		case "pool.monitor.matrix":
			t.Errorf("unexpected pool.monitor.matrix call in v1 mode")
			return nil, errors.New("unexpected")
		default:
			return nil, errors.New("sitecall_unknown_endpoint")
		}
	})
	defer cleanupV1()
	hV1 := &handler{s: &core.Server{GateHub: hubV1, Database: db, SiteCalls: sitecall.DefaultRegistry()}}
	_ = hV1.enrichAdminGroups(httptest.NewRequest(http.MethodGet, "/api/admin/groups", nil), siteIDV1, []adminGroupView{{ID: 1, Name: "G1"}})
}

func TestAccountModelsDriftDetectionViaGateAndSecretStripping(t *testing.T) {
	hub, siteID, cleanup := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.account.get":
			return json.RawMessage(`{"code":0,"data":{
				"id":5,"name":"Acc-5","platform":"anthropic","type":"apikey","status":"active","schedulable":true,
				"credentials":{
					"api_key":"sk-SUPER-SECRET-SHOULD-DROP",
					"model_mapping":{"claude-sonnet-4-5":"claude-sonnet-4-5-20250929","claude-legacy":"claude-3-opus-retired"},
					"custom_headers":{"X-Secret":"HEADER-SECRET-DROP"}
				},
				"extra":{"model_allowlist":["claude-sonnet-4-5","gpt-retired"]}
			}}`), nil
		case "pool.account.models":
			return json.RawMessage(`{"code":0,"data":[
				{"id":"claude-sonnet-4-5-20250929","display_name":"Claude Sonnet 4.5"},
				{"id":"claude-opus-4-6","display_name":"Claude Opus 4.6"}
			]}`), nil
		default:
			return nil, errors.New("sitecall_unknown_endpoint")
		}
	})
	defer cleanup()

	siteDB := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			if strings.Contains(query, `"sites"`) {
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == "site-alpha" {
					return []string{site.FieldID}, [][]any{{siteID}}, nil
				}
			}
			return []string{site.FieldID}, nil, nil
		},
	}))
	h := &handler{s: &core.Server{GateHub: hub, Database: siteDB}}
	// Verify account detail strips secrets and sets credentials_status["api_key"] = true.
	dReq := httptest.NewRequest(http.MethodGet, "/api/admin/accounts/5?site_key=site-alpha", nil)
	dReq.SetPathValue("id", "5")
	dRec := httptest.NewRecorder()
	if err := h.adminAccountDetail(dRec, dReq, ownerAuth()); err != nil {
		t.Fatalf("adminAccountDetail error: %v", err)
	}
	detailJSON := dRec.Body.String()
	for _, secret := range []string{"sk-SUPER-SECRET-SHOULD-DROP", "HEADER-SECRET-DROP"} {
		if strings.Contains(detailJSON, secret) {
			t.Fatalf("secret %q leaked in detail response: %s", secret, detailJSON)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/admin/accounts/5/models/drift?site_key=site-alpha", nil)
	req.SetPathValue("id", "5")
	rec := httptest.NewRecorder()
	if err := h.adminAccountModelsDrift(rec, req, ownerAuth()); err != nil {
		t.Fatalf("drift error: %v", err)
	}
	var got AccountModelDriftView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UpstreamCount != 2 || got.MappedCount != 3 || got.MatchedCount != 1 {
		t.Fatalf("unexpected drift counts: %+v", got)
	}
	if !reflect.DeepEqual(got.MissingUpstream, []string{"claude-3-opus-retired", "gpt-retired"}) {
		t.Fatalf("unexpected missing_upstream: %v", got.MissingUpstream)
	}
	if !reflect.DeepEqual(got.NewUpstream, []string{"claude-opus-4-6"}) {
		t.Fatalf("unexpected new_upstream: %v", got.NewUpstream)
	}
}

func TestBuildAccountActivitySnapshotFailClosed(t *testing.T) {
	fn := BuildAccountActivitySnapshot(&core.Server{})
	// Missing PrincipalRef -> 401 sign_in_required.
	_, err := fn(context.Background(), "site_key=site-alpha&page=1")
	assertProblemStatus(t, err, http.StatusUnauthorized, "sign_in_required")

	// Invalid query -> 400 invalid_input.
	_, err = fn(core.WithPrincipalRef(context.Background(), core.CenterPrincipalRef(1)), "%zz")
	assertProblemStatus(t, err, http.StatusBadRequest, "invalid_input")

	// Missing DB with center principal -> fail closed 401 sign_in_required.
	_, err = fn(core.WithPrincipalRef(context.Background(), core.CenterPrincipalRef(1)), "site_key=site-alpha&page=1")
	assertProblemStatus(t, err, http.StatusUnauthorized, "sign_in_required")
}

func TestPoolSiteCallMapperStripsSecrets(t *testing.T) {
	// Proxy mapper strips username/password into HasAuth bool.
	pRaw := json.RawMessage(`{"code":0,"data":{"id":3,"name":"JP","protocol":"socks5","host":"1.2.3.4","port":1080,"username":"u-secret","password":"p-secret","status":"active"}}`)
	pView, err := sitecall.MapAs[sitecall.PoolProxyView](sitecall.DefaultRegistry(), "pool.proxy.get", pRaw)
	if err != nil {
		t.Fatalf("map proxy: %v", err)
	}
	if !pView.HasAuth {
		t.Fatal("expected HasAuth=true")
	}
	pBytes, _ := json.Marshal(pView)
	if strings.Contains(string(pBytes), "u-secret") || strings.Contains(string(pBytes), "p-secret") {
		t.Fatalf("proxy credentials leaked: %s", pBytes)
	}

	// Group key mapper masks raw API key.
	kRaw := json.RawMessage(`{"code":0,"data":{"items":[{"id":9,"name":"Key9","key":"sk-live-1234567890abcd","status":"active","user_id":4}],"total":1,"pages":1}}`)
	kPage, err := sitecall.MapAs[sitecall.PoolPage[sitecall.PoolGroupKeyView]](sitecall.DefaultRegistry(), "pool.group.keys", kRaw)
	if err != nil {
		t.Fatalf("map group keys: %v", err)
	}
	if len(kPage.Items) != 1 || kPage.Items[0].Masked != "••••••••abcd" {
		t.Fatalf("unexpected masked key: %+v", kPage.Items)
	}
	kBytes, _ := json.Marshal(kPage)
	if strings.Contains(string(kBytes), "sk-live-1234567890") {
		t.Fatalf("raw API key leaked: %s", kBytes)
	}

	// Account export mapper strips api_key and proxy_key.
	eRaw := json.RawMessage(`{"code":0,"data":{"exported_at":"2026-01-01T00:00:00Z","accounts":[{"name":"A","platform":"openai","type":"apikey","proxy_key":"px-secret","credentials":{"api_key":"sk-drop","base_url":"https://api.openai.com/v1"}}]}}`)
	eView, err := sitecall.MapAs[sitecall.PoolAccountExportView](sitecall.DefaultRegistry(), "pool.account.data_export", eRaw)
	if err != nil {
		t.Fatalf("map export: %v", err)
	}
	eBytes, _ := json.Marshal(eView)
	if strings.Contains(string(eBytes), "sk-drop") || strings.Contains(string(eBytes), "px-secret") {
		t.Fatalf("export secrets leaked: %s", eBytes)
	}
}

func TestProxyInputRejectsWhitespaceHostAndDirtyValues(t *testing.T) {
	negWarn := -1
	cases := []struct {
		name   string
		input  proxyInput
		create bool
		want   bool
	}{
		{name: "valid create", input: proxyInput{Name: "JP-01", Protocol: "socks5", Host: "127.0.0.1", Port: 1080}, create: true, want: true},
		{name: "create port zero", input: proxyInput{Name: "JP-01", Protocol: "socks5", Host: "127.0.0.1", Port: 0}, create: true, want: false},
		{name: "create whitespace name", input: proxyInput{Name: "   ", Protocol: "http", Host: "127.0.0.1", Port: 8080}, create: true, want: false},
		{name: "create whitespace host", input: proxyInput{Name: "JP-01", Protocol: "http", Host: "   ", Port: 8080}, create: true, want: false},
		{name: "update whitespace host", input: proxyInput{Host: "   "}, create: false, want: false},
		{name: "update whitespace name", input: proxyInput{Name: "   "}, create: false, want: false},
		{name: "update negative warn days", input: proxyInput{ExpiryWarnDays: &negWarn}, create: false, want: false},
		{name: "update port out of range", input: proxyInput{Port: 70000}, create: false, want: false},
		{name: "update partial valid", input: proxyInput{Status: "inactive"}, create: false, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.input.valid(tc.create); got != tc.want {
				t.Fatalf("valid(%v) = %v, want %v", tc.create, got, tc.want)
			}
		})
	}
}

func itoa64(v int64) string {
	return strconv.FormatInt(v, 10)
}

func TestPoolAllowlistAndMapperParity(t *testing.T) {
	gateReg := gatesitecall.NewRegistry()
	gatesitecall.RegisterPool(gateReg)
	centerReg := sitecall.NewRegistry()
	sitecall.RegisterPool(centerReg)

	ids := []string{
		"pool.accounts.list", "pool.account.get", "pool.account.create", "pool.account.update",
		"pool.account.delete", "pool.account.duplicate", "pool.account.check_mixed", "pool.account.schedule",
		"pool.account.recover", "pool.account.clear_error", "pool.account.clear_rate_limit", "pool.account.reset_quota",
		"pool.account.refresh", "pool.account.clear_temp_unsched", "pool.account.usage", "pool.account.usage_batch",
		"pool.account.today_stats_batch", "pool.account.stats", "pool.account.models", "pool.account.models_sync",
		"pool.account.balance", "pool.account.revert_proxy", "pool.account.privacy", "pool.account.shadow",
		"pool.account.bulk_update", "pool.account.batch_create", "pool.account.batch_delete", "pool.account.batch_clear_error", "pool.account.batch_refresh",
		"pool.account.data_export", "pool.account.data_import", "pool.account.sync_crs_preview", "pool.account.sync_crs",
		"pool.account.import_codex_session", "pool.account.create_codex_pat", "pool.account.import_grok_sso", "pool.ops.concurrency",
		"pool.account.test_plans.list", "pool.test_plans.create", "pool.test_plans.results", "pool.test_plans.update", "pool.test_plans.delete",
		"pool.oauth.start.openai", "pool.oauth.start.anthropic", "pool.oauth.start.anthropic_setup",
		"pool.oauth.start.gemini", "pool.oauth.start.antigravity", "pool.oauth.start.grok",
		"pool.oauth.complete.openai", "pool.oauth.complete.anthropic", "pool.oauth.complete.anthropic_setup",
		"pool.oauth.complete.gemini", "pool.oauth.complete.antigravity", "pool.oauth.complete.grok",
		"pool.oauth.cookie_auth.anthropic", "pool.oauth.cookie_auth.anthropic_setup",
		"pool.groups.list", "pool.groups.all", "pool.groups.capacity", "pool.groups.usage_summary", "pool.groups.sort_order",
		"pool.group.get", "pool.group.create", "pool.group.update", "pool.group.delete", "pool.group.duplicate",
		"pool.group.keys", "pool.group.model_candidates", "pool.group.rate_multipliers.get", "pool.group.rate_multipliers.set", "pool.group.rate_multipliers.clear",
		"pool.group.composite.list", "pool.group.composite.create", "pool.group.composite.update", "pool.group.composite.delete", "pool.group.composite.preview",
		"pool.channels.list", "pool.channel.get", "pool.channel.create", "pool.channel.update", "pool.channel.delete",
		"pool.channel.model_pricing", "pool.channel.sync_models",
		"pool.monitor.rules.list", "pool.monitor.rule.get", "pool.monitor.rule.create", "pool.monitor.rule.update", "pool.monitor.rule.delete",
		"pool.monitor.matrix", "pool.monitor.public", "pool.settings.public",
		"pool.proxies.list", "pool.proxy.get", "pool.proxy.create", "pool.proxy.update", "pool.proxy.delete",
		"pool.proxy.test", "pool.proxy.quality_check", "pool.proxy.stats", "pool.proxy.accounts",
		"pool.proxies.batch_delete", "pool.proxies.batch_create", "pool.proxies.data_export", "pool.proxies.data_import",
		"pool.passthrough.list", "pool.passthrough.get", "pool.passthrough.create", "pool.passthrough.update", "pool.passthrough.delete",
		"pool.tls_profiles.list", "pool.tls_profile.get", "pool.tls_profile.create", "pool.tls_profile.update", "pool.tls_profile.delete",
	}
	for _, id := range ids {
		if _, ok := gateReg.Lookup(id); !ok {
			t.Errorf("endpoint %q missing from gate allow_pool.go", id)
		}
		if _, err := centerReg.Map(id, json.RawMessage(`{"code":0,"data":{}}`)); errors.Is(err, sitecall.ErrNoMapper) {
			t.Errorf("endpoint %q missing mapper in center map_pool.go", id)
		}
	}
}
