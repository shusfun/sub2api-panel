package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

type fakeKV struct {
	mu      sync.Mutex
	data    map[string]string
	counts  map[string]int64
	lastKey string
	failGet bool
	failInc bool
}

func newFakeKV() *fakeKV {
	return &fakeKV{
		data:   map[string]string{},
		counts: map[string]int64{},
	}
}

func (k *fakeKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.data[key]
	return v, ok, nil
}

func (k *fakeKV) Set(_ context.Context, key, val string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.lastKey = key
	k.data[key] = val
	return nil
}

func (k *fakeKV) SetNX(_ context.Context, key, val string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, exists := k.data[key]; exists {
		return false, nil
	}
	k.data[key] = val
	return true, nil
}

func (k *fakeKV) SetXX(_ context.Context, key, val string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, exists := k.data[key]; !exists {
		return false, nil
	}
	k.data[key] = val
	return true, nil
}

func (k *fakeKV) GetDel(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failGet {
		return "", false, errors.New("redis down")
	}
	v, ok := k.data[key]
	delete(k.data, key)
	return v, ok, nil
}

func (k *fakeKV) Del(_ context.Context, keys ...string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, key := range keys {
		delete(k.data, key)
	}
	return nil
}

func (k *fakeKV) IncrWindow(_ context.Context, key string, _ time.Duration) (int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failInc {
		return 0, errors.New("redis down")
	}
	k.counts[key]++
	return k.counts[key], nil
}

func (k *fakeKV) Ping(context.Context) error { return nil }
func (k *fakeKV) Close() error               { return nil }

type testEnv struct {
	origin     string
	srv        *core.Server
	mux        *http.ServeMux
	kv         *fakeKV
	official   *httptest.Server
	now        time.Time
	logBuf     *bytes.Buffer
	origLogger *slog.Logger
}

func newTestEnv(t *testing.T, origin string, officialHandler http.HandlerFunc) *testEnv {
	t.Helper()
	var logBuf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(orig) })

	off := httptest.NewServer(officialHandler)
	t.Cleanup(off.Close)

	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	env := &testEnv{
		origin:     origin,
		official:   off,
		now:        now,
		logBuf:     &logBuf,
		origLogger: orig,
	}
	oc, err := official.NewClient(off.URL, official.WithNow(func() time.Time { return env.now }))
	if err != nil {
		t.Fatal(err)
	}
	kv := newFakeKV()
	box := platform.NewSecretBox("standalone-auth-unit-test-secret-32b!")
	mgr := standalone.NewSessionManager(nil, box, oc)
	srv := &core.Server{
		Role:               core.DeployRoleStandalone,
		Origin:             origin,
		Official:           off.URL,
		OfficialClient:     oc,
		StandaloneSessions: mgr,
		SecretBox:          box,
		KV:                 kv,
	}
	srv.SetStandaloneSiteKey("site-alpha")
	mux := http.NewServeMux()
	env.srv = srv
	env.mux = mux
	env.kv = kv
	RegisterRoutes(mux, srv, Options{
		KV:    kv,
		NowFn: func() time.Time { return env.now },
	})
	return env
}

func (e *testEnv) doJSON(method, path string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "203.0.113.10:12345"
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", e.origin)
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rr := httptest.NewRecorder()
	e.mux.ServeHTTP(rr, req)
	return rr
}

func assertNoSecretLeak(t *testing.T, body, logs string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(body, s) {
			t.Fatalf("secret %q leaked in HTTP response body: %s", s, body)
		}
		if strings.Contains(logs, s) {
			t.Fatalf("secret %q leaked in logs: %s", s, logs)
		}
	}
}

func findSessionCookie(rr *httptest.ResponseRecorder) *http.Cookie {
	for _, ck := range rr.Result().Cookies() {
		if ck.Name == standalone.CookieName {
			return ck
		}
	}
	return nil
}

