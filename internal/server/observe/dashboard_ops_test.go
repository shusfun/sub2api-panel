package observe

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
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/auditevent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	gatesitecall "sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type obsRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *obsRows) Columns() ([]string, error)                 { return r.cols, nil }
func (r *obsRows) ColumnTypes() ([]*stdsql.ColumnType, error) { return nil, nil }
func (r *obsRows) NextResultSet() bool                        { return false }
func (r *obsRows) Close() error                               { return nil }
func (r *obsRows) Err() error                                 { return nil }
func (r *obsRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *obsRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		if scanner, ok := dest[i].(stdsql.Scanner); ok {
			if err := scanner.Scan(row[i]); err != nil {
				return err
			}
			continue
		}
		if row[i] == nil {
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

type obsDriver struct{ sites map[string]int64 }

func (d *obsDriver) Close() error                           { return nil }
func (d *obsDriver) Dialect() string                        { return dialect.Postgres }
func (d *obsDriver) Tx(context.Context) (dialect.Tx, error) { return nil, errors.New("no tx") }
func (d *obsDriver) Exec(context.Context, string, any, any) error {
	return nil
}
func (d *obsDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	switch {
	case strings.Contains(query, `"operators"`):
		*out = entsql.Rows{ColumnScanner: &obsRows{cols: operator.Columns, data: [][]any{{
			int64(1), "owner@panel.test", "Owner", "hash", "", false, int64(0), int64(0),
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
		}}}}
	case strings.Contains(query, `"operator_site_grants"`):
		*out = entsql.Rows{ColumnScanner: &obsRows{cols: operatorsitegrant.Columns, data: nil}}
	case strings.Contains(query, `"audit_events"`):
		*out = entsql.Rows{ColumnScanner: &obsRows{cols: []string{auditevent.FieldID}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"sites"`):
		var rows [][]any
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, ok2 := d.sites[key]; ok2 {
					rows = append(rows, []any{id})
				}
			}
		}
		*out = entsql.Rows{ColumnScanner: &obsRows{cols: []string{site.FieldID}, data: rows}}
	default:
		*out = entsql.Rows{ColumnScanner: &obsRows{cols: nil, data: nil}}
	}
	return nil
}

type obsGateStore struct {
	mu       sync.Mutex
	nextID   int64
	sites    map[string]gatehub.SiteRecord
	siteByID map[int64]string
	devices  map[string]gatehub.DeviceRecord
	commands map[string]gatehub.CommandRecord
	opIndex  map[string]string
}

func newObsGateStore() *obsGateStore {
	return &obsGateStore{
		nextID: 1, sites: map[string]gatehub.SiteRecord{}, siteByID: map[int64]string{},
		devices: map[string]gatehub.DeviceRecord{}, commands: map[string]gatehub.CommandRecord{}, opIndex: map[string]string{},
	}
}
func (m *obsGateStore) CreateSiteAndDevice(_ context.Context, s gatehub.SiteRecord, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.ID == 0 {
		s.ID = m.nextID
		m.nextID++
	}
	m.sites[s.SiteKey], m.siteByID[s.ID], m.devices[d.DeviceID] = s, s.SiteKey, d
	return nil
}
func (m *obsGateStore) GetSite(_ context.Context, k string) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sites[k]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := s
	return &cp, nil
}
func (m *obsGateStore) GetSiteByID(_ context.Context, id int64) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.siteByID[id]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	s := m.sites[k]
	return &s, nil
}
func (m *obsGateStore) UpdateSiteSnapshot(_ context.Context, s gatehub.SiteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sites[s.SiteKey] = s
	return nil
}
func (m *obsGateStore) GetDevice(_ context.Context, id string) (*gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[id]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := d
	return &cp, nil
}
func (m *obsGateStore) ListActiveDevicesBySiteKey(_ context.Context, siteKey string) ([]gatehub.DeviceRecord, error) {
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
func (m *obsGateStore) ListActiveDevices(_ context.Context) ([]gatehub.DeviceRecord, error) {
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
func (m *obsGateStore) UpdateDeviceSnapshot(_ context.Context, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[d.DeviceID] = d
	return nil
}
func (m *obsGateStore) UpdateDeviceLastSeenIfOlder(_ context.Context, id string, ts int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[id]
	if !ok || d.LastSeenAt >= ts {
		return false, nil
	}
	d.LastSeenAt = ts
	m.devices[id] = d
	return true, nil
}
func (m *obsGateStore) RevokeDevice(_ context.Context, id string, ts int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[id]
	if !ok {
		return gatehub.ErrNotFound
	}
	d.Status, d.RevokedAt = "revoked", ts
	m.devices[id] = d
	return nil
}
func (m *obsGateStore) CreateCommand(_ context.Context, c gatehub.CommandRecord) (*gatehub.CommandRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.opIndex[c.OpID]; ok {
		ex := m.commands[id]
		return &ex, false, nil
	}
	m.commands[c.CommandID], m.opIndex[c.OpID] = c, c.CommandID
	cp := c
	return &cp, true, nil
}
func (m *obsGateStore) GetCommand(_ context.Context, id string) (*gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.commands[id]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := c
	return &cp, nil
}
func (m *obsGateStore) ListLeaseableCommands(_ context.Context, dev string, now int64, limit int) ([]gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.CommandRecord
	for _, c := range m.commands {
		if c.DeviceID == dev && c.ExpiresAt > now && c.Status == fleetproto.CommandStatusPending {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
func (m *obsGateStore) UpdateCommand(_ context.Context, c gatehub.CommandRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commands[c.CommandID] = c
	return nil
}

func startObsGate(t *testing.T) (*core.Server, int64, string, func()) {
	t.Helper()
	store := newObsGateStore()
	now := time.Now().UTC().Truncate(time.Second)
	hub, err := gatehub.NewHub(gatehub.Options{
		Store: store, DataDir: t.TempDir(), Version: "test",
		PollWait: 200 * time.Millisecond, CallPollInterval: 10 * time.Millisecond, NowFn: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	tok, _ := hub.CreatePairToken(context.Background(), "Obs", "obs.example.com", "us", nil)
	post := func(path, bearer string, body any) *http.Response {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, doErr := http.DefaultClient.Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		return resp
	}
	var pr fleetproto.PairResult
	r := post("/api/v1/gate/pair", "", fleetproto.PairRequest{Token: tok, PublicKey: base64.StdEncoding.EncodeToString(pub)})
	_ = json.NewDecoder(r.Body).Decode(&pr)
	r.Body.Close()
	var ch fleetproto.ChallengeResponse
	r = post("/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	_ = json.NewDecoder(r.Body).Decode(&ch)
	r.Body.Close()
	var ar fleetproto.AuthResponse
	r = post("/api/v1/gate/auth", "", fleetproto.AuthRequest{DeviceID: pr.DeviceID, Challenge: ch.Challenge, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge)))})
	_ = json.NewDecoder(r.Body).Decode(&ar)
	r.Body.Close()
	hb := fleetproto.Heartbeat{Protocol: fleetproto.HeartbeatProtocol, Full: true, Version: "1.0.0", Arch: "amd64", Health: &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now}}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	post("/api/v1/gate/heartbeat", ar.Token, hb).Body.Close()
	sr, _ := store.GetSite(context.Background(), pr.SiteKey)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			prsp := post("/api/v1/gate/poll", ar.Token, fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion, Concurrency: 4})
			var poll fleetproto.PollResponse
			_ = json.NewDecoder(prsp.Body).Decode(&poll)
			prsp.Body.Close()
			for _, cmd := range poll.Commands {
				var params fleetproto.SiteCallParams
				_ = json.Unmarshal(cmd.Payload, &params)
				var res json.RawMessage
				switch params.EndpointID {
				case "observe.dashboard.user_breakdown":
					res = json.RawMessage(`{"code":0,"data":{"start_date":"2026-12-01","end_date":"2026-12-20","users":[{"user_id":10,"email":"alice@example.com","requests":12,"input_tokens":1000,"output_tokens":200,"cache_tokens":50,"total_tokens":1250,"cost":1.2,"actual_cost":1.0,"account_cost":0.6}]}}`)
				case "observe.dashboard.aggregation.backfill":
					res = json.RawMessage(`{"code":0,"data":{"status":"accepted"}}`)
				}
				post("/api/v1/gate/commands/"+cmd.CommandID+"/result", ar.Token, fleetproto.CommandResultRequest{
					Attempt: cmd.Attempt, LeaseToken: cmd.LeaseToken, OK: res != nil, Result: res, FinishedAt: now.Unix(),
				}).Body.Close()
			}
		}
	}()
	db := ent.NewClient(ent.Driver(&obsDriver{sites: map[string]int64{pr.SiteKey: sr.ID}}))
	return &core.Server{GateHub: hub, SiteCalls: sitecall.DefaultRegistry(), Database: db}, sr.ID, pr.SiteKey, func() {
		close(stop)
		<-done
		srv.Close()
	}
}

func assertObsStatus(t *testing.T, err error, want int, wantCode string) {
	t.Helper()
	var prob *platform.Problem
	if !errors.As(err, &prob) || prob.Status != want || (wantCode != "" && prob.Code != wantCode) {
		t.Fatalf("expected Problem(%d, %q), got %v", want, wantCode, err)
	}
}

func TestDashboardUserBreakdownAndBackfill(t *testing.T) {
	s, siteID, siteKey, cleanup := startObsGate(t)
	defer cleanup()

	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, Email: "owner@panel.test", RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}
	otherOp := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: siteID + 99}},
	}}

	// user-breakdown success + 403 + 400 + 503
	ubFn := dashboardUserBreakdown(s)
	req := httptest.NewRequest(http.MethodGet, "/api/admin/dashboard/user-breakdown?site_key="+siteKey+"&start_date=2026-12-01&end_date=2026-12-20&limit=50", nil)
	rec := httptest.NewRecorder()
	if err := ubFn(rec, req, owner); err != nil {
		t.Fatalf("user-breakdown error: %v", err)
	}
	if !strings.Contains(rec.Body.String(), `"email":"alice@example.com"`) {
		t.Fatalf("unexpected breakdown: %s", rec.Body.String())
	}
	assertObsStatus(t, ubFn(httptest.NewRecorder(), req, otherOp), http.StatusForbidden, "forbidden")
	for _, target := range []string{
		"/api/admin/dashboard/user-breakdown?site_key=" + siteKey + "&limit=0",
		"/api/admin/dashboard/user-breakdown?site_key=" + siteKey + "&limit=201",
		"/api/admin/dashboard/user-breakdown?site_key=" + siteKey + "&model_source=bogus",
		"/api/admin/dashboard/user-breakdown?site_key=" + siteKey + "&start_date=2026-12-20&end_date=2026-12-01",
		"/api/admin/dashboard/user-breakdown?site_key=" + siteKey + "&user_id=0",
	} {
		assertObsStatus(t, ubFn(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil), owner), http.StatusBadRequest, "invalid_input")
	}

	// backfill success + 403 + 400 + 503
	bfFn := dashboardAggregationBackfill(s)
	bfReq := httptest.NewRequest(http.MethodPost, "/api/admin/dashboard/aggregation/backfill?site_key="+siteKey, strings.NewReader(`{"start":"2026-12-01T00:00:00Z","end":"2026-12-02T00:00:00Z"}`))
	bfReq.Header.Set("Content-Type", "application/json")
	bfRec := httptest.NewRecorder()
	if err := bfFn(bfRec, bfReq, owner); err != nil {
		t.Fatalf("backfill error: %v", err)
	}
	if !strings.Contains(bfRec.Body.String(), `"status":"accepted"`) {
		t.Fatalf("unexpected backfill response: %s", bfRec.Body.String())
	}
	assertObsStatus(t, bfFn(httptest.NewRecorder(), bfReq, viewer), http.StatusForbidden, "not_allowed")
	for _, body := range []string{
		`{"start":"bad","end":"2026-12-02T00:00:00Z"}`,
		`{"start":"2026-12-02T00:00:00Z","end":"2026-12-01T00:00:00Z"}`,
		`{"start":"2025-01-01T00:00:00Z","end":"2026-12-01T00:00:00Z"}`,
	} {
		br := httptest.NewRequest(http.MethodPost, "/api/admin/dashboard/aggregation/backfill?site_key="+siteKey, strings.NewReader(body))
		br.Header.Set("Content-Type", "application/json")
		assertObsStatus(t, bfFn(httptest.NewRecorder(), br, owner), http.StatusBadRequest, "invalid_input")
	}

	// offline Gate -> 503
	offline := &core.Server{Database: s.Database, SiteCalls: sitecall.DefaultRegistry()}
	assertObsStatus(t, dashboardUserBreakdown(offline)(httptest.NewRecorder(), req, owner), http.StatusServiceUnavailable, "")
	bfOffline := httptest.NewRequest(http.MethodPost, "/api/admin/dashboard/aggregation/backfill?site_key="+siteKey, strings.NewReader(`{"start":"2026-12-01T00:00:00Z","end":"2026-12-02T00:00:00Z"}`))
	bfOffline.Header.Set("Content-Type", "application/json")
	assertObsStatus(t, dashboardAggregationBackfill(offline)(httptest.NewRecorder(), bfOffline, owner), http.StatusServiceUnavailable, "")

	// gate & center parity
	gateReg := gatesitecall.DefaultRegistry()
	centerReg := sitecall.DefaultRegistry()
	for _, id := range []string{"observe.dashboard.user_breakdown", "observe.dashboard.aggregation.backfill"} {
		if _, ok := gateReg.Lookup(id); !ok {
			t.Fatalf("missing gate entry %q", id)
		}
		if _, err := centerReg.Map(id, json.RawMessage(`{}`)); errors.Is(err, sitecall.ErrNoMapper) {
			t.Fatalf("missing center mapper %q", id)
		}
	}
}
