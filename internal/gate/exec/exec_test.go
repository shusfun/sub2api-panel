package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/platform"
)

const testAdminKey = "adm_local_only_secret_9876543210"

func newTestRegistry(t *testing.T, handler http.Handler, pubHTTP *http.Client, pubDial *platform.PublicDialer) (*gate.ExecutorRegistry, *bytes.Buffer, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	reg := gate.NewExecutorRegistry()
	Register(reg, Deps{
		OfficialBaseURL:  srv.URL,
		AdminKey:         testAdminKey,
		OfficialClient:   srv.Client(),
		PublicHTTPClient: pubHTTP,
		PublicDialer:     pubDial,
		Logger:           logger,
	})
	return reg, &logBuf, srv
}

func runCmd(t *testing.T, reg *gate.ExecutorRegistry, kind fleetproto.CommandKind, opID string, payload any) (json.RawMessage, error) {
	t.Helper()
	fn, ok := reg.Get(kind)
	if !ok {
		t.Fatalf("missing executor for %s", kind)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return fn(context.Background(), fleetproto.CommandEnvelope{
		CommandID: "cmd_test_00000001",
		OpID:      opID,
		Kind:      kind,
		Version:   1,
		Payload:   raw,
	})
}

func writeEnvelope(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
}

func TestAccountActionAndProbeSync(t *testing.T) {
	var createCalls, updateCalls, probeCalls, deleteCalls atomic.Int32
	var mu sync.Mutex
	var lastUpdateBody map[string]any
	var lastAdminHeader string

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/admin/accounts", func(w http.ResponseWriter, r *http.Request) {
		createCalls.Add(1)
		mu.Lock()
		lastAdminHeader = r.Header.Get("X-API-Key")
		mu.Unlock()
		writeEnvelope(w, 201, map[string]any{
			"id": 10, "name": "relay-1", "platform": "anthropic", "type": "apikey",
			"status": "active", "schedulable": true, "priority": 5, "concurrency": 10,
			"rate_multiplier": 1.25, "credentials": map[string]any{"api_key": "sk-upstream-secret"},
		})
	})
	mux.HandleFunc("GET /api/v1/admin/accounts/10", func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, 200, map[string]any{
			"id":          10,
			"credentials": map[string]any{"api_key": "sk-existing", "base_url": "https://up.example.com"},
			"extra":       map[string]any{"keep": true},
		})
	})
	mux.HandleFunc("PUT /api/v1/admin/accounts/10", func(w http.ResponseWriter, r *http.Request) {
		updateCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		lastUpdateBody = body
		mu.Unlock()
		writeEnvelope(w, 200, map[string]any{
			"id": 10, "name": "relay-1", "platform": "anthropic", "type": "apikey",
			"status": "active", "schedulable": true, "rate_multiplier": 1.5,
		})
	})
	mux.HandleFunc("POST /api/v1/admin/accounts/10/schedulable", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Schedulable bool `json:"schedulable"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeEnvelope(w, 200, map[string]any{"id": 10, "schedulable": body.Schedulable})
	})
	mux.HandleFunc("DELETE /api/v1/admin/accounts/10", func(w http.ResponseWriter, r *http.Request) {
		deleteCalls.Add(1)
		writeEnvelope(w, 200, map[string]any{})
	})
	mux.HandleFunc("POST /api/v1/admin/accounts/10/test", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprint(w, "data: {\"type\":\"test_start\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"test_complete\",\"success\":true}\n\n")
	})
	mux.HandleFunc("POST /api/v1/admin/accounts/10/models/sync-upstream", func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, 200, map[string]any{"models": []string{"claude-sonnet-4", "claude-opus-4"}})
	})
	mux.HandleFunc("POST /api/v1/admin/accounts/10/upstream-billing-probe", func(w http.ResponseWriter, r *http.Request) {
		probeCalls.Add(1)
		writeEnvelope(w, 200, map[string]any{
			"account_id": 10,
			"snapshot": map[string]any{
				"status":                 "ok",
				"http_status":            200,
				"synced_rate_multiplier": 1.35,
				"data": map[string]any{
					"resolved_rate_multiplier":  1.35,
					"effective_rate_multiplier": 1.62,
				},
			},
		})
	})
	mux.HandleFunc("DELETE /api/v1/admin/accounts/999", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"code":404,"message":"raw db error key=%s"}`, testAdminKey)
	})
	mux.HandleFunc("POST /api/v1/admin/accounts/998/models/sync-upstream", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"code":500,"message":"secret stack trace"}`)
	})

	reg, logs, _ := newTestRegistry(t, mux, nil, nil)

	// Create succeeds, sends admin key header, never echoes credentials, idempotent on replay.
	rate := int64(1_250_000)
	createPayload := map[string]any{
		"action": "create",
		"patch": map[string]any{
			"name":                   "relay-1",
			"platform":               "anthropic",
			"type":                   "apikey",
			"credentials":            map[string]any{"api_key": "sk-upstream-secret"},
			"rate_multiplier_micros": rate,
		},
	}
	res, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-create-1", createPayload)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if strings.Contains(string(res), "sk-upstream-secret") || strings.Contains(string(res), testAdminKey) {
		t.Fatalf("account create result leaked credential: %s", string(res))
	}
	if lastAdminHeader != testAdminKey {
		t.Fatalf("expected X-API-Key header sent to local official")
	}
	// Duplicate op_id does not re-call upstream.
	if _, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-create-1", createPayload); err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
	if createCalls.Load() != 1 {
		t.Fatalf("expected 1 create call, got %d", createCalls.Load())
	}

	// Update merges credentials while keeping existing secret when patch sends blank api_key.
	if _, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-upd-1", map[string]any{
		"action":     "update",
		"account_id": 10,
		"patch": map[string]any{
			"credentials": map[string]any{"api_key": "   ", "base_url": "https://new.example.com"},
			"extra":       map[string]any{"note": "ok"},
		},
	}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	mu.Lock()
	creds, _ := lastUpdateBody["credentials"].(map[string]any)
	mu.Unlock()
	if creds["api_key"] != "sk-existing" || creds["base_url"] != "https://new.example.com" {
		t.Fatalf("credential merge failed: %+v", creds)
	}

	// Enable, disable, test (SSE), sync_models, delete.
	if _, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-en-1", map[string]any{"action": "enable", "account_id": 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-dis-1", map[string]any{"action": "disable", "account_id": 10}); err != nil {
		t.Fatal(err)
	}
	testRes, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-test-1", map[string]any{"action": "test", "account_id": 10, "model_id": "claude-sonnet-4"})
	if err != nil || !strings.Contains(string(testRes), `"passed":true`) {
		t.Fatalf("account test failed: res=%s err=%v", string(testRes), err)
	}
	syncRes, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-sync-1", map[string]any{"action": "sync_models", "account_id": 10})
	if err != nil || !strings.Contains(string(syncRes), "claude-opus-4") {
		t.Fatalf("sync_models failed: res=%s err=%v", string(syncRes), err)
	}
	if _, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-del-1", map[string]any{"action": "delete", "account_id": 10}); err != nil {
		t.Fatal(err)
	}
	if deleteCalls.Load() != 1 {
		t.Fatalf("expected 1 delete call")
	}

	// Unknown field rejected.
	if _, err := runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-bad-1", map[string]any{"action": "delete", "account_id": 10, "unexpected": true}); err == nil {
		t.Fatal("expected unknown field rejected")
	}

	// 404 and 500 map to controlled codes without leaking raw upstream text or admin key.
	var ce *fleetproto.CommandError
	_, err = runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-404-1", map[string]any{"action": "delete", "account_id": 999})
	if !errors.As(err, &ce) || ce.Code != errCodeNotFound || strings.Contains(ce.Message, "raw db") || strings.Contains(ce.Message, testAdminKey) {
		t.Fatalf("unexpected 404 mapping: %+v", err)
	}
	_, err = runCmd(t, reg, fleetproto.CommandAccountAction, "op-acc-500-1", map[string]any{"action": "sync_models", "account_id": 998})
	if !errors.As(err, &ce) || ce.Code != errCodeServerError || !ce.Retryable || strings.Contains(ce.Message, "stack trace") {
		t.Fatalf("unexpected 500 mapping: %+v", err)
	}

	// account.probe_sync toggles rate sync and returns exact micros.
	probeRes, err := runCmd(t, reg, fleetproto.CommandAccountProbeSync, "op-probe-1", map[string]any{
		"account_id":       10,
		"enable_rate_sync": true,
	})
	if err != nil {
		t.Fatalf("probe_sync failed: %v", err)
	}
	var pr accountProbeSyncResult
	_ = json.Unmarshal(probeRes, &pr)
	if pr.ProbeStatus != "ok" || pr.SyncedRateMicros == nil || *pr.SyncedRateMicros != 1_350_000 ||
		pr.EffectiveRateMicros == nil || *pr.EffectiveRateMicros != 1_620_000 || probeCalls.Load() != 1 {
		t.Fatalf("unexpected probe_sync result: %+v", pr)
	}
	if strings.Contains(logs.String(), testAdminKey) {
		t.Fatalf("admin key leaked into logs: %s", logs.String())
	}
}

func TestUserActionAndRedeemIssueOneTimeSecretsAndExactCents(t *testing.T) {
	const issuedKey = "sk-custom-onetime-plaintext-999999"
	const issuedCode = "RDM-ONETIME-PLAINTEXT-888888"

	var keyCalls, redeemCalls atomic.Int32
	var gotBalanceRaw string
	var gotRedeemRaw string

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/admin/users/42/balance", func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]json.Number
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		_ = dec.Decode(&raw)
		gotBalanceRaw = raw["balance"].String()
		writeEnvelope(w, 200, map[string]any{"id": 42, "status": "active", "balance": 125.5})
	})
	mux.HandleFunc("PUT /api/v1/admin/users/42", func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, 200, map[string]any{"id": 42, "status": "disabled"})
	})
	mux.HandleFunc("POST /api/v1/admin/users/42/platform-quotas/reset", func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, 200, map[string]any{"id": 42})
	})
	mux.HandleFunc("POST /api/v1/admin/users/42/api-keys", func(w http.ResponseWriter, r *http.Request) {
		keyCalls.Add(1)
		writeEnvelope(w, 201, map[string]any{
			"id": 77, "name": "ci-key", "key": issuedKey, "group_id": 3, "status": "active",
		})
	})
	mux.HandleFunc("GET /api/v1/settings/public", func(w http.ResponseWriter, r *http.Request) {
		writeEnvelope(w, 200, map[string]any{"invitation_code_enabled": false})
	})
	mux.HandleFunc("POST /api/v1/admin/redeem-codes/generate", func(w http.ResponseWriter, r *http.Request) {
		n := redeemCalls.Add(1)
		var body struct {
			Type  string      `json:"type"`
			Value json.Number `json:"value"`
		}
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		_ = dec.Decode(&body)
		gotRedeemRaw = body.Value.String()
		retVal := json.Number("19.99")
		if n == 2 {
			// Simulate mismatch that float comparisons might mishandle.
			retVal = json.Number("19.995")
		}
		writeEnvelope(w, 201, []map[string]any{
			{"id": 500 + n, "code": issuedCode, "type": body.Type, "value": retVal},
		})
	})

	reg, logs, _ := newTestRegistry(t, mux, nil, nil)

	// adjust_balance sends exact decimal and returns micros.
	balRes, err := runCmd(t, reg, fleetproto.CommandUserAction, "op-user-bal-1", map[string]any{
		"action": "adjust_balance", "user_id": 42, "operation": "add", "amount_micros": 19_990_000,
	})
	if err != nil {
		t.Fatalf("adjust_balance failed: %v", err)
	}
	if gotBalanceRaw != "19.99" || !strings.Contains(string(balRes), `"balance_micros":125500000`) {
		t.Fatalf("unexpected balance result: raw=%s res=%s", gotBalanceRaw, string(balRes))
	}

	// disable, set_group_rate (clear with nil), reset_limits.
	if _, err := runCmd(t, reg, fleetproto.CommandUserAction, "op-user-dis-1", map[string]any{"action": "disable", "user_id": 42}); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, reg, fleetproto.CommandUserAction, "op-user-rate-1", map[string]any{"action": "set_group_rate", "user_id": 42, "group_id": 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, reg, fleetproto.CommandUserAction, "op-user-rst-1", map[string]any{"action": "reset_limits", "user_id": 42, "platform": "anthropic", "window": "daily"}); err != nil {
		t.Fatal(err)
	}

	// issue_key: plaintext appears ONLY in first result, NOT in replay, NOT in logs.
	issueKeyPayload := map[string]any{
		"action": "issue_key", "user_id": 42, "name": "ci-key", "group_id": 3, "custom_key": issuedKey,
	}
	firstKey, err := runCmd(t, reg, fleetproto.CommandUserAction, "op-user-key-1", issueKeyPayload)
	if err != nil || !strings.Contains(string(firstKey), issuedKey) {
		t.Fatalf("expected plaintext key in first result: res=%s err=%v", string(firstKey), err)
	}
	replayKey, err := runCmd(t, reg, fleetproto.CommandUserAction, "op-user-key-1", issueKeyPayload)
	if err != nil || strings.Contains(string(replayKey), issuedKey) || !strings.Contains(string(replayKey), `"replayed":true`) {
		t.Fatalf("plaintext key MUST NOT appear on replay: res=%s err=%v", string(replayKey), err)
	}
	if keyCalls.Load() != 1 {
		t.Fatalf("expected 1 key creation call, got %d", keyCalls.Load())
	}

	// redeem.issue balance: exact cents match, plaintext ONLY once, NOT in logs.
	firstRedeem, err := runCmd(t, reg, fleetproto.CommandRedeemIssue, "op-rdm-1", map[string]any{"kind": "balance", "amount_cents": 1999})
	if err != nil || gotRedeemRaw != "19.99" || !strings.Contains(string(firstRedeem), issuedCode) {
		t.Fatalf("expected plaintext redeem code once: raw=%s res=%s err=%v", gotRedeemRaw, string(firstRedeem), err)
	}
	replayRedeem, err := runCmd(t, reg, fleetproto.CommandRedeemIssue, "op-rdm-1", map[string]any{"kind": "balance", "amount_cents": 1999})
	if err != nil || strings.Contains(string(replayRedeem), issuedCode) || !strings.Contains(string(replayRedeem), `"replayed":true`) {
		t.Fatalf("plaintext redeem code MUST NOT appear on replay: res=%s err=%v", string(replayRedeem), err)
	}
	if redeemCalls.Load() != 1 {
		t.Fatalf("expected 1 redeem generate call, got %d", redeemCalls.Load())
	}

	// redeem.issue with sub-cent mismatch (19.995 != 19.99) rejected with code_mismatch.
	var ce *fleetproto.CommandError
	_, err = runCmd(t, reg, fleetproto.CommandRedeemIssue, "op-rdm-mismatch", map[string]any{"kind": "balance", "amount_cents": 1999})
	if !errors.As(err, &ce) || ce.Code != errCodeCodeMismatch {
		t.Fatalf("expected code_mismatch, got %+v", err)
	}

	// redeem.issue invitation rejected when disabled on site.
	_, err = runCmd(t, reg, fleetproto.CommandRedeemIssue, "op-rdm-inv", map[string]any{"kind": "invitation", "amount_cents": 0})
	if !errors.As(err, &ce) || ce.Code != errCodeNotAllowed {
		t.Fatalf("expected not_allowed for disabled invitation, got %+v", err)
	}

	// Verify neither plaintext Key, redeem code, nor admin key ever touched logs.
	logText := logs.String()
	for _, secret := range []string{issuedKey, issuedCode, testAdminKey} {
		if strings.Contains(logText, secret) {
			t.Fatalf("secret leaked in logs: %s", secret)
		}
	}
}

type fakeResolver struct {
	addrs []netip.Addr
	err   error
}

func (f fakeResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return f.addrs, f.err
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSiteHealthCheckAndExitProbe(t *testing.T) {
	var healthStatus atomic.Int32
	healthStatus.Store(http.StatusOK)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(healthStatus.Load()))
	})

	// Test DNS rebinding rejection using fake private resolver (no custom HTTP client).
	privDial := &platform.PublicDialer{
		Resolver: fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("10.0.0.5")}},
		Dialer:   &net.Dialer{},
	}
	regPriv, _, _ := newTestRegistry(t, mux, nil, privDial)

	// Local health check succeeds then reflects unhealthy.
	hr1, err := runCmd(t, regPriv, fleetproto.CommandSiteHealthCheck, "op-hlth-1", map[string]any{})
	if err != nil || !strings.Contains(string(hr1), `"status":"healthy"`) {
		t.Fatalf("expected healthy, got res=%s err=%v", string(hr1), err)
	}
	healthStatus.Store(http.StatusServiceUnavailable)
	hr2, err := runCmd(t, regPriv, fleetproto.CommandSiteHealthCheck, "op-hlth-2", map[string]any{})
	if err != nil || !strings.Contains(string(hr2), `"status":"unhealthy"`) {
		t.Fatalf("expected unhealthy, got res=%s err=%v", string(hr2), err)
	}

	// Literal loopback / private URLs rejected before dialing.
	var ce *fleetproto.CommandError
	for _, badURL := range []string{"http://127.0.0.1:8080", "http://localhost:9000", "http://192.168.1.1"} {
		_, err := runCmd(t, regPriv, fleetproto.CommandExitProbe, "op-exit-bad-"+badURL, map[string]any{"url": badURL})
		if !errors.As(err, &ce) || ce.Code != errCodeInvalidInput {
			t.Fatalf("expected invalid_input for %s, got %+v", badURL, err)
		}
	}

	// Hostname resolving to private IP rejected (DNS rebinding guard).
	_, err = runCmd(t, regPriv, fleetproto.CommandExitProbe, "op-exit-rebind", map[string]any{"url": "https://rebind.example.com"})
	if !errors.As(err, &ce) || ce.Code != errCodeInvalidInput {
		t.Fatalf("expected invalid_input for private DNS resolution, got %+v", err)
	}

	// Successful public probe with HEAD -> 405 -> GET fallback.
	var methods []string
	mockPub := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			methods = append(methods, r.Method)
			rec := httptest.NewRecorder()
			if r.Method == http.MethodHead {
				rec.WriteHeader(http.StatusMethodNotAllowed)
			} else {
				rec.WriteHeader(http.StatusOK)
			}
			return rec.Result(), nil
		}),
	}
	regPub, _, _ := newTestRegistry(t, mux, mockPub, nil)
	pr, err := runCmd(t, regPub, fleetproto.CommandExitProbe, "op-exit-ok-1", map[string]any{"url": "https://api.example.com/v1/models"})
	if err != nil || !strings.Contains(string(pr), `"reachable":true`) || !strings.Contains(string(pr), `"status_code":200`) {
		t.Fatalf("expected reachable probe, got res=%s err=%v", string(pr), err)
	}
	if len(methods) != 2 || methods[0] != http.MethodHead || methods[1] != http.MethodGet {
		t.Fatalf("expected HEAD then GET fallback, got %v", methods)
	}
}
