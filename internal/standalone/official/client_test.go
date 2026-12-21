package official

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
)

func assertProblem(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus || prob.Code != wantCode {
		t.Fatalf("got (%d, %q), want (%d, %q)", prob.Status, prob.Code, wantStatus, wantCode)
	}
}

func TestNewClientLoopbackOnly(t *testing.T) {
	for _, bad := range []string{
		"",
		"https://official.example.com",
		"http://10.0.0.1:8080",
		"http://192.168.1.10:8080",
		"ftp://127.0.0.1:8080",
		"http://user:pass@127.0.0.1:8080",
		"http://127.0.0.1:8080/api",
		"http://127.0.0.1:8080?x=1",
		"http://127.0.0.1:8080#frag",
	} {
		if _, err := NewClient(bad); err == nil {
			t.Errorf("expected non-loopback/invalid URL %q to be rejected", bad)
		}
	}
	for _, ok := range []string{
		"http://127.0.0.1:8080",
		"http://127.0.0.1:8080/",
		"http://localhost:8080",
		"https://[::1]:8443",
	} {
		c, err := NewClient(ok)
		if err != nil {
			t.Errorf("expected loopback URL %q to succeed, got %v", ok, err)
			continue
		}
		if strings.HasSuffix(c.BaseURL(), "/") {
			t.Errorf("expected normalized base URL without trailing slash, got %q", c.BaseURL())
		}
	}
}

func TestTokenPairRefusesSerializationAndRedacts(t *testing.T) {
	p := TokenPair{AccessToken: "secret-at", RefreshToken: "secret-rt", ExpiresIn: 3600}
	if strings.Contains(p.String(), "secret") || strings.Contains(fmt.Sprintf("%#v", p), "secret") {
		t.Fatal("TokenPair leaked secret in String/GoString")
	}
	if _, err := json.Marshal(p); err == nil {
		t.Fatal("expected TokenPair.MarshalJSON to refuse serialization")
	}
}

