package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/observe"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/server/system"
)

func TestPreviewAllWorkspaceAndSettingRoutes(t *testing.T) {
	f := setupOperatorFixture(t, true)
	admin := operatorBrowser(t, f.app, "admin@example.test")

	for _, section := range system.SettingCatalog {
		if section.ID == "access-keys" || section.ID == "connection" {
			continue
		}
		admin.expect("GET", withSiteKey("/admin/settings/"+section.ID, previewSingleSiteKey), "", http.StatusOK)
	}

	siteEndpoints := []string{
		"/admin/audit-logs",
		"/admin/settings-tools/mail/templates",
		"/admin/settings-tools/mail/templates/verify_code/zh",
		"/admin/settings-tools/admin-key",
		"/admin/settings-tools/access-keys",
		"/admin/settings-tools/connection",
		"/admin/settings-tools/system",
		"/admin/user-attributes",
		"/admin/users/2/attributes",
		"/admin/users/2/platform-quotas",
	}
	for _, ep := range siteEndpoints {
		checkResponse(t, admin.request("GET", withSiteKey(ep, previewSingleSiteKey), ""), http.StatusOK)
	}
	auditItems, _ := admin.expect("GET", withSiteKey("/admin/audit-logs", previewSingleSiteKey), "", http.StatusOK)["items"].([]any)
	if len(auditItems) > 0 {
		id := auditItems[0].(map[string]any)["id"]
		checkResponse(t, admin.request("GET", withSiteKey(fmt.Sprintf("/admin/audit-logs/%v", id), previewSingleSiteKey), ""), http.StatusOK)
	}
	checkResponse(t, admin.request("GET", withSiteKey("/admin/audit-logs/999999999", previewSingleSiteKey), ""), http.StatusNotFound)
	for _, ep := range []string{"/settings/profile", "/settings/totp"} {
		checkResponse(t, admin.request("GET", ep, ""), http.StatusOK)
	}
}

func TestPreviewModelCatalog(t *testing.T) {
	f := setupOperatorFixture(t, true)
	wantModels := previewModelIDs("composite")
	if len(wantModels) != 18 {
		t.Fatalf("expected 18 models, got %d", len(wantModels))
	}
	var records []map[string]any
	now := time.Now()
	for i := range wantModels {
		for user := 1; user <= 3; user++ {
			records = append(records, map[string]any{
				"id": i*3 + user, "user_id": user, "api_key_id": 1000 + user, "created_at": now,
				"model": fmt.Sprintf("sample-model-%02d", i+1), "input_tokens": 10, "output_tokens": 1,
				"cache_read_tokens": 2, "cache_creation_tokens": 3, "actual_cost": 0.5,
			})
		}
	}
	dir := t.TempDir()
	usagePath, catalogPath := filepath.Join(dir, "usage.json"), filepath.Join(dir, "catalog.json")
	payload, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usagePath, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.loadPreviewUsage(usagePath); err != nil {
		t.Fatal(err)
	}
	if err := f.loadPreviewCatalog(catalogPath); err != nil {
		t.Fatal(err)
	}
	admin := operatorBrowser(t, f.app, "admin@example.test")
	opsSite := operatorBrowser(t, f.app, previewSingleSiteOperatorEmail)
	compositeID := previewGroupBase + len(f.preview.Groups) - 1
	query := url.Values{"period": {"7d"}, "user_id": {"all"}, "analysis": {"models"}}
	oldScope := observe.DashboardScopeForPrincipal(f.panel, core.CenterPrincipalRef(1), query, true)
	f.panel.UsageSampleVersion = previewSampleVersion
	if observe.DashboardScopeForPrincipal(f.panel, core.CenterPrincipalRef(1), query, true) == oldScope {
		t.Fatal("preview version reused the old dashboard scope")
	}
	for _, provider := range previewModelCatalog {
		model := provider.models[0].ID
		route := f.previewRoutes[model]
		group := fmt.Sprintf("/admin/groups/%d", route.group.ID)
		account := fmt.Sprintf("/admin/accounts/%d", route.account.ID)
		want := previewModelIDs(provider.platform)
		for _, path := range []string{group + "/model-candidates", "/admin/channels/sync-models?platform=" + provider.platform} {
			var result struct {
				Models []string `json:"models"`
			}
			response := admin.request("GET", withSiteKey(path, previewSingleSiteKey), "")
			checkResponse(t, response, 200)
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || !slices.Equal(result.Models, want) {
				t.Fatal(path, result, err)
			}
		}
		var candidates []previewModel
		response := admin.request("GET", withSiteKey(account+"/models", previewSingleSiteKey), "")
		checkResponse(t, response, 200)
		if err := json.Unmarshal(response.Body.Bytes(), &candidates); err != nil || len(candidates) != len(want) {
			t.Fatal(account, candidates, err)
		}
		for i, candidate := range candidates {
			if candidate.ID != want[i] || candidate.Name != provider.models[i].Name {
				t.Fatal(account, candidate)
			}
		}
		response = admin.request("POST", withSiteKey(account+"/test", previewSingleSiteKey), fmt.Sprintf(`{"model_id":%q}`, model))
		checkResponse(t, response, http.StatusNotImplemented)
		decision := admin.expect("POST", withSiteKey(fmt.Sprintf("/admin/groups/%d/composite-routes/preview", compositeID), previewSingleSiteKey), fmt.Sprintf(`{"model":%q}`, model), 200)
		if decision["matched"] != true || decision["target_platform"] != provider.platform || decision["upstream_model"] != model {
			t.Fatal(decision)
		}
	}
	opsSite.expect("GET", withSiteKey("/admin/usage/summary?user_id=all", "site-hk-01"), "", 403)
}

