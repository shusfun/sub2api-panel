package users

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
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
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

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

func postTestJSON(t *testing.T, url, bearer string, body any) *http.Response {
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

type fakeUserSiteRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeUserSiteRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeUserSiteRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeUserSiteRows) NextResultSet() bool                     { return false }
func (r *fakeUserSiteRows) Close() error                            { return nil }
func (r *fakeUserSiteRows) Err() error                              { return nil }
func (r *fakeUserSiteRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeUserSiteRows) Scan(dest ...any) error {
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

type fakeUserSiteDriver struct{ sites map[string]int64 }

func (d *fakeUserSiteDriver) Close() error                                 { return nil }
func (d *fakeUserSiteDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeUserSiteDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeUserSiteDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeUserSiteDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if strings.Contains(query, `COUNT`) {
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: []string{"count"}, data: [][]any{{int64(0)}}}}
		return nil
	}
	var rows [][]any
	if strings.Contains(query, `"sites"`) {
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, exists := d.sites[key]; exists {
					rows = append(rows, []any{id})
				}
			}
		}
	}
	*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: []string{site.FieldID}, data: rows}}
	return nil
}

func startFakeGate(t *testing.T, respond func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError)) (*core.Server, int64, string, func()) {
	t.Helper()
	store := newFakeGateStore()
	now := time.Now().UTC().Truncate(time.Second)
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:            store,
		DataDir:          t.TempDir(),
		Version:          "test",
		PollWait:         200 * time.Millisecond,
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
	tok, err := hub.CreatePairToken(context.Background(), "Demo", "demo.example.com", "us", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := postTestJSON(t, srv.URL+"/api/v1/gate/pair", "", fleetproto.PairRequest{
		Token:     tok,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()

	resp = postTestJSON(t, srv.URL+"/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()

	resp = postTestJSON(t, srv.URL+"/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	var ar fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&ar)
	resp.Body.Close()

	hb := fleetproto.Heartbeat{
		Protocol: fleetproto.HeartbeatProtocol,
		Full:     true,
		Version:  "1.0.0",
		Arch:     "amd64",
		Health:   &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now},
	}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	postTestJSON(t, srv.URL+"/api/v1/gate/heartbeat", ar.Token, hb).Body.Close()

	sr, err := store.GetSite(context.Background(), pr.SiteKey)
	if err != nil {
		t.Fatal(err)
	}

	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for {
			select {
			case <-stopCh:
				return
			default:
			}
			pResp := postTestJSON(t, srv.URL+"/api/v1/gate/poll", ar.Token, fleetproto.PollRequest{
				Protocol:    fleetproto.ProtocolVersion,
				Concurrency: 4,
			})
			var poll fleetproto.PollResponse
			_ = json.NewDecoder(pResp.Body).Decode(&poll)
			pResp.Body.Close()
			for _, cmd := range poll.Commands {
				ok, res, cmdErr := respond(cmd)
				rResp := postTestJSON(t, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", ar.Token, fleetproto.CommandResultRequest{
					Attempt:    cmd.Attempt,
					LeaseToken: cmd.LeaseToken,
					OK:         ok,
					Result:     res,
					Error:      cmdErr,
					FinishedAt: now.Unix(),
				})
				rResp.Body.Close()
			}
		}
	}()

	cleanup := func() {
		close(stopCh)
		<-doneCh
		srv.Close()
	}
	db := ent.NewClient(ent.Driver(&fakeUserSiteDriver{sites: map[string]int64{pr.SiteKey: sr.ID}}))
	return &core.Server{GateHub: hub, SiteCalls: sitecall.DefaultRegistry(), Database: db}, sr.ID, pr.SiteKey, cleanup
}

func assertProblemStatus(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected Problem(%d, %q), got %T (%v)", wantStatus, wantCode, err, err)
	}
	if prob.Status != wantStatus {
		t.Fatalf("status = %d, want %d (code=%q)", prob.Status, wantStatus, prob.Code)
	}
	if wantCode != "" && prob.Code != wantCode {
		t.Fatalf("code = %q, want %q", prob.Code, wantCode)
	}
}

func TestAdminSubscriptionsResolvesMissingGroupAndMarksDeleted(t *testing.T) {
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		switch p.EndpointID {
		case "subscriptions.list":
			return true, json.RawMessage(`{"code":0,"data":{"items":[
				{"id":1,"user_id":2,"group_id":22,"status":"active","expires_at":"2030-01-01T00:00:00Z"},
				{"id":2,"user_id":2,"group_id":20,"status":"active","expires_at":"2030-01-01T00:00:00Z","group":{"id":20,"name":"","platform":""}},
				{"id":3,"user_id":2,"group_id":18,"status":"expired","expires_at":"2025-01-01T00:00:00Z"}
			],"pages":1,"total":3}}`), nil
		case "groups.all":
			if p.Query["include_inactive"] != "true" {
				return false, nil, &fleetproto.CommandError{Code: "upstream_bad_request"}
			}
			return true, json.RawMessage(`{"code":0,"data":[{"id":22,"name":"Claude Pro 专线","platform":"anthropic","is_exclusive":false}]}`), nil
		case "groups.get":
			if p.PathParams["id"] == "20" {
				return true, json.RawMessage(`{"code":0,"data":{"id":20,"name":"已归档订阅组","platform":"openai","is_exclusive":true}}`), nil
			}
			return false, nil, &fleetproto.CommandError{Code: "upstream_not_found"}
		default:
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
	})
	defer cleanup()

	h := &handler{s: s}
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions?site_key="+siteKey, nil)
	err := h.adminSubscriptionsList(rec, req, owner)
	if err != nil {
		t.Fatalf("adminSubscriptionsList error: %v", err)
	}
	var got platform.PageResult[adminSubscriptionView]
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(got.Items))
	}
	if got.Items[0].Group != "Claude Pro 专线" || got.Items[0].Platform != "anthropic" {
		t.Fatalf("expected group 22 resolved from groups.all, got %+v", got.Items[0])
	}
	if got.Items[1].Group != "已归档订阅组" || got.Items[1].Platform != "openai" {
		t.Fatalf("expected group 20 resolved from groups.get, got %+v", got.Items[1])
	}
	if got.Items[2].Group != "已删除分组 #18" {
		t.Fatalf("expected physically deleted group 18 label, got %+v", got.Items[2])
	}

	// Verify unauthorized site returns 403 forbidden.
	opOtherSite := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: siteID + 99}},
	}}
	err = h.adminSubscriptionsList(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions?site_key="+siteKey, nil), opOtherSite)
	assertProblemStatus(t, err, http.StatusForbidden, "forbidden")

	// Verify Viewer cannot mutate (403 not_allowed).
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/admin/users/2?site_key="+siteKey, nil)
	reqDel.SetPathValue("user", "2")
	err = h.deleteAdminUser(httptest.NewRecorder(), reqDel, viewer)
	assertProblemStatus(t, err, http.StatusForbidden, "not_allowed")

	// Verify dirty site_key and legacy site params return 400.
	for _, target := range []string{
		"/api/admin/subscriptions?site_key=",
		"/api/admin/subscriptions?site_key=bad!key",
		"/api/admin/subscriptions?site=1",
		"/api/admin/subscriptions?site=0",
		"/api/admin/subscriptions?site=null",
		"/api/admin/subscriptions?site=",
	} {
		err = h.adminSubscriptionsList(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil), owner)
		assertProblemStatus(t, err, http.StatusBadRequest, "invalid_input")
	}
}

