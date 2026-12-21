package fleetapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sub2api-panel/ent/keypurpose"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestEntRepoExcludesDeletedCatalogAndPreservesUsageAttribution(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "fleetapi_deleted")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	nowUnix := now.Unix()
	day := now.Format("2006-01-02")

	st, err := db.Site.Create().
		SetSiteKey("delfix-site").
		SetName("DELFIX Site").
		SetDomain("delfix.test").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteUser.Create().
		SetSiteID(siteID).SetUserID(11).SetEmail("buyer@example.com").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(1).SetName("Acc 1").SetPlatform("anthropic").SetStatus("active").SetSchedulable(true).SetConcurrency(5).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	liveGrp, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(10).SetName("Live Group").SetPlatform("anthropic").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	delGrp, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(20).SetName("Deleted Group").SetPlatform("anthropic").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	delEmptyGrp, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(30).SetName("Deleted Empty Group").SetPlatform("anthropic").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(1).SetGroupID(liveGrp.GroupID).SetPriority(1).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(1).SetGroupID(delGrp.GroupID).SetPriority(2).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	// Keys: 101 (user, live), 102 (user, to be deleted), 103 (self, to be deleted).
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(101).SetUserID(11).SetName("Live User Key").SetPrefix("sk-l").SetMask("sk-l...1").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	userKeyDel, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(102).SetUserID(11).SetName("Old User Key").SetPrefix("sk-u").SetMask("sk-u...2").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	selfKeyDel, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(103).SetUserID(11).SetName("Old Self Key").SetPrefix("sk-s").SetMask("sk-s...3").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.KeyPurpose.Create().
		SetSiteID(siteID).SetKeyID(103).SetPurpose(keypurpose.PurposeSelf).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	// Historical usage rows:
	// - key 101 (live user):  actual=1_000_000, cost=400_000
	// - key 102 (del user):   actual=2_000_000, cost=800_000
	// - key 103 (del self):   actual=500_000,   cost=300_000 (self revenue excluded, self cost included)
	for _, row := range []struct {
		keyID, req, actual, cost int64
	}{
		{101, 10, 1_000_000, 400_000},
		{102, 20, 2_000_000, 800_000},
		{103, 5, 500_000, 300_000},
	} {
		if _, err := db.UsageDay.Create().
			SetSiteID(siteID).SetDay(day).SetDimension(usageday.DimensionKey).SetRefID(row.keyID).SetModel("claude-sonnet").
			SetRequests(row.req).SetActualMicros(row.actual).SetAccountCostMicros(row.cost).SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	repo := NewEntRepo(db)
	mux := http.NewServeMux()
	op := platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@panel.test",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
	RegisterRoutes(mux, Config{
		Server: &core.Server{Origin: "https://panel.test"},
		Repo:   repo,
		NowFn:  func() time.Time { return now },
		AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
			return core.SessionAuth{Operator: op}, nil
		},
	})

	doGet := func(path string, out any) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}

	var beforeOv OverviewView
	doGet("/api/fleet/overview?period=today", &beforeOv)

	// Mark groups 20 & 30, user key 102, and self key 103 as deleted tombstones.
	if _, err := db.SiteGroup.UpdateOneID(delGrp.ID).SetStatus("deleted").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.UpdateOneID(delEmptyGrp.ID).SetStatus("deleted").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.UpdateOneID(userKeyDel.ID).SetStatus("deleted").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.UpdateOneID(selfKeyDel.ID).SetStatus("deleted").Save(ctx); err != nil {
		t.Fatal(err)
	}

	// 1. Direct EntRepo contract checks.
	groups, err := repo.ListGroups(ctx, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].GroupID != 10 {
		t.Fatalf("ListGroups must exclude deleted group, got %+v", groups)
	}
	liveKeys, err := repo.ListAPIKeys(ctx, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if len(liveKeys) != 1 || liveKeys[0].KeyID != 101 {
		t.Fatalf("ListAPIKeys must exclude deleted keys, got %+v", liveKeys)
	}
	allKeys, err := repo.ListAPIKeysIncludingDeleted(ctx, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if len(allKeys) != 3 {
		t.Fatalf("ListAPIKeysIncludingDeleted must keep all 3 keys, got %+v", allKeys)
	}
	userKeys, err := repo.ListUserAPIKeys(ctx, siteID, 11)
	if err != nil {
		t.Fatal(err)
	}
	if len(userKeys) != 1 || userKeys[0].KeyID != 101 {
		t.Fatalf("ListUserAPIKeys must exclude deleted keys, got %+v", userKeys)
	}

	// 2. Directory endpoints exclude deleted groups/keys.
	var gv GroupsListView
	doGet("/api/fleet/groups", &gv)
	if len(gv.Items) != 1 || gv.Items[0].GroupID != "10" {
		t.Fatalf("GET /api/fleet/groups must exclude deleted group, got %+v", gv.Items)
	}
	var ukv UserKeysListView
	doGet("/api/fleet/users/delfix-site/11/keys", &ukv)
	if len(ukv.Items) != 1 || ukv.Items[0].KeyID != "101" {
		t.Fatalf("GET user keys must exclude deleted keys, got %+v", ukv.Items)
	}
	var uv UsersListView
	doGet("/api/fleet/users", &uv)
	if len(uv.Items) != 1 || uv.Items[0].KeyCount != 1 || uv.Items[0].Purpose != "user" {
		t.Fatalf("GET /api/fleet/users KeyCount/Purpose must exclude deleted keys, got %+v", uv.Items)
	}
	// Historical 7d spend must still include deleted keys owned by user 11 (1e6 + 2e6 + 5e5 = 3.5e6).
	if uv.Items[0].Spend7dMicros != 3_500_000 {
		t.Fatalf("expected user Spend7dMicros=3500000 preserving deleted keys, got %d", uv.Items[0].Spend7dMicros)
	}
	var tv TodosView
	doGet("/api/fleet/todos", &tv)
	for _, it := range tv.Items {
		if it.ID == "group_no_usable_account" {
			t.Fatalf("todos must not flag deleted empty group, got %+v", it)
		}
	}
	var alv AccountsListView
	doGet("/api/fleet/accounts", &alv)
	if len(alv.Items) != 1 || alv.Items[0].GroupName != "Live Group" {
		t.Fatalf("accounts list must use live group name, got %+v", alv.Items)
	}
	var adv AccountDetailView
	doGet("/api/fleet/accounts/delfix-site/1", &adv)
	if len(adv.Dispatch.Groups) != 1 || adv.Dispatch.Groups[0] != "Live Group" {
		t.Fatalf("account detail groups must exclude deleted group, got %+v", adv.Dispatch.Groups)
	}

	// 3. Overview totals & net profit must remain identical before vs after deletion,
	//    with deleted self key counting cost (not revenue) and deleted user key counting revenue.
	var afterOv OverviewView
	doGet("/api/fleet/overview?period=today", &afterOv)
	if afterOv.Revenue != beforeOv.Revenue ||
		afterOv.CostMicros != beforeOv.CostMicros ||
		afterOv.SelfCostMicros != beforeOv.SelfCostMicros ||
		afterOv.ProfitMicros != beforeOv.ProfitMicros ||
		afterOv.Requests != beforeOv.Requests {
		t.Fatalf("overview changed after tombstone deletion:\nbefore=%+v\nafter=%+v", beforeOv, afterOv)
	}
	if afterOv.Revenue.UsersMicros != 3_000_000 || afterOv.Revenue.SelfMicros != 500_000 {
		t.Fatalf("unexpected revenue breakdown: %+v", afterOv.Revenue)
	}
	if afterOv.CostMicros != 1_200_000 || afterOv.SelfCostMicros != 300_000 || afterOv.ProfitMicros != 1_500_000 {
		t.Fatalf("unexpected cost/profit totals: cost=%d self_cost=%d profit=%d", afterOv.CostMicros, afterOv.SelfCostMicros, afterOv.ProfitMicros)
	}
	if len(afterOv.Payers) != 1 || afterOv.Payers[0].Name != "buyer@example.com" || afterOv.Payers[0].ActualMicros != 3_000_000 || afterOv.Payers[0].KeyCount != 2 {
		t.Fatalf("expected payer attribution preserved across deleted user key, got %+v", afterOv.Payers)
	}

	// Verify self_cost=false keeps deleted user revenue & cost and excludes deleted self cost.
	var noSelfOv OverviewView
	doGet("/api/fleet/overview?period=today&self_cost=false", &noSelfOv)
	if noSelfOv.Revenue.UsersMicros != 3_000_000 || noSelfOv.CostMicros != 1_200_000 || noSelfOv.SelfCostMicros != 300_000 || noSelfOv.ProfitMicros != 1_800_000 {
		t.Fatalf("unexpected self_cost=false overview: %+v", noSelfOv)
	}
}
