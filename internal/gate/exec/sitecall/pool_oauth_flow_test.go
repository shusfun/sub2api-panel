package sitecall

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"sub2api-panel/internal/fleetproto"
)

func TestOAuthClosedLoopAndCookieFlows(t *testing.T) {
	type capturedReq struct {
		method string
		path   string
		idem   string
		body   map[string]any
	}
	var mu sync.Mutex
	var reqs []capturedReq

	const secretAccess = "ya29.SECRET-ACCESS-TOKEN-XYZ"
	const secretRefresh = "1//SECRET-REFRESH-TOKEN-ABC"
	const secretID = "eyJ.SECRET-ID-TOKEN-123"
	const secretSessionKey = "sk-ant-sid01-SECRET-COOKIE"

	var failExchangeStatus int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		reqs = append(reqs, capturedReq{
			method: r.Method,
			path:   r.URL.Path,
			idem:   r.Header.Get("Idempotency-Key"),
			body:   body,
		})
		status := failExchangeStatus
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if status >= 400 && (strings.Contains(r.URL.Path, "exchange") || strings.Contains(r.URL.Path, "cookie-auth")) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"RAW_OAUTH_SECRET_` + secretAccess + `"}`))
			return
		}

		switch {
		case strings.Contains(r.URL.Path, "exchange-code") || strings.Contains(r.URL.Path, "exchange-setup-token-code") || strings.Contains(r.URL.Path, "cookie-auth"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"` + secretAccess + `","refresh_token":"` + secretRefresh + `","id_token":"` + secretID + `","token_type":"Bearer","expires_in":3600,"expires_at":1900000000,"email":"u@example.com","email_address":"c@example.com","org_uuid":"org-1","project_id":"proj-1","privacy_mode":"standard"}}`))
		case r.URL.Path == "/api/v1/admin/accounts" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":99,"name":"Created","platform":"openai","type":"oauth","status":"active","schedulable":true,"credentials":{"access_token":"` + secretAccess + `"}}}`))
		case strings.HasSuffix(r.URL.Path, "/apply-oauth-credentials") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":7,"name":"Reauthed","platform":"anthropic","type":"oauth","status":"active","schedulable":true}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v1/admin/accounts/") && r.Method == http.MethodPut:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":7,"name":"Updated","platform":"openai","type":"oauth","status":"active","schedulable":true}}`))
		case r.URL.Path == "/api/v1/admin/accounts/batch" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"success":1,"failed":0,"results":[{"name":"A1","id":11,"success":true}]}}`))
		case r.URL.Path == "/api/v1/admin/proxies/data" && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"data":{"exported_at":"2026-01-01T00:00:00Z","proxies":[{"name":"P1","protocol":"socks5","host":"1.2.3.4","port":1080,"password":"PROXY_SECRET_PWD","status":"active"}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, logBuf := newTestClient(t, srv.URL, "local-admin-key", DefaultRegistry())

	cases := []struct {
		name           string
		endpointID     string
		payload        map[string]any
		wantExchange   string
		wantPersist    string
		wantPersistMet string
		checkCookie    bool
	}{
		{
			name:           "openai create",
			endpointID:     "pool.oauth.complete.openai",
			payload:        map[string]any{"session_id": "s1", "state": "st1", "code": "c1", "name": "OAI-1", "group_ids": []int{2}},
			wantExchange:   "/api/v1/admin/openai/exchange-code",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "openai reauth uses PUT",
			endpointID:     "pool.oauth.complete.openai",
			payload:        map[string]any{"session_id": "s1", "state": "st1", "code": "c1", "account_id": 7},
			wantExchange:   "/api/v1/admin/openai/exchange-code",
			wantPersist:    "/api/v1/admin/accounts/7",
			wantPersistMet: http.MethodPut,
		},
		{
			name:           "anthropic create",
			endpointID:     "pool.oauth.complete.anthropic",
			payload:        map[string]any{"session_id": "s2", "code": "c2", "name": "Claude-1"},
			wantExchange:   "/api/v1/admin/accounts/exchange-code",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "anthropic reauth uses apply-oauth-credentials",
			endpointID:     "pool.oauth.complete.anthropic",
			payload:        map[string]any{"session_id": "s2", "code": "c2", "account_id": 7},
			wantExchange:   "/api/v1/admin/accounts/exchange-code",
			wantPersist:    "/api/v1/admin/accounts/7/apply-oauth-credentials",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "anthropic setup-token create",
			endpointID:     "pool.oauth.complete.anthropic_setup",
			payload:        map[string]any{"session_id": "s3", "code": "c3", "name": "Claude-Setup"},
			wantExchange:   "/api/v1/admin/accounts/exchange-setup-token-code",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "gemini create",
			endpointID:     "pool.oauth.complete.gemini",
			payload:        map[string]any{"session_id": "s4", "state": "st4", "code": "c4", "name": "Gem-1", "oauth_type": "code_assist"},
			wantExchange:   "/api/v1/admin/gemini/oauth/exchange-code",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "antigravity create",
			endpointID:     "pool.oauth.complete.antigravity",
			payload:        map[string]any{"session_id": "s5", "state": "st5", "code": "c5", "name": "AG-1"},
			wantExchange:   "/api/v1/admin/antigravity/oauth/exchange-code",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "grok create",
			endpointID:     "pool.oauth.complete.grok",
			payload:        map[string]any{"session_id": "s6", "code": "c6", "name": "Grok-1"},
			wantExchange:   "/api/v1/admin/grok/oauth/exchange-code",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
		},
		{
			name:           "cookie auth anthropic",
			endpointID:     "pool.oauth.cookie_auth.anthropic",
			payload:        map[string]any{"session_key": secretSessionKey, "name": "Cookie-1"},
			wantExchange:   "/api/v1/admin/accounts/cookie-auth",
			wantPersist:    "/api/v1/admin/accounts",
			wantPersistMet: http.MethodPost,
			checkCookie:    true,
		},
		{
			name:           "cookie auth setup-token",
			endpointID:     "pool.oauth.cookie_auth.anthropic_setup",
			payload:        map[string]any{"session_key": secretSessionKey, "account_id": 7},
			wantExchange:   "/api/v1/admin/accounts/setup-token-cookie-auth",
			wantPersist:    "/api/v1/admin/accounts/7/apply-oauth-credentials",
			wantPersistMet: http.MethodPost,
			checkCookie:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			reqs = nil
			failExchangeStatus = 0
			mu.Unlock()

			bodyRaw, _ := json.Marshal(tc.payload)
			rawParams, _ := json.Marshal(fleetproto.SiteCallParams{
				EndpointID: tc.endpointID,
				Body:       bodyRaw,
			})
			res, err := client.ExecuteMutate(context.Background(), fleetproto.CommandEnvelope{
				Kind:    fleetproto.CommandSiteMutate,
				OpID:    "op_oauth_test_1234",
				Payload: rawParams,
			})
			if err != nil {
				t.Fatalf("ExecuteMutate failed: %v", err)
			}
			if len(res) == 0 {
				t.Fatal("expected non-empty account result")
			}
			mu.Lock()
			got := append([]capturedReq(nil), reqs...)
			mu.Unlock()
			if len(got) != 2 {
				t.Fatalf("expected 2 local calls (exchange + persist), got %d: %+v", len(got), got)
			}
			if got[0].path != tc.wantExchange {
				t.Fatalf("exchange path = %q, want %q", got[0].path, tc.wantExchange)
			}
			if tc.checkCookie && got[0].body["code"] != secretSessionKey {
				t.Fatalf("cookie auth must map session_key to official 'code' field, got %+v", got[0].body)
			}
			if got[1].path != tc.wantPersist || got[1].method != tc.wantPersistMet {
				t.Fatalf("persist call = %s %s, want %s %s", got[1].method, got[1].path, tc.wantPersistMet, tc.wantPersist)
			}
		})
	}

	// Missing required state for openai/gemini/antigravity fails closed without hitting official API.
	for _, epID := range []string{"pool.oauth.complete.openai", "pool.oauth.complete.gemini", "pool.oauth.complete.antigravity"} {
		mu.Lock()
		reqs = nil
		mu.Unlock()
		rawParams, _ := json.Marshal(fleetproto.SiteCallParams{
			EndpointID: epID,
			Body:       json.RawMessage(`{"session_id":"s1","code":"c1","name":"MissingState"}`),
		})
		_, err := client.ExecuteMutate(context.Background(), fleetproto.CommandEnvelope{
			Kind:    fleetproto.CommandSiteMutate,
			OpID:    "op_missing_state_1",
			Payload: rawParams,
		})
		var se *Error
		if !errors.As(err, &se) || se.Code != ErrCodeInvalidBody {
			t.Fatalf("%s missing state: want %s, got %v", epID, ErrCodeInvalidBody, err)
		}
		if len(reqs) != 0 {
			t.Fatalf("%s missing state must not call official API", epID)
		}
	}

	// Exchange error must map to controlled code and NEVER leak raw response/token into error or Gate logs.
	mu.Lock()
	failExchangeStatus = http.StatusBadRequest
	mu.Unlock()
	logBuf.Reset()
	rawParams, _ := json.Marshal(fleetproto.SiteCallParams{
		EndpointID: "pool.oauth.complete.openai",
		Body:       json.RawMessage(`{"session_id":"s1","state":"st1","code":"c1","name":"FailOAI"}`),
	})
	_, err := client.ExecuteMutate(context.Background(), fleetproto.CommandEnvelope{
		Kind:    fleetproto.CommandSiteMutate,
		OpID:    "op_fail_exchange_1",
		Payload: rawParams,
	})
	var se *Error
	if !errors.As(err, &se) || se.Code != ErrCodeBadRequest {
		t.Fatalf("expected %s, got %v", ErrCodeBadRequest, err)
	}
	if strings.Contains(err.Error(), secretAccess) || strings.Contains(logBuf.String(), secretAccess) {
		t.Fatalf("upstream token leaked into error or Gate log! err=%q log=%q", err.Error(), logBuf.String())
	}

	// pool.account.batch_create forwards Idempotency-Key matching cmd.OpID.
	mu.Lock()
	reqs = nil
	failExchangeStatus = 0
	mu.Unlock()
	batchParams, _ := json.Marshal(fleetproto.SiteCallParams{
		EndpointID: "pool.account.batch_create",
		Body:       json.RawMessage(`{"accounts":[{"name":"A1","platform":"openai","type":"apikey","credentials":{"api_key":"sk-1"}}]}`),
	})
	if _, err := client.ExecuteMutate(context.Background(), fleetproto.CommandEnvelope{
		Kind:    fleetproto.CommandSiteMutate,
		OpID:    "op_batch_idem_9999",
		Payload: batchParams,
	}); err != nil {
		t.Fatalf("batch_create failed: %v", err)
	}
	if len(reqs) != 1 || reqs[0].idem != "op_batch_idem_9999" {
		t.Fatalf("expected Idempotency-Key=op_batch_idem_9999, got %+v", reqs)
	}
}
