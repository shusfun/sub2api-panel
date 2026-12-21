package ingest

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/paymenthour"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
)

func TestIngestUsageDuplicateKeyBucketsMergedAndUnknownKeyZero(t *testing.T) {
	url := pgtest.IsolatedURL(t, "ingest_usage_invariant")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	h := time.Date(2026, 12, 17, 16, 0, 0, 0, time.UTC) // 2026-12-18 00:00 Asia/Shanghai
	ing := New(
		fleetstore.NewEntStore(db),
		NewEntSiteStore(db),
		WithLocation(loc),
		WithNow(func() time.Time { return now }),
	)

	report := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   now,
		UsageBuckets: []fleetproto.UsageAccountHourBucket{
			{HourStart: h, GroupID: 1, AccountID: 10, Model: "gpt-5", Requests: 3, InputTokens: 300, OutputTokens: 150, TotalCostMicros: 300_000, ActualCostMicros: 360_000, AccountCostMicros: 240_000, Sealed: true},
			{HourStart: h, GroupID: 2, AccountID: 10, Model: "gpt-5", Requests: 2, InputTokens: 200, OutputTokens: 100, TotalCostMicros: 200_000, ActualCostMicros: 240_000, AccountCostMicros: 160_000, Sealed: true},
			// Duplicate account bucket key must be summed instead of overwritten.
			{HourStart: h, GroupID: 1, AccountID: 10, Model: "gpt-5", Requests: 1, InputTokens: 100, OutputTokens: 50, TotalCostMicros: 100_000, ActualCostMicros: 120_000, AccountCostMicros: 80_000, Sealed: true},
		},
		KeyUsageBuckets: []fleetproto.UsageKeyHourBucket{
			// Same (hour, api_key_id=77, model="gpt-5") across different (user, group) must be summed.
			{HourStart: h, APIKeyID: 77, UserID: 1, GroupID: 1, Model: "gpt-5", Requests: 3, InputTokens: 300, OutputTokens: 150, TotalCostMicros: 300_000, ActualCostMicros: 360_000, AccountCostMicros: 240_000, Sealed: true},
			{HourStart: h, APIKeyID: 77, UserID: 2, GroupID: 2, Model: "gpt-5", Requests: 2, InputTokens: 200, OutputTokens: 100, TotalCostMicros: 200_000, ActualCostMicros: 240_000, AccountCostMicros: 160_000, Sealed: true},
			// Unknown key bucket (api_key_id=0) must be accepted and persisted.
			{HourStart: h, APIKeyID: 0, Model: "gpt-5", Requests: 1, InputTokens: 100, OutputTokens: 50, TotalCostMicros: 100_000, ActualCostMicros: 120_000, AccountCostMicros: 80_000, Sealed: true},
		},
	}

	if err := fleetproto.ValidateReport(&report); err != nil {
		t.Fatalf("ValidateReport failed for api_key_id=0: %v", err)
	}
	if err := ing.HandleReport(ctx, 1, report); err != nil {
		t.Fatalf("HandleReport failed: %v", err)
	}

	uhRows, err := db.UsageHour.Query().Where(usagehour.SiteIDEQ(1)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	khRows, err := db.UsageKeyHour.Query().Where(usagekeyhour.SiteIDEQ(1)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	daRows, err := db.UsageDay.Query().Where(usageday.SiteIDEQ(1), usageday.DimensionEQ(usageday.DimensionAccount)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dkRows, err := db.UsageDay.Query().Where(usageday.SiteIDEQ(1), usageday.DimensionEQ(usageday.DimensionKey)).All(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var uhReq, khReq, daReq, dkReq, uhAct, khAct, daAct, dkAct int64
	for _, r := range uhRows {
		uhReq += r.Requests
		uhAct += r.ActualMicros
	}
	for _, r := range khRows {
		khReq += r.Requests
		khAct += r.ActualMicros
	}
	for _, r := range daRows {
		daReq += r.Requests
		daAct += r.ActualMicros
	}
	for _, r := range dkRows {
		dkReq += r.Requests
		dkAct += r.ActualMicros
	}

	if uhReq != 6 || khReq != 6 || daReq != 6 || dkReq != 6 {
		t.Fatalf("request mismatch: uh=%d kh=%d da=%d dk=%d (want 6)", uhReq, khReq, daReq, dkReq)
	}
	if uhAct != 720_000 || khAct != 720_000 || daAct != 720_000 || dkAct != 720_000 {
		t.Fatalf("actual_micros mismatch: uh=%d kh=%d da=%d dk=%d (want 720000)", uhAct, khAct, daAct, dkAct)
	}
	if len(daRows) != 1 || daRows[0].Day != "2026-12-18" {
		t.Fatalf("expected Asia/Shanghai day 2026-12-18, got %+v", daRows)
	}

	// Verify idle re-ingest produces zero updates.
	prevUpdated := daRows[0].UpdatedAt
	ingLater := New(
		fleetstore.NewEntStore(db),
		NewEntSiteStore(db),
		WithLocation(loc),
		WithNow(func() time.Time { return now.Add(time.Hour) }),
	)
	if err := ingLater.HandleReport(ctx, 1, report); err != nil {
		t.Fatalf("idempotent re-ingest failed: %v", err)
	}
	afterDay, err := db.UsageDay.Get(ctx, daRows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterDay.UpdatedAt != prevUpdated {
		t.Fatalf("idle re-ingest rewrote usage_days: before=%d after=%d", prevUpdated, afterDay.UpdatedAt)
	}
}

func TestIngestCatalogSoftDeleteTombstones(t *testing.T) {
	url := pgtest.IsolatedURL(t, "ingest_catalog_soft_delete")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	delAt := now.Add(-time.Minute)
	ing := New(fleetstore.NewEntStore(db), NewEntSiteStore(db), WithNow(func() time.Time { return now }))

	rep := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   now,
		Catalog: &fleetproto.CatalogDelta{
			Users: []fleetproto.UserSnapshot{
				{ID: 1, Email: "u@example.com", Status: "active", UpdatedAt: now, DeletedAt: &delAt},
			},
			APIKeys: []fleetproto.APIKeySnapshot{
				{ID: 2, UserID: 1, Name: "k", Prefix: "sk-1", Mask: "sk-1...2", Status: "active", UpdatedAt: now, DeletedAt: &delAt},
			},
			Accounts: []fleetproto.AccountSnapshot{
				{ID: 3, Name: "a", Platform: "openai", Type: "apikey", Status: "active", Schedulable: true, UpdatedAt: now, DeletedAt: &delAt},
			},
			Groups: []fleetproto.GroupSnapshot{
				{ID: 4, Name: "g", Platform: "openai", Status: "active", UpdatedAt: now, DeletedAt: &delAt},
			},
		},
	}
	if err := ing.HandleReport(ctx, 1, rep); err != nil {
		t.Fatalf("HandleReport failed: %v", err)
	}

	u, err := db.SiteUser.Query().Where(siteuser.SiteIDEQ(1), siteuser.UserIDEQ(1)).Only(ctx)
	if err != nil || !u.Deleted {
		t.Fatalf("expected SiteUser.Deleted=true, got %+v err=%v", u, err)
	}
	k, err := db.SiteAPIKey.Query().Where(siteapikey.SiteIDEQ(1), siteapikey.KeyIDEQ(2)).Only(ctx)
	if err != nil || k.Status != "deleted" {
		t.Fatalf("expected SiteAPIKey.Status=deleted, got %+v err=%v", k, err)
	}
	a, err := db.SiteAccount.Query().Where(siteaccount.SiteIDEQ(1), siteaccount.AccountIDEQ(3)).Only(ctx)
	if err != nil || a.Status != "deleted" || a.Schedulable {
		t.Fatalf("expected SiteAccount.Status=deleted/schedulable=false, got %+v err=%v", a, err)
	}
	g, err := db.SiteGroup.Query().Where(sitegroup.SiteIDEQ(1), sitegroup.GroupIDEQ(4)).Only(ctx)
	if err != nil || g.Status != "deleted" {
		t.Fatalf("expected SiteGroup.Status=deleted, got %+v err=%v", g, err)
	}
}

func TestIngestPaymentHoursCrossTimezoneAndTopUsers(t *testing.T) {
	url := pgtest.IsolatedURL(t, "ingest_payment_hours_tz")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	ing := New(
		fleetstore.NewEntStore(db),
		NewEntSiteStore(db),
		WithLocation(loc),
		WithPaymentDays(NewEntPaymentDayStore(db)),
		WithNow(func() time.Time { return now }),
	)

	h1 := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC) // 2026-12-10 23:00 CST
	h2 := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC) // 2026-12-11 00:00 CST
	h3 := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)  // 2026-12-11 10:00 CST

	rep := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   now,
		PaymentHours: []fleetproto.PaymentHourSnapshot{
			{
				HourStart: h1, AmountMicros: 20_000_000, PayAmountMicros: 20_000_000, OrderCount: 1,
				PaymentMethods: []fleetproto.PaymentMethodHourSnapshot{{Type: "alipay", AmountMicros: 20_000_000, PayAmountMicros: 20_000_000, Count: 1}},
				Users:          []fleetproto.PaymentUserHourSnapshot{{UserID: 101, AmountMicros: 20_000_000, Count: 1}},
			},
			{
				HourStart: h2, AmountMicros: 60_000_000, PayAmountMicros: 60_000_000, RefundAmountMicros: 5_000_000, OrderCount: 2,
				PaymentMethods: []fleetproto.PaymentMethodHourSnapshot{
					{Type: "stripe", AmountMicros: 50_000_000, PayAmountMicros: 50_000_000, Count: 1},
					{Type: "alipay", AmountMicros: 10_000_000, PayAmountMicros: 10_000_000, Count: 1},
				},
				Users: []fleetproto.PaymentUserHourSnapshot{
					{UserID: 102, AmountMicros: 50_000_000, Count: 1},
					{UserID: 101, AmountMicros: 10_000_000, Count: 1},
				},
			},
			{
				HourStart: h3, AmountMicros: 90_000_000, PayAmountMicros: 88_000_000, OrderCount: 2,
				PaymentMethods: []fleetproto.PaymentMethodHourSnapshot{
					{Type: "alipay", AmountMicros: 60_000_000, PayAmountMicros: 58_000_000, Count: 1},
					{Type: "wxpay", AmountMicros: 30_000_000, PayAmountMicros: 30_000_000, Count: 1},
				},
				Users: []fleetproto.PaymentUserHourSnapshot{
					{UserID: 101, AmountMicros: 60_000_000, Count: 1},
					{UserID: 103, AmountMicros: 30_000_000, Count: 1},
				},
			},
		},
	}

	if err := fleetproto.ValidateReport(&rep); err != nil {
		t.Fatalf("ValidateReport failed: %v", err)
	}
	if err := ing.HandleReport(ctx, 1, rep); err != nil {
		t.Fatalf("HandleReport failed: %v", err)
	}

	d10, err := db.PaymentDay.Query().Where(paymentday.SiteIDEQ(1), paymentday.DayEQ("2026-12-10")).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d10.AmountMicros != 20_000_000 || d10.OrderCount != 1 {
		t.Fatalf("unexpected 2026-12-10 rollup: %+v", d10)
	}
	d11, err := db.PaymentDay.Query().Where(paymentday.SiteIDEQ(1), paymentday.DayEQ("2026-12-11")).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// h2 (60M, refund 5M, 2 orders) + h3 (90M, 2 orders) = 150M, refund 5M, 4 orders
	if d11.AmountMicros != 150_000_000 || d11.PayAmountMicros != 148_000_000 || d11.RefundAmountMicros != 5_000_000 || d11.OrderCount != 4 {
		t.Fatalf("unexpected 2026-12-11 rollup: %+v", d11)
	}
	// Top users on 2026-12-11: user 101 (10M + 60M = 70M), user 102 (50M), user 103 (30M)
	if len(d11.TopUsers) != 3 ||
		d11.TopUsers[0].UserID != 101 || d11.TopUsers[0].AmountMicros != 70_000_000 || d11.TopUsers[0].Count != 2 ||
		d11.TopUsers[1].UserID != 102 || d11.TopUsers[1].AmountMicros != 50_000_000 ||
		d11.TopUsers[2].UserID != 103 || d11.TopUsers[2].AmountMicros != 30_000_000 {
		t.Fatalf("unexpected 2026-12-11 top users: %+v", d11.TopUsers)
	}
	if len(d11.PaymentMethods) != 3 || d11.PaymentMethods[0].Type != "alipay" || d11.PaymentMethods[0].AmountMicros != 70_000_000 {
		t.Fatalf("unexpected 2026-12-11 payment methods: %+v", d11.PaymentMethods)
	}

	// Idle zero-write verification: re-ingesting identical report must not update updated_at.
	prevHourUpdated := d11.UpdatedAt
	hrRow, err := db.PaymentHour.Query().Where(paymenthour.SiteIDEQ(1), paymenthour.HourEQ(h2.Unix())).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ingLater := New(
		fleetstore.NewEntStore(db),
		NewEntSiteStore(db),
		WithLocation(loc),
		WithPaymentDays(NewEntPaymentDayStore(db)),
		WithNow(func() time.Time { return now.Add(time.Hour) }),
	)
	if err := ingLater.HandleReport(ctx, 1, rep); err != nil {
		t.Fatalf("re-ingest failed: %v", err)
	}
	hrAfter, _ := db.PaymentHour.Get(ctx, hrRow.ID)
	d11After, _ := db.PaymentDay.Get(ctx, d11.ID)
	if hrAfter.UpdatedAt != hrRow.UpdatedAt || d11After.UpdatedAt != prevHourUpdated {
		t.Fatalf("idle payment re-ingest rewrote rows: hour %d->%d day %d->%d", hrRow.UpdatedAt, hrAfter.UpdatedAt, prevHourUpdated, d11After.UpdatedAt)
	}
}

