package testkit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/observe"
	"sub2api-panel/internal/server/pool"
	"sub2api-panel/internal/server/users"
)

func TestProjectProxyOmitsCredentials(t *testing.T) {
	username, password := "proxy-user", "proxy-password"
	view, err := pool.ProjectProxy(pool.ProxyWire{
		ID: 7, Name: "edge", Protocol: "http", Host: "127.0.0.1", Port: 8080,
		Username: &username, Password: &password, Status: "active", Fallback: "none",
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), username) || strings.Contains(string(encoded), password) || strings.Contains(string(encoded), `"password"`) || strings.Contains(string(encoded), `"username"`) {
		t.Fatalf("proxy credentials leaked through view: %s", encoded)
	}
	if !view.HasAuth {
		t.Fatal("expected the view to indicate configured authentication")
	}
}

func TestProjectKeyEnforcesOwnerAndMasksSecret(t *testing.T) {
	key := users.KeyWire{NamedItem: platform.NamedItem{ID: 4, Name: "Demo"}, Key: "sk-secret-material", Owner: 9, Status: "active"}
	view, err := users.ProjectKey(key, 9)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(view.Masked, key.Key) {
		t.Fatalf("full key appeared in masked field: %s", view.Masked)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), key.Key) || strings.Contains(string(encoded), `"key"`) {
		t.Fatalf("raw key field leaked through the list projection: %s", encoded)
	}
	if _, err := users.ProjectKey(key, 10); err == nil {
		t.Fatal("projectKey accepted a key owned by another user")
	}
}

