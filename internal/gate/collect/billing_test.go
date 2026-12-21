package collect

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"sub2api-panel/internal/platform/pgtest"
	officialent "sub2api-panel/official"
)

func TestCollectRedeemActivationsAndPromoUsagesCursor(t *testing.T) {
	url := pgtest.IsolatedURL(t, "collect_billing")

	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	db := officialent.NewClient(officialent.Driver(entsql.OpenDB(dialect.Postgres, sqlDB)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(10 * time.Minute)
	t2 := t0.Add(20 * time.Minute)

	// Seed: old code #1 (unused), newer code #2 (used at t1), subscription code #3 (used at t1, must be ignored),
	// invitation code #4 (unused).
	if err := db.RedeemCode.Create().SetID(1).SetType("balance").SetValue(10).SetStatus("unused").SetCreatedAt(t0).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemCode.Create().SetID(2).SetType("balance").SetValue(20).SetStatus("used").SetUsedBy(7).SetUsedAt(t1).SetCreatedAt(t0.Add(time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemCode.Create().SetID(3).SetType("subscription").SetValue(1).SetStatus("used").SetUsedBy(7).SetUsedAt(t1).SetCreatedAt(t0.Add(time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemCode.Create().SetID(4).SetType("invitation").SetValue(0).SetStatus("unused").SetCreatedAt(t0.Add(2 * time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.PromoCodeUsage.Create().SetID(1).SetPromoCodeID(10).SetUserID(7).SetBonusAmount(2.5).SetUsedAt(t1).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	svc, err := New(Config{
		OfficialDB:      db,
		DataDir:         dataDir,
		BatchSize:       10,
		VersionProvider: func(context.Context) (string, error) { return "0.2.30", nil },
		Now:             func() time.Time { return t2 },
	})
	if err != nil {
		t.Fatal(err)
	}

	// First collect: captures #2 (balance used) and promo #1; ignores #1 (unused), #3 (subscription), #4 (unused).
	rep1, err := svc.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep1.RedeemActivations) != 1 || rep1.RedeemActivations[0].ID != 2 || rep1.RedeemActivations[0].ValueMicros != 20_000_000 {
		t.Fatalf("unexpected first redeem activations: %+v", rep1.RedeemActivations)
	}
	if len(rep1.PromoUsages) != 1 || rep1.PromoUsages[0].ID != 1 || rep1.PromoUsages[0].BonusAmountMicros != 2_500_000 {
		t.Fatalf("unexpected first promo usages: %+v", rep1.PromoUsages)
	}

	statePath := filepath.Join(dataDir, stateFileName)
	stat1, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}

	// Idle collect: returns zero token and does NOT modify state file.
	time.Sleep(20 * time.Millisecond)
	repIdle, tokIdle, err := svc.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tokIdle != 0 || repIdle.HasChanges() {
		t.Fatalf("expected idle zero changes, got tok=%d rep=%+v", tokIdle, repIdle)
	}
	stat2, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !stat2.ModTime().Equal(stat1.ModTime()) {
		t.Fatalf("expected state file untouched on idle collect")
	}

	// Now activate older code #1 (id < 2!) and invitation code #4 at t2.
	if err := db.RedeemCode.DeleteOneID(1).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemCode.Create().SetID(1).SetType("balance").SetValue(10).SetStatus("used").SetUsedBy(8).SetUsedAt(t2).SetCreatedAt(t0).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemCode.DeleteOneID(4).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.RedeemCode.Create().SetID(4).SetType("invitation").SetValue(0).SetStatus("used").SetUsedBy(9).SetUsedAt(t2).SetCreatedAt(t0.Add(2 * time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	rep2, err := svc.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.RedeemActivations) != 2 {
		t.Fatalf("expected 2 newly activated codes (including older id=1), got %+v", rep2.RedeemActivations)
	}
	if rep2.RedeemActivations[0].ID != 1 || rep2.RedeemActivations[1].ID != 4 {
		t.Fatalf("unexpected ordering/ids: %+v", rep2.RedeemActivations)
	}
}