func TestValidateReportBoundaryCases(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	base := fleetproto.Report{SchemaVersion: fleetproto.ReportSchemaVersion, GeneratedAt: now}

	okZeroKey := base
	okZeroKey.KeyUsageBuckets = []fleetproto.UsageKeyHourBucket{{HourStart: now, APIKeyID: 0, Model: "m", Requests: 1}}
	if err := fleetproto.ValidateReport(&okZeroKey); err != nil {
		t.Fatalf("api_key_id=0 should be valid: %v", err)
	}

	negKey := base
	negKey.KeyUsageBuckets = []fleetproto.UsageKeyHourBucket{{HourStart: now, APIKeyID: -1, Model: "m", Requests: 1}}
	if err := fleetproto.ValidateReport(&negKey); err == nil {
		t.Fatal("expected error for negative api_key_id")
	}

	negAcct := base
	negAcct.UsageBuckets = []fleetproto.UsageAccountHourBucket{{HourStart: now, AccountID: -1, Model: "m", Requests: 1}}
	if err := fleetproto.ValidateReport(&negAcct); err == nil {
		t.Fatal("expected error for negative account_id")
	}

	badPayHour := base
	badPayHour.PaymentHours = []fleetproto.PaymentHourSnapshot{{HourStart: now.Add(30 * time.Minute), OrderCount: 1}}
	if err := fleetproto.ValidateReport(&badPayHour); err == nil {
		t.Fatal("expected error for non-hour-aligned payment_hours.hour_start")
	}
}
