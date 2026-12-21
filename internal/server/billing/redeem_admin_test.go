package billing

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

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestMaskRedeemCode(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"空字符串", "", "••••••••"},
		{"极短码", "A", "••••••••"},
		{"边界8位短码全掩码", "12345678", "••••••••"},
		{"带空白8位短码全掩码", "  12345678  ", "••••••••"},
		{"9位保留末4位", "123456789", "••••••••6789"},
		{"标准兑换码保留末4位", "SUB2-ABCD-EFGH-9988", "••••••••9988"},
		{"多字节字符安全截断", "优惠码测试1234", "••••••••1234"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := maskRedeemCode(c.raw); got != c.want {
				t.Fatalf("maskRedeemCode(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}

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
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			if strings.Contains(query, `"sites"`) {
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == pr.SiteKey {
					return []string{site.FieldID}, [][]any{{sr.ID}}, nil
				}
				return []string{site.FieldID}, nil, nil
			}
			return []string{"id"}, nil, nil
		},
	}))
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

func TestAdminRedeemCodeHandlersMaskingStatsAndPermissions(t *testing.T) {
	var (
		mu         sync.Mutex
		queries    []string
		missingTot bool
	)
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		switch p.EndpointID {
		case "redeem.list":
			mu.Lock()
			queries = append(queries, p.Query["status"]+":"+p.Query["page_size"])
			needMissing := missingTot
			mu.Unlock()
			if needMissing {
				return true, json.RawMessage(`{"code":0,"data":{"items":[],"pages":1}}`), nil
			}
			if p.Query["page_size"] == "1" {
				totals := map[string]int64{"": 12, "unused": 5, "used": 4, "expired": 3}
				tot := totals[p.Query["status"]]
				raw, _ := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"items": []any{}, "total": tot, "pages": tot}})
				return true, raw, nil
			}
			return true, json.RawMessage(`{"code":0,"data":{"items":[
				{"id":1,"code":"PLAIN-LIST-1234","type":"balance","value":10,"status":"unused","created_at":"2026-11-20T00:00:00Z"},
				{"id":2,"code":"SHORT","type":"balance","value":5,"status":"used","created_at":"2026-11-20T00:00:00Z"}
			],"total":2,"pages":1}}`), nil
		case "redeem.expire":
			return true, json.RawMessage(`{"code":0,"data":{"id":51,"code":"EXPIRE-PLAIN-5678","type":"balance","value":20,"status":"expired","created_at":"2026-11-20T00:00:00Z"}}`), nil
		case "redeem.generate":
			return true, json.RawMessage(`{"code":0,"data":[{"id":99,"code":"SUB2-FULL-PLAIN-1111","type":"balance","value":25}]}`), nil
		default:
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
	})
	defer cleanup()

	h := &handler{s: s}
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	issuer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: siteID}},
	}}
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}

	t.Run("list masks code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes?site_key="+siteKey, nil)
		if err := h.listAdminRedeemCodes(rec, req, owner); err != nil {
			t.Fatalf("list error: %v", err)
		}
		var body platform.PageResult[adminRedeemCodeView]
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Items) != 2 || body.Items[0].Code != "••••••••1234" || body.Items[1].Code != "••••••••" {
			t.Fatalf("unexpected masked list items: %+v", body.Items)
		}
		if strings.Contains(rec.Body.String(), "PLAIN-LIST") || strings.Contains(rec.Body.String(), "SHORT") {
			t.Fatalf("plaintext code leaked in list response: %s", rec.Body.String())
		}
	})

	t.Run("export masks code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes/export?site_key="+siteKey, nil)
		if err := h.exportMaskedRedeemCodes(rec, req, viewer); err != nil {
			t.Fatalf("export error: %v", err)
		}
		if strings.Contains(rec.Body.String(), "PLAIN-LIST") || strings.Contains(rec.Body.String(), "SHORT") {
			t.Fatalf("plaintext code leaked in export response: %s", rec.Body.String())
		}
	})

	t.Run("expire masks code and blocks issuer", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/redeem-codes/51/expire?site_key="+siteKey, nil)
		req.SetPathValue("id", "51")
		err := h.expireAdminRedeemCode(httptest.NewRecorder(), req, issuer)
		assertProblemStatus(t, err, http.StatusForbidden, "not_allowed")

		rec := httptest.NewRecorder()
		if err := h.expireAdminRedeemCode(rec, req, owner); err != nil {
			t.Fatalf("expire error: %v", err)
		}
		var view adminRedeemCodeView
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		if view.Code != "••••••••5678" || strings.Contains(rec.Body.String(), "EXPIRE-PLAIN") {
			t.Fatalf("plaintext code leaked in expire response: %s", rec.Body.String())
		}
	})

	t.Run("generate blocks non-owner and requires totp", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/redeem-codes/generate?site_key="+siteKey, strings.NewReader(`{"count":1,"type":"balance","value_micros":25000000,"batch_type":"shop_sale","unit_received_micros":25000000}`))
		req.Header.Set("Content-Type", "application/json")
		err := h.generateAdminRedeemCodes(httptest.NewRecorder(), req, issuer)
		assertProblemStatus(t, err, http.StatusForbidden, "not_allowed")

		req2 := httptest.NewRequest(http.MethodPost, "/api/admin/redeem-codes/generate?site_key="+siteKey, strings.NewReader(`{"count":1,"type":"balance","value_micros":25000000,"batch_type":"shop_sale","unit_received_micros":25000000}`))
		req2.Header.Set("Content-Type", "application/json")
		err = h.generateAdminRedeemCodes(httptest.NewRecorder(), req2, owner)
		assertProblemStatus(t, err, http.StatusForbidden, "totp_required")
	})

	t.Run("generate rejects negative or over-face received micros with 400", func(t *testing.T) {
		for _, body := range []string{
			`{"count":1,"type":"balance","value_micros":25000000}`,
			`{"count":1,"type":"balance","value_micros":25000000,"batch_type":"shop_sale","unit_received_micros":-1}`,
			`{"count":1,"type":"balance","value_micros":25000000,"batch_type":"shop_sale","unit_received_micros":25000001}`,
			`{"count":1,"type":"balance","value_micros":25000000,"batch_type":"gift","unit_received_micros":100}`,
		} {
			req := httptest.NewRequest(http.MethodPost, "/api/admin/redeem-codes/generate?site_key="+siteKey, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			err := h.generateAdminRedeemCodes(httptest.NewRecorder(), req, owner)
			assertProblemStatus(t, err, http.StatusBadRequest, "invalid_input")
		}
	})

	t.Run("stats uses paginated queries", func(t *testing.T) {
		mu.Lock()
		queries = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes/stats?site_key="+siteKey, nil)
		if err := h.adminRedeemCodeStats(rec, req, owner); err != nil {
			t.Fatalf("stats error: %v", err)
		}
		var got redeemCodeStatsView
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Total != 12 || got.Active != 5 || got.Used != 4 || got.Expired != 3 {
			t.Fatalf("unexpected stats: %+v", got)
		}
		mu.Lock()
		n := len(queries)
		mu.Unlock()
		if n != 4 {
			t.Fatalf("expected 4 paginated queries, got %d", n)
		}
	})

	t.Run("stats fails when upstream omits total", func(t *testing.T) {
		mu.Lock()
		missingTot = true
		mu.Unlock()
		defer func() {
			mu.Lock()
			missingTot = false
			mu.Unlock()
		}()
		err := h.adminRedeemCodeStats(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes/stats?site_key="+siteKey, nil), owner)
		assertProblemStatus(t, err, http.StatusBadGateway, "invalid_upstream")
	})
}

func TestNormalizeGrantAmountsAndIssueAuthGuards(t *testing.T) {
	got, ok := normalizeGrantAmounts([]int64{500, 100, 500, 1000})
	if !ok || len(got) != 3 || got[0] != 100 || got[1] != 500 || got[2] != 1000 {
		t.Fatalf("unexpected normalized amounts: %v ok=%v", got, ok)
	}
	for _, bad := range [][]int64{{0}, {-1}, {maxRedeemIssueCents + 1}, make([]int64, maxGrantAmounts+1)} {
		if _, ok := normalizeGrantAmounts(bad); ok {
			t.Fatalf("expected invalid grant amounts for %v", bad)
		}
	}

	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			if strings.Contains(query, `"sites"`) {
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == "site-alpha" {
					return []string{site.FieldID}, [][]any{{int64(1)}}, nil
				}
			}
			return []string{site.FieldID}, nil, nil
		},
	}))
	h := &handler{s: &core.Server{Database: db}}
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
	}}
	issuer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: 1}},
	}}

	// Viewer cannot issue redeem codes (403 not_allowed).
	req := httptest.NewRequest(http.MethodPost, "/api/issues?site_key=site-alpha", strings.NewReader(`{"operation_id":"op_12345678","kind":"balance","amount_cents":100}`))
	req.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.createIssue(httptest.NewRecorder(), req, viewer), http.StatusForbidden, "not_allowed")

	// Issuer cannot manage grants or resolve issues (403 not_allowed).
	reqGrant := httptest.NewRequest(http.MethodGet, "/api/admin/grants/2", nil)
	reqGrant.SetPathValue("user", "2")
	assertProblemStatus(t, h.getOperatorGrant(httptest.NewRecorder(), reqGrant, issuer), http.StatusForbidden, "not_allowed")

	reqResolve := httptest.NewRequest(http.MethodPost, "/api/admin/issues/op_12345678/resolve", strings.NewReader(`{"code_id":null}`))
	reqResolve.Header.Set("Content-Type", "application/json")
	reqResolve.SetPathValue("operation", "op_12345678")
	assertProblemStatus(t, h.resolveIssue(httptest.NewRecorder(), reqResolve, issuer), http.StatusForbidden, "not_allowed")
}
