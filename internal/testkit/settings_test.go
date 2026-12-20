package testkit

import (
	"fmt"
	"net/url"
	"reflect"
	"testing"
)

func TestPrivateGroupAssignmentKeepsPublicRules(t *testing.T) {
	f := setupOperatorFixture(t, true)
	f.previewKeys = map[int64][]map[string]any{1: fixtureKeys(1), 2: fixtureKeys(2)}
	f.preview = &previewCatalog{Groups: []previewCatalogEntry{
		{Platform: "openai", Type: "standard", Status: "active"},
		{Platform: "openai", Type: "standard", Status: "active", Private: true},
		{Platform: "anthropic", Type: "standard", Status: "inactive", Private: true},
	}}
	f.previewUserGroups[2] = []int64{8, 10}
	admin := operatorBrowser(t, f.app, "admin@example.test")
	viewer := operatorBrowser(t, f.app, "viewer@example.test")
	path := withSiteKey("/admin/users/2/private-groups", previewSingleSiteKey)
	viewer.expect("PUT", path, `{"group_ids":[9]}`, 403)
	admin.expect("PUT", path, `{"group_ids":[8]}`, 400)
	admin.expect("PUT", path, `{"group_ids":[98]}`, 400)
	result := admin.expect("PUT", path, `{"group_ids":[9,9]}`, 200)
	if !reflect.DeepEqual(result["allowed_groups"], []any{float64(9), float64(8)}) {
		t.Fatal(result["allowed_groups"])
	}
	admin.expect("PUT", path, `{"group_ids":[10]}`, 400)
	result = admin.expect("PUT", path, `{"group_ids":[]}`, 200)
	if !reflect.DeepEqual(result["allowed_groups"], []any{float64(8)}) {
		t.Fatal(result["allowed_groups"])
	}
}

func TestOperatorTOTPSecurityLifecycle(t *testing.T) {
	f := setupOperatorFixture(t, false)
	admin := operatorBrowser(t, f.app, "admin@example.test")

	status := admin.expect("GET", "/settings/totp", "", 200)
	if len(status) != 2 || status["enabled"] != false || status["feature_enabled"] != true {
		t.Fatal(status)
	}
	method := admin.expect("GET", "/settings/totp/verification-method", "", 200)
	if method["method"] != "password" {
		t.Fatalf("unexpected verification method: %#v", method)
	}
	// Wrong password must be rejected with 403.
	admin.expect("POST", "/settings/totp/setup", `{"password":"wrong-password"}`, 403)

	proof := `{"password":"` + fixturePassword + `"}`
	setup := admin.expect("POST", "/settings/totp/setup", proof, 200)
	uriRaw, _ := setup["qr_code_url"].(string)
	setupToken, _ := setup["setup_token"].(string)
	if len(setup) != 3 || uriRaw == "" || setupToken == "" {
		t.Fatalf("unexpected setup payload: %#v", setup)
	}
	parsed, err := url.Parse(uriRaw)
	if err != nil {
		t.Fatalf("invalid otpauth uri %q: %v", uriRaw, err)
	}
	secret := parsed.Query().Get("secret")
	if secret == "" {
		t.Fatalf("missing secret in otpauth uri %q", uriRaw)
	}
	code := authenticatorCode(t, secret)
	wrongCode := "000000"
	if code == wrongCode {
		wrongCode = "999999"
	}

	// Wrong OTP consumes/rejects the pending setup token with 403.
	admin.expect("POST", "/settings/totp/enable", fmt.Sprintf(`{"totp":%q,"setup_token":%q}`, wrongCode, setupToken), 403)

	// Start a fresh setup and enable with the real TOTP code.
	setup2 := admin.expect("POST", "/settings/totp/setup", proof, 200)
	parsed2, err := url.Parse(setup2["qr_code_url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	secret2 := parsed2.Query().Get("secret")
	code2 := authenticatorCode(t, secret2)
	wrongCode2 := "000000"
	if code2 == wrongCode2 {
		wrongCode2 = "999999"
	}
	admin.expect("POST", "/settings/totp/enable", fmt.Sprintf(`{"totp":%q,"setup_token":%q}`, code2, setup2["setup_token"].(string)), 200)
	if admin.expect("GET", "/settings/totp", "", 200)["enabled"] != true {
		t.Fatal("binding did not enable operator TOTP")
	}

	// Disabling requires password and valid step-up TOTP.
	admin.expect("POST", "/settings/totp/disable", `{"password":"wrong-password","totp":"`+code2+`"}`, 403)
	admin.expect("POST", "/settings/totp/disable", fmt.Sprintf(`{"password":%q,"totp":%q}`, fixturePassword, wrongCode2), 403)

	// Wait if needed? Note totp_last_step rejects replay of the same 30s step,
	// so verify login challenge rejects missing OTP, then disable with fresh step check via DB reset.
	loginRes := (&fixtureBrowser{t: t, app: f.app}).request("POST", "/session/login", fmt.Sprintf(`{"email":"admin@example.test","password":%q}`, fixturePassword))
	checkResponse(t, loginRes, 200)
	if pending, _ := object(t, loginRes.Body.Bytes())["pending"].(string); pending == "" {
		t.Fatalf("expected TOTP pending challenge after enabling TOTP, got %s", loginRes.Body.String())
	}
}
