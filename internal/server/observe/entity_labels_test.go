package observe

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestEnrichOpsErrorLabels(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "observe_ops_error_labels")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Unix()
	st, err := db.Site.Create().SetSiteKey("ops-lbl-site").SetName("Ops Site").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteUser.Create().SetSiteID(siteID).SetUserID(7).SetEmail("del@u.test").SetDeleted(true).SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().SetSiteID(siteID).SetGroupID(8).SetName("Alpha").SetStatus("active").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().SetSiteID(siteID).SetAccountID(9).SetName("Upstream-X").SetStatus("deleted").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().SetSiteID(siteID).SetKeyID(10).SetUserID(7).SetName("MyKey").SetStatus("active").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}

	uid, gid, aid, kid := int64(7), int64(8), int64(9), int64(10)
	items := []opsErrorView{
		{ID: 1, UserID: &uid, GroupID: &gid, AccountID: &aid, APIKeyID: &kid},
		{ID: 2, UserID: &uid, UserEmail: "upstream-keep@u.test", GroupID: &gid, GroupName: "Keep"},
	}
	enrichOpsErrorLabels(ctx, &core.Server{Database: db}, siteID, items)

	if items[0].UserEmail != "del@u.test（已删除）" {
		t.Fatalf("items[0].UserEmail = %q", items[0].UserEmail)
	}
	if items[0].GroupName != "Alpha" {
		t.Fatalf("items[0].GroupName = %q", items[0].GroupName)
	}
	if items[0].AccountName != "Upstream-X（已删除）" {
		t.Fatalf("items[0].AccountName = %q", items[0].AccountName)
	}
	if items[0].APIKeyName != "MyKey" {
		t.Fatalf("items[0].APIKeyName = %q", items[0].APIKeyName)
	}
	if items[1].UserEmail != "upstream-keep@u.test" || items[1].GroupName != "Keep" {
		t.Fatalf("upstream labels overwritten: %+v", items[1])
	}
}

func TestResolvePatrolAccountNameFallbackNoID(t *testing.T) {
	got := resolvePatrolAccountName(context.Background(), nil, 1, 999)
	if got != "未知" {
		t.Fatalf("resolvePatrolAccountName = %q, want 未知", got)
	}
	breakdown := buildPatrolAccountBreakdown(nil)
	if breakdown != nil {
		t.Fatalf("expected nil breakdown, got %+v", breakdown)
	}
}
