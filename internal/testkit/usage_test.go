package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/observe"
)

func TestUsageDashboard(t *testing.T) {
	f := setupOperatorFixture(t, false)
	admin := operatorBrowser(t, f.app, "admin@example.test")
	opsSite := operatorBrowser(t, f.app, previewSingleSiteOperatorEmail)
	zone, err := core.LoadUsageLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(zone).Format(observe.UsageDateLayout)
	summary := admin.expect("GET", "/admin/usage/summary?user_id=all&period=today", "", 200)
	totals := summary["totals"].(map[string]any)
	if len(summary) != 12 || len(totals) != 6 || summary["user_ranking_total"] == nil || totals["requests"].(float64) <= 0 || totals["input_tokens"].(float64) <= 0 {
		t.Fatalf("unexpected center-DB usage summary: %#v", summary)
	}
	if fourteen := admin.expect("GET", "/admin/usage/summary?user_id=all&period=14d", "", 200); len(fourteen["days"].([]any)) != 14 {
		t.Fatal(fourteen)
	}
	if ninety := admin.expect("GET", "/admin/usage/summary?user_id=all&period=90d", "", 200); len(ninety["days"].([]any)) != 90 {
		t.Fatal(ninety)
	}
	// Single-site operator (site-caowo only) can read their own site and is denied 403 on another site.
	opsSite.expect("GET", withSiteKey("/admin/usage/summary?period=today", previewSingleSiteKey), "", 200)
	opsSite.expect("GET", withSiteKey("/admin/usage/summary?period=today", "site-hk-01"), "", 403)
	opsSite.expect("GET", withSiteKey("/admin/usage?period=today", "site-hk-01"), "", 403)
	// Invalid filter guards.
	admin.expect("GET", "/admin/usage/summary?user_id=2&model=claude-sonnet", "", 400)
	admin.expect("GET", "/admin/usage?user_id=2&model=", "", 400)
	for _, route := range []string{"/admin/usage", "/admin/usage/summary"} {
		admin.expect("GET", route+"?user_id=2&api_key_id=0", "", 400)
	}
	for _, path := range []string{"/admin/usage", "/admin/usage/summary"} {
		for _, length := range []int{90, 91} {
			status := 200
			if length == 91 {
				status = 400
			}
			now := time.Now().In(zone)
			admin.expect("GET", fmt.Sprintf("%s?user_id=all&start_date=%s&end_date=%s", path, now.AddDate(0, 0, 1-length).Format(observe.UsageDateLayout), day), "", status)
		}
		admin.expect("GET", path+"?user_id=all&start_date=2026-02-29&end_date="+day, "", 400)
	}
	// Per-user usage route stays scoped to allowed sites.
	opsSite.expect("GET", withSiteKey("/admin/users/1/usage", previewSingleSiteKey), "", 200)
	opsSite.expect("GET", withSiteKey("/admin/users/1/usage", "site-hk-01"), "", 403)
}

