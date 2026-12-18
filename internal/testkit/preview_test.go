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

	"sub2api-panel/internal/server/observe"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/server/system"
)

func TestPreviewAllWorkspaceAndSettingRoutes(t *testing.T) {
	f := setupFixture(t, http.NotFoundHandler())
	admin := browserLogin(t, f.app, "admin")

	for _, section := range system.SettingCatalog {
		if section.ID == "access-keys" || section.ID == "connection" {
			continue
		}
		admin.expect("GET", "/admin/settings/"+section.ID, "", http.StatusOK)
	}

	endpoints := []string{
		"/admin/audit-logs",
		"/admin/audit-logs/101",
		"/admin/settings-tools/mail/templates",
		"/admin/settings-tools/mail/templates/verify_code/zh",
		"/admin/settings-tools/admin-key",
		"/admin/settings-tools/access-keys",
		"/admin/settings-tools/connection",
		"/admin/settings-tools/system",
		"/settings/profile",
		"/settings/totp",
		"/settings/passkeys",
		"/mcp/config",
		"/mcp/grants",
		"/admin/user-attributes",
		"/admin/users/2/attributes",
		"/admin/users/2/platform-quotas",
		"/affiliate",
		"/channels/available",
		"/model-plaza",
	}
	for _, ep := range endpoints {
		checkResponse(t, admin.request("GET", ep, ""), http.StatusOK)
	}
}

func TestPreviewUsageForAdditionalUsers(t *testing.T) {
	f := setupFixture(t, http.NotFoundHandler())
	path := filepath.Join(t.TempDir(), "usage.json")
	records := make([]map[string]any, 0, maxPreviewUser)
	now := time.Now()
	for id := 1; id <= maxPreviewUser; id++ {
		records = append(records, map[string]any{
			"id": id, "user_id": id, "api_key_id": 1000 + id, "created_at": now, "model": "sample-model",
			"input_tokens": 10, "output_tokens": 1, "cache_read_tokens": 0, "cache_creation_tokens": 0, "actual_cost": 0.5,
		})
	}
	payload, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.loadPreviewUsage(path); err != nil {
		t.Fatal(err)
	}
	admin := browserLogin(t, f.app, "admin")
	sample := browserLogin(t, f.app, "sample10")
	all := admin.expect("GET", "/admin/users", "", 200)["items"].([]any)
	if len(all) != maxPreviewUser {
		t.Fatalf("expected %d preview users, got %d", maxPreviewUser, len(all))
	}
	summary := admin.expect("GET", "/admin/usage/summary?user_id=11&api_key_id=1011", "", 200)
	if summary["totals"].(map[string]any)["requests"] != float64(1) {
		t.Fatal(summary)
	}
	admin.expect("GET", "/admin/usage/summary?user_id=11&api_key_id=1002", "", 403)
	sample.expect("GET", "/admin/usage/summary?user_id=2", "", 403)
	rows := sample.expect("GET", "/usage?api_key_id=1011", "", 200)["items"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["id"] != float64(11) {
		t.Fatal(rows)
	}
}

func TestPreviewModelCatalog(t *testing.T) {
	f := setupFixture(t, http.NotFoundHandler())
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
	admin := browserLogin(t, f.app, "admin")
	user := browserLogin(t, f.app, "user")
	compositeID := previewGroupBase + len(f.preview.Groups) - 1
	query := url.Values{"period": {"7d"}, "user_id": {"all"}, "analysis": {"models"}}
	oldScope := observe.DashboardScope(f.panel, 1, query, true)
	f.panel.UsageSampleVersion = previewSampleVersion
	if observe.DashboardScope(f.panel, 1, query, true) == oldScope {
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
			response := admin.request("GET", path, "")
			checkResponse(t, response, 200)
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || !slices.Equal(result.Models, want) {
				t.Fatal(path, result, err)
			}
		}
		var candidates []previewModel
		response := admin.request("GET", account+"/models", "")
		checkResponse(t, response, 200)
		if err := json.Unmarshal(response.Body.Bytes(), &candidates); err != nil || len(candidates) != len(want) {
			t.Fatal(account, candidates, err)
		}
		for i, candidate := range candidates {
			if candidate.ID != want[i] || candidate.Name != provider.models[i].Name {
				t.Fatal(account, candidate)
			}
		}
		response = admin.request("POST", account+"/test", fmt.Sprintf(`{"model_id":%q}`, model))
		checkResponse(t, response, 200)
		if !strings.Contains(response.Body.String(), `"state":"passed"`) {
			t.Fatal(account, response.Body.String())
		}
		decision := admin.expect("POST", fmt.Sprintf("/admin/groups/%d/composite-routes/preview", compositeID), fmt.Sprintf(`{"model":%q}`, model), 200)
		if decision["matched"] != true || decision["target_platform"] != provider.platform || decision["upstream_model"] != model {
			t.Fatal(decision)
		}
		filters := fmt.Sprintf("user_id=all&group_id=%d&account_id=%d", route.group.ID, route.account.ID)
		summary := admin.expect("GET", "/admin/usage/summary?"+filters, "", 200)
		models := summary["models"].(map[string]any)["items"].([]any)
		if len(models) != len(provider.models) || summary["totals"].(map[string]any)["requests"] != float64(len(models)*3) {
			t.Fatal(provider.platform, summary)
		}
		details := admin.expect("GET", "/admin/usage?"+filters+"&model="+url.QueryEscape(model), "", 200)["items"].([]any)
		if len(details) != 3 {
			t.Fatal(model, details)
		}
		for _, detail := range details {
			row := detail.(map[string]any)
			if row["model"] != model || row["actual_cost"] != 0.5 || row["group_id"] != float64(route.group.ID) || row["account_id"] != float64(route.account.ID) {
				t.Fatal(row)
			}
		}
		own := user.expect("GET", "/usage?model="+url.QueryEscape(model), "", 200)["items"].([]any)
		if len(own) != 1 || own[0].(map[string]any)["id"] != details[1].(map[string]any)["id"] {
			t.Fatal(model, own)
		}
	}
	user.expect("GET", "/admin/usage/summary?user_id=all", "", 403)
	user.expect("GET", "/usage?api_key_id=1003", "", 403)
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
	f := setupFixture(t, http.NotFoundHandler())
	admin := browserLogin(t, f.app, "admin")

	users := admin.expect("GET", "/admin/users", "", 200)
	if users["total"] != float64(1) {
		t.Fatalf("expected /admin/users total=1, got %v", users["total"])
	}
	subs := admin.expect("GET", "/admin/subscriptions", "", 200)
	if subs["total"] != float64(1) {
		t.Fatalf("expected /admin/subscriptions total=1, got %v", subs["total"])
	}
	g8 := admin.expect("GET", "/admin/groups/8", "", 200)
	if g8["name"] != "Example" {
		t.Fatalf("expected /admin/groups/8 name=Example, got %v", g8["name"])
	}
	g12 := admin.expect("GET", "/admin/groups/12", "", 200)
	if g12["name"] != "Pro-Composite" {
		t.Fatalf("expected /admin/groups/12 name=Pro-Composite, got %v", g12["name"])
	}
	overview := admin.expect("GET", "/admin/overview", "", 200)
	if overview["groups"] != float64(2) || overview["announcements"] != float64(0) ||
		overview["subscriptions"].(map[string]any)["total"] != float64(1) ||
		overview["proxies"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("inconsistent overview counts: %#v", overview)
	}
}