func TestBuildAdminUsageSummaryReturnsEmptyWithoutCenterDB(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call %q; admin usage summary must read center DB only", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	zone, _ := core.LoadUsageLocation("Asia/Shanghai")
	app := &core.Server{Upstream: platform.NewClient(server.URL), UsageLocation: zone}
	query := url.Values{
		"user_id": {"42"}, "model": {"model-a"},
		"start_date": {"2026-01-01"}, "end_date": {"2026-01-01"},
	}
	op := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
	result, err := observe.BuildAdminUsageSummary(app, context.Background(), op, query, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Totals.Requests != 0 || len(result.Models.Items) != 0 {
		t.Fatalf("expected empty summary without center DB, got %+v", result)
	}
}

func TestAdminUsageScopeSeparatesActorAndTarget(t *testing.T) {
	query := url.Values{"user_id": {"42"}, "period": {"7d"}}
	first := core.PrincipalScope(core.CenterPrincipalRef(1), "42\x00"+query.Encode())
	second := core.PrincipalScope(core.CenterPrincipalRef(1), "43\x00"+query.Encode())
	otherAdmin := core.PrincipalScope(core.CenterPrincipalRef(2), "42\x00"+query.Encode())
	if first == second || first == otherAdmin {
		t.Fatal("admin usage scopes must separate target users and administrators")
	}
}

func TestUsageStreamPreservesTraceOnSharedSample(t *testing.T) {
	trace := platform.CallMeta{Trace: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Span: "bbbbbbbbbbbbbbbb"}
	observed := make(chan platform.CallMeta, 1)
	hub := core.NewUsageStreamHub(func(ctx context.Context, _ string) ([]byte, error) {
		observed <- platform.Meta(ctx)
		return []byte(`{"timezone":"Asia/Shanghai","start_date":"2026-01-01","end_date":"2026-01-01","totals":{"input_tokens":0,"output_tokens":0,"cache_read_tokens":0,"cache_creation_tokens":0,"requests":0,"actual_cost":0},"days":[{"date":"2026-01-01","input_tokens":0,"output_tokens":0,"cache_read_tokens":0,"cache_creation_tokens":0,"requests":0,"actual_cost":0}],"models":{"items":[],"more":false}}`), nil
	})
	channel, unsubscribe := hub.Subscribe(context.Background(), "scope", "period=today", trace)
	defer unsubscribe()
	select {
	case got := <-observed:
		if got.Trace != trace.Trace || got.Span != trace.Span {
			t.Fatalf("sample trace metadata = %#v, want %#v", got, trace)
		}
	case <-time.After(time.Second):
		t.Fatal("usage stream did not start its shared sample")
	}
	select {
	case event := <-channel:
		if len(event) == 0 {
			t.Fatal("usage stream sent an empty event")
		}
	case <-time.After(time.Second):
		t.Fatal("usage stream did not deliver the first snapshot")
	}
}

func TestAdminUsageFilterAcceptsModelAndDateWindow(t *testing.T) {
	zone, err := core.LoadUsageLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{
		"user_id": {"42"}, "model": {"claude-sonnet"},
		"start_date": {"2026-01-01"}, "end_date": {"2026-01-02"},
	}
	filter, err := observe.ParseUsageFilter(query, time.Date(2026, 1, 5, 0, 0, 0, 0, zone), false)
	if err != nil {
		t.Fatal(err)
	}
	if filter.Model != "claude-sonnet" || filter.Start.Format(observe.UsageDateLayout) != "2026-01-01" || filter.End.Format(observe.UsageDateLayout) != "2026-01-02" {
		t.Fatalf("unexpected admin usage filter %#v", filter)
	}
}

func TestConsolidatedWorkspacesAndSecurityBoundaries(t *testing.T) {
	f := setupOperatorFixture(t, true)
	viewer := operatorBrowser(t, f.app, "viewer@example.test")
	admin := operatorBrowser(t, f.app, "admin@example.test")

	for _, writeReq := range []struct {
		method string
		path   string
		body   string
	}{
		{"PUT", "/admin/ops/request-errors/77/resolve", `{"resolved":true}`},
		{"POST", "/admin/accounts/5/recover", `{}`},
		{"POST", "/admin/users/2/balance", `{"balance_micros":50000000,"operation":"add","source":"gift","notes":"topup"}`},
		{"POST", "/admin/subscriptions/assign", `{"user_id":2,"group_id":12,"validity_days":30}`},
		{"POST", "/admin/redeem-codes/generate", `{"count":2,"type":"balance","value_micros":10000000,"batch_type":"gift","unit_received_micros":0,"expires_in_days":30}`},
	} {
		viewer.expect(writeReq.method, withSiteKey(writeReq.path, previewSingleSiteKey), writeReq.body, 403)
	}
	// Single-site operator (granted site-caowo only) cannot access site-hk-01.
	opsSite := operatorBrowser(t, f.app, previewSingleSiteOperatorEmail)
	opsSite.expect("GET", withSiteKey("/admin/accounts", "site-hk-01"), "", 403)

	overview := admin.expect("GET", withSiteKey("/admin/overview", previewSingleSiteKey), "", 200)
	if overview["traffic"] == nil || overview["top_users"] == nil {
		t.Fatalf("expected enriched admin overview: %#v", overview)
	}
	opsView := admin.expect("GET", withSiteKey("/admin/ops/overview?time_range=1h", previewSingleSiteKey), "", 200)
	if _, ok := opsView["throughput_points"].([]any); !ok {
		t.Fatalf("unexpected ops overview throughput_points: %#v", opsView)
	}
	if ttftBuckets, ok := opsView["ttft_buckets"].([]any); !ok || len(ttftBuckets) != 5 {
		t.Fatalf("unexpected ops overview ttft_buckets: %#v", opsView)
	}
	opsConc := admin.expect("GET", withSiteKey("/admin/ops/concurrency?time_range=1h", previewSingleSiteKey), "", 200)
	if _, ok := opsConc["groups"].([]any); !ok {
		t.Fatalf("unexpected ops concurrency groups: %#v", opsConc)
	}
	if _, ok := opsConc["accounts"].([]any); !ok {
		t.Fatalf("unexpected ops concurrency accounts: %#v", opsConc)
	}
	errPage := admin.expect("GET", withSiteKey("/admin/ops/request-errors?time_range=1h", previewSingleSiteKey), "", 200)
	errItem := errPage["items"].([]any)[0].(map[string]any)
	if errItem["error_body"] != nil || errItem["message"] != nil || errItem["upstream_status_code"] != float64(429) {
		t.Fatalf("ops error projection leaked raw payload or missed status: %#v", errItem)
	}
	admin.expect("PUT", withSiteKey("/admin/ops/request-errors/77/resolve", previewSingleSiteKey), `{"resolved":true}`, 200)
	checkResponse(t, admin.request("GET", withSiteKey("/admin/ops/alert-rules", previewSingleSiteKey), ""), 200)
	admin.expect("GET", withSiteKey("/admin/ops/settings", previewSingleSiteKey), "", 200)

	groups := admin.expect("GET", withSiteKey("/admin/groups", previewSingleSiteKey), "", 200)["items"].([]any)
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	preview := admin.expect("POST", withSiteKey("/admin/groups/12/composite-routes/preview", previewSingleSiteKey), `{"model":"claude-sonnet-4-5","endpoint":"any"}`, 200)
	if preview["matched"] != true || preview["target_platform"] != "anthropic" {
		t.Fatalf("unexpected composite route preview: %#v", preview)
	}
	admin.expect("GET", withSiteKey("/admin/channels", previewSingleSiteKey), "", 200)

	startOAuth := admin.expect("POST", withSiteKey("/admin/accounts/oauth/start", previewSingleSiteKey), `{"platform":"openai"}`, 200)
	if startOAuth["session_id"] != "sess-123" {
		t.Fatalf("unexpected oauth start: %#v", startOAuth)
	}
	completed := admin.expect("POST", withSiteKey("/admin/accounts/oauth/complete", previewSingleSiteKey), `{"platform":"openai","session_id":"sess-123","state":"state-456","code":"auth-code-xyz","name":"ClosedLoop OAuth","group_ids":[8]}`, 201)
	if completed["credentials"] != nil || completed["name"] != "ClosedLoop OAuth" {
		t.Fatalf("oauth complete leaked credentials or wrong name: %#v", completed)
	}
	admin.expect("POST", withSiteKey("/admin/accounts/5/recover", previewSingleSiteKey), `{}`, 200)

	admin.expect("POST", withSiteKey("/admin/users/2/balance", previewSingleSiteKey), `{"balance_micros":50000000,"operation":"add","source":"gift","notes":"topup"}`, 200)
	admin.expect("GET", withSiteKey("/admin/users/2/balance-history", previewSingleSiteKey), "", 200)
	admin.expect("POST", withSiteKey("/admin/subscriptions/assign", previewSingleSiteKey), `{"user_id":2,"group_id":12,"validity_days":30}`, 201)
	admin.expect("POST", withSiteKey("/admin/subscriptions/11/extend", previewSingleSiteKey), `{"days":30}`, 200)

	codeList := admin.expect("GET", withSiteKey("/admin/redeem-codes", previewSingleSiteKey), "", 200)["items"].([]any)[0].(map[string]any)
	if code, _ := codeList["code"].(string); code == "" {
		t.Fatalf("redeem code list missing code: %#v", codeList)
	}
	generated := admin.expect("POST", withSiteKey("/admin/redeem-codes/generate", previewSingleSiteKey), `{"count":2,"type":"balance","value_micros":10000000,"batch_type":"gift","unit_received_micros":0,"expires_in_days":30}`, 201)
	if len(generated["codes"].([]any)) != 2 {
		t.Fatalf("expected 2 generated codes: %#v", generated)
	}
	admin.expect("POST", withSiteKey("/admin/redeem-codes/create-and-redeem", previewSingleSiteKey), `{"user_id":2,"type":"balance","value_micros":15000000,"batch_type":"gift","unit_received_micros":0}`, 200)

	accPage := admin.expect("GET", withSiteKey("/admin/accounts", previewSingleSiteKey), "", 200)["items"].([]any)
	accRow := accPage[0].(map[string]any)
	if accRow["today_requests"] != float64(19) || accRow["today_tokens"] != float64(48000) || accRow["today_cost_micros"] != float64(1450000) {
		t.Fatalf("expected today-stats/batch fallback on account list: %#v", accRow)
	}
	batchQuota := admin.expect("POST", withSiteKey("/admin/accounts/quota/batch", previewSingleSiteKey), `{"account_ids":[5,9],"force":false}`, 200)
	rawQuotaBytes, _ := json.Marshal(batchQuota)
	if strings.Contains(string(rawQuotaBytes), fixtureLeak) {
		t.Fatalf("batch quota leaked upstream error or secret: %s", rawQuotaBytes)
	}
	q5 := batchQuota["quotas"].(map[string]any)["5"].(map[string]any)
	if q5["five_hours"].(map[string]any)["percent_used"] != float64(32) || len(batchQuota["unavailable"].([]any)) != 1 {
		t.Fatalf("unexpected batch quota projection: %#v", batchQuota)
	}
	bal := admin.expect("POST", withSiteKey("/admin/accounts/5/balance", previewSingleSiteKey), `{}`, 200)
	rawBalBytes, _ := json.Marshal(bal)
	if strings.Contains(string(rawBalBytes), fixtureLeak) || bal["balance_micros"] != float64(88500000) || bal["currency"] != "CNY" {
		t.Fatalf("unexpected balance projection: %s", rawBalBytes)
	}
}
