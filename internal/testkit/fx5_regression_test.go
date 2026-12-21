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

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
)

func TestStatefulUserBalanceFixture(t *testing.T) {
	scopedURL, _ := pgtest.IsolatedSchema(t, "fx5_balance")
	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL)
	f.applyDefaultPreviewSeed(true)
	if err := seedFleetPreview(context.Background(), f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seedFleetPreview: %v", err)
	}
	if _, _, err := f.startPreviewGateSpecs(t, context.Background(), previewSiteSpecs()[:1]); err != nil {
		t.Fatalf("startPreviewGateSpecs: %v", err)
	}

	admin := operatorBrowser(t, f.app, "admin@example.test")

	readBalance := func() int64 {
		t.Helper()
		res := admin.request(http.MethodGet, withSiteKey("/admin/users/2", previewSingleSiteKey), "")
		checkResponse(t, res, http.StatusOK)
		var out struct {
			BalanceMicros int64 `json:"balance_micros"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode user: %v (%s)", err, res.Body.String())
		}
		return out.BalanceMicros
	}

	// Initial balance follows the unified previewFleetUsers() source for (site-caowo, 2) = 640_000_000.
	if got := readBalance(); got != 640_000_000 {
		t.Fatalf("initial balance = %d, want 640000000", got)
	}
	// add 12.340000 -> 652.340000
	admin.expect(http.MethodPost, withSiteKey("/admin/users/2/balance", previewSingleSiteKey), `{"operation":"add","source":"gift","balance_micros":12340000}`, http.StatusOK)
	if got := readBalance(); got != 652_340_000 {
		t.Fatalf("after add balance = %d, want 652340000", got)
	}
	// subtract 0.340000 -> 652.000000
	admin.expect(http.MethodPost, withSiteKey("/admin/users/2/balance", previewSingleSiteKey), `{"operation":"subtract","source":"correction_clawback","balance_micros":340000}`, http.StatusOK)
	if got := readBalance(); got != 652_000_000 {
		t.Fatalf("after subtract balance = %d, want 652000000", got)
	}
	// subtract exceeding balance -> 400 and balance unchanged
	admin.expect(http.MethodPost, withSiteKey("/admin/users/2/balance", previewSingleSiteKey), `{"operation":"subtract","source":"correction_clawback","balance_micros":999000000}`, http.StatusBadRequest)
	if got := readBalance(); got != 652_000_000 {
		t.Fatalf("after rejected subtract balance = %d, want 652000000", got)
	}
	// set 100.123456 (sub-cent micro precision) -> 100123456
	admin.expect(http.MethodPost, withSiteKey("/admin/users/2/balance", previewSingleSiteKey), `{"operation":"set","source":"correction_clawback","balance_micros":100123456}`, http.StatusOK)
	if got := readBalance(); got != 100_123_456 {
		t.Fatalf("after set precision balance = %d, want 100123456", got)
	}
	// set 0 -> 0
	admin.expect(http.MethodPost, withSiteKey("/admin/users/2/balance", previewSingleSiteKey), `{"operation":"set","source":"correction_clawback","balance_micros":0}`, http.StatusOK)
	if got := readBalance(); got != 0 {
		t.Fatalf("after set zero balance = %d, want 0", got)
	}
}

func TestSiteStepUpRequiredFixtureHK01(t *testing.T) {
	scopedURL, _ := pgtest.IsolatedSchema(t, "fx5_step_up")
	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL)
	f.applyDefaultPreviewSeed(true)
	if err := seedFleetPreview(context.Background(), f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seedFleetPreview: %v", err)
	}
	// Start both site-caowo (normal) and site-hk-01 (step_up_enabled).
	if _, _, err := f.startPreviewGateSpecs(t, context.Background(), previewSiteSpecs()[:2]); err != nil {
		t.Fatalf("startPreviewGateSpecs: %v", err)
	}

	admin := operatorBrowser(t, f.app, "admin@example.test")
	const wantHint = "该站点开启了官方敏感操作二次验证，中控台无法代为执行，请在该站点的单站面板中操作。"

	assertStepUp409 := func(label, method, target, body string) {
		t.Helper()
		res := admin.request(method, target, body)
		if res.Code != http.StatusConflict {
			t.Fatalf("%s: expected 409, got %d (%s)", label, res.Code, res.Body.String())
		}
		var prob platform.ProblemResponse
		if err := json.Unmarshal(res.Body.Bytes(), &prob); err != nil {
			t.Fatalf("%s: decode problem: %v", label, err)
		}
		if prob.Code != "site_step_up_required" || prob.Hint != wantHint {
			t.Fatalf("%s: got code=%q hint=%q, want site_step_up_required / %q", label, prob.Code, prob.Hint, wantHint)
		}
	}

	// Read endpoints on site-hk-01 continue to work normally.
	if res := admin.request(http.MethodGet, withSiteKey("/admin/gateway-plugins", "site-hk-01"), ""); res.Code != http.StatusOK {
		t.Fatalf("GET gateway-plugins on site-hk-01 expected 200, got %d (%s)", res.Code, res.Body.String())
	}
	if res := admin.request(http.MethodGet, withSiteKey("/admin/backups", "site-hk-01"), ""); res.Code != http.StatusOK {
		t.Fatalf("GET backups on site-hk-01 expected 200, got %d (%s)", res.Code, res.Body.String())
	}

	// High-sensitivity writes on site-hk-01 return 409 site_step_up_required.
	assertStepUp409("plugin disable", http.MethodPost, withSiteKey("/admin/gateway-plugins/1/disable", "site-hk-01"), `{}`)
	assertStepUp409("plugin enable", http.MethodPost, withSiteKey("/admin/gateway-plugins/1/enable", "site-hk-01"), `{"rollout_percent":50}`)
	assertStepUp409("plugin config put", http.MethodPut, withSiteKey("/admin/gateway-plugins/1/config", "site-hk-01"), `{"config":{"timeout_ms":9000}}`)
	assertStepUp409("plugin test", http.MethodPost, withSiteKey("/admin/gateway-plugins/1/test", "site-hk-01"), `{}`)
	assertStepUp409("plugin delete", http.MethodDelete, withSiteKey("/admin/gateway-plugins/2", "site-hk-01"), `{}`)
	assertStepUp409("dm backup create", http.MethodPost, withSiteKey("/admin/data-management/backups", "site-hk-01"), `{"backup_type":"full"}`)
	assertStepUp409("dm s3 profile activate", http.MethodPost, withSiteKey("/admin/data-management/s3/profiles/s3-primary/activate", "site-hk-01"), `{}`)
	assertStepUp409("backup create", http.MethodPost, withSiteKey("/admin/backups", "site-hk-01"), `{}`)
	assertStepUp409("backup s3 put", http.MethodPut, withSiteKey("/admin/backups/s3-config", "site-hk-01"), `{"endpoint":"https://s3.example.test","region":"us-east-1","bucket":"b"}`)
	assertStepUp409("backup image-storage put", http.MethodPut, withSiteKey("/admin/backups/image-storage", "site-hk-01"), `{"enabled":true,"bucket":"images"}`)

	// Plugin multipart upload on site-hk-01 returns 409 site_step_up_required.
	var upBody bytes.Buffer
	mw := multipart.NewWriter(&upBody)
	part, err := mw.CreateFormFile("plugin", "hk-step-up.s2plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte{'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	upReq := httptest.NewRequest(http.MethodPost, fixtureOrigin+"/api/admin/gateway-plugins/upload?site_key=site-hk-01", &upBody)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Origin", fixtureOrigin)
	upReq.Header.Set("X-CSRF-Token", admin.csrf)
	upReq.AddCookie(admin.cookie)
	upRec := admin.send(upReq)
	if upRec.Code != http.StatusConflict || !strings.Contains(upRec.Body.String(), `"site_step_up_required"`) {
		t.Fatalf("plugin upload on site-hk-01 expected 409 site_step_up_required, got %d (%s)", upRec.Code, upRec.Body.String())
	}

	// Same operations on site-caowo remain allowed.
	admin.expect(http.MethodPost, withSiteKey("/admin/gateway-plugins/1/test", "site-caowo"), `{}`, http.StatusOK)
	admin.expect(http.MethodPost, withSiteKey("/admin/data-management/backups", "site-caowo"), `{"backup_type":"full"}`, http.StatusAccepted)
}
