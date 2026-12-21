package userproxy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const (
	testMCPResource  = "https://site.example.test/api/v1/mcp"
	testMCPRedirect  = "http://127.0.0.1:54123/callback"
	testMCPChallenge = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
)

func newMCPTestEnv(t *testing.T, role string, officialHandler http.HandlerFunc) (*testEnv, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(officialHandler)
	t.Cleanup(srv.Close)
	oc, err := official.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := standalone.NewSessionManager(nil, platform.NewSecretBox("userproxy-mcp-test-secret-32byte"), oc)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	cookie, sess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID:      42,
		Role:        role,
		Email:       "u@example.test",
		Username:    "alice",
		DisplayName: "Alice",
	}, standalone.Tokens{
		Access:    "at-valid",
		Refresh:   "rt-valid",
		ExpiresAt: now.Add(time.Hour),
	}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, Deps{
		Enabled:  true,
		Origin:   testOrigin,
		Sessions: mgr,
		Official: oc,
		Now:      func() time.Time { return now },
	})
	return &testEnv{
		mux:    mux,
		mgr:    mgr,
		oc:     oc,
		cookie: cookie,
		csrf:   sess.CSRFToken(),
		now:    now,
	}, srv
}

func testMCPQuery() string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", "mcp_client_01")
	q.Set("redirect_uri", testMCPRedirect)
	q.Set("code_challenge", testMCPChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("resource", testMCPResource)
	q.Set("scope", "mcp")
	q.Set("state", "xyz123")
	return "?" + q.Encode()
}

func testMCPAuthJSON() string {
	raw, _ := json.Marshal(map[string]any{
		"response_type":         "code",
		"client_id":             "mcp_client_01",
		"redirect_uri":          testMCPRedirect,
		"code_challenge":        testMCPChallenge,
		"code_challenge_method": "S256",
		"resource":              testMCPResource,
		"scope":                 "mcp",
		"state":                 "xyz123",
	})
	return string(raw)
}

func TestMCPFeatureDisabledFailClosed(t *testing.T) {
	env, _ := newMCPTestEnv(t, standalone.RoleUser, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/settings/public" {
			writeOfficialOK(w, map[string]any{"mcp_enabled": false})
			return
		}
		t.Fatalf("unexpected official call when mcp_enabled=false: %s %s", r.Method, r.URL.Path)
	})
	cases := []struct {
		method string
		path   string
		body   string
		csrf   bool
	}{
		{http.MethodGet, "/api/user/mcp/config", "", false},
		{http.MethodGet, "/api/user/mcp/grants", "", false},
		{http.MethodDelete, "/api/user/mcp/grants/mcp_grant_01", "", true},
		{http.MethodGet, "/api/user/mcp/authorize" + testMCPQuery(), "", false},
		{http.MethodPost, "/api/user/mcp/authorize", `{"authorization":` + testMCPAuthJSON() + `,"approved":true,"scope":"user","read_only":true}`, true},
	}
	for _, tc := range cases {
		rr := env.do(tc.method, tc.path, tc.body, tc.csrf)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("%s %s expected 403 when mcp disabled, got %d (%s)", tc.method, tc.path, rr.Code, rr.Body.String())
		}
		if rr.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s expected Cache-Control: no-store, got %q", tc.method, tc.path, rr.Header().Get("Cache-Control"))
		}
	}
}

