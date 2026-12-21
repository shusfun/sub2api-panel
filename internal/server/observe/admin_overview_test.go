package observe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

type fakeOverviewAccountsDriver struct {
	rows [][]any
}

func (d *fakeOverviewAccountsDriver) Close() error    { return nil }
func (d *fakeOverviewAccountsDriver) Dialect() string { return dialect.Postgres }
func (d *fakeOverviewAccountsDriver) Tx(context.Context) (dialect.Tx, error) {
	return nil, errors.New("no tx")
}
func (d *fakeOverviewAccountsDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeOverviewAccountsDriver) Query(_ context.Context, query string, _, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if strings.Contains(query, `"site_accounts"`) {
		*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{"status", "schedulable"}, data: d.rows}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{"id"}, data: nil}}
	return nil
}

func TestAdminOverviewNormalAccountsRequiresSchedulable(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeOverviewAccountsDriver{
		rows: [][]any{
			{"active", true},
			{"active", false},
			{"normal", false},
			{"error", false},
			{"rate_limited", true},
		},
	}))
	s := &core.Server{Database: db}
	ov, err := buildAdminOverview(context.Background(), s, true, nil)
	if err != nil {
		t.Fatalf("buildAdminOverview failed: %v", err)
	}
	if ov.Accounts.Total != 5 || ov.Accounts.Normal != 1 || ov.Accounts.Error != 1 || ov.Accounts.RateLimited != 1 {
		t.Fatalf("expected total=5 normal=1 error=1 rate_limited=1, got %+v", ov.Accounts)
	}
}

