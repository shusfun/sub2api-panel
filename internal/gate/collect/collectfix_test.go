package collect

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform/pgtest"
	officialent "sub2api-panel/official"
)

func openOfficialTestDB(t *testing.T, name string) *officialent.Client {
	t.Helper()
	url := pgtest.IsolatedURL(t, name)
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	db := officialent.NewClient(officialent.Driver(entsql.OpenDB(dialect.Postgres, sqlDB)))
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}

type dimTotals struct {
	requests, inputTokens, outputTokens, cacheRead, cacheWrite, stdMicros, actualMicros, accountCostMicros int64
}

func (d *dimTotals) addAcct(b fleetproto.UsageAccountHourBucket) {
	d.requests += b.Requests
	d.inputTokens += b.InputTokens
	d.outputTokens += b.OutputTokens
	d.cacheRead += b.CacheReadTokens
	d.cacheWrite += b.CacheCreationTokens
	d.stdMicros += b.TotalCostMicros
	d.actualMicros += b.ActualCostMicros
	d.accountCostMicros += b.AccountCostMicros
}

func (d *dimTotals) addKey(b fleetproto.UsageKeyHourBucket) {
	d.requests += b.Requests
	d.inputTokens += b.InputTokens
	d.outputTokens += b.OutputTokens
	d.cacheRead += b.CacheReadTokens
	d.cacheWrite += b.CacheCreationTokens
	d.stdMicros += b.TotalCostMicros
	d.actualMicros += b.ActualCostMicros
	d.accountCostMicros += b.AccountCostMicros
}