func TestConfigMappingCacheAndFailClosed(t *testing.T) {
	var hits atomic.Int32
	var fail atomic.Bool
	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/settings/public" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		hits.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":500,"message":"internal db secret"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"site_name":                      "Demo Site",
				"site_subtitle":                  "Gateway",
				"registration_enabled":           true,
				"email_verify_enabled":           true,
				"invitation_code_enabled":        false,
				"promo_code_enabled":             true,
				"password_reset_enabled":         true,
				"totp_enabled":                   true,
				"passkey_enabled":                true,
				"turnstile_enabled":              true,
				"turnstile_site_key":             "0xTurnstileKey",
				"github_oauth_enabled":           true,
				"linuxdo_oauth_enabled":          true,
				"oidc_oauth_enabled":             false,
				"oidc_oauth_provider_name":       "Corp SSO",
				"payment_enabled":                true,
				"payment_balance_disabled":       false,
				"subscription_enabled":           true,
				"purchase_subscription_enabled":  true,
				"purchase_subscription_url":      "https://pay.example.test",
				"affiliate_enabled":              true,
				"available_channels_enabled":     true,
				"model_plaza_enabled":            true,
				"model_plaza_require_auth":       false,
				"channel_monitor_enabled":        true,
				"channel_monitor_mode":           "public",
				"mcp_enabled":                    true,
				"allow_user_view_error_requests": false,
				"api_base_url":                   "https://api.example.test",
				"custom_menu_items": []map[string]any{
					{"id": "faq", "label": "FAQ", "url": "https://docs.example.test/faq", "page_slug": "faq", "visibility": "user", "sort_order": 1},
					{"id": "adm", "label": "AdminOnly", "url": "https://docs.example.test/admin", "page_slug": "adm", "visibility": "admin", "sort_order": 2},
				},
			},
		})
	})

	rr1 := env.doJSON(http.MethodGet, "/api/config", nil, nil, "")
	if rr1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr1.Code, rr1.Body.String())
	}
	var cfg StandaloneConfigResponse
	if err := json.Unmarshal(rr1.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != "standalone" || cfg.SiteName != "Demo Site" || !cfg.PasskeyEnabled || !cfg.OAuth.GitHub || !cfg.Features.MCP || cfg.Captcha == nil || cfg.Captcha.Provider != "turnstile" {
		t.Fatalf("unexpected mapped config: %+v", cfg)
	}
	if len(cfg.CustomMenuItems) != 1 || cfg.CustomMenuItems[0].ID != "faq" {
		t.Fatalf("expected only user menu item, got %+v", cfg.CustomMenuItems)
	}

	// Second request inside TTL hits cache.
	_ = env.doJSON(http.MethodGet, "/api/config", nil, nil, "")
	if hits.Load() != 1 {
		t.Fatalf("expected config cache hit (1 upstream call), got %d", hits.Load())
	}

	// Advance past cache TTL and force failure -> still 200 with all switches false.
	env.now = env.now.Add(time.Minute)
	fail.Store(true)
	rr2 := env.doJSON(http.MethodGet, "/api/config", nil, nil, "")
	if rr2.Code != http.StatusOK {
		t.Fatalf("fail-closed config expected 200, got %d", rr2.Code)
	}
	var down StandaloneConfigResponse
	if err := json.Unmarshal(rr2.Body.Bytes(), &down); err != nil {
		t.Fatal(err)
	}
	if down.RegistrationEnabled || down.PasskeyEnabled || down.TOTPEnabled || down.OAuth.GitHub || down.Features.Payment || down.Captcha != nil {
		t.Fatalf("expected all switches false on official failure, got %+v", down)
	}
	assertNoSecretLeak(t, rr2.Body.String(), env.logBuf.String(), "internal db secret")
}