func TestAdminOverviewExcludesDeletedCountsAndKeepsAttribution(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "admin_overview_deleted")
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
	now := time.Now().In(s.UsageZone())
	nowUnix := now.Unix()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dayStr := today.Format(UsageDateLayout)
	hourUnix := today.UTC().Truncate(time.Hour).Unix()

	st, err := db.Site.Create().
		SetSiteKey("ov-del-site").
		SetName("Overview Deleted Test").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteUser.Create().
		SetSiteID(siteID).SetUserID(101).SetEmail("alice@example.com").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(1).SetName("Live Acc").SetStatus("active").SetSchedulable(true).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	delAcc, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(2).SetName("Soon Deleted Acc").SetStatus("active").SetSchedulable(true).SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(10).SetName("Live Group").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	delGrp, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(20).SetName("Legacy Group").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(1001).SetUserID(101).SetName("Live Key").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	delKey, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(1002).SetUserID(101).SetName("Legacy Key").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.UsageHour.Create().
		SetSiteID(siteID).SetHour(hourUnix).SetGroupID(20).SetAccountID(2).SetModel("claude-sonnet").
		SetRequests(3).SetInputTokens(100).SetOutputTokens(200).SetActualMicros(300_000).SetAccountCostMicros(120_000).
		SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UsageDay.Create().
		SetSiteID(siteID).SetDay(dayStr).SetDimension(usageday.DimensionAccount).SetRefID(2).SetModel("claude-sonnet").
		SetRequests(3).SetInputTokens(100).SetOutputTokens(200).SetActualMicros(300_000).SetAccountCostMicros(120_000).
		SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UsageDay.Create().
		SetSiteID(siteID).SetDay(dayStr).SetDimension(usageday.DimensionKey).SetRefID(1002).SetModel("claude-sonnet").
		SetRequests(3).SetInputTokens(100).SetOutputTokens(200).SetActualMicros(300_000).SetAccountCostMicros(120_000).
		SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	before, err := buildAdminOverview(ctx, s, false, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if before.Accounts.Total != 2 || before.Keys.Total != 2 || before.Keys.Active != 2 || before.Groups != 2 {
		t.Fatalf("unexpected before counts: acc=%+v keys=%+v groups=%d", before.Accounts, before.Keys, before.Groups)
	}

	// Mark account, group, and key as deleted tombstones.
	if _, err := db.SiteAccount.UpdateOneID(delAcc.ID).SetStatus("deleted").SetSchedulable(false).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.UpdateOneID(delGrp.ID).SetStatus("deleted").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.UpdateOneID(delKey.ID).SetStatus("deleted").Save(ctx); err != nil {
		t.Fatal(err)
	}

	after, err := buildAdminOverview(ctx, s, false, []int64{siteID})
	if err != nil {
		t.Fatal(err)
	}
	if after.Accounts.Total != 1 || after.Accounts.Normal != 1 {
		t.Fatalf("expected deleted account excluded from counts, got %+v", after.Accounts)
	}
	if after.Keys.Total != 1 || after.Keys.Active != 1 {
		t.Fatalf("expected deleted key excluded from counts, got %+v", after.Keys)
	}
	if after.Groups != 1 {
		t.Fatalf("expected deleted group excluded from count, got %d", after.Groups)
	}
	if after.Traffic.TotalRequests != before.Traffic.TotalRequests ||
		after.Traffic.TotalTokens != before.Traffic.TotalTokens ||
		after.Traffic.TotalCostMicros != before.Traffic.TotalCostMicros {
		t.Fatalf("traffic totals changed after deletion: before=%+v after=%+v", before.Traffic, after.Traffic)
	}
	if len(after.TopGroups) != 1 || after.TopGroups[0].GroupID != 20 || after.TopGroups[0].Name != "Legacy Group（已删除）" || after.TopGroups[0].CostMicros != 300_000 {
		t.Fatalf("expected deleted group retained in TopGroups with deleted marker, got %+v", after.TopGroups)
	}
	if len(after.TopUsers) != 1 || after.TopUsers[0].UserID != 101 || after.TopUsers[0].Email != "alice@example.com" || after.TopUsers[0].CostMicros != 300_000 {
		t.Fatalf("expected deleted key usage attributed to owner in TopUsers, got %+v", after.TopUsers)
	}

	// Ensure unused imports aren't flagged by checking scoped query sanity.
	if _, err := db.Site.Query().Where(site.ID(st.ID)).Count(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := db.SiteAccount.Query().Where(siteaccount.SiteID(siteID), siteaccount.StatusEQ("deleted")).Count(ctx); err != nil || n != 1 {
		t.Fatalf("expected 1 deleted account row persisted, n=%d err=%v", n, err)
	}
	if n, err := db.SiteAPIKey.Query().Where(siteapikey.SiteID(siteID), siteapikey.StatusEQ("deleted")).Count(ctx); err != nil || n != 1 {
		t.Fatalf("expected 1 deleted key row persisted, n=%d err=%v", n, err)
	}
	if n, err := db.SiteGroup.Query().Where(sitegroup.SiteID(siteID), sitegroup.StatusEQ("deleted")).Count(ctx); err != nil || n != 1 {
		t.Fatalf("expected 1 deleted group row persisted, n=%d err=%v", n, err)
	}
}

func TestComputeTopUsersMarksDeletedUsers(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "admin_overview_top_users_del")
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
	now := time.Now().In(s.UsageZone())
	nowUnix := now.Unix()
	dayStr := now.Format(UsageDateLayout)

	st, err := db.Site.Create().
		SetSiteKey("top-user-del").
		SetName("Top User Deleted").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	users := []struct {
		uid      int64
		email    string
		username string
		deleted  bool
		cost     int64
	}{
		{1, "live@example.com", "live_u", false, 400_000},
		{2, "gone@example.com", "gone_u", true, 300_000},
		{3, "", "ghost_nick", true, 200_000},
		{4, "", "", true, 100_000},
	}
	for _, u := range users {
		if _, err := db.SiteUser.Create().
			SetSiteID(siteID).SetUserID(u.uid).SetEmail(u.email).SetUsername(u.username).SetDeleted(u.deleted).SetStatus("active").SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
		kid := 100 + u.uid
		if _, err := db.SiteAPIKey.Create().
			SetSiteID(siteID).SetKeyID(kid).SetUserID(u.uid).SetName("K").SetStatus("active").SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := db.UsageDay.Create().
			SetSiteID(siteID).SetDay(dayStr).SetDimension(usageday.DimensionKey).SetRefID(kid).SetModel("claude-sonnet").
			SetRequests(1).SetActualMicros(u.cost).SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	got, err := computeTopUsers(ctx, s, false, []int64{siteID}, dayStr, dayStr, 10)
	if err != nil {
		t.Fatalf("computeTopUsers failed: %v", err)
	}
	want := []struct {
		uid   int64
		email string
	}{
		{1, "live@example.com"},
		{2, "gone@example.com（已删除）"},
		{3, "ghost_nick（已删除）"},
		{4, "未知用户（已删除）"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d users, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].UserID != w.uid || got[i].Email != w.email {
			t.Fatalf("rank[%d] got=(%d,%q), want=(%d,%q)", i, got[i].UserID, got[i].Email, w.uid, w.email)
		}
	}
}
