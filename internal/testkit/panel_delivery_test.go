package testkit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"sub2api-panel/internal/cli"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/pool"
	"sub2api-panel/internal/server/router"
)

func activityIDs(page platform.PageResult[pool.AccountAdminView]) []int64 {
	ids := make([]int64, 0, len(page.Items))
	for _, row := range page.Items {
		ids = append(ids, row.ID)
	}
	return ids
}

func TestActivityTieBreak(t *testing.T) {
	when := "2026-11-23T06:00:00+08:00"
	rows := []pool.AccountAdminView{{ID: 4, Priority: 1, LastUsedAt: &when}, {ID: 2, Priority: 1, LastUsedAt: &when}, {ID: 3, Priority: 0, LastUsedAt: &when}, {ID: 1, Priority: 0}}
	pool.SortAccountsByActivity(rows)
	if got := activityIDs(platform.PageResult[pool.AccountAdminView]{Items: rows}); !reflect.DeepEqual(got, []int64{3, 2, 4, 1}) {
		t.Fatal(got)
	}
}

func TestBalanceSourceClassification(t *testing.T) {
	cases := []struct {
		source, body, kind string
		amountMicros       int64
	}{
		{"sub2api", `{"mode":"unrestricted","balance":0,"remaining":0}`, "account", 0},
		{"sub2api", `{"mode":"quota_limited","remaining":7}`, "key_quota", 7_000_000},
		{"sub2api", `{"mode":"unrestricted","planName":"test","remaining":3}`, "subscription", 3_000_000},
		{"deepseek", `{"balance_infos":[{"currency":"CNY","total_balance":"0"}]}`, "account", 0},
		{"kimi", `{"data":{"available_balance":1}}`, "account", 1_000_000},
	}
	for _, tc := range cases {
		out, err := core.ReadBalanceResponse(strings.NewReader(tc.body), tc.source)
		if err != nil || out.Kind != tc.kind || out.BalanceMicros != tc.amountMicros {
			t.Fatalf("%s: %+v %v", tc.source, out, err)
		}
	}
	if _, err := core.ReadBalanceResponse(strings.NewReader(`{"mode":"quota_limited"}`), "sub2api"); err == nil {
		t.Fatal("missing amount accepted")
	}
	if _, err := core.BalanceEndpoint(core.BalanceConfig{Provider: "sub2api", BaseURL: "https://127.0.0.1"}); err == nil {
		t.Fatal("loopback endpoint accepted")
	}
	if _, err := core.BalanceEndpoint(core.BalanceConfig{Provider: "sub2api", BaseURL: "https://[::ffff:127.0.0.1]"}); err == nil {
		t.Fatal("mapped loopback endpoint accepted")
	}
}

func TestHistoryDocumentRouting(t *testing.T) {
	handler := router.SPAFileServer(fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}})
	cases := map[string]int{
		"/":                                200,
		"/login":                           200,
		"/auth/callback":                   404,
		"/admin/accounts/14?sort=activity": 200,
		"/custom/docs":                     200,
		"/keys/7":                          404,
		"/api/nonexistent":                 404,
		"/assets/no.js":                    404,
		"/admin/accounts/not-id":           404,
		"/channels/available":              404,
		"/channels/monitor":                404,
		"/admin/promo-codes":               404,
	}
	for route, status := range cases {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, route, nil))
		if out.Code != status {
			t.Errorf("%s: got %d, want %d", route, out.Code, status)
		}
	}
}

func TestCustomMenusAreScoped(t *testing.T) {
	input := []core.CustomMenuItem{{ID: "one", Label: "first", URL: "https://example.test", Visibility: "user"}, {ID: "two", Label: "second", URL: "https://example.test", Visibility: "admin"}, {ID: "bad", Label: "other", URL: "javascript:alert(1)", Visibility: "user"}}
	user := core.ProjectCustomMenu(input, "user")
	if len(user) != 1 || user[0].ID != "one" {
		t.Fatal(user)
	}
	admin := core.ProjectCustomMenu(input, "admin")
	if len(admin) != 1 || admin[0].ID != "two" {
		t.Fatal(admin)
	}
	out, err := json.Marshal(user)
	if err != nil || strings.Contains(string(out), "admin") {
		t.Fatalf("unexpected public menu projection")
	}
}

func TestLocalBinaryUpdateAndRollback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "panel")
	candidate := filepath.Join(dir, "candidate")
	if err := os.WriteFile(target, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candidate, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := cli.UpdateManifest{Version: "v1.0.0", SHA256: "00"}
	if err := cli.InstallUpdate(candidate, target, manifest); err == nil {
		t.Fatal("invalid checksum accepted")
	}
	manifest.SHA256 = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if err := cli.InstallUpdate(candidate, target, manifest); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "abc" {
		t.Fatal("candidate was not installed")
	}
	if err := cli.RollbackUpdate(target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "old" {
		t.Fatal("backup was not restored")
	}
}