func TestLogin2FALogoutAndTokenRedaction(t *testing.T) {
	const (
		secretAT   = "official-jwt-access-secret-999"
		secretRT   = "official-jwt-refresh-secret-888"
		secretTemp = "official-temp-2fa-secret-777"
	)
	var revokedRT string
	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch req["email"] {
			case "admin@example.com":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"access_token":  secretAT,
						"refresh_token": secretRT,
						"expires_in":    3600,
						"token_type":    "Bearer",
						"user": map[string]any{
							"id": 1, "email": "admin@example.com", "username": "root", "role": "admin", "balance": 12.5,
						},
					},
				})
			case "2fa@example.com":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"requires_2fa":      true,
						"temp_token":        secretTemp,
						"user_email_masked": "2***@example.com",
					},
				})
			default:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":401,"reason":"INVALID_CREDENTIALS","message":"sql password hash mismatch secret"}`))
			}
		case "/api/v1/auth/login/2fa":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["temp_token"] != secretTemp || req["totp_code"] != "123456" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":401,"reason":"INVALID_TOTP_CODE","message":"bad totp detail"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token":  secretAT,
					"refresh_token": secretRT,
					"expires_in":    3600,
					"user":          map[string]any{"id": 2, "email": "2fa@example.com", "username": "alice", "role": "user", "balance": 3.25},
				},
			})
		case "/api/v1/user/totp/status":
			// Use Unix integer timestamp for enabled_at to verify compatibility.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"enabled": true, "enabled_at": 1766275200, "feature_enabled": true},
			})
		case "/api/v1/auth/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"id": 1, "email": "admin@example.com", "username": "root", "role": "admin", "balance": 12.5},
			})
		case "/api/v1/auth/logout":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			revokedRT = req["refresh_token"]
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"message": "ok"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// Bad credentials -> mapped code, no raw message.
	rrBad := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "bad@example.com", "password": "wrong"}, nil, "")
	if rrBad.Code != http.StatusUnauthorized || !strings.Contains(rrBad.Body.String(), `"invalid_credentials"`) {
		t.Fatalf("expected 401 invalid_credentials, got %d %s", rrBad.Code, rrBad.Body.String())
	}
	assertNoSecretLeak(t, rrBad.Body.String(), env.logBuf.String(), "sql password hash mismatch secret")

	// Direct admin login succeeds with Secure cookie and zero token leakage.
	rrLogin := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "admin@example.com", "password": "pw"}, nil, "")
	if rrLogin.Code != http.StatusOK {
		t.Fatalf("login expected 200, got %d %s", rrLogin.Code, rrLogin.Body.String())
	}
	ck := findSessionCookie(rrLogin)
	if ck == nil || !ck.HttpOnly || !ck.Secure {
		t.Fatalf("expected HttpOnly+Secure session cookie, got %+v", ck)
	}
	var sess StandaloneSessionResponse
	if err := json.Unmarshal(rrLogin.Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	if sess.OfficialRole != "admin" || sess.BalanceMicros != 12500000 || !sess.TOTPEnabled || !sess.StepUpEnabled {
		t.Fatalf("unexpected session payload: %+v", sess)
	}
	assertNoSecretLeak(t, rrLogin.Body.String(), env.logBuf.String(), secretAT, secretRT)

	// GET /api/session with cookie returns same authenticated shape.
	rrSess := env.doJSON(http.MethodGet, "/api/session", nil, ck, "")
	if rrSess.Code != http.StatusOK || !strings.Contains(rrSess.Body.String(), `"official_role":"admin"`) {
		t.Fatalf("expected 200 admin session, got %d %s", rrSess.Code, rrSess.Body.String())
	}
	assertNoSecretLeak(t, rrSess.Body.String(), env.logBuf.String(), secretAT, secretRT)

	// Logout without CSRF must return 403 csrf_invalid.
	rrNoCSRF := env.doJSON(http.MethodPost, "/api/session/logout", map[string]any{}, ck, "")
	if rrNoCSRF.Code != http.StatusForbidden || !strings.Contains(rrNoCSRF.Body.String(), `"csrf_invalid"`) {
		t.Fatalf("expected 403 csrf_invalid, got %d %s", rrNoCSRF.Code, rrNoCSRF.Body.String())
	}

	// Logout with valid CSRF revokes refresh token upstream and clears cookie.
	rrOut := env.doJSON(http.MethodPost, "/api/session/logout", map[string]any{}, ck, sess.CSRF)
	if rrOut.Code != http.StatusOK || revokedRT != secretRT {
		t.Fatalf("expected logout 200 & upstream revoke, got code=%d revokedRT=%q body=%s", rrOut.Code, revokedRT, rrOut.Body.String())
	}

	// Unauthenticated GET /api/session returns {authenticated:false, mode:"standalone"}.
	rrUnauth := env.doJSON(http.MethodGet, "/api/session", nil, ck, "")
	if rrUnauth.Code != http.StatusOK || !strings.Contains(rrUnauth.Body.String(), `"authenticated":false`) {
		t.Fatalf("expected unauth session after logout, got %d %s", rrUnauth.Code, rrUnauth.Body.String())
	}

	// 2FA login challenge stored under standalone:challenge:<id> and single-use.
	rr2FA := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "2fa@example.com", "password": "pw"}, nil, "")
	if rr2FA.Code != http.StatusOK {
		t.Fatalf("2fa login expected 200, got %d %s", rr2FA.Code, rr2FA.Body.String())
	}
	assertNoSecretLeak(t, rr2FA.Body.String(), env.logBuf.String(), secretTemp)
	var chal Challenge2FAResponse
	if err := json.Unmarshal(rr2FA.Body.Bytes(), &chal); err != nil {
		t.Fatal(err)
	}
	if !chal.Requires2FA || chal.ChallengeID == "" || !strings.HasPrefix(env.kv.lastKey, "standalone:challenge:") {
		t.Fatalf("unexpected 2FA challenge=%+v lastKey=%q", chal, env.kv.lastKey)
	}
	rrFinish := env.doJSON(http.MethodPost, "/api/session/login/2fa", map[string]any{"challenge_id": chal.ChallengeID, "totp_code": "123456"}, nil, "")
	if rrFinish.Code != http.StatusOK || !strings.Contains(rrFinish.Body.String(), `"official_role":"user"`) {
		t.Fatalf("2fa finish expected 200 user, got %d %s", rrFinish.Code, rrFinish.Body.String())
	}
	assertNoSecretLeak(t, rrFinish.Body.String(), env.logBuf.String(), secretAT, secretRT, secretTemp)

	// Reusing challenge_id fails with 401 challenge_expired.
	rrReuse := env.doJSON(http.MethodPost, "/api/session/login/2fa", map[string]any{"challenge_id": chal.ChallengeID, "totp_code": "123456"}, nil, "")
	if rrReuse.Code != http.StatusUnauthorized || !strings.Contains(rrReuse.Body.String(), `"challenge_expired"`) {
		t.Fatalf("reused challenge expected 401 challenge_expired, got %d %s", rrReuse.Code, rrReuse.Body.String())
	}
}

func TestLocalHTTPOriginOmitsSecureCookie(t *testing.T) {
	env := newTestEnv(t, "http://127.0.0.1:28741", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token": "at-local",
					"expires_in":   3600,
					"user":         map[string]any{"id": 5, "email": "dev@example.com", "username": "dev", "role": "user", "balance": 1.0},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": false, "feature_enabled": false}})
	})
	rr := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "dev@example.com", "password": "pw"}, nil, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rr.Code, rr.Body.String())
	}
	ck := findSessionCookie(rr)
	if ck == nil || !ck.HttpOnly || ck.Secure {
		t.Fatalf("expected HttpOnly non-Secure cookie on http://127.0.0.1, got %+v", ck)
	}
}

