package observe

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestUsageDashboardDeletedKeySemantics(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "observe_usage_dash_deleted")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	s := &core.Server{Database: db}
	now := time.Now().UTC().Truncate(time.Hour)
	nowUnix := now.Unix()

	st, err := db.Site.Create().
		SetSiteKey("dash-del-site").
		SetName("Dash Deleted Site").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	// Keys: 101 live, 102 deleted named, 103 deleted mask-only, 104 deleted empty.
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(101).SetUserID(7).SetName("Live Key").SetMask("sk-l...1").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(102).SetUserID(7).SetName("Old Key").SetMask("sk-o...2").SetStatus("deleted").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(103).SetUserID(7).SetName("").SetMask("sk-m...3").SetStatus("deleted").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(104).SetUserID(7).SetName("").SetMask("").SetStatus("deleted").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	for _, kid := range []int64{101, 102, 103, 104} {
		if _, err := db.UsageKeyHour.Create().
			SetSiteID(siteID).SetKeyID(kid).SetHour(nowUnix).SetModel("claude-sonnet").
			SetRequests(2).SetInputTokens(100).SetOutputTokens(50).SetActualMicros(100_000).SetAccountCostMicros(40_000).
			SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// 1. dashboardKeys (dropdown options) must exclude deleted keys.
	dropdown, err := dashboardKeys(s, ctx, false, []int64{siteID}, 7, 1)
	if err != nil {
		t.Fatalf("dashboardKeys failed: %v", err)
	}
	if dropdown.Total == nil || *dropdown.Total != 1 || len(dropdown.Items) != 1 || dropdown.Items[0].ID != 101 || dropdown.Items[0].Name != "Live Key" {
		t.Fatalf("expected only live key 101 in dropdown, got total=%v items=%+v", dropdown.Total, dropdown.Items)
	}

	// 2. verifyDashboardKey must allow querying deleted key history, while rejecting unknown keys.
	if err := verifyDashboardKey(s, ctx, false, []int64{siteID}, 7, 102); err != nil {
		t.Fatalf("verifyDashboardKey must allow deleted key 102, got err=%v", err)
	}
	if err := verifyDashboardKey(s, ctx, false, []int64{siteID}, 7, 999); err == nil {
		t.Fatalf("verifyDashboardKey must reject unknown key 999")
	} else if pe, ok := err.(*platform.Problem); !ok || pe.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for unknown key, got %v", err)
	}

	// 3. queryRollupRecords by user retains deleted keys and marks them with "（已删除）".
	filter := UsageFilter{Timezone: "UTC"}
	byUser, err := queryRollupRecords(ctx, s, false, []int64{siteID}, 7, filter, 1)
	if err != nil {
		t.Fatalf("queryRollupRecords(byUser) failed: %v", err)
	}
	if byUser.Total == nil || *byUser.Total != 4 || len(byUser.Items) != 4 {
		t.Fatalf("expected all 4 historical key rows, got total=%v items=%+v", byUser.Total, byUser.Items)
	}
	gotNames := make(map[int64]string, len(byUser.Items))
	for _, it := range byUser.Items {
		gotNames[it.KeyID] = it.KeyName
	}
	wantNames := map[int64]string{
		101: "Live Key",
		102: "Old Key（已删除）",
		103: "sk-m...3（已删除）",
		104: "Key #104（已删除）",
	}
	for kid, want := range wantNames {
		if gotNames[kid] != want {
			t.Fatalf("key %d label=%q, want %q", kid, gotNames[kid], want)
		}
	}

	// 4. queryRollupRecords by deleted key ID returns its history with deleted marker.
	byKey, err := queryRollupRecords(ctx, s, false, []int64{siteID}, 7, UsageFilter{Timezone: "UTC", Key: 102}, 1)
	if err != nil {
		t.Fatalf("queryRollupRecords(byKey) failed: %v", err)
	}
	if len(byKey.Items) != 1 || byKey.Items[0].KeyID != 102 || byKey.Items[0].KeyName != "Old Key（已删除）" {
		t.Fatalf("unexpected deleted key lookup result: %+v", byKey.Items)
	}

	// 5. BuildAdminUsageSummary returns filtered_key_name (including deleted marker) even with 0 rows in range.
	op := platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@panel.test",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
	emptyStart := now.AddDate(0, 0, -30).Format("2006-01-02")
	emptyEnd := now.AddDate(0, 0, -25).Format("2006-01-02")
	sumDelEmpty, err := BuildAdminUsageSummary(s, ctx, op, url.Values{
		"site_key":   {"dash-del-site"},
		"start_date": {emptyStart},
		"end_date":   {emptyEnd},
		"api_key_id": {"102"},
	}, 1)
	if err != nil {
		t.Fatalf("BuildAdminUsageSummary(deleted key empty range) failed: %v", err)
	}
	if sumDelEmpty.Totals.Requests != 0 || sumDelEmpty.FilteredKeyName != "Old Key（已删除）" {
		t.Fatalf("expected 0 requests and FilteredKeyName='Old Key（已删除）', got reqs=%d name=%q", sumDelEmpty.Totals.Requests, sumDelEmpty.FilteredKeyName)
	}
	sumLiveEmpty, err := BuildAdminUsageSummary(s, ctx, op, url.Values{
		"site_key":   {"dash-del-site"},
		"start_date": {emptyStart},
		"end_date":   {emptyEnd},
		"api_key_id": {"101"},
	}, 1)
	if err != nil {
		t.Fatalf("BuildAdminUsageSummary(live key empty range) failed: %v", err)
	}
	if sumLiveEmpty.FilteredKeyName != "Live Key" {
		t.Fatalf("expected FilteredKeyName='Live Key', got %q", sumLiveEmpty.FilteredKeyName)
	}
	sumWrongUser, err := BuildAdminUsageSummary(s, ctx, op, url.Values{
		"site_key":   {"dash-del-site"},
		"start_date": {emptyStart},
		"end_date":   {emptyEnd},
		"user_id":    {"999"},
		"api_key_id": {"102"},
	}, 1)
	if err != nil {
		t.Fatalf("BuildAdminUsageSummary(wrong user) failed: %v", err)
	}
	if sumWrongUser.FilteredKeyName != "" {
		t.Fatalf("expected empty FilteredKeyName for mismatched user_id, got %q", sumWrongUser.FilteredKeyName)
	}
}