func TestHourlyUsageAndPostgresResume(t *testing.T) {
	f := setupOperatorFixture(t, false)
	admin := operatorBrowser(t, f.app, "admin@example.test")
	const filters = "period=today&granularity=hour&analysis=models"
	own := admin.expect("GET", "/admin/usage/summary?"+filters, "", 200)
	totals := own["totals"].(map[string]any)
	if totals["requests"].(float64) <= 0 || len(own["buckets"].([]any)) != 24 || len(own["ranking"].([]any)) == 0 {
		t.Fatalf("unexpected hourly center-DB usage summary: %#v", own)
	}
	admin.expect("GET", "/admin/usage/summary?"+filters+"&granularity=hour&period=14d", "", 400)
	ctx := platform.WithMeta(context.Background(), platform.CallMeta{Trace: platform.RandomHex(16), Span: platform.RandomHex(8)})
	ctx = core.WithPrincipalRef(ctx, core.CenterPrincipalRef(1))
	query, _ := url.ParseQuery(filters + "&user_id=all")
	query.Set("admin", "true")
	scope := observe.DashboardScopeForPrincipal(f.panel, core.CenterPrincipalRef(1), query, true)
	build := observe.BuildUsageStreamSnapshot(f.panel)
	first, err := build(ctx, query.Encode())
	if err != nil {
		t.Fatal(err)
	}
	var summary observe.UsageSummary
	if err := json.Unmarshal(first, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.ModelSeries.Unavailable || summary.ModelSeries.ReadyDays != 1 || summary.Totals.Requests <= 0 {
		t.Fatalf("observation reconciliation failed: %s", first)
	}
	commit := observe.CommitUsageSnapshot(f.panel)
	version, err := commit(ctx, scope, first)
	if err != nil || version != 1 {
		t.Fatalf("version %d: %v", version, err)
	}
	again, err := commit(ctx, scope, first)
	if err != nil || again != version {
		t.Fatalf("unchanged snapshot advanced to %d: %v", again, err)
	}
	base, err := observe.ResumeUsage(ctx, f.panel, scope, scope+".1")
	if err != nil || base == nil || base.Totals.Requests != summary.Totals.Requests {
		t.Fatalf("resume failed: %v", err)
	}
	foreign, err := observe.ResumeUsage(ctx, f.panel, "other-scope", scope+".1")
	if err != nil || foreign != nil {
		t.Fatal("foreign cursor accepted")
	}
	bucket := url.QueryEscape(summary.Buckets[0].Start.Format(time.RFC3339))
	admin.expect("GET", "/admin/usage?"+filters+"&bucket_start="+bucket, "", 200)
	selfQuery, _ := url.ParseQuery(filters)
	selfQuery.Set("admin", "true")
	implicitSelf := observe.DashboardScopeForPrincipal(f.panel, core.CenterPrincipalRef(1), selfQuery, true)
	selfQuery.Set("user_id", "1")
	if explicitSelf := observe.DashboardScopeForPrincipal(f.panel, core.CenterPrincipalRef(1), selfQuery, true); explicitSelf != implicitSelf {
		t.Fatalf("implicit self scope %q did not match explicit scope %q", implicitSelf, explicitSelf)
	}
}

func TestHourlyWindowsHaveDistinctDSTOffsets(t *testing.T) {
	zone, err := core.LoadUsageLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []struct {
		day   string
		count int
	}{{"2026-03-08", 23}, {"2026-11-01", 25}} {
		day, err := time.ParseInLocation(observe.UsageDateLayout, example.day, zone)
		if err != nil {
			t.Fatal(err)
		}
		windows := observe.UsageWindows(observe.UsageFilter{Start: day, End: day, Granularity: "hour"})
		if len(windows) != example.count {
			t.Fatalf("%s: %d", example.day, len(windows))
		}
		if example.count == 25 && (windows[1].Start.Hour() != windows[2].Start.Hour() || windows[1].Start.Equal(windows[2].Start)) {
			t.Fatal("repeated wall hour was collapsed")
		}
	}
}

func TestRepeatedDSTHourIsRebuiltFromObservations(t *testing.T) {
	zone, err := core.LoadUsageLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day, err := time.ParseInLocation(observe.UsageDateLayout, "2026-11-01", zone)
	if err != nil {
		t.Fatal(err)
	}
	requests, input, output, read, write := int64(1), int64(100), int64(20), int64(30), int64(10)
	cost := .01
	filter := observe.UsageFilter{Start: day, End: day, Granularity: "hour", Timezone: zone.String()}
	snapshot := observe.UsageSnapshotWire{
		Trend: []observe.UsageTrendWire{
			{Date: "2026-11-01 01:00", Requests: &requests, Input: &input, Output: &output, CacheRead: &read, CacheWrite: &write, Cost: &cost},
			{Date: "2026-11-01 01:00", Requests: &requests, Input: &input, Output: &output, CacheRead: &read, CacheWrite: &write, Cost: &cost},
		},
		Models: []observe.UsageModelWire{},
	}
	result, err := observe.ProjectUsageSummary(filter, snapshot, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Totals.Requests != 2 {
		t.Fatalf("folded hour totals were lost: %+v", result.Totals)
	}
	indices := []int{}
	for i, bucket := range result.Buckets {
		if bucket.Start.Hour() == 1 {
			indices = append(indices, i)
			if !bucket.Pending {
				t.Fatal("repeated wall hour needs observation reconstruction")
			}
		}
	}
	if len(indices) != 2 || result.Buckets[indices[0]].Start.Equal(result.Buckets[indices[1]].Start) {
		t.Fatal("the repeated DST hour did not keep two distinct instants")
	}
}
