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

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform/pgtest"
	officialent "sub2api-panel/official"
)

func TestCollectPaymentDaysCreditedRefundAndLatePaid(t *testing.T) {
	url := pgtest.IsolatedURL(t, "collect_payment_days")
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	db := officialent.NewClient(officialent.Driver(entsql.OpenDB(dialect.Postgres, sqlDB)))
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	t3 := t0.Add(3 * time.Hour)

	// Order #1: older pending order (updated later -> must still be collected).
	if err := db.PaymentOrder.Create().
		SetID(1).SetUserID(101).SetAmount(19.9).SetBonusAmount(2.0).SetPayAmount(17.9).SetRefundAmount(0).
		SetOrderType("subscription").SetPaymentType("alipay").SetStatus("PENDING").
		SetCreatedAt(t0).SetUpdatedAt(t0).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	// Order #2: paid order (amount != pay_amount).
	if err := db.PaymentOrder.Create().
		SetID(2).SetUserID(102).SetAmount(100.0).SetBonusAmount(10.0).SetPayAmount(95.0).SetRefundAmount(0).
		SetOrderType("balance").SetPaymentType("stripe").SetStatus("completed").
		SetPaidAt(t1).SetCreatedAt(t0).SetUpdatedAt(t1).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	// Order #3: recharging order counts as paid; lowercase/uppercase both supported.
	if err := db.PaymentOrder.Create().
		SetID(3).SetUserID(101).SetAmount(30.0).SetBonusAmount(0).SetPayAmount(31.5).SetRefundAmount(0).
		SetOrderType("balance").SetPaymentType("wxpay").SetStatus("RECHARGING").
		SetPaidAt(t1).SetCreatedAt(t0).SetUpdatedAt(t1).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	// Order #4: failed order ignored from credited amount, but refund tracked independently.
	if err := db.PaymentOrder.Create().
		SetID(4).SetUserID(103).SetAmount(50.0).SetBonusAmount(0).SetPayAmount(50.0).SetRefundAmount(5.0).
		SetOrderType("balance").SetPaymentType("alipay").SetStatus("REFUNDED").
		SetPaidAt(t1).SetCreatedAt(t0).SetUpdatedAt(t1).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	svc, err := New(Config{
		OfficialDB:           db,
		DataDir:              dir,
		BatchSize:            2,
		MaxBatchesPerCollect: 10,
		VersionProvider:      func(context.Context) (string, error) { return "0.2.30", nil },
		Now:                  func() time.Time { return t2 },
	})
	if err != nil {
		t.Fatal(err)
	}

	rep1, err := svc.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep1.PaymentDays) != 1 {
		t.Fatalf("expected 1 payment day, got %+v", rep1.PaymentDays)
	}
	d1 := rep1.PaymentDays[0]
	// Paid: #2 (100/10/95) + #3 (30/0/31.5) = 130 / 10 / 126.5, count=2
	// Refund: #4 = 5.0 (independent of paid status whitelist)
	if d1.AmountMicros != 130_000_000 || d1.BonusAmountMicros != 10_000_000 || d1.PayAmountMicros != 126_500_000 ||
		d1.RefundAmountMicros != 5_000_000 || d1.OrderCount != 2 {
		t.Fatalf("unexpected first day rollup: %+v", d1)
	}
	if err := fleetproto.ValidateReport(&rep1); err != nil {
		t.Fatalf("ValidateReport failed: %v", err)
	}

	// Idle collect: zero output and state file untouched.
	statePath := filepath.Join(dir, stateFileName)
	stat1, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	idleRep, idleTok, err := svc.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if idleTok != 0 || idleRep.HasChanges() {
		t.Fatalf("expected idle zero changes, got tok=%d rep=%+v", idleTok, idleRep)
	}
	stat2, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !stat2.ModTime().Equal(stat1.ModTime()) {
		t.Fatal("state file was rewritten during idle payment collect")
	}

	// Older order #1 transitions PENDING -> PAID at t2; refund on #4 increases 5 -> 12.5 at t3.
	if err := db.PaymentOrder.DeleteOneID(1).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.PaymentOrder.Create().
		SetID(1).SetUserID(101).SetAmount(19.9).SetBonusAmount(2.0).SetPayAmount(17.9).SetRefundAmount(0).
		SetOrderType("subscription").SetPaymentType("alipay").SetStatus("PAID").
		SetPaidAt(t2).SetCreatedAt(t0).SetUpdatedAt(t2).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.PaymentOrder.DeleteOneID(4).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.PaymentOrder.Create().
		SetID(4).SetUserID(103).SetAmount(50.0).SetBonusAmount(0).SetPayAmount(50.0).SetRefundAmount(12.5).
		SetOrderType("balance").SetPaymentType("alipay").SetStatus("REFUNDED").
		SetPaidAt(t1).SetCreatedAt(t0).SetUpdatedAt(t3).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	rep2, err := svc.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.PaymentDays) != 1 {
		t.Fatalf("expected 1 updated payment day, got %+v", rep2.PaymentDays)
	}
	d2 := rep2.PaymentDays[0]
	// Total paid: #1 (19.9/2.0/17.9) + #2 (100/10/95) + #3 (30/0/31.5) = 149.9 / 12.0 / 144.4, count=3
	// Refund must be replaced to 12.5 (NOT double-counted as 17.5!).
	if d2.AmountMicros != 149_900_000 || d2.BonusAmountMicros != 12_000_000 || d2.PayAmountMicros != 144_400_000 ||
		d2.RefundAmountMicros != 12_500_000 || d2.OrderCount != 3 {
		t.Fatalf("unexpected second day rollup: %+v", d2)
	}
	if len(d2.TopUsers) != 2 || d2.TopUsers[0].UserID != 102 || d2.TopUsers[0].AmountMicros != 100_000_000 ||
		d2.TopUsers[1].UserID != 101 || d2.TopUsers[1].AmountMicros != 49_900_000 {
		t.Fatalf("unexpected top users ranking: %+v", d2.TopUsers)
	}
}