func TestMCPConfigGrantsAndRevoke(t *testing.T) {
	env, _ := newMCPTestEnv(t, standalone.RoleUser, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/settings/public":
			writeOfficialOK(w, map[string]any{"mcp_enabled": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/mcp/config":
			writeOfficialOK(w, map[string]any{
				"resource": testMCPResource,
				"secret":   "must-be-dropped",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/mcp/grants":
			writeOfficialOK(w, []map[string]any{
				{
					"id":            "mcp_grant_demo_01",
					"client_id":     "mcp_client_01",
					"client_name":   "Claude Desktop",
					"scope":         "user",
					"read_only":     true,
					"created_at":    "2026-12-01T00:00:00Z",
					"expires_at":    "2027-01-01T00:00:00Z",
					"last_used_at":  nil,
					"revoked_at":    nil,
					"invalidated":   false,
					"user_id":       42,
					"token_version": 9,
					"access_token":  "secret-token",
					"resource":      "https://internal.invalid",
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/user/mcp/grants/mcp_grant_demo_01":
			writeOfficialOK(w, map[string]any{"revoked": true, "extra": "drop"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	rrCfg := env.do(http.MethodGet, "/api/user/mcp/config", "", false)
	if rrCfg.Code != http.StatusOK || strings.Contains(rrCfg.Body.String(), "must-be-dropped") || !strings.Contains(rrCfg.Body.String(), testMCPResource) {
		t.Fatalf("GET /api/user/mcp/config unexpected: %d %s", rrCfg.Code, rrCfg.Body.String())
	}

	rrGrants := env.do(http.MethodGet, "/api/user/mcp/grants", "", false)
	if rrGrants.Code != http.StatusOK {
		t.Fatalf("GET /api/user/mcp/grants failed: %d %s", rrGrants.Code, rrGrants.Body.String())
	}
	body := rrGrants.Body.String()
	for _, secret := range []string{"secret-token", "token_version", "user_id", "internal.invalid"} {
		if strings.Contains(body, secret) {
			t.Fatalf("GET /api/user/mcp/grants leaked %q: %s", secret, body)
		}
	}

	if rr := env.do(http.MethodDelete, "/api/user/mcp/grants/mcp_grant_demo_01", "", false); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF on revoke, got %d", rr.Code)
	}
	if rr := env.do(http.MethodDelete, "/api/user/mcp/grants/bad!id", "", true); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid grant_id, got %d", rr.Code)
	}
	rrRev := env.do(http.MethodDelete, "/api/user/mcp/grants/mcp_grant_demo_01", "", true)
	if rrRev.Code != http.StatusOK || !strings.Contains(rrRev.Body.String(), `"revoked":true`) || strings.Contains(rrRev.Body.String(), "drop") {
		t.Fatalf("DELETE grant unexpected: %d %s", rrRev.Code, rrRev.Body.String())
	}
}

func TestMCPAuthorizePreviewValidationAndMismatch(t *testing.T) {
	mismatch := false
	env, _ := newMCPTestEnv(t, standalone.RoleUser, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings/public":
			writeOfficialOK(w, map[string]any{"mcp_enabled": true})
		case "/api/v1/user/mcp/authorize":
			cid := "mcp_client_01"
			if mismatch {
				cid = "evil_client"
			}
			writeOfficialOK(w, map[string]any{
				"client_id":    cid,
				"client_name":  "Claude Desktop",
				"redirect_uri": testMCPRedirect,
				"resource":     testMCPResource,
				"scope":        "mcp",
			})
		}
	})

	if rr := env.do(http.MethodGet, "/api/user/mcp/authorize"+testMCPQuery(), "", false); rr.Code != http.StatusOK {
		t.Fatalf("valid preview expected 200, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := env.do(http.MethodGet, "/api/user/mcp/authorize"+testMCPQuery()+"&client_id=dup", "", false); rr.Code != http.StatusBadRequest {
		t.Fatalf("duplicate query param expected 400, got %d", rr.Code)
	}
	if rr := env.do(http.MethodGet, "/api/user/mcp/authorize"+testMCPQuery()+"&extra=1", "", false); rr.Code != http.StatusBadRequest {
		t.Fatalf("unknown query param expected 400, got %d", rr.Code)
	}
	if rr := env.do(http.MethodGet, "/api/user/mcp/authorize?response_type=code&client_id=a&redirect_uri="+url.QueryEscape(testMCPRedirect)+"&code_challenge=short&code_challenge_method=S256&resource="+url.QueryEscape(testMCPResource), "", false); rr.Code != http.StatusBadRequest {
		t.Fatalf("bad PKCE challenge expected 400, got %d", rr.Code)
	}

	mismatch = true
	if rr := env.do(http.MethodGet, "/api/user/mcp/authorize"+testMCPQuery(), "", false); rr.Code != http.StatusBadGateway {
		t.Fatalf("mismatched upstream preview expected 502, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestMCPAuthorizeDecideStepUpAndRedirectGuards(t *testing.T) {
	var totpEnabled atomic.Bool
	totpEnabled.Store(true)
	var stepUpHits atomic.Int32
	var officialAuthSeenTOTP atomic.Bool
	var forceStepUpErr atomic.Bool
	var forceEvilRedirect atomic.Bool

	adminEnv, _ := newMCPTestEnv(t, standalone.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/settings/public":
			writeOfficialOK(w, map[string]any{"mcp_enabled": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/totp/status":
			writeOfficialOK(w, map[string]any{"enabled": totpEnabled.Load(), "feature_enabled": true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/totp/step-up":
			stepUpHits.Add(1)
			var in struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			writeOfficialOK(w, map[string]any{"verified": in.Code == "123456", "expires_in": 300})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/mcp/authorize":
			var raw map[string]any
			_ = json.NewDecoder(r.Body).Decode(&raw)
			if _, hasTOTP := raw["totp"]; hasTOTP {
				officialAuthSeenTOTP.Store(true)
			}
			if forceStepUpErr.Load() {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 403, "reason": "STEP_UP_REQUIRED", "message": "raw"})
				return
			}
			redir := testMCPRedirect + "?code=ok&state=xyz123"
			if forceEvilRedirect.Load() {
				redir = "https://evil.example.test/callback?code=ok"
			}
			writeOfficialOK(w, map[string]any{"redirect_url": redir})
		}
	})

	// Admin write without totp -> 403 totp_required.
	adminWriteNoTOTP := `{"authorization":` + testMCPAuthJSON() + `,"approved":true,"scope":"admin","read_only":false}`
	rrNoTOTP := adminEnv.do(http.MethodPost, "/api/user/mcp/authorize", adminWriteNoTOTP, true)
	if rrNoTOTP.Code != http.StatusForbidden || !strings.Contains(rrNoTOTP.Body.String(), `"totp_required"`) {
		t.Fatalf("expected 403 totp_required, got %d %s", rrNoTOTP.Code, rrNoTOTP.Body.String())
	}

	// Admin write when TOTP not enabled -> 403 totp_setup_required.
	totpEnabled.Store(false)
	rrSetup := adminEnv.do(http.MethodPost, "/api/user/mcp/authorize", adminWriteNoTOTP, true)
	if rrSetup.Code != http.StatusForbidden || !strings.Contains(rrSetup.Body.String(), `"totp_setup_required"`) {
		t.Fatalf("expected 403 totp_setup_required, got %d %s", rrSetup.Code, rrSetup.Body.String())
	}
	totpEnabled.Store(true)

	// Admin write with valid totp -> verifies step-up, strips totp before official call, returns 200.
	adminWriteWithTOTP := `{"authorization":` + testMCPAuthJSON() + `,"approved":true,"scope":"admin","read_only":false,"totp":"123456"}`
	rrOK := adminEnv.do(http.MethodPost, "/api/user/mcp/authorize", adminWriteWithTOTP, true)
	if rrOK.Code != http.StatusOK || stepUpHits.Load() != 1 || officialAuthSeenTOTP.Load() {
		t.Fatalf("expected 200 with stepUpHits=1 and stripped totp, got code=%d body=%s hits=%d leaked=%v", rrOK.Code, rrOK.Body.String(), stepUpHits.Load(), officialAuthSeenTOTP.Load())
	}

	// Admin read-only maps official STEP_UP_REQUIRED to 403 totp_required.
	forceStepUpErr.Store(true)
	adminReadBody := `{"authorization":` + testMCPAuthJSON() + `,"approved":true,"scope":"admin","read_only":true}`
	rrROStepUp := adminEnv.do(http.MethodPost, "/api/user/mcp/authorize", adminReadBody, true)
	if rrROStepUp.Code != http.StatusForbidden || !strings.Contains(rrROStepUp.Body.String(), `"totp_required"`) {
		t.Fatalf("expected 403 totp_required for read_only step-up error, got %d %s", rrROStepUp.Code, rrROStepUp.Body.String())
	}
	forceStepUpErr.Store(false)

	// Evil redirect_url rejected with 502 invalid_upstream.
	forceEvilRedirect.Store(true)
	rrEvil := adminEnv.do(http.MethodPost, "/api/user/mcp/authorize", adminWriteWithTOTP, true)
	if rrEvil.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on mismatched redirect_url, got %d %s", rrEvil.Code, rrEvil.Body.String())
	}

	// Unknown top-level field rejected with 400.
	rrUnknown := adminEnv.do(http.MethodPost, "/api/user/mcp/authorize", `{"authorization":`+testMCPAuthJSON()+`,"approved":true,"scope":"user","read_only":true,"extra":1}`, true)
	if rrUnknown.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unknown field, got %d", rrUnknown.Code)
	}

	// Normal user requesting admin scope -> 403 not_allowed without hitting official.
	userEnv, _ := newMCPTestEnv(t, standalone.RoleUser, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/settings/public" {
			writeOfficialOK(w, map[string]any{"mcp_enabled": true})
			return
		}
		t.Fatalf("normal user admin authorize must not call official: %s %s", r.Method, r.URL.Path)
	})
	rrUserAdmin := userEnv.do(http.MethodPost, "/api/user/mcp/authorize", adminWriteWithTOTP, true)
	if rrUserAdmin.Code != http.StatusForbidden || !strings.Contains(rrUserAdmin.Body.String(), `"not_allowed"`) {
		t.Fatalf("expected 403 not_allowed for user requesting admin scope, got %d %s", rrUserAdmin.Code, rrUserAdmin.Body.String())
	}
}