func TestOpsConcurrencyExcludesDeletedGroupsAndAccounts(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "observe_ops_conc_deleted")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	s := &core.Server{Database: db}
	nowUnix := time.Now().UTC().Unix()

	st, err := db.Site.Create().
		SetSiteKey("ops-del-site").
		SetName("Ops Deleted Site").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(10).SetName("Live Group").SetPlatform("anthropic").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(20).SetName("Deleted Group").SetPlatform("anthropic").SetStatus("deleted").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(1).SetName("Live Acc").SetPlatform("anthropic").SetStatus("active").SetSchedulable(true).SetConcurrency(5).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(2).SetName("Deleted Acc").SetPlatform("anthropic").SetStatus("deleted").SetSchedulable(false).SetConcurrency(9).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	// Stale memberships: live acc -> deleted group (20), deleted acc -> live group (10).
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(1).SetGroupID(20).SetPriority(1).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(1).SetGroupID(10).SetPriority(2).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(2).SetGroupID(10).SetPriority(1).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	view, err := fetchOpsConcurrency(s, ctx, false, []int64{siteID}, url.Values{})
	if err != nil {
		t.Fatalf("fetchOpsConcurrency failed: %v", err)
	}
	if len(view.Accounts) != 1 || view.Accounts[0].AccountID != 1 || view.Accounts[0].GroupID != 10 || view.Accounts[0].GroupName != "Live Group" {
		t.Fatalf("expected only live acc 1 in live group 10, got %+v", view.Accounts)
	}
	if len(view.Groups) != 1 || view.Groups[0].GroupID != 10 || view.Groups[0].GroupName != "Live Group" || view.Groups[0].TotalAccounts != 1 || view.Groups[0].MaxCapacity != 5 {
		t.Fatalf("expected only live group 10 with 1 acc / cap 5, got %+v", view.Groups)
	}
	if len(view.Platforms) != 1 || view.Platforms[0].TotalAccounts != 1 || view.Platforms[0].MaxCapacity != 5 {
		t.Fatalf("expected platform totals excluding deleted acc, got %+v", view.Platforms)
	}

	// Filtering by deleted group must return no groups/accounts.
	byDelGroup, err := fetchOpsConcurrency(s, ctx, false, []int64{siteID}, url.Values{"group_id": {"20"}})
	if err != nil {
		t.Fatalf("fetchOpsConcurrency(deleted group) failed: %v", err)
	}
	if len(byDelGroup.Groups) != 0 || len(byDelGroup.Accounts) != 0 {
		t.Fatalf("expected empty result when filtering deleted group 20, got %+v", byDelGroup)
	}
}
