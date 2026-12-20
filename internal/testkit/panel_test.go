package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"sub2api-panel/internal/platform"
)

func TestPanelSmoke(t *testing.T) {
	f := setupOperatorFixture(t, true)
	f.panel.DevAccounts = nil
	v := operatorBrowser(t, f.app, "viewer@example.test")
	a := operatorBrowser(t, f.app, "admin@example.test")
	if devs, _ := v.expect("GET", "/config", "", 200)["dev_accounts"].([]any); len(devs) != 0 {
		t.Fatalf("development accounts leaked outside the browser fixture: %#v", devs)
	}
	a.expect("GET", withSiteKey("/admin/users", previewSingleSiteKey), "", 200)
	accounts := a.expect("GET", withSiteKey("/admin/accounts?platform=openai", previewSingleSiteKey), "", 200)["items"].([]any)[0].(map[string]any)
	if accounts["extra"] != nil || accounts["credentials"] != nil || accounts["name"] != "Demo upstream" {
		t.Fatal(accounts)
	}
	quota := a.expect("GET", withSiteKey("/admin/accounts/5/quota", previewSingleSiteKey), "", 200)["five_hours"].(map[string]any)
	if len(quota) != 2 || quota["percent_used"] != float64(25) {
		t.Fatal(quota)
	}
	res := a.request("POST", withSiteKey("/admin/accounts/5/test", previewSingleSiteKey), `{}`)
	checkResponse(t, res, http.StatusNotImplemented)
	a.expect("PUT", withSiteKey("/admin/accounts/5/scheduling", previewSingleSiteKey), `{"schedulable":false}`, 200)
	if f.scheduled.Load() {
		t.Fatal("schedule did not change")
	}
}

func TestSessionAndRoleBoundaries(t *testing.T) {
	f := setupOperatorFixture(t, true)
	v := operatorBrowser(t, f.app, "viewer@example.test")
	a := operatorBrowser(t, f.app, "admin@example.test")
	// Unauthenticated probe returns 200 authenticated=false (zero noisy 401 on public pages).
	anonProbe := v.send(httptest.NewRequest("GET", fixtureOrigin+"/api/session", nil))
	checkResponse(t, anonProbe, 200)
	if object(t, anonProbe.Body.Bytes())["authenticated"] != false {
		t.Fatalf("expected authenticated=false for anonymous /session, got %s", anonProbe.Body.String())
	}
	// Protected endpoints without cookie must be rejected with 401.
	r := httptest.NewRequest("GET", fixtureOrigin+"/api/session/devices", nil)
	checkResponse(t, v.send(r), 401)
	// Mutating requests without CSRF token or with wrong Origin must be rejected with 403.
	r = httptest.NewRequest("POST", fixtureOrigin+"/api/session/logout", nil)
	r.AddCookie(v.cookie)
	r.Header.Set("Origin", fixtureOrigin)
	checkResponse(t, v.send(r), 403)
	r = v.signRequest("POST", "/session/logout", "")
	r.Header.Set("Origin", "https://other.example.test")
	checkResponse(t, v.send(r), 403)
	r = v.signRequest("POST", "/session/logout", "")
	r.Header.Del("X-CSRF-Token")
	checkResponse(t, v.send(r), 403)
	// Cross-operator session device revocation must be rejected with 403.
	ops := operatorBrowser(t, f.app, "ops@example.test")
	vDevices := v.expect("GET", "/session/devices", "", 200)
	items, _ := vDevices["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("expected active session device for viewer, got %v", vDevices)
	}
	vFirstID := int64(items[0].(map[string]any)["id"].(float64))
	ops.expect("DELETE", fmt.Sprintf("/session/devices/%d", vFirstID), "", 403)
	v.expect("GET", withSiteKey("/admin/users", previewSingleSiteKey), "", 200)
	v.expect("GET", "/admin/settings-tools/panel-update", "", 403)
	v.expect("POST", "/admin/settings-tools/panel-update", `{"version":"0.1.0001"}`, 403)
	v.expect("POST", withSiteKey("/admin/users/batch-enable", previewSingleSiteKey), `{"user_ids":[2]}`, 403)
	a.expect("POST", "/admin/settings-tools/panel-update", `{"version":"0.1.0001"}`, 503)
	if status := a.expect("GET", "/admin/settings-tools/panel-update", "", 200); status["configured"] != false {
		t.Fatal("unmanaged panel should report online updates disabled")
	}
	v.expect("POST", "/session/logout", "", 200)
	if afterLogout := v.expect("GET", "/session", "", 200); afterLogout["authenticated"] != false {
		t.Fatalf("expected authenticated=false after logout, got %v", afterLogout)
	}
	v.expect("GET", "/session/devices", "", 401)
	// Logout on an already-revoked session clears cookie cleanly and stays idempotent.
	v.expect("POST", "/session/logout", "", 200)
}

func TestPanelUpdateAdminFlow(t *testing.T) {
	f := setupOperatorFixture(t, false)
	setupUpdateFixture(t, f)
	admin := operatorBrowser(t, f.app, "admin@example.test")
	const path = "/admin/settings-tools/panel-update"
	admin.expect("GET", path, "", 200)
	admin.expect("GET", path+"/release", "", 200)
	job := admin.expect("POST", path, `{"version":"0.1.0001"}`, 202)
	if job["phase"] != "queued" || job["to"] != "0.1.0001" {
		t.Fatalf("unexpected queued job: %v", job)
	}
	admin.expect("POST", path, `{"version":"0.1.0001"}`, 409)
	admin.expect("POST", "/session/logout", "", 200)
	admin = operatorBrowser(t, f.app, "admin@example.test")
	status := admin.expect("GET", path, "", 200)
	if stored, ok := status["job"].(map[string]any); !ok || stored["id"] != job["id"] {
		t.Fatalf("re-login lost latest update job: %v", status)
	}
}

func TestFieldErrorAndConflictContract(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/test", nil)
	rec := httptest.NewRecorder()
	req, end := platform.TraceRequest(req, rec, "POST /api/test")
	end()
	platform.WriteError(rec, req, platform.FailFields(map[string]string{"name": "名称不能为空", "allowed_ips": "CIDR 格式有误"}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var out platform.ProblemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Code != "invalid_input" || out.Fields["name"] != "名称不能为空" || out.Fields["allowed_ips"] != "CIDR 格式有误" || out.ID == "" {
		t.Fatalf("unexpected field error payload: %+v", out)
	}

	conflictErr := platform.TranslateUpstream(platform.UpstreamStatus{Status: http.StatusConflict})
	var prob *platform.Problem
	if conflictErr == nil || conflictErr.Error() != "conflict" {
		t.Fatalf("expected 409 upstream status to map to conflict, got %v", conflictErr)
	}
	_ = prob
}
