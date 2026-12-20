package fleetstore

import (
	"context"
	"os"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
)

func TestEntStorePostgreSQLIntegration(t *testing.T) {
	dbURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL fleetstore integration tests")
	}
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	store := NewEntStore(db)
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	const siteID int64 = 99001
	h := utcHour(2026, 12, 20, 4)

	res, err := store.UpsertUsageHours(ctx, siteID, []UsageHourRecord{
		{Hour: h, GroupID: 1, AccountID: 1, Model: "integration-model", Requests: 2, ActualMicros: 200_000, AccountCostMicros: 100_000, Sealed: true},
	}, h)
	if err != nil || res.Inserted != 1 {
		t.Fatalf("insert usage hour failed: %+v err=%v", res, err)
	}
	res, err = store.UpsertUsageHours(ctx, siteID, []UsageHourRecord{
		{Hour: h, GroupID: 1, AccountID: 1, Model: "integration-model", Requests: 2, ActualMicros: 200_000, AccountCostMicros: 100_000, Sealed: true},
	}, h+60)
	if err != nil || res.Unchanged != 1 {
		t.Fatalf("expected unchanged sealed bucket: %+v err=%v", res, err)
	}
	if _, err := store.UpsertUsageKeyHours(ctx, siteID, []UsageKeyHourRecord{
		{Hour: h, KeyID: 1, Model: "integration-model", Requests: 2, ActualMicros: 200_000, AccountCostMicros: 100_000, Sealed: true},
	}, h); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RollupDayFromHours(ctx, siteID, "2026-12-20", shanghai, h+120); err != nil {
		t.Fatal(err)
	}
	summary, err := store.AggregateProfitByDay(ctx, DayRangeQuery{
		SiteIDs:         []int64{siteID},
		StartDay:        "2026-12-20",
		EndDay:          "2026-12-20",
		IncludeSelfCost: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary.UsersMicros != 200_000 || summary.CostMicros != 100_000 || summary.ProfitMicros != 100_000 {
		t.Fatalf("unexpected PostgreSQL profit summary: %+v", summary)
	}
}