func TestAdminUserKeysMasksPlaintextSecret(t *testing.T) {
	s, _, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		if p.EndpointID != "users.keys.list" {
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
		return true, json.RawMessage(`{"code":0,"data":{"items":[
			{"id":7,"name":"Primary","key":"sk-super-secret-value-9988","user_id":5,"status":"active","quota":10,"quota_used":2,"last_used_ip":"203.0.113.57"},
			{"id":8,"name":"IPv6","key":"sk-super-secret-value-7766","user_id":5,"status":"active","quota":5,"quota_used":1,"last_used_ip":"2001:db8:1:2:3:4:5:6"}
		],"pages":1,"total":2}}`), nil
	})
	defer cleanup()

	h := &handler{s: s}
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/users/5/keys?site_key="+siteKey, nil)
	req.SetPathValue("user", "5")
	if err := h.adminUserKeys(rec, req, owner); err != nil {
		t.Fatalf("adminUserKeys error: %v", err)
	}
	body := rec.Body.String()
	if strings.Contains(body, "sk-super-secret-value") {
		t.Fatalf("plaintext API key leaked: %s", body)
	}
	for _, rawIP := range []string{"203.0.113.57", "2001:db8:1:2:3:4:5:6"} {
		if strings.Contains(body, rawIP) {
			t.Fatalf("raw last_used_ip %q leaked: %s", rawIP, body)
		}
	}
	var got platform.PageResult[KeyView]
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[0].Masked != "••••••••9988" ||
		got.Items[0].QuotaMicros != 10_000_000 || got.Items[0].QuotaUsedMicros != 2_000_000 {
		t.Fatalf("unexpected masked key view: %+v", got.Items)
	}
	if got.Items[0].LastIP == nil || *got.Items[0].LastIP != "203.0.113.0/24" {
		t.Fatalf("expected IPv4 last_used_ip masked to 203.0.113.0/24, got %+v", got.Items[0].LastIP)
	}
	if got.Items[1].LastIP == nil || *got.Items[1].LastIP != "2001:db8:1:2::/64" {
		t.Fatalf("expected IPv6 last_used_ip masked to 2001:db8:1:2::/64, got %+v", got.Items[1].LastIP)
	}
	if strings.Contains(body, `"quota":`) || strings.Contains(body, `"quota_used":`) {
		t.Fatalf("legacy float quota leaked: %s", body)
	}
}