func TestClientRefreshAndTOTP(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			var body struct {
				RefreshToken string `json:"refresh_token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.RefreshToken {
			case "good-rt":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"access_token":  "new-at",
						"refresh_token": "new-rt",
						"expires_in":    86400,
						"token_type":    "Bearer",
					},
				})
			case "bad-rt":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":400,"message":"raw-secret-db-detail"}`))
			case "empty-at":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"refresh_token": "x"}})
			default:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"jwt expired leak"}`))
			}
		case "/api/v1/user/totp/status":
			if gotAuth == "Bearer expired" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"expired"}`))
				return
			}
			if gotAuth == "Bearer err500" {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`panic stack trace secret`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"enabled": true, "feature_enabled": true},
			})
		case "/api/v1/user/totp/step-up":
			var body struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Code == "123456" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"verified": true, "expires_in": 900}})
				return
			}
			if body.Code == "999999" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"verified": false, "expires_in": 0}})
				return
			}
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"invalid totp secret detail"}`))
		case "/redirect":
			http.Redirect(w, r, "http://127.0.0.1:9999/evil", http.StatusFound)
		case "/huge":
			_, _ = w.Write([]byte(`{"code":0,"data":"` + strings.Repeat("a", 2048) + `"}`))
		case "/nonzero":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 1001, "message": "raw err"})
		case "/trailing":
			_, _ = w.Write([]byte(`{"code":0,"data":{}}{}`))
		case "/slow":
			time.Sleep(150 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, WithMaxResponseBytes(512), WithTimeout(80*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	pair, err := c.RefreshTokens(ctx, "good-rt")
	if err != nil || pair.AccessToken != "new-at" || pair.RefreshToken != "new-rt" || pair.ExpiresIn != 86400 {
		t.Fatalf("unexpected refresh result: pair=%+v err=%v", pair, err)
	}
	_, err = c.RefreshTokens(ctx, "")
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
	_, err = c.RefreshTokens(ctx, "bad-rt")
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
	if strings.Contains(err.Error(), "raw-secret") {
		t.Fatalf("raw upstream message leaked: %v", err)
	}
	_, err = c.RefreshTokens(ctx, "empty-at")
	assertProblem(t, err, http.StatusBadGateway, "invalid_upstream")

	st, err := c.GetTOTPStatus(ctx, "ok-jwt")
	if err != nil || !st.Enabled || !st.FeatureEnabled {
		t.Fatalf("unexpected totp status: %+v err=%v", st, err)
	}
	if gotAuth != "Bearer ok-jwt" {
		t.Fatalf("expected bearer header, got %q", gotAuth)
	}
	_, err = c.GetTOTPStatus(ctx, "expired")
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
	_, err = c.GetTOTPStatus(ctx, "err500")
	assertProblem(t, err, http.StatusBadGateway, "upstream_unavailable")

	res, err := c.VerifyTOTPStepUp(ctx, "ok-jwt", "123456")
	if err != nil || !res.Verified {
		t.Fatalf("unexpected step-up result: %+v err=%v", res, err)
	}
	_, err = c.VerifyTOTPStepUp(ctx, "ok-jwt", "bad")
	assertProblem(t, err, http.StatusForbidden, "totp_required")
	_, err = c.VerifyTOTPStepUp(ctx, "ok-jwt", "999999")
	assertProblem(t, err, http.StatusForbidden, "totp_required")
	_, err = c.VerifyTOTPStepUp(ctx, "ok-jwt", "000000")
	assertProblem(t, err, http.StatusForbidden, "not_allowed")

	// Safety guards: redirect, oversized, non-zero code, trailing JSON, timeout, bad paths.
	assertProblem(t, c.DoJSON(ctx, http.MethodGet, "/redirect", "", nil, nil), http.StatusBadGateway, "invalid_upstream")
	assertProblem(t, c.DoJSON(ctx, http.MethodGet, "/huge", "", nil, nil), http.StatusBadGateway, "invalid_upstream")
	assertProblem(t, c.DoJSON(ctx, http.MethodGet, "/nonzero", "", nil, nil), http.StatusBadGateway, "invalid_upstream")
	assertProblem(t, c.DoJSON(ctx, http.MethodGet, "/trailing", "", nil, nil), http.StatusBadGateway, "invalid_upstream")
	assertProblem(t, c.DoJSON(ctx, http.MethodGet, "/slow", "", nil, nil), http.StatusGatewayTimeout, "upstream_unavailable")
	for _, badPath := range []string{"", "api/v1", "//evil.com/x", "/api/../secret", "/api/has space"} {
		assertProblem(t, c.DoJSON(ctx, http.MethodGet, badPath, "", nil, nil), http.StatusBadRequest, "invalid_input")
	}
}

func TestPluginCallsPropagateTraceHeaders(t *testing.T) {
	var seen []struct {
		path        string
		requestID   string
		traceparent string
		auth        string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, struct {
			path        string
			requestID   string
			traceparent string
			auth        string
		}{
			path:        r.URL.Path,
			requestID:   r.Header.Get("X-Request-ID"),
			traceparent: r.Header.Get("traceparent"),
			auth:        r.Header.Get("Authorization"),
		})
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/admin/plugins/upload" {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":9}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"url":"/api/v1/plugin-ui/abc/index.html"}}`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	traceID := "0123456789abcdef0123456789abcdef"
	ctx := platform.WithMeta(context.Background(), platform.CallMeta{Trace: traceID, Span: "0123456789abcdef"})

	if _, err := c.UploadPluginMultipart(ctx, "adm-jwt", "demo.s2plugin", []byte{'P', 'K', 0x03, 0x04, 0x00}); err != nil {
		t.Fatalf("UploadPluginMultipart: %v", err)
	}
	if _, err := c.CreatePluginUISession(ctx, "adm-jwt", "1"); err != nil {
		t.Fatalf("CreatePluginUISession: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("expected 2 upstream calls, got %d", len(seen))
	}
	for _, call := range seen {
		if call.auth != "Bearer adm-jwt" {
			t.Fatalf("%s: unexpected auth header %q", call.path, call.auth)
		}
		if call.requestID != traceID {
			t.Fatalf("%s: X-Request-ID=%q, want %q", call.path, call.requestID, traceID)
		}
		m := platform.SpanHex.FindStringSubmatch(call.traceparent)
		if len(m) != 3 || m[1] != traceID {
			t.Fatalf("%s: invalid traceparent %q for trace %q", call.path, call.traceparent, traceID)
		}
	}
}