func TestPreviewUsesStaticFallbackForHistoryRoutes(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "development document")
	}))
	defer up.Close()
	target, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := previewViteForTarget(router.SPAFileServer(fstest.MapFS{"index.html": {Data: []byte("static document")}}), target)
	request := func(path string, status int, body string) {
		t.Helper()
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "http://"+browserFixtureAddr+path, nil))
		if out.Code != status || !strings.Contains(out.Body.String(), body) {
			t.Fatalf("%s returned %d %q", path, out.Code, out.Body.String())
		}
	}
	request("/admin/accounts/1?tab=config", http.StatusOK, "development document")
	request("/missing.js", http.StatusNotFound, "404")
	up.Close()
	request("/admin/accounts/1?tab=config", http.StatusOK, "static document")
}

func TestFixtureConsistencyFixes(t *testing.T) {
	f := setupOperatorFixture(t, true)
	admin := operatorBrowser(t, f.app, "admin@example.test")

	users := admin.expect("GET", withSiteKey("/admin/users", previewSingleSiteKey), "", 200)
	if users["total"] != float64(3) {
		t.Fatalf("expected /admin/users total=3 from seeded snapshot, got %v", users["total"])
	}
	subs := admin.expect("GET", withSiteKey("/admin/subscriptions", previewSingleSiteKey), "", 200)
	if subs["total"] != float64(1) {
		t.Fatalf("expected /admin/subscriptions total=1, got %v", subs["total"])
	}
	g8 := admin.expect("GET", withSiteKey("/admin/groups/8", previewSingleSiteKey), "", 200)
	if g8["name"] != "Example" {
		t.Fatalf("expected /admin/groups/8 name=Example, got %v", g8["name"])
	}
	g12 := admin.expect("GET", withSiteKey("/admin/groups/12", previewSingleSiteKey), "", 200)
	if g12["name"] != "Pro-Composite" {
		t.Fatalf("expected /admin/groups/12 name=Pro-Composite, got %v", g12["name"])
	}
	overview := admin.expect("GET", withSiteKey("/admin/overview", previewSingleSiteKey), "", 200)
	if overview["groups"] != float64(2) || overview["announcements"] != float64(0) ||
		overview["accounts"].(map[string]any)["total"] != float64(3) ||
		overview["users"].(map[string]any)["total"] != float64(3) {
		t.Fatalf("inconsistent overview counts: %#v", overview)
	}
}

