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
	if len(rep1.PaymentHours) != 2 {
		t.Fatalf("expected 2 payment hours (t0 pending + t1 paid/refund), got %+v", rep1.PaymentHours)
	}
	h0, h1 := rep1.PaymentHours[0], rep1.PaymentHours[1]
	if !h0.HourStart.Equal(t0.Truncate(time.Hour)) || h0.OrderCount != 0 || h0.AmountMicros != 0 || h0.RefundAmountMicros != 0 {
		t.Fatalf("unexpected pending t0 hour rollup: %+v", h0)
	}
	// Paid: #2 (100/10/95) + #3 (30/0/31.5) = 130 / 10 / 126.5, count=2
	// Refund: #4 = 5.0 (independent of paid status whitelist)
	if !h1.HourStart.Equal(t1.Truncate(time.Hour)) ||
		h1.AmountMicros != 130_000_000 || h1.BonusAmountMicros != 10_000_000 || h1.PayAmountMicros != 126_500_000 ||
		h1.RefundAmountMicros != 5_000_000 || h1.OrderCount != 2 {
		t.Fatalf("unexpected first hour rollup: %+v", h1)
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
	if len(rep2.PaymentHours) != 2 {
		t.Fatalf("expected 2 updated payment hours (t1 refund + t2 paid), got %+v", rep2.PaymentHours)
	}
	h1u, h2u := rep2.PaymentHours[0], rep2.PaymentHours[1]
	if !h1u.HourStart.Equal(t1.Truncate(time.Hour)) || !h2u.HourStart.Equal(t2.Truncate(time.Hour)) {
		t.Fatalf("unexpected updated payment hour timestamps: %+v", rep2.PaymentHours)
	}
	// Hour t1: paid #2 (100/10/95) + #3 (30/0/31.5) = 130/10/126.5, refund replaced to 12.5 (NOT 17.5!)
	if h1u.AmountMicros != 130_000_000 || h1u.BonusAmountMicros != 10_000_000 || h1u.PayAmountMicros != 126_500_000 ||
		h1u.RefundAmountMicros != 12_500_000 || h1u.OrderCount != 2 {
		t.Fatalf("unexpected updated t1 hour rollup: %+v", h1u)
	}
	// Hour t2: paid #1 (19.9/2.0/17.9)
	if h2u.AmountMicros != 19_900_000 || h2u.BonusAmountMicros != 2_000_000 || h2u.PayAmountMicros != 17_900_000 ||
		h2u.RefundAmountMicros != 0 || h2u.OrderCount != 1 {
		t.Fatalf("unexpected updated t2 hour rollup: %+v", h2u)
	}
	if len(h1u.Users) != 2 || h1u.Users[0].UserID != 102 || h1u.Users[0].AmountMicros != 100_000_000 ||
		h1u.Users[1].UserID != 101 || h1u.Users[1].AmountMicros != 30_000_000 {
		t.Fatalf("unexpected t1 users ranking: %+v", h1u.Users)
	}
	if len(h2u.Users) != 1 || h2u.Users[0].UserID != 101 || h2u.Users[0].AmountMicros != 19_900_000 {
		t.Fatalf("unexpected t2 users ranking: %+v", h2u.Users)
	}
}
