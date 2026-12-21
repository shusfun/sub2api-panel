package users

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestListKeysFromSnapshotExcludesDeleted(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "users_keys_deleted")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	nowUnix := time.Now().UTC().Unix()
	st, err := db.Site.Create().
		SetSiteKey("usr-del-site").
		SetName("Users Deleted Site").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(101).SetUserID(7).SetName("Live Key").SetMask("sk-live...1").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(102).SetUserID(7).SetName("Deleted Key").SetMask("sk-del...2").SetStatus("deleted").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	h := &handler{s: &core.Server{Database: db}}
	page, ok, err := h.listKeysFromSnapshot(ctx, siteID, 7, 1)
	if err != nil {
		t.Fatalf("listKeysFromSnapshot failed: %v", err)
	}
	if !ok {
		t.Fatalf("expected snapshot hit ok=true")
	}
	if page.Total == nil || *page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != 101 || page.Items[0].Name != "Live Key" {
		t.Fatalf("expected only live key 101, got total=%v items=%+v", page.Total, page.Items)
	}
}
