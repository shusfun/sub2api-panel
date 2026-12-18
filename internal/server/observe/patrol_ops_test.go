package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func officialJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
}

func TestAttributeGroupPatrolRunViaAdminUsageFallback(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	startedAt := now.Add(-3 * time.Second)
	finishedAt := now
	var capturedQuery string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/keys":
			officialJSON(w, map[string]any{
				"items": []map[string]any{
					{"id": 88, "name": "panel-patrol-plan-7-group-8", "key": "sk-patrol-secret"},
				},
				"total": 1,
				"pages": 1,
			})
		case "/api/v1/admin/usage":
			capturedQuery = r.URL.RawQuery
			officialJSON(w, map[string]any{
				"items": []map[string]any{
					{
						"id":         101,
						"model":      "gpt-5.4",
						"created_at": now.Add(-1 * time.Second).Format(time.RFC3339),
						"api_key_id": 99,
						"group_id":   8,
						"account_id": 12,
						"account":    map[string]any{"id": 12, "name": "Wrong Key Site"},
					},
					{
						"id":         102,
						"model":      "gpt-5.4",
						"created_at": now.Add(-1 * time.Second).Format(time.RFC3339),
						"api_key_id": 88,
						"group_id":   8,
						"account_id": 25,
						"account":    map[string]any{"id": 25, "name": "Upstream Site A"},
					},
				},
				"total": 2,
				"pages": 1,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	s := &core.Server{Upstream: platform.NewClient(srv.URL)}
	pol := &ent.PatrolPolicy{ID: 7, TargetType: "group", GroupID: 8, PatrolAPIKey: "sk-patrol-secret"}
	accID, accName := attributeGroupPatrolRun(context.Background(), s, "admin-tok", pol, 0, "gpt-5.4", startedAt, finishedAt)
	if accID != 25 || accName != "Upstream Site A" {
		t.Fatalf("expected account 25 Upstream Site A, got %d %q", accID, accName)
	}
	if !strings.Contains(capturedQuery, "group_id=8") || !strings.Contains(capturedQuery, "page_size=5") {
		t.Fatalf("unexpected /admin/usage query: %q", capturedQuery)
	}
}

func TestPatrolAccountBreakdownAndPrivacyProjection(t *testing.T) {
	runs := []*ent.PatrolRun{
		{ID: 1, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "ok"},
		{ID: 2, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "degraded"},
		{ID: 3, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "failed"},
		{ID: 4, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "skipped_idle"},
		{ID: 5, GroupName: "Prod", AccountID: 20, AccountName: "Site-B", Verdict: "ok"},
	}
	bd := buildPatrolAccountBreakdown(runs)
	if len(bd) != 2 {
		t.Fatalf("expected 2 account breakdowns, got %d", len(bd))
	}
	if bd[0].AccountID != 10 || bd[0].TotalRuns != 3 || bd[0].OkRuns != 1 || bd[0].DegradedRuns != 1 || bd[0].FailedRuns != 1 {
		t.Fatalf("unexpected breakdown[0]: %+v", bd[0])
	}
	if bd[0].HealthyRate == nil || *bd[0].HealthyRate != 50 {
		t.Fatalf("expected healthy_rate 50, got %v", bd[0].HealthyRate)
	}

	pubRaw, _ := json.Marshal(projectPatrolRunDetail(runs[0], false))
	if strings.Contains(string(pubRaw), "routed_account_id") || strings.Contains(string(pubRaw), "routed_account_name") || strings.Contains(string(pubRaw), "Site-A") {
		t.Fatalf("non-admin patrol run detail leaked upstream account: %s", pubRaw)
	}
	admRaw, _ := json.Marshal(projectPatrolRunDetail(runs[0], true))
	if !strings.Contains(string(admRaw), `"routed_account_id":10`) || !strings.Contains(string(admRaw), `"routed_account_name":"Site-A"`) {
		t.Fatalf("admin patrol run detail missing routed account: %s", admRaw)
	}
}

func TestOpsLatencyAndConcurrencyEnrichment(t *testing.T) {
	futureReset := time.Now().Add(95 * time.Second).UTC().Format(time.RFC3339)
	futureOverload := time.Now().Add(45 * time.Second).UTC().Format(time.RFC3339)
	futureTemp := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/ops/dashboard/snapshot-v2":
			officialJSON(w, map[string]any{
				"generated_at": "2026-12-19T00:00:00Z",
				"overview": map[string]any{
					"start_time":          "2026-12-18T23:00:00Z",
					"end_time":            "2026-12-19T00:00:00Z",
					"success_count":       850,
					"request_count_total": 850,
					"duration":            map[string]any{"p50_ms": 540, "p90_ms": 1350, "p95_ms": 1950, "p99_ms": 3200, "avg_ms": 680, "max_ms": 4100},
					"ttft":                map[string]any{"p50_ms": 240, "p90_ms": 580, "p95_ms": 790, "p99_ms": 1150, "avg_ms": 310, "max_ms": 1520},
				},
				"throughput_trend": map[string]any{"points": []any{}},
				"error_trend":      map[string]any{"points": []any{}},
			})
		case "/api/v1/admin/ops/dashboard/latency-histogram":
			officialJSON(w, map[string]any{
				"buckets": []any{
					map[string]any{"range": "<200ms", "count": 142},
					map[string]any{"range": "200-500ms", "count": 318},
					map[string]any{"range": "500ms-1.5s", "count": 264},
					map[string]any{"range": "1.5s-3s", "count": 98},
					map[string]any{"range": ">3s", "count": 28},
				},
			})
		case "/api/v1/admin/ops/dashboard/error-distribution":
			officialJSON(w, map[string]any{"items": []any{}})
		case "/api/v1/admin/ops/concurrency":
			officialJSON(w, map[string]any{
				"enabled":   true,
				"timestamp": "2026-12-19T00:00:00Z",
				"platform":  map[string]any{},
				"group":     map[string]any{},
				"account": map[string]any{
					"5": map[string]any{"account_id": 5, "account_name": "Demo", "platform": "openai", "group_id": 8, "group_name": "G", "current_in_use": 1, "max_capacity": 5, "load_percentage": 20},
				},
			})
		case "/api/v1/admin/ops/account-availability":
			officialJSON(w, map[string]any{
				"platform": map[string]any{},
				"group":    map[string]any{},
				"account": map[string]any{
					"5": map[string]any{
						"account_id":          5,
						"account_name":        "Demo",
						"platform":            "openai",
						"group_id":            8,
						"group_name":          "G",
						"status":              "active",
						"is_available":        false,
						"is_rate_limited":     true,
						"rate_limit_reset_at": futureReset,
						"is_overloaded":       true,
						"overload_until":      futureOverload,
					},
				},
			})
		case "/api/v1/admin/ops/user-concurrency":
			officialJSON(w, map[string]any{"user": map[string]any{}})
		case "/api/v1/admin/ops/realtime-traffic":
			officialJSON(w, map[string]any{"summary": map[string]any{"qps": map[string]any{}, "tps": map[string]any{}}})
		case "/api/v1/admin/accounts":
			officialJSON(w, map[string]any{
				"items": []map[string]any{
					{"id": 5, "temp_unschedulable_until": futureTemp},
				},
				"total": 1,
				"pages": 1,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	s := &core.Server{Upstream: platform.NewClient(srv.URL)}
	ov, err := fetchOpsOverview(s, context.Background(), "tok", url.Values{"time_range": {"1h"}})
	if err != nil {
		t.Fatalf("fetchOpsOverview error: %v", err)
	}
	if len(ov.LLMLatencyBuckets) != 5 {
		t.Fatalf("expected 5 llm buckets, got %d", len(ov.LLMLatencyBuckets))
	}
	wantLabels := []string{"<1s", "1-3s", "3-10s", "10-30s", "30s+"}
	var llmSum int64
	for i, b := range ov.LLMLatencyBuckets {
		if b.Range != wantLabels[i] {
			t.Fatalf("llm bucket %d range = %q, want %q", i, b.Range, wantLabels[i])
		}
		llmSum += b.Count
	}
	if llmSum != 850 {
		t.Fatalf("expected merged LLM buckets sum = 850, got %d (%+v)", llmSum, ov.LLMLatencyBuckets)
	}
	if ov.TTFT.P50 == nil || *ov.TTFT.P50 != 240 {
		t.Fatalf("expected TTFT P50=240, got %+v", ov.TTFT)
	}
	var ttftSum int64
	for _, b := range ov.TTFTBuckets {
		ttftSum += b.Count
	}
	if ttftSum != 850 {
		t.Fatalf("expected TTFT buckets sum = 850, got %d (%+v)", ttftSum, ov.TTFTBuckets)
	}

	conc, err := fetchOpsConcurrency(s, context.Background(), "tok", url.Values{"time_range": {"1h"}})
	if err != nil {
		t.Fatalf("fetchOpsConcurrency error: %v", err)
	}
	if len(conc.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(conc.Accounts))
	}
	acct := conc.Accounts[0]
	if acct.TempUnschedulableUntil != futureTemp {
		t.Fatalf("expected temp_unschedulable_until=%q, got %q", futureTemp, acct.TempUnschedulableUntil)
	}
	if acct.RateLimitRemainingSec <= 0 || acct.OverloadRemainingSec <= 0 {
		t.Fatalf("expected positive remaining secs, got rate=%d overload=%d", acct.RateLimitRemainingSec, acct.OverloadRemainingSec)
	}
	if acct.TrafficSharePct != nil {
		t.Fatalf("expected nil traffic_share_pct without OfficialDB, got %v", *acct.TrafficSharePct)
	}
}

func TestAdminOverviewDoesNotCallMockRedeemStats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/redeem-codes/stats":
			t.Fatal("forbidden call to mock /admin/redeem-codes/stats")
		case "/api/v1/admin/dashboard/stats":
			officialJSON(w, map[string]any{
				"total_users": 10, "today_new_users": 1, "active_users": 5,
				"total_accounts": 3, "normal_accounts": 3, "error_accounts": 0,
				"ratelimit_accounts": 0, "overload_accounts": 0,
				"total_api_keys": 4, "active_api_keys": 3,
				"today_requests": 100, "total_requests": 1000,
				"today_tokens": 5000, "total_tokens": 50000,
				"today_actual_cost": 1.2, "total_actual_cost": 12.3,
				"average_duration_ms": 400, "uptime": 3600, "rpm": 2.0, "tpm": 200.0,
			})
		case "/api/v1/admin/redeem-codes":
			var total int64
			switch r.URL.Query().Get("status") {
			case "":
				total = 15
			case "unused":
				total = 7
			case "used":
				total = 5
			case "expired":
				total = 3
			}
			officialJSON(w, map[string]any{"items": []any{}, "total": total, "pages": 1})
		case "/api/v1/admin/subscriptions", "/api/v1/admin/announcements", "/api/v1/admin/groups", "/api/v1/admin/proxies":
			officialJSON(w, map[string]any{"items": []any{}, "total": 2, "pages": 1})
		case "/api/v1/admin/dashboard/snapshot-v2":
			officialJSON(w, map[string]any{"trend": []any{}, "models": []any{}, "groups": []any{}})
		case "/api/v1/admin/dashboard/users-ranking":
			officialJSON(w, map[string]any{"ranking": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	s := &core.Server{Upstream: platform.NewClient(srv.URL)}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/overview", nil)
	auth := core.SessionAuth{User: platform.Identity{ID: 1, Role: "admin"}, Tokens: platform.Credentials{Access: "tok"}}
	if err := adminOverview(s)(rec, req, auth); err != nil {
		t.Fatalf("adminOverview error: %v", err)
	}
	var out adminOverviewView
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if out.Codes.Total != 15 || out.Codes.Active != 7 || out.Codes.Used != 5 || out.Codes.Expired != 3 {
		t.Fatalf("unexpected aggregated codes: %+v", out.Codes)
	}
}
