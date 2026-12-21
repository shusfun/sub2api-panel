package testkit

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUsersBillingParityEndpoints(t *testing.T) {
	f := setupOperatorFixture(t, true)
	admin := operatorBrowser(t, f.app, "admin@example.test")

	// 1. User Attribute Schema CRUD
	rec := admin.request("GET", withSiteKey("/admin/user-attributes/all", previewSingleSiteKey), "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"key":"company"`) {
		t.Fatalf("GET /admin/user-attributes/all: %d %s", rec.Code, rec.Body.String())
	}
	created := admin.expect("POST", withSiteKey("/admin/user-attributes", previewSingleSiteKey), `{"key":"dept","label":"部门","type":"select","required":true,"options":[{"value":"eng","label":"eng"}]}`, 201)
	if created["key"] != "dept" {
		t.Fatalf("POST /admin/user-attributes: %#v", created)
	}
	updated := admin.expect("PUT", withSiteKey("/admin/user-attributes/1", previewSingleSiteKey), `{"key":"company","label":"公司","type":"text","required":true,"enabled":false}`, 200)
	if updated["enabled"] != false {
		t.Fatalf("PUT /admin/user-attributes/1: %#v", updated)
	}
	admin.expect("PUT", withSiteKey("/admin/user-attributes/reorder", previewSingleSiteKey), `{"ids":[2,1]}`, 200)
	admin.expect("DELETE", withSiteKey("/admin/user-attributes/1", previewSingleSiteKey), "", 200)

	// 2. Batch enable users
	batch := admin.expect("POST", withSiteKey("/admin/users/batch-enable", previewSingleSiteKey), `{"user_ids":[2]}`, 200)
	if batch["affected"] != float64(1) {
		t.Fatalf("POST /admin/users/batch-enable: %#v", batch)
	}

	// 3. Admin API key extended PUT & DELETE (secret must stay masked / never leaked)
	keyPut := admin.expect("PUT", withSiteKey("/admin/api-keys/1", previewSingleSiteKey), `{"status":"disabled","quota_micros":50000000,"reset_usage":true,"rate_multiplier":1.5,"allowed_groups":[1],"ip_whitelist":["1.2.3.4"],"ip_blacklist":["5.6.7.8"]}`, 200)
	encoded, _ := json.Marshal(keyPut)
	if strings.Contains(string(encoded), fixtureLeak) {
		t.Fatalf("PUT /admin/api-keys/1 leaked secret: %s", string(encoded))
	}
	admin.expect("DELETE", withSiteKey("/admin/api-keys/1", previewSingleSiteKey), "", 200)

	// 4. Subscriptions search query
	admin.expect("GET", withSiteKey("/admin/subscriptions?search=user", previewSingleSiteKey), "", 200)

	// 5. Redeem code single delete
	admin.expect("DELETE", withSiteKey("/admin/redeem-codes/51", previewSingleSiteKey), "", 200)
}