func TestRegisterSendCodeForgotResetAndRateLimit(t *testing.T) {
	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/send-verify-code":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"message": "sent", "countdown": 60}})
		case "/api/v1/auth/register":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["email"] == "taken@example.com" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"code":409,"reason":"EMAIL_EXISTS","message":"dup"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"message": "created"}})
		case "/api/v1/auth/forgot-password":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"reason":"USER_NOT_FOUND"}`))
		case "/api/v1/auth/reset-password":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["token"] != "good-reset-tok" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":400,"reason":"INVALID_RESET_TOKEN"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"message": "reset"}})
		}
	})

	rrSend := env.doJSON(http.MethodPost, "/api/session/register/send-code", map[string]any{"email": "new@example.com"}, nil, "")
	if rrSend.Code != http.StatusOK || !strings.Contains(rrSend.Body.String(), `"cooldown_seconds":60`) {
		t.Fatalf("send-code expected cooldown_seconds=60, got %d %s", rrSend.Code, rrSend.Body.String())
	}

	rrReg := env.doJSON(http.MethodPost, "/api/session/register", map[string]any{"email": "new@example.com", "password": "password123"}, nil, "")
	if rrReg.Code != http.StatusOK || !strings.Contains(rrReg.Body.String(), `"requires_login":true`) {
		t.Fatalf("register pending expected requires_login=true, got %d %s", rrReg.Code, rrReg.Body.String())
	}
	rrDup := env.doJSON(http.MethodPost, "/api/session/register", map[string]any{"email": "taken@example.com", "password": "password123"}, nil, "")
	if rrDup.Code != http.StatusConflict || !strings.Contains(rrDup.Body.String(), `"email_taken"`) {
		t.Fatalf("duplicate register expected 409 email_taken, got %d %s", rrDup.Code, rrDup.Body.String())
	}

	// Forgot password returns {ok:true} even when official returns 404.
	for i := 0; i < 3; i++ {
		rr := env.doJSON(http.MethodPost, "/api/session/password/forgot", map[string]any{"email": "ghost@example.com"}, nil, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("forgot #%d expected 200, got %d %s", i+1, rr.Code, rr.Body.String())
		}
	}
	// 4th attempt within window is rate limited.
	rrRL := env.doJSON(http.MethodPost, "/api/session/password/forgot", map[string]any{"email": "ghost@example.com"}, nil, "")
	if rrRL.Code != http.StatusTooManyRequests || !strings.Contains(rrRL.Body.String(), `"rate_limited"`) {
		t.Fatalf("expected 429 rate_limited, got %d %s", rrRL.Code, rrRL.Body.String())
	}

	rrResetBad := env.doJSON(http.MethodPost, "/api/session/password/reset", map[string]any{"email": "u@example.com", "token": "bad", "new_password": "password123"}, nil, "")
	if rrResetBad.Code != http.StatusBadRequest || !strings.Contains(rrResetBad.Body.String(), `"reset_token_invalid"`) {
		t.Fatalf("expected 400 reset_token_invalid, got %d %s", rrResetBad.Code, rrResetBad.Body.String())
	}
	rrResetOK := env.doJSON(http.MethodPost, "/api/session/password/reset", map[string]any{"email": "u@example.com", "token": "good-reset-tok", "new_password": "password123"}, nil, "")
	if rrResetOK.Code != http.StatusOK || !strings.Contains(rrResetOK.Body.String(), `"ok":true`) {
		t.Fatalf("expected 200 ok=true, got %d %s", rrResetOK.Code, rrResetOK.Body.String())
	}
}

func TestPasskeyAndOAuthFlowsAndRedirectValidation(t *testing.T) {
	var passkeyOn atomic.Bool
	passkeyOn.Store(false)
	var sawPanelCookie atomic.Bool
	var lastStartRedirect string

	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		for _, ck := range r.Cookies() {
			if ck.Name == standalone.CookieName || ck.Name == platform.CookieName {
				sawPanelCookie.Store(true)
			}
		}
		switch r.URL.Path {
		case "/api/v1/settings/public":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"passkey_enabled":       passkeyOn.Load(),
					"github_oauth_enabled":  true,
					"linuxdo_oauth_enabled": true,
					"google_oauth_enabled":  false,
				},
			})
		case "/api/v1/auth/passkey/login/begin":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"session_token": "pk-secret-tok", "options": map[string]any{"challenge": "abc"}},
			})
		case "/api/v1/auth/passkey/login/finish":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["session_token"] != "pk-secret-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"access_token": "pk-at", "expires_in": 3600, "user": map[string]any{"id": 9, "email": "pk@example.com", "username": "pk", "role": "user", "balance": 0}},
			})
		case "/api/v1/auth/oauth/github/start":
			lastStartRedirect = r.URL.Query().Get("redirect")
			http.SetCookie(w, &http.Cookie{Name: "oauth_state", Value: "st-1", Path: "/"})
			http.Redirect(w, r, "https://github.com/login/oauth/authorize?state=st-1", http.StatusFound)
		case "/api/v1/auth/oauth/github/callback":
			http.Redirect(w, r, "https://site.example.test/auth/oauth/callback#access_token=gh-at&refresh_token=gh-rt&expires_in=3600", http.StatusFound)
		case "/api/v1/auth/oauth/pending/exchange":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"step": "email_completion", "requires_email_completion": true},
			})
		case "/api/v1/auth/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"id": 12, "email": "gh@example.com", "username": "ghuser", "role": "user", "balance": 2.0},
			})
		case "/api/v1/user/totp/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": false, "feature_enabled": false}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// Passkey disabled -> 404 passkey_disabled.
	rrPKOff := env.doJSON(http.MethodPost, "/api/session/passkey/begin", map[string]any{}, nil, "")
	if rrPKOff.Code != http.StatusNotFound || !strings.Contains(rrPKOff.Body.String(), `"passkey_disabled"`) {
		t.Fatalf("expected 404 passkey_disabled, got %d %s", rrPKOff.Code, rrPKOff.Body.String())
	}

	// Enable passkey, advance cache, begin + finish + reuse fails.
	passkeyOn.Store(true)
	env.now = env.now.Add(time.Minute)
	rrPKBegin := env.doJSON(http.MethodPost, "/api/session/passkey/begin", map[string]any{}, nil, "")
	if rrPKBegin.Code != http.StatusOK {
		t.Fatalf("passkey begin expected 200, got %d %s", rrPKBegin.Code, rrPKBegin.Body.String())
	}
	assertNoSecretLeak(t, rrPKBegin.Body.String(), env.logBuf.String(), "pk-secret-tok")
	var pkResp PasskeyBeginResponse
	_ = json.Unmarshal(rrPKBegin.Body.Bytes(), &pkResp)
	rrPKFin := env.doJSON(http.MethodPost, "/api/session/passkey/finish", map[string]any{"challenge_id": pkResp.ChallengeID, "credential": map[string]any{"id": "cred-1"}}, nil, "")
	if rrPKFin.Code != http.StatusOK {
		t.Fatalf("passkey finish expected 200, got %d %s", rrPKFin.Code, rrPKFin.Body.String())
	}
	assertNoSecretLeak(t, rrPKFin.Body.String(), env.logBuf.String(), "pk-at")
	rrPKReuse := env.doJSON(http.MethodPost, "/api/session/passkey/finish", map[string]any{"challenge_id": pkResp.ChallengeID, "credential": map[string]any{"id": "cred-1"}}, nil, "")
	if rrPKReuse.Code != http.StatusUnauthorized || !strings.Contains(rrPKReuse.Body.String(), `"challenge_expired"`) {
		t.Fatalf("reused passkey challenge expected 401 challenge_expired, got %d %s", rrPKReuse.Code, rrPKReuse.Body.String())
	}

	// Disabled & unknown OAuth providers -> 404 oauth_disabled.
	for _, p := range []string{"google", "unknown"} {
		rr := env.doJSON(http.MethodGet, "/api/session/oauth/"+p+"/start", nil, nil, "")
		if rr.Code != http.StatusNotFound || !strings.Contains(rr.Body.String(), `"oauth_disabled"`) {
			t.Fatalf("provider %s expected 404 oauth_disabled, got %d %s", p, rr.Code, rr.Body.String())
		}
	}

	// Redirect validation: unsafe values dropped, safe relative path preserved.
	for _, bad := range []string{"//evil.com", "https://evil.com", "/\\evil", "/ok\r\nbad"} {
		if got := sanitizeRedirect(bad); got != "" {
			t.Fatalf("expected unsafe redirect %q to be rejected, got %q", bad, got)
		}
	}
	if got := sanitizeRedirect("/dashboard?tab=keys"); got != "/dashboard?tab=keys" {
		t.Fatalf("expected safe redirect preserved, got %q", got)
	}
	rrStart := env.doJSON(http.MethodGet, "/api/session/oauth/github/start?redirect=//evil.com", nil, nil, "")
	if rrStart.Code != http.StatusFound || lastStartRedirect != "" {
		t.Fatalf("expected 302 with dropped unsafe redirect, got code=%d redirect=%q", rrStart.Code, lastStartRedirect)
	}

	// Unknown payload key rejected with 400 invalid_request.
	rrUnknownKey := env.doJSON(http.MethodPost, "/api/session/oauth/complete", map[string]any{"provider": "github", "payload": map[string]any{"evil": "x"}}, nil, "")
	if rrUnknownKey.Code != http.StatusBadRequest || !strings.Contains(rrUnknownKey.Body.String(), `"invalid_request"`) {
		t.Fatalf("expected 400 invalid_request on unknown oauth payload key, got %d %s", rrUnknownKey.Code, rrUnknownKey.Body.String())
	}

	// GitHub code+state flow exchanges server-side without leaking tokens or forwarding panel cookie.
	panelCookie := &http.Cookie{Name: standalone.CookieName, Value: "do-not-forward"}
	rrGH := env.doJSON(http.MethodPost, "/api/session/oauth/complete", map[string]any{"provider": "github", "payload": map[string]any{"code": "c1", "state": "st-1"}}, panelCookie, "")
	if rrGH.Code != http.StatusOK || !strings.Contains(rrGH.Body.String(), `"email":"gh@example.com"`) {
		t.Fatalf("expected github oauth complete 200, got %d %s", rrGH.Code, rrGH.Body.String())
	}
	assertNoSecretLeak(t, rrGH.Body.String(), env.logBuf.String(), "gh-at", "gh-rt")
	if sawPanelCookie.Load() {
		t.Fatal("panel session cookie was leaked to local official backend")
	}

	// LinuxDo pending exchange requiring email completion.
	rrLD := env.doJSON(http.MethodPost, "/api/session/oauth/complete", map[string]any{"provider": "linuxdo", "payload": map[string]any{}}, nil, "")
	if rrLD.Code != http.StatusOK || !strings.Contains(rrLD.Body.String(), `"requires_email":true`) {
		t.Fatalf("expected requires_email=true, got %d %s", rrLD.Code, rrLD.Body.String())
	}
}

func TestOAuthCompleteEmailAndAliyunCaptcha(t *testing.T) {
	var seenCookies []string
	var seenPath string
	var seenBody map[string]any
	mode := "created"

	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings/public":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"dingtalk_oauth_enabled":  true,
					"aliyun_captcha_enabled":  true,
					"aliyun_captcha_scene_id": "scene-123",
					"aliyun_captcha_prefix":   "pref-1",
					"aliyun_captcha_region":   "cn",
				},
			})
		case "/api/v1/auth/oauth/pending/exchange":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"requires_email_completion": true, "step": "email_completion"},
			})
		case "/api/v1/auth/oauth/pending/create-account":
			seenPath = r.URL.Path
			seenCookies = nil
			for _, ck := range r.Cookies() {
				seenCookies = append(seenCookies, ck.Name)
			}
			_ = json.NewDecoder(r.Body).Decode(&seenBody)
			if mode == "existing" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"auth_result": "pending_session",
						"step":        "choose_account_action_required",
						"email":       "bob@example.com",
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token":  "at-oauth-email-secret",
					"refresh_token": "rt-oauth-email-secret",
					"expires_in":    3600,
					"user":          map[string]any{"id": 9, "email": "new@example.com", "username": "newu", "role": "user", "balance": 1.25},
				},
			})
		case "/api/v1/auth/oauth/pending/bind-login":
			seenPath = r.URL.Path
			seenCookies = nil
			for _, ck := range r.Cookies() {
				seenCookies = append(seenCookies, ck.Name)
			}
			_ = json.NewDecoder(r.Body).Decode(&seenBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"requires_2fa":      true,
					"temp_token":        "temp-bind-secret",
					"user_email_masked": "b***@example.com",
				},
			})
		case "/api/v1/auth/login/2fa":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token":  "at-bind-2fa-secret",
					"refresh_token": "rt-bind-2fa-secret",
					"expires_in":    3600,
					"user":          map[string]any{"id": 10, "email": "bob@example.com", "username": "bob", "role": "user", "balance": 5.0},
				},
			})
		case "/api/v1/user/totp/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": true, "feature_enabled": true}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// 1. Aliyun captcha is surfaced in /api/config.
	rrCfg := env.doJSON(http.MethodGet, "/api/config", nil, nil, "")
	if rrCfg.Code != http.StatusOK || !strings.Contains(rrCfg.Body.String(), `"provider":"aliyun"`) {
		t.Fatalf("expected aliyun captcha in /api/config, got %d (%s)", rrCfg.Code, rrCfg.Body.String())
	}

	startPending := func() string {
		req := httptest.NewRequest(http.MethodPost, "/api/session/oauth/complete", strings.NewReader(`{"provider":"dingtalk","payload":{"mode":"web"}}`))
		req.RemoteAddr = "203.0.113.10:12345"
		req.Header.Set("Origin", env.origin)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "oauth_pending_session", Value: "ps-1"})
		req.AddCookie(&http.Cookie{Name: "oauth_pending_browser_session", Value: "pb-1"})
		req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: "panel-secret-must-not-forward"})
		rr := httptest.NewRecorder()
		env.mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("oauth/complete expected 200, got %d (%s)", rr.Code, rr.Body.String())
		}
		var chal ChallengeEmailResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &chal); err != nil || !chal.RequiresEmail || chal.ChallengeID == "" {
			t.Fatalf("unexpected oauth/complete response: %s", rr.Body.String())
		}
		return chal.ChallengeID
	}

	// 2. Validation rejects short password & invalid action.
	rrBad := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": "any", "email": "new@example.com", "password": "123",
	}, nil, "")
	if rrBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password, got %d (%s)", rrBad.Code, rrBad.Body.String())
	}
	rrBadAct := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": "any", "email": "new@example.com", "password": "password1", "action": "unknown",
	}, nil, "")
	if rrBadAct.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid action, got %d (%s)", rrBadAct.Code, rrBadAct.Body.String())
	}

	// 3. Create account succeeds with Aliyun captcha forwarded as turnstile_token, cookies merged, panel cookie excluded.
	cid := startPending()
	rrCreate := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id":    cid,
		"email":           "new@example.com",
		"password":        "password1",
		"turnstile_token": "ali-proof-token",
	}, nil, "")
	if rrCreate.Code != http.StatusOK {
		t.Fatalf("create-account expected 200, got %d (%s)", rrCreate.Code, rrCreate.Body.String())
	}
	if seenPath != pathOAuthPendingCreate {
		t.Fatalf("expected %s, got %s", pathOAuthPendingCreate, seenPath)
	}
	if seenBody["turnstile_token"] != "ali-proof-token" {
		t.Fatalf("expected turnstile_token forwarded, got %#v", seenBody)
	}
	cookieJoined := strings.Join(seenCookies, ",")
	if !strings.Contains(cookieJoined, "oauth_pending_session") || !strings.Contains(cookieJoined, "oauth_pending_browser_session") {
		t.Fatalf("expected both official pending cookies forwarded, got %v", seenCookies)
	}
	if strings.Contains(cookieJoined, standalone.CookieName) {
		t.Fatalf("panel session cookie leaked to official backend: %v", seenCookies)
	}
	assertNoSecretLeak(t, rrCreate.Body.String(), env.logBuf.String(), "at-oauth-email-secret", "rt-oauth-email-secret", "panel-secret-must-not-forward")

	// Reusing single-use challenge returns 401 challenge_expired.
	rrReuse := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": cid, "email": "new@example.com", "password": "password1",
	}, nil, "")
	if rrReuse.Code != http.StatusUnauthorized || !strings.Contains(rrReuse.Body.String(), `"challenge_expired"`) {
		t.Fatalf("expected 401 challenge_expired on reuse, got %d (%s)", rrReuse.Code, rrReuse.Body.String())
	}

	// 4. Existing account returns requires_bind with fresh challenge -> bind-login returns requires_2fa -> 2fa completes.
	mode = "existing"
	cid2 := startPending()
	rrExist := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": cid2, "email": "bob@example.com", "password": "password1",
	}, nil, "")
	if rrExist.Code != http.StatusOK {
		t.Fatalf("existing account expected 200, got %d (%s)", rrExist.Code, rrExist.Body.String())
	}
	var bindResp ChallengeBindResponse
	if err := json.Unmarshal(rrExist.Body.Bytes(), &bindResp); err != nil || !bindResp.RequiresBind || bindResp.ChallengeID == "" || bindResp.Email != "bob@example.com" {
		t.Fatalf("unexpected requires_bind payload: %s", rrExist.Body.String())
	}
	rrBind := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": bindResp.ChallengeID, "email": "bob@example.com", "password": "password1", "action": "bind",
	}, nil, "")
	if rrBind.Code != http.StatusOK {
		t.Fatalf("bind-login expected 200, got %d (%s)", rrBind.Code, rrBind.Body.String())
	}
	if seenPath != pathOAuthPendingBindLogin {
		t.Fatalf("expected %s, got %s", pathOAuthPendingBindLogin, seenPath)
	}
	var twoFA Challenge2FAResponse
	if err := json.Unmarshal(rrBind.Body.Bytes(), &twoFA); err != nil || !twoFA.Requires2FA || twoFA.ChallengeID == "" {
		t.Fatalf("unexpected bind 2FA response: %s", rrBind.Body.String())
	}
	assertNoSecretLeak(t, rrBind.Body.String(), env.logBuf.String(), "temp-bind-secret")
	rr2FA := env.doJSON(http.MethodPost, "/api/session/login/2fa", map[string]any{
		"challenge_id": twoFA.ChallengeID, "totp_code": "123456",
	}, nil, "")
	if rr2FA.Code != http.StatusOK || !strings.Contains(rr2FA.Body.String(), `"email":"bob@example.com"`) {
		t.Fatalf("bind 2FA finish expected 200, got %d (%s)", rr2FA.Code, rr2FA.Body.String())
	}
	assertNoSecretLeak(t, rr2FA.Body.String(), env.logBuf.String(), "at-bind-2fa-secret", "rt-bind-2fa-secret")
}

func TestOAuthSendVerifyCode(t *testing.T) {
	var seenPath string
	var seenCookies []string
	var seenBody map[string]any
	mode := "ok"
	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings/public":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"site_name":              "Alpha",
					"dingtalk_oauth_enabled": true,
					"email_verify_enabled":   true,
				},
			})
		case "/api/v1/auth/oauth/pending/exchange":
			http.SetCookie(w, &http.Cookie{Name: "oauth_pending_session", Value: "pend-sess-1"})
			http.SetCookie(w, &http.Cookie{Name: "oauth_pending_browser_session", Value: "pend-browser-1"})
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"requires_email_completion": true}})
		case pathOAuthPendingSendCode:
			seenPath = r.URL.Path
			seenCookies = nil
			for _, ck := range r.Cookies() {
				seenCookies = append(seenCookies, ck.Name+"="+ck.Value)
			}
			seenBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&seenBody)
			switch mode {
			case "ok":
				http.SetCookie(w, &http.Cookie{Name: "oauth_pending_session", Value: "pend-sess-refreshed"})
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"message": "sent", "countdown": 60}})
			case "negative_countdown":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"countdown": -5}})
			case "existing":
				http.SetCookie(w, &http.Cookie{Name: "oauth_pending_session", Value: "pend-sess-choice"})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"auth_result": "pending_session", "step": "choose_account_action_required"},
				})
			case "upstream_err":
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 429, "reason": "VERIFY_CODE_TOO_FREQUENT", "message": "raw secret"})
			}
		case pathOAuthPendingCreate:
			seenPath = r.URL.Path
			seenCookies = nil
			for _, ck := range r.Cookies() {
				seenCookies = append(seenCookies, ck.Name+"="+ck.Value)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token":  "at-after-send",
					"refresh_token": "rt-after-send",
					"expires_in":    3600,
					"user":          map[string]any{"id": 9, "email": "new@example.com", "username": "neo", "role": "user", "balance": 1.0},
				},
			})
		case "/api/v1/user/totp/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": false, "feature_enabled": true}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	startPending := func() string {
		rr := env.doJSON(http.MethodPost, "/api/session/oauth/complete", map[string]any{
			"provider": "dingtalk",
			"payload":  map[string]any{"pending_oauth_token": "p-tok"},
		}, &http.Cookie{Name: standalone.CookieName, Value: "panel-secret-must-not-forward"}, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("oauth/complete failed: %d %s", rr.Code, rr.Body.String())
		}
		var out ChallengeEmailResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || !out.RequiresEmail || out.ChallengeID == "" {
			t.Fatalf("unexpected oauth/complete response: %s", rr.Body.String())
		}
		return out.ChallengeID
	}

	// 1. Validation rejects invalid email and unknown body field.
	rrBadEmail := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": "any", "email": "not-an-email",
	}, nil, "")
	if rrBadEmail.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid email, got %d (%s)", rrBadEmail.Code, rrBadEmail.Body.String())
	}
	rrUnknown := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": "any", "email": "a@example.com", "extra": true,
	}, nil, "")
	if rrUnknown.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d (%s)", rrUnknown.Code, rrUnknown.Body.String())
	}

	// 2. Missing/invalid challenge returns 401 challenge_expired.
	rrMiss := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": "missing-challenge", "email": "a@example.com",
	}, nil, "")
	if rrMiss.Code != http.StatusUnauthorized || !strings.Contains(rrMiss.Body.String(), `"challenge_expired"`) {
		t.Fatalf("expected 401 challenge_expired, got %d (%s)", rrMiss.Code, rrMiss.Body.String())
	}

	// 3. Valid request forwards sealed pending cookies, excludes panel cookie, preserves challenge ID, and updates refreshed cookie.
	cid := startPending()
	rrOK := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id":    cid,
		"email":           "new@example.com",
		"turnstile_token": "cap-tok",
	}, &http.Cookie{Name: standalone.CookieName, Value: "panel-secret-must-not-forward"}, "")
	if rrOK.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rrOK.Code, rrOK.Body.String())
	}
	if seenPath != pathOAuthPendingSendCode {
		t.Fatalf("expected path %s, got %s", pathOAuthPendingSendCode, seenPath)
	}
	if seenBody["email"] != "new@example.com" || seenBody["turnstile_token"] != "cap-tok" {
		t.Fatalf("unexpected forwarded body: %#v", seenBody)
	}
	joined := strings.Join(seenCookies, ",")
	if !strings.Contains(joined, "oauth_pending_session=pend-sess-1") || !strings.Contains(joined, "oauth_pending_browser_session=pend-browser-1") {
		t.Fatalf("expected sealed pending cookies forwarded, got %v", seenCookies)
	}
	if strings.Contains(joined, standalone.CookieName) {
		t.Fatalf("panel cookie leaked to official backend: %v", seenCookies)
	}
	var sendResp SendCodeResponse
	if err := json.Unmarshal(rrOK.Body.Bytes(), &sendResp); err != nil || !sendResp.OK || sendResp.CooldownSeconds != 60 {
		t.Fatalf("unexpected response: %s", rrOK.Body.String())
	}

	// Subsequent complete-email reuses the same challenge ID and receives the refreshed cookie.
	rrCreate := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": cid, "email": "new@example.com", "password": "password1", "verify_code": "123456",
	}, nil, "")
	if rrCreate.Code != http.StatusOK {
		t.Fatalf("complete-email after send-verify-code expected 200, got %d (%s)", rrCreate.Code, rrCreate.Body.String())
	}
	if seenPath != pathOAuthPendingCreate {
		t.Fatalf("expected %s, got %s", pathOAuthPendingCreate, seenPath)
	}
	if !strings.Contains(strings.Join(seenCookies, ","), "oauth_pending_session=pend-sess-refreshed") {
		t.Fatalf("expected refreshed pending cookie persisted on challenge, got %v", seenCookies)
	}
	assertNoSecretLeak(t, rrCreate.Body.String(), env.logBuf.String(), "at-after-send", "rt-after-send", "panel-secret-must-not-forward")

	// 4. Negative countdown clamps to 0.
	mode = "negative_countdown"
	cidNeg := startPending()
	rrNeg := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": cidNeg, "email": "neg@example.com",
	}, nil, "")
	if rrNeg.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rrNeg.Code, rrNeg.Body.String())
	}
	var negResp SendCodeResponse
	if err := json.Unmarshal(rrNeg.Body.Bytes(), &negResp); err != nil || negResp.CooldownSeconds != 0 {
		t.Fatalf("expected clamped cooldown 0, got %s", rrNeg.Body.String())
	}

	// 5. Existing account choice state returns 409 email_taken while keeping challenge usable with updated cookie.
	mode = "existing"
	cidExist := startPending()
	rrExist := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": cidExist, "email": "exist@example.com",
	}, nil, "")
	if rrExist.Code != http.StatusConflict || !strings.Contains(rrExist.Body.String(), `"email_taken"`) {
		t.Fatalf("expected 409 email_taken, got %d (%s)", rrExist.Code, rrExist.Body.String())
	}
	rrFollow := env.doJSON(http.MethodPost, "/api/session/oauth/complete-email", map[string]any{
		"challenge_id": cidExist, "email": "exist@example.com", "password": "password1",
	}, nil, "")
	if rrFollow.Code != http.StatusOK {
		t.Fatalf("expected complete-email to reuse preserved challenge after 409 email_taken, got %d (%s)", rrFollow.Code, rrFollow.Body.String())
	}
	if !strings.Contains(strings.Join(seenCookies, ","), "oauth_pending_session=pend-sess-choice") {
		t.Fatalf("expected choice cookie persisted on challenge, got %v", seenCookies)
	}

	// 6. Upstream error maps cleanly without leaking raw message.
	mode = "upstream_err"
	cidErr := startPending()
	rrUpErr := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": cidErr, "email": "err@example.com",
	}, nil, "")
	if rrUpErr.Code != http.StatusTooManyRequests || !strings.Contains(rrUpErr.Body.String(), `"rate_limited"`) {
		t.Fatalf("expected 429 rate_limited, got %d (%s)", rrUpErr.Code, rrUpErr.Body.String())
	}
	assertNoSecretLeak(t, rrUpErr.Body.String(), env.logBuf.String(), "raw secret")

	// 7. Rate limiting (rlSendCodeMail = 3/min) triggers 429 rate_limited.
	mode = "ok"
	cidRL := startPending()
	for i := 0; i < 3; i++ {
		rr := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
			"challenge_id": cidRL, "email": "rl@example.com",
		}, nil, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("attempt %d expected 200, got %d (%s)", i+1, rr.Code, rr.Body.String())
		}
	}
	rrRL := env.doJSON(http.MethodPost, "/api/session/oauth/send-verify-code", map[string]any{
		"challenge_id": cidRL, "email": "rl@example.com",
	}, nil, "")
	if rrRL.Code != http.StatusTooManyRequests || !strings.Contains(rrRL.Body.String(), `"rate_limited"`) {
		t.Fatalf("expected 429 rate_limited, got %d (%s)", rrRL.Code, rrRL.Body.String())
	}
}
