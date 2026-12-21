package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/standalone"
)

func TestStandalonePreviewFixture(t *testing.T) {
	origin := "http://" + browserFixtureAddr
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>standalone</body></html>")}}
	scopedURL, _ := pgtest.IsolatedSchema(t, "standalone_preview")
	f := setupFixtureWithURL(t, http.FileServerFS(static), nil, scopedURL, origin)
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
	if cfg["totp_enabled"] != true {
		t.Fatalf("expected totp_enabled=true, got %#v", cfg["totp_enabled"])
	}
	features, _ := cfg["features"].(map[string]any)
	if features["subscription"] != true {
		t.Fatalf("expected features.subscription=true, got %#v", features)
	}
	if features["mcp"] != true {
		t.Fatalf("expected features.mcp=true, got %#v", features)
	}
	agreement, _ := cfg["agreement"].(map[string]any)
	docs, _ := agreement["docs"].([]any)
	if agreement["enabled"] != true || len(docs) == 0 {
		t.Fatalf("expected agreement.enabled=true with at least one doc, got %#v", agreement)
	}
	firstDoc, _ := docs[0].(map[string]any)
	if firstDoc["id"] != "terms" {
		t.Fatalf("expected first agreement doc id=terms, got %#v", firstDoc)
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

	// Key list must mask key and last_used_ip, while POST create returns plaintext key once.
	rrKeysList := doReq(http.MethodGet, "/api/user/keys", nil, userCookie, "", nil)
	if strings.Contains(rrKeysList.Body.String(), standalonePreviewSampleKey) {
		t.Fatalf("GET /api/user/keys leaked plaintext key")
	}
	if !strings.Contains(rrKeysList.Body.String(), `"last_used_ip":"203.0.113.0/24"`) || strings.Contains(rrKeysList.Body.String(), "203.0.113.57") {
		t.Fatalf("GET /api/user/keys did not mask IPv4 last_used_ip: %s", rrKeysList.Body.String())
	}
	rrAdminKeys := doReq(http.MethodGet, "/api/user/keys", nil, adminCookie, "", nil)
	if !strings.Contains(rrAdminKeys.Body.String(), `"last_used_ip":"2001:db8:1:2::/64"`) || strings.Contains(rrAdminKeys.Body.String(), "2001:db8:1:2:3:4:5:6") {
		t.Fatalf("GET /api/user/keys (admin) did not mask IPv6 last_used_ip: %s", rrAdminKeys.Body.String())
	}
	rrKeyCreate := doReq(http.MethodPost, "/api/user/keys", map[string]any{
		"name": "CI Key", "group_id": 8, "quota_micros": 5_000_000,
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

	// Admin payment dashboard & plans routes return 200 through the standalone Gate.
	for _, p := range []string{
		"/api/admin/payment/dashboard?days=30&site_key=site-caowo",
		"/api/admin/payment/plans?site_key=site-caowo",
	} {
		rr := doReq(http.MethodGet, p, nil, adminCookie, "", nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: got %d (%s)", p, rr.Code, rr.Body.String())
		}
	}

	// Normal user usage endpoint respects model, group_id, api_key_id, and date filters.
	rrUsageModel := doReq(http.MethodGet, "/api/user/usage?model=gpt-5.4", nil, userCookie, "", nil)
	if rrUsageModel.Code != http.StatusOK {
		t.Fatalf("GET /api/user/usage?model=gpt-5.4: got %d (%s)", rrUsageModel.Code, rrUsageModel.Body.String())
	}
	if !strings.Contains(rrUsageModel.Body.String(), `"gpt-5.4"`) || strings.Contains(rrUsageModel.Body.String(), `"claude-sonnet-4-6"`) {
		t.Fatalf("model filter failed: %s", rrUsageModel.Body.String())
	}
	rrUsageGroup := doReq(http.MethodGet, "/api/user/usage?group_id=9", nil, userCookie, "", nil)
	if rrUsageGroup.Code != http.StatusOK {
		t.Fatalf("GET /api/user/usage?group_id=9: got %d (%s)", rrUsageGroup.Code, rrUsageGroup.Body.String())
	}
	if !strings.Contains(rrUsageGroup.Body.String(), `"claude-sonnet-4-6"`) || strings.Contains(rrUsageGroup.Body.String(), `"gpt-5.4"`) {
		t.Fatalf("group_id filter failed: %s", rrUsageGroup.Body.String())
	}
	rrUsageKeyMiss := doReq(http.MethodGet, "/api/user/usage?api_key_id=102", nil, userCookie, "", nil)
	if rrUsageKeyMiss.Code != http.StatusOK || !strings.Contains(rrUsageKeyMiss.Body.String(), `"items":[]`) {
		t.Fatalf("api_key_id filter expected empty items, got %d (%s)", rrUsageKeyMiss.Code, rrUsageKeyMiss.Body.String())
	}
	futureDay := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	rrUsageFuture := doReq(http.MethodGet, "/api/user/usage?start_date="+futureDay, nil, userCookie, "", nil)
	if rrUsageFuture.Code != http.StatusOK || !strings.Contains(rrUsageFuture.Body.String(), `"items":[]`) {
		t.Fatalf("start_date filter expected empty items, got %d (%s)", rrUsageFuture.Code, rrUsageFuture.Body.String())
	}
	pastDay := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
	rrUsagePast := doReq(http.MethodGet, "/api/user/usage?end_date="+pastDay, nil, userCookie, "", nil)
	if rrUsagePast.Code != http.StatusOK || !strings.Contains(rrUsagePast.Body.String(), `"items":[]`) {
		t.Fatalf("end_date filter expected empty items, got %d (%s)", rrUsagePast.Code, rrUsagePast.Body.String())
	}

	// Redeem history normalizes zero group_id cleanly instead of emitting "0".
	rrRedeemHist := doReq(http.MethodGet, "/api/user/redeem/history", nil, userCookie, "", nil)
	if rrRedeemHist.Code != http.StatusOK || strings.Contains(rrRedeemHist.Body.String(), `"group_id":"0"`) {
		t.Fatalf("GET /api/user/redeem/history invalid: %d (%s)", rrRedeemHist.Code, rrRedeemHist.Body.String())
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

func TestStandalonePreviewMCPFlow(t *testing.T) {
	origin := "http://" + browserFixtureAddr
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>standalone</body></html>")}}
	scopedURL, _ := pgtest.IsolatedSchema(t, "standalone_mcp")
	f := setupFixtureWithURL(t, http.FileServerFS(static), nil, scopedURL, origin)
	f.applyDefaultPreviewSeed(true)
	if _, err := configureStandalonePreview(t, f, http.FileServerFS(static), nil, origin, "standalone-preview-test-mcp-key-32b"); err != nil {
		t.Fatalf("configureStandalonePreview: %v", err)
	}
	doReq := func(method, target string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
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
		rr := httptest.NewRecorder()
		f.app.ServeHTTP(rr, req)
		return rr
	}
	// Login as admin (with TOTP).
	rrChal := doReq(http.MethodPost, "/api/session/login", map[string]any{"email": standalonePreviewAdminEmail, "password": fixturePassword}, nil, "")
	chal := object(t, rrChal.Body.Bytes())
	rrAdmin := doReq(http.MethodPost, "/api/session/login/2fa", map[string]any{"challenge_id": chal["challenge_id"], "totp_code": standalonePreviewTOTPCode}, nil, "")
	adminSess := object(t, rrAdmin.Body.Bytes())
	adminCSRF, _ := adminSess["csrf"].(string)
	var adminCookie *http.Cookie
	for _, ck := range rrAdmin.Result().Cookies() {
		if ck.Name == standalone.CookieName {
			adminCookie = ck
		}
	}
	// Config uses /api/v1/mcp (not legacy /mcp/sse).
	rrCfg := doReq(http.MethodGet, "/api/user/mcp/config", nil, adminCookie, "")
	if rrCfg.Code != http.StatusOK || !strings.Contains(rrCfg.Body.String(), "/api/v1/mcp") || strings.Contains(rrCfg.Body.String(), "/mcp/sse") {
		t.Fatalf("GET /api/user/mcp/config unexpected: %d %s", rrCfg.Code, rrCfg.Body.String())
	}
	// Grants list includes client_id.
	rrGrants := doReq(http.MethodGet, "/api/user/mcp/grants", nil, adminCookie, "")
	if rrGrants.Code != http.StatusOK || !strings.Contains(rrGrants.Body.String(), `"client_id":"mcp_client_demo_01"`) {
		t.Fatalf("GET /api/user/mcp/grants unexpected: %d %s", rrGrants.Code, rrGrants.Body.String())
	}
	// Preview returns client_id and scope.
	const challenge = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	const redirectURI = "http://127.0.0.1:54123/callback"
	rrPrev := doReq(http.MethodGet, "/api/user/mcp/authorize?response_type=code&client_id=mcp_client_demo_01&redirect_uri="+redirectURI+"&code_challenge="+challenge+"&code_challenge_method=S256&resource="+previewMCPResource+"&scope=mcp&state=s1", nil, adminCookie, "")
	if rrPrev.Code != http.StatusOK || !strings.Contains(rrPrev.Body.String(), `"client_id":"mcp_client_demo_01"`) || !strings.Contains(rrPrev.Body.String(), `"scope":"mcp"`) {
		t.Fatalf("GET /api/user/mcp/authorize unexpected: %d %s", rrPrev.Code, rrPrev.Body.String())
	}
	authObj := map[string]any{
		"response_type":         "code",
		"client_id":             "mcp_client_demo_01",
		"redirect_uri":          redirectURI,
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
		"resource":              previewMCPResource,
		"scope":                 "mcp",
		"state":                 "s1",
	}
	// Admin write without TOTP -> 403 totp_required.
	rrNeedTOTP := doReq(http.MethodPost, "/api/user/mcp/authorize", map[string]any{"authorization": authObj, "approved": true, "scope": "admin", "read_only": false}, adminCookie, adminCSRF)
	if rrNeedTOTP.Code != http.StatusForbidden || !strings.Contains(rrNeedTOTP.Body.String(), `"totp_required"`) {
		t.Fatalf("admin write without TOTP expected 403 totp_required, got %d %s", rrNeedTOTP.Code, rrNeedTOTP.Body.String())
	}
	// Admin write with TOTP -> 200 redirect_url matching origin+path with state.
	rrApprove := doReq(http.MethodPost, "/api/user/mcp/authorize", map[string]any{"authorization": authObj, "approved": true, "scope": "admin", "read_only": false, "totp": standalonePreviewTOTPCode}, adminCookie, adminCSRF)
	if rrApprove.Code != http.StatusOK || !strings.Contains(rrApprove.Body.String(), redirectURI) || !strings.Contains(rrApprove.Body.String(), "state=s1") {
		t.Fatalf("admin write approve unexpected: %d %s", rrApprove.Code, rrApprove.Body.String())
	}
	// Revoke returns {revoked:true}.
	rrRev := doReq(http.MethodDelete, "/api/user/mcp/grants/mcp_grant_demo_01", nil, adminCookie, adminCSRF)
	if rrRev.Code != http.StatusOK || !strings.Contains(rrRev.Body.String(), `"revoked":true`) {
		t.Fatalf("DELETE grant unexpected: %d %s", rrRev.Code, rrRev.Body.String())
	}
}

func TestStandalonePreviewPluginUIAndUploadAuth(t *testing.T) {
	origin := "http://" + browserFixtureAddr
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>standalone</body></html>")}}
	scopedURL, _ := pgtest.IsolatedSchema(t, "standalone_preview_plugins")
	f := setupFixtureWithURL(t, http.FileServerFS(static), nil, scopedURL, origin)
	f.applyDefaultPreviewSeed(true)
	mock, err := configureStandalonePreview(t, f, http.FileServerFS(static), nil, origin, "standalone-preview-test-plugin-key-32b")
	if err != nil {
		t.Fatalf("configureStandalonePreview: %v", err)
	}
	mux := newPreviewMux(f, mock)

	doJSON := func(method, target string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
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
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	doUpload := func(cookie *http.Cookie, csrf, totp string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("plugin", "fx5-demo.s2plugin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte{'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}); err != nil {
			t.Fatal(err)
		}
		if totp != "" {
			if err := mw.WriteField("totp", totp); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, origin+"/api/admin/gateway-plugins/upload?site_key="+previewSingleSiteKey, &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Origin", origin)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	sessionCookie := func(rr *httptest.ResponseRecorder) *http.Cookie {
		for _, ck := range rr.Result().Cookies() {
			if ck.Name == standalone.CookieName {
				return ck
			}
		}
		t.Fatalf("missing standalone session cookie")
		return nil
	}

	// Admin login (with 2FA).
	rrChal := doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": standalonePreviewAdminEmail, "password": fixturePassword}, nil, "")
	chal := object(t, rrChal.Body.Bytes())
	rrAdmin := doJSON(http.MethodPost, "/api/session/login/2fa", map[string]any{"challenge_id": chal["challenge_id"], "totp_code": standalonePreviewTOTPCode}, nil, "")
	adminSess := object(t, rrAdmin.Body.Bytes())
	adminCSRF, _ := adminSess["csrf"].(string)
	adminCookie := sessionCookie(rrAdmin)

	// Admin can create plugin UI session and load the proxied iframe document from previewMux.
	rrUI := doJSON(http.MethodPost, "/api/admin/gateway-plugins/1/ui-session?site_key="+previewSingleSiteKey, map[string]any{}, adminCookie, adminCSRF)
	if rrUI.Code != http.StatusOK {
		t.Fatalf("admin ui-session expected 200, got %d (%s)", rrUI.Code, rrUI.Body.String())
	}
	uiData := object(t, rrUI.Body.Bytes())
	uiURL, _ := uiData["url"].(string)
	uiPath, _, _ := strings.Cut(uiURL, "#")
	if !strings.HasPrefix(uiPath, "/api/v1/plugin-ui/") {
		t.Fatalf("unexpected plugin ui url: %q", uiURL)
	}
	rrFrame := doJSON(http.MethodGet, uiPath, nil, nil, "")
	if rrFrame.Code != http.StatusOK || !strings.Contains(rrFrame.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("GET %s expected 200 text/html, got %d (%s)", uiPath, rrFrame.Code, rrFrame.Header().Get("Content-Type"))
	}

	// Admin can upload a valid .s2plugin ZIP package.
	rrUp := doUpload(adminCookie, adminCSRF, standalonePreviewTOTPCode)
	if rrUp.Code != http.StatusCreated {
		t.Fatalf("admin plugin upload expected 201, got %d (%s)", rrUp.Code, rrUp.Body.String())
	}

	// Regular user receives 403 on both ui-session and upload.
	rrUser := doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": standalonePreviewUserEmail, "password": fixturePassword}, nil, "")
	userSess := object(t, rrUser.Body.Bytes())
	userCSRF, _ := userSess["csrf"].(string)
	userCookie := sessionCookie(rrUser)

	rrUserUI := doJSON(http.MethodPost, "/api/admin/gateway-plugins/1/ui-session?site_key="+previewSingleSiteKey, map[string]any{}, userCookie, userCSRF)
	if rrUserUI.Code != http.StatusForbidden {
		t.Fatalf("regular user ui-session expected 403, got %d (%s)", rrUserUI.Code, rrUserUI.Body.String())
	}
	rrUserUp := doUpload(userCookie, userCSRF, "")
	if rrUserUp.Code != http.StatusForbidden {
		t.Fatalf("regular user plugin upload expected 403, got %d (%s)", rrUserUp.Code, rrUserUp.Body.String())
	}
}
