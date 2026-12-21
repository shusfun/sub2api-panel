package billing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sub2api-panel/ent/schema"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestLedgerProfitAndPaymentDashboardDeletedUserMarkers(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "billing_deleted_user_markers")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	loc, err := core.LoadUsageLocation("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(loc)
	nowUnix := now.Unix()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	todayStr := today.Format("2006-01-02")

	st, err := db.Site.Create().
		SetSiteKey("bill-del-site").
		SetName("Billing Deleted Site").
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
		kid := 200 + u.uid
		if _, err := db.SiteAPIKey.Create().
			SetSiteID(siteID).SetKeyID(kid).SetUserID(u.uid).SetName("K").SetStatus("active").SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := db.UsageKeyHour.Create().
			SetSiteID(siteID).SetKeyID(kid).SetHour(today.Unix()).SetModel("claude-sonnet").
			SetRequests(1).SetActualMicros(u.cost).SetAccountCostMicros(u.cost / 2).SetUpdatedAt(nowUnix).
			Save(ctx); err != nil {
			t.Fatal(err)
		}
	}

	s := &core.Server{Database: db}
	h := &handler{s: s}

	// 1. computeCenterProfit marks deleted users in ByUser (including empty name -> 未知用户（已删除）).
	var view LedgerProfitSummary
	ok, err := h.computeCenterProfit(ctx, db, false, []int64{siteID}, today, today.AddDate(0, 0, 1), loc, true, nil, &view)
	if err != nil {
		t.Fatalf("computeCenterProfit failed: %v", err)
	}
	if !ok {
		t.Fatalf("expected computeCenterProfit to return ok=true")
	}
	wantByUID := map[int64]string{
		1: "live@example.com",
		2: "gone@example.com（已删除）",
		3: "ghost_nick（已删除）",
		4: "未知用户（已删除）",
	}
	if len(view.ByUser) != len(wantByUID) {
		t.Fatalf("expected %d users in ByUser, got %+v", len(wantByUID), view.ByUser)
	}
	for _, row := range view.ByUser {
		if want, exists := wantByUID[row.UserID]; !exists || row.UserEmail != want {
			t.Fatalf("ByUser[%d] email=%q, want %q", row.UserID, row.UserEmail, want)
		}
	}

	// 2. adminPaymentDashboard marks deleted users in TopUsers (including empty name -> 未知用户（已删除）).
	if _, err := db.PaymentDay.Create().
		SetSiteID(siteID).
		SetDay(todayStr).
		SetAmountMicros(1_000_000).
		SetBonusAmountMicros(0).
		SetPayAmountMicros(1_000_000).
		SetRefundAmountMicros(0).
		SetOrderCount(4).
		SetPaymentMethods([]schema.PaymentMethodDayJSON{}).
		SetTopUsers([]schema.PaymentTopUserDayJSON{
			{UserID: 1, AmountMicros: 400_000, Count: 1},
			{UserID: 2, AmountMicros: 300_000, Count: 1},
			{UserID: 3, AmountMicros: 200_000, Count: 1},
			{UserID: 4, AmountMicros: 100_000, Count: 1},
		}).
		SetUpdatedAt(nowUnix).
		Save(ctx); err != nil {
		t.Fatal(err)
	}
	op := platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@panel.test",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key=bill-del-site", nil)
	rec := httptest.NewRecorder()
	if err := h.adminPaymentDashboard(rec, req, core.SessionAuth{Operator: op}); err != nil {
		t.Fatalf("adminPaymentDashboard failed: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("adminPaymentDashboard status=%d body=%s", rec.Code, rec.Body.String())
	}
	var dash PaymentDashboardView
	if err := json.Unmarshal(rec.Body.Bytes(), &dash); err != nil {
		t.Fatalf("decode PaymentDashboardView: %v", err)
	}
	if len(dash.TopUsers) != len(wantByUID) {
		t.Fatalf("expected %d TopUsers, got %+v", len(wantByUID), dash.TopUsers)
	}
	for _, row := range dash.TopUsers {
		if want, exists := wantByUID[row.UserID]; !exists || row.Email != want {
			t.Fatalf("TopUsers[%d] email=%q, want %q", row.UserID, row.Email, want)
		}
	}
}