func TestPreviewDefaultSeedAndWorkspaceRoutes(t *testing.T) {
	f := setupOperatorFixture(t, true)
	f.applyDefaultPreviewSeed(true)
	seedPreviewPatrol(t, f.panel)
	seedPreviewLedger(t, f)

	admin := operatorBrowser(t, f.app, "admin@example.test")
	opsSite := operatorBrowser(t, f.app, previewSingleSiteOperatorEmail)

	// 1. Overview & ops availability (reads center DB snapshots seeded by seedFleetPreview)
	overview := admin.expect("GET", withSiteKey("/admin/overview", previewSingleSiteKey), "", 200)
	accSummary := overview["accounts"].(map[string]any)
	if accSummary["total"] != float64(3) || accSummary["normal"] != float64(3) {
		t.Fatalf("unexpected overview account stats: %#v", accSummary)
	}
	opsConc := admin.expect("GET", withSiteKey("/admin/ops/concurrency?time_range=1h", previewSingleSiteKey), "", 200)
	if _, ok := opsConc["accounts"].([]any); !ok {
		t.Fatalf("unexpected ops concurrency: %#v", opsConc)
	}

	// 2. Accounts: unified fleet source (site-caowo has IDs 101..103 matching center DB snapshots).
	accounts := admin.expect("GET", withSiteKey("/admin/accounts", previewSingleSiteKey), "", 200)["items"].([]any)
	if len(accounts) != 3 {
		t.Fatalf("expected 3 accounts matching site-caowo fleet snapshot, got %d: %#v", len(accounts), accounts)
	}

	// 3. Groups & aggregates & totals
	if g8 := admin.expect("GET", withSiteKey("/admin/groups/8", previewSingleSiteKey), "", 200); g8["name"] != "Example" {
		t.Fatalf("expected group 8 name Example, got %v", g8["name"])
	}
	if g12 := admin.expect("GET", withSiteKey("/admin/groups/12", previewSingleSiteKey), "", 200); g12["name"] != "Pro-Composite" {
		t.Fatalf("expected group 12 name Pro-Composite, got %v", g12["name"])
	}
	admin.expect("GET", withSiteKey("/admin/groups/8/stats", previewSingleSiteKey), "", 200)
	admin.expect("GET", withSiteKey("/admin/groups/8/keys", previewSingleSiteKey), "", 200)
	if subs := admin.expect("GET", withSiteKey("/admin/subscriptions", previewSingleSiteKey), "", 200); subs["total"] != float64(3) {
		t.Fatalf("expected subscriptions total=3, got %v", subs["total"])
	}

	// 4. Announcements & promo codes
	adminNotices := admin.expect("GET", withSiteKey("/admin/announcements", previewSingleSiteKey), "", 200)
	if adminNotices["total"] != float64(len(adminNotices["items"].([]any))) || adminNotices["total"] != float64(3) {
		t.Fatalf("announcements total mismatch: %#v", adminNotices)
	}
	promos := admin.expect("GET", withSiteKey("/admin/promo-codes", previewSingleSiteKey), "", 200)
	if promos["total"] != float64(2) {
		t.Fatalf("expected 2 promo codes, got %#v", promos)
	}
	promoID := promos["items"].([]any)[0].(map[string]any)["id"]
	admin.expect("GET", withSiteKey(fmt.Sprintf("/admin/promo-codes/%v/usages", promoID), previewSingleSiteKey), "", 200)

	// 5. Payment admin retry/refund/cancel
	adminOrders := admin.expect("GET", withSiteKey(adminOrderPath, previewSingleSiteKey), "", 200)
	if adminOrders["total"] != float64(3) {
		t.Fatalf("expected 3 admin orders, got %#v", adminOrders)
	}
	admin.expect("POST", withSiteKey(adminOrderPath+"/102/cancel", previewSingleSiteKey), "", 200)
	admin.expect("POST", withSiteKey(adminOrderPath+"/103/retry", previewSingleSiteKey), "", 200)
	refund := admin.expect("POST", withSiteKey(adminOrderPath+"/101/refund", previewSingleSiteKey), `{"amount_micros":10000000,"reason":"test","deduct_balance":true,"force":false}`, 200)
	if refund["success"] != true || refund["balance_deducted_micros"] != float64(10000000) {
		t.Fatalf("unexpected refund response: %#v", refund)
	}
	admin.expect("POST", withSiteKey(adminOrderPath+"/101/refund/query", previewSingleSiteKey), "", 200)

	// 6. Backups & image-storage writes
	createdBackup := admin.expect("POST", withSiteKey(backupPath, previewSingleSiteKey), `{"expire_days":7}`, 202)
	backupID := createdBackup["id"].(string)
	admin.expect("PUT", withSiteKey(backupPath+"/s3-config", previewSingleSiteKey), `{"endpoint":"https://s3.example.test","region":"us-west-2","bucket":"b1","access_key_id":"AK1","prefix":"p/","force_path_style":true}`, 200)
	admin.expect("POST", withSiteKey(backupPath+"/s3-config/test", previewSingleSiteKey), `{"endpoint":"https://s3.example.test","region":"us-west-2","bucket":"b1","access_key_id":"AK1"}`, 200)
	admin.expect("PUT", withSiteKey(backupPath+"/schedule", previewSingleSiteKey), `{"enabled":true,"cron_expr":"0 4 * * *","retain_days":7,"retain_count":5}`, 200)
	admin.expect("POST", withSiteKey(backupPath+"/"+backupID+"/download-url", previewSingleSiteKey), `{}`, 200)
	admin.expect("POST", withSiteKey(backupPath+"/"+backupID+"/restore", previewSingleSiteKey), `{"password":"restore-pass"}`, 202)
	admin.expect("DELETE", withSiteKey(backupPath+"/"+backupID, previewSingleSiteKey), "", 200)
	admin.expect("PUT", withSiteKey(backupPath+"/image-storage", previewSingleSiteKey), `{"enabled":true,"bucket":"images-v2","prefix":"gen/","presign_expiry_hours":12}`, 200)

	// 7. Risk control & unban
	admin.expect("GET", withSiteKey("/admin/risk-control/config", previewSingleSiteKey), "", 200)
	logs := admin.expect("GET", withSiteKey("/admin/risk-control/logs", previewSingleSiteKey), "", 200)
	if logs["total"] != float64(2) {
		t.Fatalf("expected 2 risk logs, got %#v", logs)
	}
	admin.expect("POST", withSiteKey("/admin/risk-control/users/3/unban", previewSingleSiteKey), "", 200)
	logsAfter := admin.expect("GET", withSiteKey("/admin/risk-control/logs?result=flagged", previewSingleSiteKey), "", 200)
	if logsAfter["items"].([]any)[0].(map[string]any)["user_status"] != "active" {
		t.Fatalf("expected user 3 unbanned in risk logs: %#v", logsAfter)
	}

	// 8. Channel monitors (v2 + v1) & upstream plugins
	admin.expect("GET", withSiteKey(monitorRulesPath, previewSingleSiteKey), "", 200)
	admin.expect("GET", withSiteKey(monitorRulesPath+"/1", previewSingleSiteKey), "", 200)
	opsSite.expect("GET", withSiteKey("/channel-monitor", "site-hk-01"), "", 403)
	admin.expect("GET", withSiteKey("/channel-monitor", previewSingleSiteKey), "", 200)
	admin.expect("PUT", withSiteKey("/admin/settings/features", previewSingleSiteKey), `{"values":{"channel_monitor_enabled":true,"channel_monitor_mode":"v1"}}`, 200)
	v1Mon := admin.expect("GET", withSiteKey("/channel-monitor", previewSingleSiteKey), "", 200)
	if v1Mon["mode"] != "v1" || len(v1Mon["active"].([]any)) != 2 {
		t.Fatalf("unexpected v1 channel monitor: %#v", v1Mon)
	}

	// 9. Mixed center-DB usage & patrol board
	usageItems := admin.expect("GET", "/admin/usage?user_id=all&period=7d", "", 200)["items"].([]any)
	if len(usageItems) == 0 {
		t.Fatal("expected seeded center-DB usage items")
	}
	opsSite.expect("GET", withSiteKey("/patrol", "site-hk-01"), "", 403)
	admin.expect("GET", withSiteKey("/patrol", previewSingleSiteKey), "", 200)
}
