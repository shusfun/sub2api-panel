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
	delAcc, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(2).SetName("Deleted Mismatch Acc").SetPlatform("anthropic").SetStatus("active").SetSchedulable(true).SetConcurrency(9).
		SetRateMicros(1_000_000).SetUpstreamRateMicros(500_000).SetUpstreamHost("del-sup.test").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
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
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(2).SetGroupID(liveGrp.GroupID).SetPriority(3).SetUpdatedAt(nowUnix).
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

	// Mark groups 20 & 30, account 2, user key 102, and self key 103 as deleted tombstones.
	if _, err := db.SiteAccount.UpdateOneID(delAcc.ID).SetStatus("deleted").SetSchedulable(false).Save(ctx); err != nil {
		t.Fatal(err)
	}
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
	liveAccs, err := repo.ListAccounts(ctx, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if len(liveAccs) != 1 || liveAccs[0].AccountID != 1 {
		t.Fatalf("ListAccounts must exclude deleted account, got %+v", liveAccs)
	}
	allAccs, err := repo.ListAccountsIncludingDeleted(ctx, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if len(allAccs) != 2 {
		t.Fatalf("ListAccountsIncludingDeleted must keep both accounts, got %+v", allAccs)
	}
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
	// GetAccount must exclude deleted accounts and return ErrNotFound (HTTP 404).
	if liveAcc, err := repo.GetAccount(ctx, siteID, 1); err != nil || liveAcc == nil || liveAcc.AccountID != 1 {
		t.Fatalf("GetAccount(live) failed: acc=%+v err=%v", liveAcc, err)
	}
	if gotAcc, err := repo.GetAccount(ctx, siteID, 2); err != ErrNotFound || gotAcc != nil {
		t.Fatalf("GetAccount(deleted) must return ErrNotFound, got acc=%+v err=%v", gotAcc, err)
	}
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, httptest.NewRequest(http.MethodGet, "/api/fleet/accounts/delfix-site/2", nil))
	if delRec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/fleet/accounts/delfix-site/2 status=%d body=%s, want 404", delRec.Code, delRec.Body.String())
	}

	// 2. Directory endpoints exclude deleted groups/keys/accounts.
	var gv GroupsListView
	doGet("/api/fleet/groups", &gv)
	if len(gv.Items) != 1 || gv.Items[0].GroupID != "10" || gv.Items[0].AccountCount != 1 || gv.Items[0].ConcurrencyCap != 5 {
		t.Fatalf("GET /api/fleet/groups must exclude deleted group and deleted account, got %+v", gv.Items)
	}
	var slv SuppliersListView
	doGet("/api/fleet/suppliers", &slv)
	for _, s := range slv.Items {
		if s.Host == "del-sup.test" {
			t.Fatalf("GET /api/fleet/suppliers must exclude deleted account host, got %+v", slv.Items)
		}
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
	// Historical 7d profit must follow ComputeProfit: self key 103 contributes cost only (3e5), zero revenue.
	// Profit = (1e6 + 2e6) - (4e5 + 8e5 + 3e5) = 1_500_000.
	if uv.Items[0].Profit7dMicros == nil || *uv.Items[0].Profit7dMicros != 1_500_000 {
		t.Fatalf("expected user Profit7dMicros=1500000 matching ComputeProfit, got %v", uv.Items[0].Profit7dMicros)
	}
	var tv TodosView
	doGet("/api/fleet/todos", &tv)
	for _, it := range tv.Items {
		if it.ID == "group_no_usable_account" || it.ID == "account_rate_mismatch" {
			t.Fatalf("todos must not flag deleted empty group or deleted mismatched account, got %+v", it)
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
	if afterOv.MismatchAccounts != 0 {
		t.Fatalf("expected deleted mismatched account excluded from MismatchAccounts, got %d", afterOv.MismatchAccounts)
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

func TestUsersProfitSumMatchesOverviewAndDeletedUserPayerMarker(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "fleetapi_profit_parity")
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

	s1, err := db.Site.Create().SetSiteKey("parity-a").SetName("Site A").SetDomain("a.test").SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := db.Site.Create().SetSiteKey("parity-b").SetName("Site B").SetDomain("b.test").SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	site1, site2 := int64(s1.ID), int64(s2.ID)

	// Users across two sites:
	// - site1 user 1 (alice@test.com): normal user key
	// - site2 user 2 (alice@test.com): self key (merged with user 1)
	// - site1 user 3 (reseller@test.com): downstream key
	// - site1 user 4 (ops@test.com): self key only
	// - site1 user 5 (gone@test.com, deleted=true): soft-deleted user (for payer attribution test)
	// - site1 user 6 (username-only, deleted=true): soft-deleted user without email
	// - site1 user 7 (empty label, deleted=true): soft-deleted user without email/username
	users := []struct {
		siteID, userID  int64
		email, username string
		deleted         bool
	}{
		{site1, 1, "alice@test.com", "alice", false},
		{site2, 2, "alice@test.com", "alice2", false},
		{site1, 3, "reseller@test.com", "reseller", false},
		{site1, 4, "ops@test.com", "ops", false},
		{site1, 5, "gone@test.com", "gone", true},
		{site1, 6, "", "ghost_user", true},
		{site1, 7, "", "", true},
	}
	for _, u := range users {
		if _, err := db.SiteUser.Create().
			SetSiteID(u.siteID).SetUserID(u.userID).SetEmail(u.email).SetUsername(u.username).
			SetStatus("active").SetDeleted(u.deleted).SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	keys := []struct {
		siteID, keyID, userID int64
		status                string
		purpose               keypurpose.Purpose
		actual, cost          int64
	}{
		{site1, 101, 1, "active", keypurpose.PurposeUser, 1_000_000, 400_000},       // profit +600_000
		{site2, 201, 2, "active", keypurpose.PurposeSelf, 700_000, 250_000},         // self: profit -250_000
		{site1, 102, 3, "active", keypurpose.PurposeDownstream, 2_000_000, 900_000}, // profit +1_100_000
		{site1, 103, 4, "active", keypurpose.PurposeSelf, 800_000, 300_000},         // self: profit -300_000
		{site1, 104, 4, "deleted", keypurpose.PurposeUser, 400_000, 150_000},        // deleted user key on ops: profit +250_000
	}
	for _, k := range keys {
		if _, err := db.SiteAPIKey.Create().
			SetSiteID(k.siteID).SetKeyID(k.keyID).SetUserID(k.userID).SetName("k").SetPrefix("sk-").SetMask("sk-...").
			SetStatus(k.status).SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
		if k.purpose != keypurpose.PurposeUser {
			if _, err := db.KeyPurpose.Create().
				SetSiteID(k.siteID).SetKeyID(k.keyID).SetPurpose(k.purpose).SetUpdatedAt(nowUnix).
				Save(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.UsageDay.Create().
			SetSiteID(k.siteID).SetDay(day).SetDimension(usageday.DimensionKey).SetRefID(k.keyID).SetModel("claude-sonnet").
			SetRequests(1).SetActualMicros(k.actual).SetAccountCostMicros(k.cost).SetUpdatedAt(nowUnix).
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

	// 1. Live users parity check: sum(user.Profit7dMicros) == overview.ProfitMicros (both flat and merged).
	var ov OverviewView
	doGet("/api/fleet/overview?period=7d", &ov)
	// Expected: rev = 1_000_000 + 2_000_000 + 400_000 = 3_400_000
	//           cost = 400_000 + 900_000 + 150_000 = 1_450_000
	//           self_cost = 250_000 + 300_000 = 550_000
	//           profit = 3_400_000 - 2_000_000 = 1_400_000
	if ov.ProfitMicros != 1_400_000 {
		t.Fatalf("expected overview profit=1400000, got %+v", ov)
	}

	for _, path := range []string{"/api/fleet/users", "/api/fleet/users?merge=1"} {
		var uv UsersListView
		doGet(path, &uv)
		var sum int64
		for _, u := range uv.Items {
			if u.Profit7dMicros == nil {
				t.Fatalf("%s: expected non-nil profit for %s", path, u.Email)
			}
			sum += *u.Profit7dMicros
		}
		if sum != ov.ProfitMicros {
			t.Fatalf("%s: sum(user.Profit7dMicros)=%d != overview.ProfitMicros=%d (items=%+v)", path, sum, ov.ProfitMicros, uv.Items)
		}
	}

	// Verify individual flat user rows: ops (self live 800k/300k + user del 400k/150k) => spend=1.2M, profit=-50k.
	var flat UsersListView
	doGet("/api/fleet/users", &flat)
	for _, u := range flat.Items {
		if u.Email == "ops@test.com" {
			if u.Spend7dMicros != 1_200_000 || u.Profit7dMicros == nil || *u.Profit7dMicros != -50_000 {
				t.Fatalf("unexpected ops row: %+v", u)
			}
		}
	}
	// Verify merged alice (user 1: +600k, user 2 self: -250k) => spend=1.7M, profit=+350k.
	var merged UsersListView
	doGet("/api/fleet/users?merge=1", &merged)
	for _, u := range merged.Items {
		if u.Email == "alice@test.com" {
			if u.Spend7dMicros != 1_700_000 || u.Profit7dMicros == nil || *u.Profit7dMicros != 350_000 {
				t.Fatalf("unexpected merged alice row: %+v", u)
			}
		}
	}

	// 2. Soft-deleted users must be excluded from ListUsers but retained in ListUsersIncludingDeleted & Overview Payers with marker.
	liveUsers, err := repo.ListUsers(ctx, []int64{site1})
	if err != nil {
		t.Fatal(err)
	}
	if len(liveUsers) != 3 {
		t.Fatalf("ListUsers must exclude 3 soft-deleted users on site1, got %+v", liveUsers)
	}
	allUsers, err := repo.ListUsersIncludingDeleted(ctx, []int64{site1})
	if err != nil {
		t.Fatal(err)
	}
	if len(allUsers) != 6 {
		t.Fatalf("ListUsersIncludingDeleted must return all 6 users on site1, got %+v", allUsers)
	}

	for _, dk := range []struct {
		keyID, userID, actual int64
	}{
		{105, 5, 100_000},
		{106, 6, 90_000},
		{107, 7, 80_000},
	} {
		if _, err := db.SiteAPIKey.Create().
			SetSiteID(site1).SetKeyID(dk.keyID).SetUserID(dk.userID).SetName("dk").SetPrefix("sk-").SetMask("sk-...").
			SetStatus("deleted").SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := db.UsageDay.Create().
			SetSiteID(site1).SetDay(day).SetDimension(usageday.DimensionKey).SetRefID(dk.keyID).SetModel("claude-sonnet").
			SetRequests(1).SetActualMicros(dk.actual).SetAccountCostMicros(10_000).SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	var ovWithGone OverviewView
	doGet("/api/fleet/overview?period=7d", &ovWithGone)
	payerNames := make(map[string]int64, len(ovWithGone.Payers))
	for _, p := range ovWithGone.Payers {
		payerNames[p.Name] = p.ActualMicros
	}
	for name, wantActual := range map[string]int64{
		"gone@test.com（已删除）": 100_000,
		"ghost_user（已删除）":    90_000,
		"未知用户（已删除）":          80_000,
	} {
		if payerNames[name] != wantActual {
			t.Fatalf("expected payer %q actual=%d, got payers=%+v", name, wantActual, ovWithGone.Payers)
		}
	}
}
