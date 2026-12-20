package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"sub2api-panel/internal/standalone"
)

func TestStandalonePreviewFixture(t *testing.T) {
	origin := "http://" + browserFixtureAddr
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>standalone</body></html>")}}
	f := setupFixtureWithKV(t, http.FileServerFS(static), nil, origin)
	f.applyDefaultPreviewSeed(true)
	if _, err := configureStandalonePreview(t, f, http.FileServerFS(static), nil, origin, "standalone-preview-test-secret-key-32b"); err != nil {
		t.Fatalf("configureStandalonePreview: %v", err)
	}
	if online, offline, err := f.startPreviewGateSpecs(t, context.Background(), previewSiteSpecs()[:1]); err != nil || online != 1 || offline != 0 {
		t.Fatalf("expected 1 online standalone gate, got online=%d offline=%d err=%v", online, offline, err)
	}

	doReq := func(method, target string, body any, cookie *http.Cookie, csrf string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			buf = *bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, origin+target, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if method != http.MethodGet && method != http.MethodHead {
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rr := httptest.NewRecorder()
		f.app.ServeHTTP(rr, req)
		return rr
	}

	// 1. Public config reports standalone mode without center dev_accounts.
	rrCfg := doReq(http.MethodGet, "/api/config", nil, nil, "", nil)
	if rrCfg.Code != http.StatusOK {
		t.Fatalf("GET /api/config: got %d (%s)", rrCfg.Code, rrCfg.Body.String())
	}
	cfg := object(t, rrCfg.Body.Bytes())
	if cfg["mode"] != "standalone" {
		t.Fatalf("expected mode=standalone, got %#v", cfg["mode"])
	}
	if _, hasDev := cfg["dev_accounts"]; hasDev {
		t.Fatalf("standalone /api/config must not expose dev_accounts")
	}

	// 2. Public model plaza & public key usage (both unrestricted and quota-limited).
	rrPlaza := doReq(http.MethodGet, "/api/public/model-plaza", nil, nil, "", nil)
	if rrPlaza.Code != http.StatusOK || !strings.Contains(rrPlaza.Body.String(), "gpt-5.4") {
		t.Fatalf("GET /api/public/model-plaza: got %d (%s)", rrPlaza.Code, rrPlaza.Body.String())
	}
	rrUsageUnres := doReq(http.MethodGet, "/api/public/key-usage", nil, nil, "", map[string]string{"Authorization": "Bearer preview-key-usage"})
	if rrUsageUnres.Code != http.StatusOK || !strings.Contains(rrUsageUnres.Body.String(), `"mode":"unrestricted"`) {
		t.Fatalf("GET /api/public/key-usage unrestricted: got %d (%s)", rrUsageUnres.Code, rrUsageUnres.Body.String())
	}
	rrUsageQuota := doReq(http.MethodGet, "/api/public/key-usage", nil, nil, "", map[string]string{"Authorization": "Bearer " + standalonePreviewSampleKey})
	if rrUsageQuota.Code != http.StatusOK || !strings.Contains(rrUsageQuota.Body.String(), `"mode":"quota_limited"`) {
		t.Fatalf("GET /api/public/key-usage quota_limited: got %d (%s)", rrUsageQuota.Code, rrUsageQuota.Body.String())
	}

	// 3. Admin login requires 2FA, succeeds with code 123456, and sets standalone session cookie.
	rrAdmin := doReq(http.MethodPost, "/api/session/login", map[string]any{
		"email": standalonePreviewAdminEmail, "password": fixturePassword,
	}, nil, "", nil)
	if rrAdmin.Code != http.StatusOK {
		t.Fatalf("admin login: got %d (%s)", rrAdmin.Code, rrAdmin.Body.String())
	}
	adminChal := object(t, rrAdmin.Body.Bytes())
	if adminChal["requires_2fa"] != true {
		t.Fatalf("expected admin login to require 2FA, got %#v", adminChal)
	}
	rrAdmin2FA := doReq(http.MethodPost, "/api/session/login/2fa", map[string]any{
		"challenge_id": adminChal["challenge_id"], "totp_code": standalonePreviewTOTPCode,
	}, nil, "", nil)
	if rrAdmin2FA.Code != http.StatusOK {
		t.Fatalf("admin 2FA: got %d (%s)", rrAdmin2FA.Code, rrAdmin2FA.Body.String())
	}
	adminSess := object(t, rrAdmin2FA.Body.Bytes())
	if adminSess["official_role"] != "admin" || adminSess["totp_enabled"] != true {
		t.Fatalf("unexpected admin session: %#v", adminSess)
	}
	var adminCookie *http.Cookie
	for _, ck := range rrAdmin2FA.Result().Cookies() {
		if ck.Name == standalone.CookieName {
			adminCookie = ck
		}
	}
	if adminCookie == nil {
		t.Fatal("missing standalone session cookie for admin")
	}

	// 4. Normal user logs in directly without TOTP and exercises all userproxy routes.
	rrUser := doReq(http.MethodPost, "/api/session/login", map[string]any{
		"email": standalonePreviewUserEmail, "password": fixturePassword,
	}, nil, "", nil)
	if rrUser.Code != http.StatusOK {
		t.Fatalf("user login: got %d (%s)", rrUser.Code, rrUser.Body.String())
	}
	userSess := object(t, rrUser.Body.Bytes())
	if userSess["official_role"] != "user" || userSess["totp_enabled"] != false {
		t.Fatalf("unexpected user session: %#v", userSess)
	}
	userCSRF, _ := userSess["csrf"].(string)
	var userCookie *http.Cookie
	for _, ck := range rrUser.Result().Cookies() {
		if ck.Name == standalone.CookieName {
			userCookie = ck
		}
	}
	if userCookie == nil {
		t.Fatal("missing standalone session cookie for user")
	}

	getPaths := []string{
		"/api/user/profile",
		"/api/user/keys",
		"/api/user/keys/101",
		"/api/user/usage",
		"/api/user/usage/stats",
		"/api/user/usage/trend",
		"/api/user/redeem/history",
		"/api/user/subscriptions",
		"/api/user/subscriptions/progress",
		"/api/user/groups",
		"/api/user/announcements",
		"/api/user/totp/status",
		"/api/user/channels",
		"/api/user/models",
	}
	for _, p := range getPaths {
		rr := doReq(http.MethodGet, p, nil, userCookie, "", nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: got %d (%s)", p, rr.Code, rr.Body.String())
		}
	}

	// Key list must mask key, while POST create returns plaintext key once.
	rrKeysList := doReq(http.MethodGet, "/api/user/keys", nil, userCookie, "", nil)
	if strings.Contains(rrKeysList.Body.String(), standalonePreviewSampleKey) {
		t.Fatalf("GET /api/user/keys leaked plaintext key")
	}
	rrKeyCreate := doReq(http.MethodPost, "/api/user/keys", map[string]any{
		"name": "CI Key", "group_id": 8, "quota": 5,
	}, userCookie, userCSRF, nil)
	if rrKeyCreate.Code != http.StatusOK {
		t.Fatalf("POST /api/user/keys: got %d (%s)", rrKeyCreate.Code, rrKeyCreate.Body.String())
	}
	createdKey := object(t, rrKeyCreate.Body.Bytes())
	createdID, _ := createdKey["id"].(string)
	if createdKey["key"] == "" || createdID == "" {
		t.Fatalf("expected created key plaintext and id, got %#v", createdKey)
	}
	rrKeyUpdate := doReq(http.MethodPut, "/api/user/keys/"+createdID, map[string]any{"name": "CI Key Updated"}, userCookie, userCSRF, nil)
	if rrKeyUpdate.Code != http.StatusOK {
		t.Fatalf("PUT /api/user/keys/%s: got %d (%s)", createdID, rrKeyUpdate.Code, rrKeyUpdate.Body.String())
	}
	rrKeyDel := doReq(http.MethodDelete, "/api/user/keys/"+createdID, nil, userCookie, userCSRF, nil)
	if rrKeyDel.Code != http.StatusOK {
		t.Fatalf("DELETE /api/user/keys/%s: got %d (%s)", createdID, rrKeyDel.Code, rrKeyDel.Body.String())
	}

	// Redeem, announcement read, profile update, password update, and TOTP enable/disable round-trip.
	if rr := doReq(http.MethodPost, "/api/user/redeem", map[string]any{"code": standalonePreviewRedeemBalance}, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/user/redeem: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/user/announcements/1/read", nil, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/user/announcements/1/read: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPut, "/api/user/profile", map[string]any{"username": "已改名"}, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("PUT /api/user/profile: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/user/totp/setup", map[string]any{"password": fixturePassword}, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/user/totp/setup: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/user/totp/enable", map[string]any{"setup_token": standalonePreviewTOTPSetupTok, "totp_code": standalonePreviewTOTPCode}, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/user/totp/enable: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/user/totp/disable", map[string]any{"password": fixturePassword}, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/user/totp/disable: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPut, "/api/user/profile/password", map[string]any{"old_password": fixturePassword, "new_password": "new-password-123"}, userCookie, userCSRF, nil); rr.Code != http.StatusOK {
		t.Fatalf("PUT /api/user/profile/password: got %d (%s)", rr.Code, rr.Body.String())
	}

	// Normal user must receive 403 on admin endpoint.
	rrForbidden := doReq(http.MethodGet, "/api/admin/users", nil, userCookie, "", nil)
	if rrForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for normal user on /api/admin/users, got %d (%s)", rrForbidden.Code, rrForbidden.Body.String())
	}

	// Auth send-verify-code, register, forgot-password, reset-password, logout.
	if rr := doReq(http.MethodPost, "/api/session/register/send-code", map[string]any{"email": "new@example.test"}, nil, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/session/register/send-code: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/session/register", map[string]any{"email": "new@example.test", "password": "password123", "verify_code": standalonePreviewVerifyCode}, nil, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/session/register: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/session/password/forgot", map[string]any{"email": standalonePreviewUserEmail}, nil, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/session/password/forgot: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/session/password/reset", map[string]any{"email": standalonePreviewUserEmail, "token": standalonePreviewResetToken, "new_password": fixturePassword}, nil, "", nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/session/password/reset: got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/session/logout", nil, adminCookie, adminSess["csrf"].(string), nil); rr.Code != http.StatusOK {
		t.Fatalf("POST /api/session/logout: got %d (%s)", rr.Code, rr.Body.String())
	}
}