func TestCollectUsageTwoDimensionInvariantAcrossSplitsLateRowsAndRestart(t *testing.T) {
	ctx := context.Background()
	db := openOfficialTestDB(t, "collect_usage_invariant")

	histH := time.Date(2026, 9, 23, 14, 0, 0, 0, time.UTC)
	curH := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	now := curH.Add(15 * time.Minute)

	// Historical hour split across multiple batchSize=2, maxBatches=1 cycles:
	// includes colliding (hour, group, account, model) with different keys,
	// colliding (hour, key, model) with different (user, group), NULL api_key_id,
	// and api_key_id=0.
	type seedRow struct {
		id         int64
		userID     *int64
		keyID      *int64
		groupID    *int64
		accountID  int64
		model      string
		totalCost  float64
		actualCost float64
		at         time.Time
	}
	u1, u2 := int64(1), int64(2)
	k1, k2, kZero := int64(11), int64(22), int64(0)
	g1, g2 := int64(5), int64(6)

	seeds := []seedRow{
		{id: 1, userID: &u1, keyID: &k1, groupID: &g1, accountID: 100, model: "gpt-5", totalCost: 1.0, actualCost: 1.2, at: histH.Add(1 * time.Minute)},
		{id: 2, userID: &u1, keyID: &k1, groupID: &g1, accountID: 100, model: "gpt-5", totalCost: 2.0, actualCost: 2.4, at: histH.Add(2 * time.Minute)},
		// Cycle 2 starts here; collides on account (g1,100,gpt-5) with DIFFERENT key k2!
		{id: 3, userID: &u1, keyID: &k2, groupID: &g1, accountID: 100, model: "gpt-5", totalCost: 3.0, actualCost: 3.6, at: histH.Add(3 * time.Minute)},
		// Collides on key (k1,gpt-5) with DIFFERENT (user, group)!
		{id: 4, userID: &u2, keyID: &k1, groupID: &g2, accountID: 200, model: "gpt-5", totalCost: 4.0, actualCost: 4.8, at: histH.Add(4 * time.Minute)},
		// NULL and zero api_key_id must land in unknown key bucket (api_key_id=0), never dropped.
		{id: 5, userID: &u1, keyID: nil, groupID: nil, accountID: 100, model: "gpt-5", totalCost: 5.0, actualCost: 6.0, at: histH.Add(5 * time.Minute)},
		{id: 6, userID: &u2, keyID: &kZero, groupID: &g2, accountID: 200, model: "gpt-5", totalCost: 6.0, actualCost: 7.2, at: histH.Add(6 * time.Minute)},
		// Current hour row before simulated restart.
		{id: 7, userID: &u1, keyID: &k1, groupID: &g1, accountID: 100, model: "claude-4", totalCost: 7.0, actualCost: 8.4, at: curH.Add(1 * time.Minute)},
	}
	for _, s := range seeds {
		cr := db.UsageLog.Create().
			SetID(s.id).SetAccountID(s.accountID).SetModel(s.model).
			SetInputTokens(100).SetOutputTokens(50).SetTotalCost(s.totalCost).SetActualCost(s.actualCost).
			SetCreatedAt(s.at)
		if s.userID != nil {
			cr.SetUserID(*s.userID)
		}
		if s.keyID != nil {
			cr.SetAPIKeyID(*s.keyID)
		}
		if s.groupID != nil {
			cr.SetGroupID(*s.groupID)
		}
		if err := cr.Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}

	dir := t.TempDir()
	newSvc := func() *Service {
		svc, err := New(Config{
			OfficialDB:           db,
			DataDir:              dir,
			BatchSize:            2,
			MaxBatchesPerCollect: 1,
			VersionProvider:      func(context.Context) (string, error) { return "0.2.30", nil },
			Now:                  func() time.Time { return now },
		})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}

	// Simulate center replace-upsert tables keyed by exact DB unique indexes.
	type acctPK struct {
		h, g, a int64
		m       string
	}
	type keyPK struct {
		h, k int64
		m    string
	}
	acctTable := map[acctPK]fleetproto.UsageAccountHourBucket{}
	keyTable := map[keyPK]fleetproto.UsageKeyHourBucket{}
	apply := func(rep fleetproto.Report) {
		if err := fleetproto.ValidateReport(&rep); err != nil {
			t.Fatalf("ValidateReport failed: %v", err)
		}
		for _, b := range rep.UsageBuckets {
			acctTable[acctPK{b.HourStart.Unix(), b.GroupID, b.AccountID, b.Model}] = b
		}
		for _, b := range rep.KeyUsageBuckets {
			keyTable[keyPK{b.HourStart.Unix(), b.APIKeyID, b.Model}] = b
		}
	}
	assertInvariant := func(label string, wantReq, wantAct int64) {
		var aTot, kTot dimTotals
		for _, b := range acctTable {
			aTot.addAcct(b)
		}
		for _, b := range keyTable {
			kTot.addKey(b)
		}
		if aTot != kTot {
			t.Fatalf("%s: account/key mismatch: acct=%+v key=%+v", label, aTot, kTot)
		}
		if aTot.requests != wantReq || aTot.actualMicros != wantAct {
			t.Fatalf("%s: totals mismatch: got req=%d act=%d, want req=%d act=%d", label, aTot.requests, aTot.actualMicros, wantReq, wantAct)
		}
	}

	svc := newSvc()
	for i := 0; i < 10; i++ {
		rep, err := svc.Collect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.HasChanges() {
			break
		}
		apply(rep)
	}
	// Sum actual_cost: 1.2+2.4+3.6+4.8+6.0+7.2+8.4 = 33.6
	assertInvariant("after initial split catchup", 7, 33_600_000)

	// Late-arriving row into ALREADY-SEALED historical hour histH, colliding with account (g1,100,gpt-5)
	// AND a new row in current hour curH AFTER a simulated Gate restart.
	if err := db.UsageLog.Create().
		SetID(8).SetUserID(1).SetAPIKeyID(33).SetGroupID(5).SetAccountID(100).SetModel("gpt-5").
		SetInputTokens(100).SetOutputTokens(50).SetTotalCost(8.0).SetActualCost(9.6).
		SetCreatedAt(histH.Add(50 * time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.UsageLog.Create().
		SetID(9).SetUserID(1).SetAPIKeyID(11).SetGroupID(5).SetAccountID(100).SetModel("claude-4").
		SetInputTokens(100).SetOutputTokens(50).SetTotalCost(9.0).SetActualCost(10.8).
		SetCreatedAt(curH.Add(10 * time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	restarted := newSvc()
	rep2, err := restarted.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	apply(rep2)
	// Sum actual_cost: 33.6 + 9.6 + 10.8 = 54.0
	assertInvariant("after late historical row and restart mid-hour", 9, 54_000_000)

	// Verify idle tick emits zero changes.
	idleRep, idleTok, err := restarted.Prepare(ctx)
	if err != nil || idleTok != 0 || idleRep.HasChanges() {
		t.Fatalf("expected idle zero changes, got tok=%d err=%v rep=%+v", idleTok, err, idleRep)
	}
}

func TestCollectCatalogFiltersSoftDeletedOnInitThenPropagatesTombstone(t *testing.T) {
	ctx := context.Background()
	db := openOfficialTestDB(t, "collect_catalog_soft_delete")
	t0 := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	delAt := t0.Add(time.Minute)

	// 2 active + 2 soft-deleted groups (all with status="active" just like official Sub2API).
	for _, row := range []struct {
		id  int64
		del bool
	}{{1, true}, {2, false}, {3, true}, {4, false}} {
		cr := db.Group.Create().SetID(row.id).SetName("g").SetPlatform("openai").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0.Add(time.Duration(row.id) * time.Second))
		if row.del {
			cr.SetDeletedAt(delAt)
		}
		if err := cr.Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// 1 active + 1 soft-deleted api_key, account, user.
	if err := db.OfficialUser.Create().SetID(1).SetEmail("del@e").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0).SetDeletedAt(delAt).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.OfficialUser.Create().SetID(2).SetEmail("ok@e").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0.Add(time.Second)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.APIKey.Create().SetID(1).SetUserID(2).SetKey("sk-del-1234567890").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0).SetDeletedAt(delAt).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.APIKey.Create().SetID(2).SetUserID(2).SetKey("sk-ok-1234567890").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0.Add(time.Second)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Account.Create().SetID(1).SetName("del").SetPlatform("openai").SetType("apikey").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0).SetDeletedAt(delAt).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Account.Create().SetID(2).SetName("ok").SetPlatform("openai").SetType("apikey").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(t0.Add(time.Second)).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	svc, err := New(Config{
		OfficialDB:           db,
		BatchSize:            2, // Force multi-batch catchup across the 4 groups!
		MaxBatchesPerCollect: 1,
		VersionProvider:      func(context.Context) (string, error) { return "0.2.30", nil },
		Now:                  func() time.Time { return t0.Add(time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}

	var gotGroups, gotUsers, gotKeys, gotAccts []int64
	for i := 0; i < 6; i++ {
		rep, err := svc.Collect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.HasChanges() {
			break
		}
		if rep.Catalog != nil {
			for _, g := range rep.Catalog.Groups {
				gotGroups = append(gotGroups, g.ID)
			}
			for _, u := range rep.Catalog.Users {
				gotUsers = append(gotUsers, u.ID)
			}
			for _, k := range rep.Catalog.APIKeys {
				gotKeys = append(gotKeys, k.ID)
			}
			for _, a := range rep.Catalog.Accounts {
				gotAccts = append(gotAccts, a.ID)
			}
		}
	}
	if len(gotGroups) != 2 || gotGroups[0] != 2 || gotGroups[1] != 4 {
		t.Fatalf("expected only active groups [2 4], got %v", gotGroups)
	}
	if len(gotUsers) != 1 || gotUsers[0] != 2 || len(gotKeys) != 1 || gotKeys[0] != 2 || len(gotAccts) != 1 || gotAccts[0] != 2 {
		t.Fatalf("expected only active user/key/account [2], got u=%v k=%v a=%v", gotUsers, gotKeys, gotAccts)
	}

	// After catchup (Ready=true), a newly soft-deleted group must emit a tombstone!
	tLater := t0.Add(10 * time.Minute)
	if err := db.Group.DeleteOneID(2).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Group.Create().SetID(2).SetName("g").SetPlatform("openai").SetStatus("active").SetCreatedAt(t0).SetUpdatedAt(tLater).SetDeletedAt(tLater).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	repTomb, err := svc.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if repTomb.Catalog == nil || len(repTomb.Catalog.Groups) != 1 || repTomb.Catalog.Groups[0].ID != 2 || repTomb.Catalog.Groups[0].DeletedAt == nil {
		t.Fatalf("expected tombstone for newly soft-deleted group 2, got %+v", repTomb.Catalog)
	}
}

func TestCollectPaymentHoursUTC1630Boundary(t *testing.T) {
	ctx := context.Background()
	db := openOfficialTestDB(t, "collect_payment_tz")
	paidAt := time.Date(2026, 12, 10, 16, 30, 0, 0, time.UTC) // 2026-12-11 00:30 Asia/Shanghai
	if err := db.PaymentOrder.Create().
		SetID(1).SetUserID(42).SetAmount(25.0).SetBonusAmount(0).SetPayAmount(25.0).SetRefundAmount(0).
		SetOrderType("balance").SetPaymentType("stripe").SetStatus("completed").
		SetPaidAt(paidAt).SetCreatedAt(paidAt).SetUpdatedAt(paidAt).Exec(ctx); err != nil {
		t.Fatal(err)
	}

	svc, err := New(Config{
		OfficialDB:      db,
		VersionProvider: func(context.Context) (string, error) { return "0.2.30", nil },
		Now:             func() time.Time { return paidAt.Add(time.Minute) },
	})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := svc.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := fleetproto.ValidateReport(&rep); err != nil {
		t.Fatalf("ValidateReport failed: %v", err)
	}
	wantHour := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	if len(rep.PaymentHours) != 1 || !rep.PaymentHours[0].HourStart.Equal(wantHour) || rep.PaymentHours[0].AmountMicros != 25_000_000 {
		t.Fatalf("expected UTC hour %s with 25_000_000 micros, got %+v", wantHour, rep.PaymentHours)
	}
}
