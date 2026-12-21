package pool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestAccountsFromCenterDBAndGroupStatsExcludeDeleted(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "pool_deleted_catalog")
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
		SetSiteKey("pool-del-site").
		SetName("Pool Deleted Site").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(1).SetName("Live Acc").SetPlatform("anthropic").SetStatus("active").SetSchedulable(true).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(2).SetName("Deleted Acc").SetPlatform("anthropic").SetStatus("deleted").SetSchedulable(false).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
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
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(1).SetGroupID(10).SetPriority(1).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccountGroup.Create().
		SetSiteID(siteID).SetAccountID(1).SetGroupID(20).SetPriority(2).SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(101).SetUserID(7).SetGroupID(10).SetName("Active Key").SetStatus("active").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(102).SetUserID(7).SetGroupID(10).SetName("Inactive Key").SetStatus("inactive").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAPIKey.Create().
		SetSiteID(siteID).SetKeyID(103).SetUserID(7).SetGroupID(10).SetName("Deleted Key").SetStatus("deleted").SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}

	h := &handler{s: &core.Server{Database: db}}

	// 1. accountsFromCenterDB excludes deleted account and deleted group name.
	accs, err := h.accountsFromCenterDB(ctx, siteID, url.Values{})
	if err != nil {
		t.Fatalf("accountsFromCenterDB failed: %v", err)
	}
	if len(accs) != 1 || accs[0].ID != 1 {
		t.Fatalf("expected only live account 1, got %+v", accs)
	}
	if len(accs[0].GroupIDs) != 1 || accs[0].GroupIDs[0] != 10 || len(accs[0].Groups) != 1 || accs[0].Groups[0].ID != 10 || accs[0].Groups[0].Name != "Live Group" {
		t.Fatalf("expected only live group 10, got group_ids=%+v groups=%+v", accs[0].GroupIDs, accs[0].Groups)
	}

	// 2. adminGroupStats excludes deleted key from TotalKeys/ActiveKeys.
	op := platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@panel.test",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/groups/10/stats?site_key=pool-del-site", nil)
	req.SetPathValue("id", "10")
	rec := httptest.NewRecorder()
	if err := h.adminGroupStats(rec, req, core.SessionAuth{Operator: op}); err != nil {
		t.Fatalf("adminGroupStats failed: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("adminGroupStats status=%d body=%s", rec.Code, rec.Body.String())
	}
	var stats adminGroupStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode adminGroupStatsView: %v", err)
	}
	if stats.TotalKeys != 2 || stats.ActiveKeys != 1 {
		t.Fatalf("expected TotalKeys=2 ActiveKeys=1 (excluding deleted), got %+v", stats)
	}
}