func TestPreviewDefaultSeedAndWorkspaceRoutes(t *testing.T) {
	f := setupFixture(t, http.NotFoundHandler())
	f.applyDefaultPreviewSeed(true)
	seedPreviewPatrol(t, f.panel)
	seedPreviewLedger(t, f)

	admin := browserLogin(t, f.app, "admin")
	user := browserLogin(t, f.app, "user")

	// 1. Overview & ops availability strictly agree on total_accounts=4
	overview := admin.expect("GET", "/admin/overview", "", 200)
	accSummary := overview["accounts"].(map[string]any)
	if accSummary["total"] != float64(4) || accSummary["normal"] != float64(2) ||
		accSummary["rate_limited"] != float64(1) || accSummary["error"] != float64(1) {
		t.Fatalf("unexpected overview account stats: %#v", accSummary)
	}
	opsConc := admin.expect("GET", "/admin/ops/concurrency?time_range=1h", "", 200)
	opsAccounts := opsConc["accounts"].([]any)
	if len(opsAccounts) != 4 {
		t.Fatalf("expected 4 ops accounts, got %d", len(opsAccounts))
	}
	var totalFromPlatforms float64
	for _, p := range opsConc["platforms"].([]any) {
		totalFromPlatforms += p.(map[string]any)["total_accounts"].(float64)
	}
	if totalFromPlatforms != 4 {
		t.Fatalf("expected ops platform total_accounts sum=4, got %v", totalFromPlatforms)
	}

	// 2. Accounts: id=5 Demo upstream (untracked), rates 0.06 / 0.049 / 1.0, tracked & untracked ledger
	accounts := admin.expect("GET", "/admin/accounts", "", 200)["items"].([]any)
	if len(accounts) != 4 {
		t.Fatalf("expected 4 accounts, got %d", len(accounts))
	}
	first := accounts[0].(map[string]any)
	if first["id"] != float64(5) || first["name"] != "Demo upstream" || first["ledger"] != nil {
		t.Fatalf("unexpected first account: %#v", first)
	}
	if accounts[1].(map[string]any)["rate_multiplier"] != 0.06 || accounts[1].(map[string]any)["ledger"] == nil {
		t.Fatalf("expected account 6 with 0.06x and ledger: %#v", accounts[1])
	}
	if accounts[2].(map[string]any)["rate_multiplier"] != 0.049 || accounts[2].(map[string]any)["rate_limited_at"] == nil || accounts[2].(map[string]any)["ledger"] == nil {
		t.Fatalf("expected account 7 with 0.049x, rate limit and ledger: %#v", accounts[2])
	}
	if accounts[3].(map[string]any)["rate_multiplier"] != 1.0 || accounts[3].(map[string]any)["status"] != "error" || accounts[3].(map[string]any)["ledger"] == nil {
		t.Fatalf("expected account 8 with 1.0x, error and ledger: %#v", accounts[3])
	}

	// 3. Groups & aggregates & totals
	if g8 := admin.expect("GET", "/admin/groups/8", "", 200); g8["name"] != "Example" {
		t.Fatalf("expected group 8 name Example, got %v", g8["name"])
	}
	if g12 := admin.expect("GET", "/admin/groups/12", "", 200); g12["name"] != "Pro-Composite" {
		t.Fatalf("expected group 12 name Pro-Composite, got %v", g12["name"])
	}
	admin.expect("GET", "/admin/groups/8/stats", "", 200)
	admin.expect("GET", "/admin/groups/8/keys", "", 200)
	if users := admin.expect("GET", "/admin/users", "", 200); users["total"] != float64(4) {
		t.Fatalf("expected users total=4, got %v", users["total"])
	}
	if subs := admin.expect("GET", "/admin/subscriptions", "", 200); subs["total"] != float64(3) {
		t.Fatalf("expected subscriptions total=3, got %v", subs["total"])
	}

	// 4. Announcements & unread_only & promo codes
	adminNotices := admin.expect("GET", "/admin/announcements", "", 200)
	if adminNotices["total"] != float64(len(adminNotices["items"].([]any))) || adminNotices["total"] != float64(3) {
		t.Fatalf("announcements total mismatch: %#v", adminNotices)
	}
	unreadRes := user.request("GET", "/announcements?unread_only=true", "")
	checkResponse(t, unreadRes, 200)
	var unread []map[string]any
	if json.Unmarshal(unreadRes.Body.Bytes(), &unread) != nil || len(unread) != 1 {
		t.Fatalf("expected 1 unread announcement, got %s", unreadRes.Body.String())
	}
	user.expect("POST", fmt.Sprintf("/announcements/%v/read", unread[0]["id"]), "", 200)
	unreadAfter := user.request("GET", "/announcements?unread_only=true", "")
	checkResponse(t, unreadAfter, 200)
	if strings.TrimSpace(unreadAfter.Body.String()) != "[]" {
		t.Fatalf("expected 0 unread announcements after mark read, got %s", unreadAfter.Body.String())
	}
	promos := admin.expect("GET", "/admin/promo-codes", "", 200)
	if promos["total"] != float64(2) {
		t.Fatalf("expected 2 promo codes, got %#v", promos)
	}
	promoID := promos["items"].([]any)[0].(map[string]any)["id"]
	admin.expect("GET", fmt.Sprintf("/admin/promo-codes/%v/usages", promoID), "", 200)

	// 5. Payment user + admin retry/refund/cancel
	user.expect("GET", "/payment/checkout", "", 200)
	if orders := user.expect("GET", "/payment/orders", "", 200); orders["items"] == nil {
		t.Fatalf("unexpected /payment/orders: %#v", orders)
	}
	adminOrders := admin.expect("GET", adminOrderPath, "", 200)
	if adminOrders["total"] != float64(3) {
		t.Fatalf("expected 3 admin orders, got %#v", adminOrders)
	}
	admin.expect("POST", adminOrderPath+"/102/cancel", "", 200)
	admin.expect("POST", adminOrderPath+"/103/retry", "", 200)
	refund := admin.expect("POST", adminOrderPath+"/101/refund", `{"amount":10,"reason":"test","deduct_balance":true,"force":false}`, 200)
	if refund["success"] != true || refund["balance_deducted"] != float64(10) {
		t.Fatalf("unexpected refund response: %#v", refund)
	}
	admin.expect("POST", adminOrderPath+"/101/refund/query", "", 200)

	// 6. Backups & image-storage writes
	createdBackup := admin.expect("POST", backupPath, `{"expire_days":7,"totp":"123456"}`, 202)
	backupID := createdBackup["id"].(string)
	admin.expect("PUT", backupPath+"/s3-config", `{"endpoint":"https://s3.example.test","region":"us-west-2","bucket":"b1","access_key_id":"AK1","prefix":"p/","force_path_style":true,"totp":"123456"}`, 200)
	admin.expect("POST", backupPath+"/s3-config/test", `{"endpoint":"https://s3.example.test","region":"us-west-2","bucket":"b1","access_key_id":"AK1"}`, 200)
	admin.expect("PUT", backupPath+"/schedule", `{"enabled":true,"cron_expr":"0 4 * * *","retain_days":7,"retain_count":5}`, 200)
	admin.expect("POST", backupPath+"/"+backupID+"/download-url", `{"totp":"123456"}`, 200)
	admin.expect("POST", backupPath+"/"+backupID+"/restore", `{"password":"restore-pass","totp":"123456"}`, 202)
	admin.expect("DELETE", backupPath+"/"+backupID, "", 200)
	admin.expect("PUT", backupPath+"/image-storage", `{"enabled":true,"bucket":"images-v2","prefix":"gen/","presign_expiry_hours":12,"totp":"123456"}`, 200)

	// 7. Risk control & unban
	admin.expect("GET", "/admin/risk-control/config", "", 200)
	logs := admin.expect("GET", "/admin/risk-control/logs", "", 200)
	if logs["total"] != float64(2) {
		t.Fatalf("expected 2 risk logs, got %#v", logs)
	}
	admin.expect("POST", "/admin/risk-control/users/3/unban", "", 200)
	logsAfter := admin.expect("GET", "/admin/risk-control/logs?result=flagged", "", 200)
	if logsAfter["items"].([]any)[0].(map[string]any)["user_status"] != "active" {
		t.Fatalf("expected user 3 unbanned in risk logs: %#v", logsAfter)
	}

	// 8. Channel monitors (v2 + v1) & upstream plugins
	admin.expect("GET", monitorRulesPath, "", 200)
	admin.expect("GET", monitorRulesPath+"/1", "", 200)
	user.expect("GET", "/channel-monitor", "", 200)
	admin.expect("PUT", "/admin/settings/features", `{"values":{"channel_monitor_enabled":true,"channel_monitor_mode":"v1"}}`, 200)
	v1Mon := user.expect("GET", "/channel-monitor", "", 200)
	if v1Mon["mode"] != "v1" || len(v1Mon["active"].([]any)) != 2 {
		t.Fatalf("unexpected v1 channel monitor: %#v", v1Mon)
	}
	pluginsRes := admin.request("GET", "/admin/plugins/upstream", "")
	checkResponse(t, pluginsRes, 200)
	admin.expect("GET", "/admin/plugins/upstream/1/config", "", 200)
	admin.expect("PUT", "/admin/plugins/upstream/1/config", `{"totp":"123456","config":{"endpoint":"https://router2.example.test","timeout_ms":4000,"enabled":true},"preserve_secrets":["api_key"]}`, 200)
	admin.expect("POST", "/admin/plugins/upstream/1/test", `{"totp":"123456"}`, 200)
	admin.expect("POST", "/admin/plugins/upstream/1/disable", `{"totp":"123456"}`, 200)
	admin.expect("POST", "/admin/plugins/upstream/1/enable", `{"totp":"123456","rollout_percent":100,"accept_untested":true}`, 200)

	// 9. Mixed self-use & external usage + patrol board
	usageItems := admin.expect("GET", "/admin/usage?user_id=all&period=7d", "", 200)["items"].([]any)
	seenUsers := map[float64]bool{}
	for _, item := range usageItems {
		seenUsers[item.(map[string]any)["user_id"].(float64)] = true
	}
	if !seenUsers[1] || !seenUsers[2] || !seenUsers[3] || !seenUsers[4] {
		t.Fatalf("expected mixed self-use and external usage records, got users %v", seenUsers)
	}
	patrol := user.expect("GET", "/patrol", "", 200)
	if patrol["groups"].([]any)[0].(map[string]any)["group_name"] != "Example" {
		t.Fatalf("expected patrol group 8 named Example: %#v", patrol["groups"])
	}
}
