package core

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
)

func TestResolveEntityLabelsCatalogHistory(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "core_entity_labels")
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
	siteA, err := db.Site.Create().SetSiteKey("labels-a").SetName("Site A").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteB, err := db.Site.Create().SetSiteKey("labels-b").SetName("Site B").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	aID, bID := int64(siteA.ID), int64(siteB.ID)

	// Users: live email, live username-only, deleted email, deleted empty, cross-site same ID.
	if _, err := db.SiteUser.Create().SetSiteID(aID).SetUserID(1).SetEmail("live@a.test").SetUsername("liveu").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteUser.Create().SetSiteID(aID).SetUserID(2).SetEmail("").SetUsername("onlyname").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteUser.Create().SetSiteID(aID).SetUserID(3).SetEmail("gone@a.test").SetDeleted(true).SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteUser.Create().SetSiteID(aID).SetUserID(4).SetEmail("").SetUsername("").SetDeleted(true).SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteUser.Create().SetSiteID(bID).SetUserID(5).SetEmail("other@b.test").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}

	uLabels := ResolveSiteUserLabels(ctx, db, aID, []int64{0, -1, 1, 1, 2, 3, 4, 5})
	if uLabels[1] != "live@a.test" {
		t.Fatalf("user 1 = %q, want live@a.test", uLabels[1])
	}
	if uLabels[2] != "onlyname" {
		t.Fatalf("user 2 = %q, want onlyname", uLabels[2])
	}
	if uLabels[3] != "gone@a.test（已删除）" {
		t.Fatalf("user 3 = %q, want gone@a.test（已删除）", uLabels[3])
	}
	if uLabels[4] != "未知（已删除）" {
		t.Fatalf("user 4 = %q, want 未知（已删除）", uLabels[4])
	}
	if _, exists := uLabels[5]; exists {
		t.Fatalf("user 5 leaked from site B: %q", uLabels[5])
	}

	// Groups: live, deleted, deleted empty, cross-site.
	if _, err := db.SiteGroup.Create().SetSiteID(aID).SetGroupID(10).SetName("Claude Pro").SetStatus("active").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().SetSiteID(aID).SetGroupID(11).SetName("Old Group").SetStatus("deleted").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().SetSiteID(aID).SetGroupID(12).SetName("").SetStatus("deleted").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().SetSiteID(bID).SetGroupID(13).SetName("Site B Group").SetStatus("active").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	gLabels := ResolveSiteGroupLabels(ctx, db, aID, []int64{0, 10, 11, 12, 13})
	if gLabels[10] != "Claude Pro" || gLabels[11] != "Old Group（已删除）" || gLabels[12] != "未知（已删除）" {
		t.Fatalf("unexpected group labels: %+v", gLabels)
	}
	if _, exists := gLabels[13]; exists {
		t.Fatalf("group 13 leaked from site B: %q", gLabels[13])
	}

	// Accounts: live, deleted, deleted empty.
	if _, err := db.SiteAccount.Create().SetSiteID(aID).SetAccountID(20).SetName("Main Acc").SetStatus("active").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().SetSiteID(aID).SetAccountID(21).SetName("Old Acc").SetStatus("deleted").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	aLabels := ResolveSiteAccountLabels(ctx, db, aID, []int64{20, 21})
	if aLabels[20] != "Main Acc" || aLabels[21] != "Old Acc（已删除）" {
		t.Fatalf("unexpected account labels: %+v", aLabels)
	}

	// API Keys: live name, live mask fallback, deleted empty.
	if _, err := db.SiteAPIKey.Create().SetSiteID(aID).SetKeyID(30).SetUserID(1).SetName("Prod Key").SetMask("sk-p...1").SetStatus("active").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().SetSiteID(aID).SetKeyID(31).SetUserID(1).SetName("").SetMask("sk-m...2").SetStatus("deleted").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().SetSiteID(aID).SetKeyID(32).SetUserID(1).SetName("").SetMask("").SetStatus("deleted").SetUpdatedAt(now).Save(ctx); err != nil {
		t.Fatal(err)
	}
	kLabels := ResolveSiteAPIKeyLabels(ctx, db, aID, []int64{30, 31, 32})
	if kLabels[30] != "Prod Key" || kLabels[31] != "sk-m...2（已删除）" || kLabels[32] != "未知（已删除）" {
		t.Fatalf("unexpected key labels: %+v", kLabels)
	}

	// Operators: display_name preferred, email fallback.
	op1, err := db.Operator.Create().SetEmail("op1@panel.test").SetDisplayName("Alice Ops").SetPasswordHash("x").SetRoleCode("owner").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	op2, err := db.Operator.Create().SetEmail("op2@panel.test").SetDisplayName("").SetPasswordHash("x").SetRoleCode("issuer").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opLabels := ResolveOperatorLabels(ctx, db, []int64{0, int64(op1.ID), int64(op2.ID)})
	if opLabels[int64(op1.ID)] != "Alice Ops" || opLabels[int64(op2.ID)] != "op2@panel.test" {
		t.Fatalf("unexpected operator labels: %+v", opLabels)
	}
}

func TestFormatCatalogLabelAndUniqueIDs(t *testing.T) {
	if got := formatCatalogLabel("  a@b.test  ", "user", false); got != "a@b.test" {
		t.Fatalf("live primary = %q", got)
	}
	if got := formatCatalogLabel("   ", " user_name ", false); got != "user_name" {
		t.Fatalf("live secondary = %q", got)
	}
	if got := formatCatalogLabel("a@b.test", "", true); got != "a@b.test（已删除）" {
		t.Fatalf("deleted primary = %q", got)
	}
	if got := formatCatalogLabel("", "  ", true); got != "未知（已删除）" {
		t.Fatalf("deleted empty = %q", got)
	}
	if got := formatCatalogLabel("", "", false); got != "" {
		t.Fatalf("live empty = %q", got)
	}
	ids := uniquePositiveIDs([]int64{0, -5, 3, 1, 3, 2, 1})
	if len(ids) != 3 || ids[0] != 3 || ids[1] != 1 || ids[2] != 2 {
		t.Fatalf("uniquePositiveIDs = %v, want [3 1 2]", ids)
	}
}
