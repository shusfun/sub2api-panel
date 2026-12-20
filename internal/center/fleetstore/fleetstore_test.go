package fleetstore

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func int64Ptr(v int64) *int64   { return &v }
func intPtr(v int) *int         { return &v }
func strPtr(v string) *string   { return &v }
func utcHour(y int, m time.Month, d, h int) int64 {
	return time.Date(y, m, d, h, 0, 0, 0, time.UTC).Unix()
}

func TestValidationBoundaries(t *testing.T) {
	ctx := context.Background()
	s := newMemStore()

	if _, err := NormalizePurpose("unknown"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid purpose error, got %v", err)
	}
	if p, err := NormalizePurpose(""); err != nil || p != PurposeUser {
		t.Fatalf("empty purpose should default to user, got %q err=%v", p, err)
	}
	if _, err := NormalizeHost("https://api.example.com/v1"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected URL host rejection, got %v", err)
	}
	if _, err := NormalizeHost("   "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected blank host rejection, got %v", err)
	}
	if _, err := NormalizeHour(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected zero hour rejection, got %v", err)
	}
	if _, err := NormalizeHour(utcHour(2026, 12, 20, 1) + 60); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected unaligned hour rejection, got %v", err)
	}
	if _, err := NormalizeDay("2026-02-30"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid calendar day rejection, got %v", err)
	}
	if _, err := s.UpsertSiteUsers(ctx, 0, nil, 100); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid site_id rejection, got %v", err)
	}
	if _, err := s.UpsertSupplier(ctx, SupplierRecord{Host: "api.test", Kind: SupplierKindOfficial, BillingDay: intPtr(32)}, 100); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid billing_day rejection, got %v", err)
	}
	if _, err := s.UpsertUsageHours(ctx, 1, []UsageHourRecord{{Hour: utcHour(2026, 12, 20, 1), Requests: -1}}, 100); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected negative requests rejection, got %v", err)
	}
}

func TestCatalogUpsertIdempotentAndNoOpZeroWrite(t *testing.T) {
	ctx := context.Background()
	s := newMemStore()

	// SiteUser: duplicate in batch collapses; second identical call performs 0 writes.
	res, err := s.UpsertSiteUsers(ctx, 1, []SiteUserRecord{
		{UserID: 10, Email: "old@test", Username: "u10", Role: "user", BalanceMicros: 100, Status: "active", Concurrency: 2, SiteUpdatedAt: 1000},
		{UserID: 10, Email: "a@test", Username: "u10", Role: "user", BalanceMicros: 200, Status: "active", Concurrency: 2, SiteUpdatedAt: 1001},
	}, 2000)
	if err != nil || res != (UpsertResult{Inserted: 1}) || s.writes != 1 {
		t.Fatalf("unexpected insert result=%+v writes=%d err=%v", res, s.writes, err)
	}
	s.resetCounts()
	res, err = s.UpsertSiteUsers(ctx, 1, []SiteUserRecord{
		{UserID: 10, Email: "a@test", Username: "u10", Role: "user", BalanceMicros: 200, Status: "active", Concurrency: 2, SiteUpdatedAt: 1001},
	}, 9999)
	if err != nil || res != (UpsertResult{Unchanged: 1}) || s.writes != 0 {
		t.Fatalf("expected zero-write unchanged user, got result=%+v writes=%d err=%v", res, s.writes, err)
	}

	// SiteAPIKey: nullable GroupID/ExpiresAt transition triggers update; identical skips.
	res, err = s.UpsertSiteAPIKeys(ctx, 1, []SiteAPIKeyRecord{
		{KeyID: 5, UserID: 10, Name: "main", Prefix: "sk-12345", Mask: "sk-12345...abcd", GroupID: int64Ptr(3), Status: "active", QuotaMicros: 500, QuotaUsedMicros: 10},
	}, 2000)
	if err != nil || res != (UpsertResult{Inserted: 1}) {
		t.Fatalf("unexpected api key insert: %+v err=%v", res, err)
	}
	s.resetCounts()
	res, err = s.UpsertSiteAPIKeys(ctx, 1, []SiteAPIKeyRecord{
		{KeyID: 5, UserID: 10, Name: "main", Prefix: "sk-12345", Mask: "sk-12345...abcd", GroupID: int64Ptr(3), Status: "active", QuotaMicros: 500, QuotaUsedMicros: 10},
	}, 3000)
	if err != nil || res != (UpsertResult{Unchanged: 1}) || s.writes != 0 {
		t.Fatalf("expected zero-write unchanged api key, got %+v writes=%d err=%v", res, s.writes, err)
	}
	res, err = s.UpsertSiteAPIKeys(ctx, 1, []SiteAPIKeyRecord{
		{KeyID: 5, UserID: 10, Name: "main", Prefix: "sk-12345", Mask: "sk-12345...abcd", GroupID: nil, Status: "active", QuotaMicros: 500, QuotaUsedMicros: 10},
	}, 4000)
	if err != nil || res != (UpsertResult{Updated: 1}) || s.writes != 1 {
		t.Fatalf("expected update when GroupID cleared, got %+v writes=%d err=%v", res, s.writes, err)
	}

	// SiteAccount: host normalization and nullable rate detection.
	res, err = s.UpsertSiteAccounts(ctx, 1, []SiteAccountRecord{
		{AccountID: 7, Name: "acct", Platform: "anthropic", AccountType: "apikey", Official: false, Status: "active", Schedulable: true, RateMicros: MicroScale, UpstreamRateMicros: int64Ptr(800_000), UpstreamHost: strPtr(" API.Relay.TEST ")},
	}, 2000)
	if err != nil || res != (UpsertResult{Inserted: 1}) {
		t.Fatalf("unexpected account insert: %+v err=%v", res, err)
	}
	s.resetCounts()
	res, err = s.UpsertSiteAccounts(ctx, 1, []SiteAccountRecord{
		{AccountID: 7, Name: "acct", Platform: "anthropic", AccountType: "apikey", Official: false, Status: "active", Schedulable: true, RateMicros: MicroScale, UpstreamRateMicros: int64Ptr(800_000), UpstreamHost: strPtr("api.relay.test")},
	}, 5000)
	if err != nil || res != (UpsertResult{Unchanged: 1}) || s.writes != 0 {
		t.Fatalf("expected zero-write normalized account, got %+v writes=%d err=%v", res, s.writes, err)
	}

	// SiteGroup & SiteAccountGroup & Supplier & KeyPurpose no-op zero-write.
	if _, err := s.UpsertSiteGroups(ctx, 1, []SiteGroupRecord{{GroupID: 2, Name: "vip", Platform: "openai", RateMicros: 1_200_000}}, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertSiteAccountGroups(ctx, 1, []SiteAccountGroupRecord{{AccountID: 7, GroupID: 2, Priority: 1}}, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertSupplier(ctx, SupplierRecord{Host: "API.Relay.Test", DisplayName: "Relay", Kind: SupplierKindRelay}, 100); err != nil {
		t.Fatal(err)
	}
	s.resetCounts()
	if res, err := s.UpsertSiteGroups(ctx, 1, []SiteGroupRecord{{GroupID: 2, Name: "vip", Platform: "openai", RateMicros: 1_200_000}}, 200); err != nil || res.Unchanged != 1 || s.writes != 0 {
		t.Fatalf("expected zero-write group, got %+v writes=%d err=%v", res, s.writes, err)
	}
	if res, err := s.UpsertSiteAccountGroups(ctx, 1, []SiteAccountGroupRecord{{AccountID: 7, GroupID: 2, Priority: 1}}, 200); err != nil || res.Unchanged != 1 || s.writes != 0 {
		t.Fatalf("expected zero-write account group, got %+v writes=%d err=%v", res, s.writes, err)
	}
	if res, err := s.UpsertSupplier(ctx, SupplierRecord{Host: "api.relay.test", DisplayName: "Relay", Kind: SupplierKindRelay}, 200); err != nil || res.Unchanged != 1 || s.writes != 0 {
		t.Fatalf("expected zero-write supplier, got %+v writes=%d err=%v", res, s.writes, err)
	}
}

func TestSealedCorrectionAndDailyRollupIdempotent(t *testing.T) {
	ctx := context.Background()
	s := newMemStore()
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}

	// 2026-12-20 in Asia/Shanghai spans [2026-12-19 16:00Z, 2026-12-20 16:00Z).
	hPrevDay := utcHour(2026, 12, 19, 15)  // 2026-12-19 23:00+08 (excluded)
	hStart := utcHour(2026, 12, 19, 16)    // 2026-12-20 00:00+08 (included)
	hMid := utcHour(2026, 12, 20, 15)      // 2026-12-20 23:00+08 (included)
	hNextDay := utcHour(2026, 12, 20, 16)  // 2026-12-21 00:00+08 (excluded)

	res, err := s.UpsertUsageHours(ctx, 1, []UsageHourRecord{
		{Hour: hPrevDay, GroupID: 1, AccountID: 10, Model: "gpt-4", Requests: 9, ActualMicros: 900, AccountCostMicros: 400, Sealed: true},
		{Hour: hStart, GroupID: 1, AccountID: 10, Model: "gpt-4", Requests: 2, InputTokens: 100, ActualMicros: 200, AccountCostMicros: 80, Sealed: true},
		{Hour: hMid, GroupID: 2, AccountID: 10, Model: "gpt-4", Requests: 3, InputTokens: 150, ActualMicros: 300, AccountCostMicros: 120, Sealed: false},
		{Hour: hNextDay, GroupID: 1, AccountID: 10, Model: "gpt-4", Requests: 7, ActualMicros: 700, AccountCostMicros: 300, Sealed: false},
	}, 1000)
	if err != nil || res.Inserted != 4 {
		t.Fatalf("unexpected usage hour insert: %+v err=%v", res, err)
	}

	// Re-sending identical sealed bucket must be zero-write.
	s.resetCounts()
	res, err = s.UpsertUsageHours(ctx, 1, []UsageHourRecord{
		{Hour: hStart, GroupID: 1, AccountID: 10, Model: "gpt-4", Requests: 2, InputTokens: 100, ActualMicros: 200, AccountCostMicros: 80, Sealed: true},
	}, 2000)
	if err != nil || res.Unchanged != 1 || s.writes != 0 {
		t.Fatalf("expected zero-write unchanged sealed bucket, got %+v writes=%d err=%v", res, s.writes, err)
	}

	// Late correction after sealed=true must update cleanly.
	res, err = s.UpsertUsageHours(ctx, 1, []UsageHourRecord{
		{Hour: hStart, GroupID: 1, AccountID: 10, Model: "gpt-4", Requests: 4, InputTokens: 200, ActualMicros: 400, AccountCostMicros: 160, Sealed: true},
	}, 3000)
	if err != nil || res.Updated != 1 {
		t.Fatalf("expected sealed correction update, got %+v err=%v", res, err)
	}

	if _, err := s.UpsertUsageKeyHours(ctx, 1, []UsageKeyHourRecord{
		{Hour: hStart, KeyID: 101, Model: "gpt-4", Requests: 4, ActualMicros: 400, AccountCostMicros: 160, Sealed: true},
		{Hour: hMid, KeyID: 101, Model: "gpt-4", Requests: 3, ActualMicros: 300, AccountCostMicros: 120, Sealed: true},
	}, 3000); err != nil {
		t.Fatal(err)
	}

	// First rollup inserts 1 account row + 1 key row.
	res, err = s.RollupDayFromHours(ctx, 1, "2026-12-20", shanghai, 4000)
	if err != nil || res != (UpsertResult{Inserted: 2}) {
		t.Fatalf("expected 2 inserted day rows, got %+v err=%v", res, err)
	}

	acctDay := s.usageDays[usageDayKey{siteID: 1, day: "2026-12-20", dimension: DimensionAccount, refID: 10, model: "gpt-4"}]
	if acctDay.Requests != 7 || acctDay.ActualMicros != 700 || acctDay.AccountCostMicros != 280 {
		t.Fatalf("unexpected Shanghai-day rollup totals: %+v", acctDay)
	}

	// Second rollup without changes must perform zero writes.
	s.resetCounts()
	res, err = s.RollupDayFromHours(ctx, 1, "2026-12-20", shanghai, 5000)
	if err != nil || res != (UpsertResult{Unchanged: 2}) || s.writes != 0 {
		t.Fatalf("expected zero-write idempotent rollup, got %+v writes=%d err=%v", res, s.writes, err)
	}

	// After a cross-hour correction, rollup updates only changed rows.
	if _, err := s.UpsertUsageKeyHours(ctx, 1, []UsageKeyHourRecord{
		{Hour: hMid, KeyID: 101, Model: "gpt-4", Requests: 5, ActualMicros: 500, AccountCostMicros: 200, Sealed: true},
	}, 6000); err != nil {
		t.Fatal(err)
	}
	res, err = s.RollupDayFromHours(ctx, 1, "2026-12-20", shanghai, 6001)
	if err != nil || res != (UpsertResult{Updated: 1, Unchanged: 1}) {
		t.Fatalf("expected 1 updated and 1 unchanged day row, got %+v err=%v", res, err)
	}
}

func TestProfitAttributionAndSelfCostToggle(t *testing.T) {
	ctx := context.Background()
	s := newMemStore()
	h := utcHour(2026, 12, 20, 8)
	shanghai, _ := time.LoadLocation("Asia/Shanghai")

	// Key 1: untagged -> defaults to "user"
	// Key 2: downstream
	// Key 3: self
	// Site 2 Key 1: tagged downstream (ensures site isolation of KeyPurpose!)
	if _, err := s.UpsertKeyPurpose(ctx, KeyPurposeRecord{SiteID: 1, KeyID: 2, Purpose: PurposeDownstream, DownstreamName: "Partner A"}, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertKeyPurpose(ctx, KeyPurposeRecord{SiteID: 1, KeyID: 3, Purpose: PurposeSelf}, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertKeyPurpose(ctx, KeyPurposeRecord{SiteID: 2, KeyID: 1, Purpose: PurposeDownstream, DownstreamName: "Partner B"}, 100); err != nil {
		t.Fatal(err)
	}

	if _, err := s.UpsertUsageKeyHours(ctx, 1, []UsageKeyHourRecord{
		{Hour: h, KeyID: 1, Model: "m", Requests: 2, ActualMicros: 1_000_000, AccountCostMicros: 400_000},
		{Hour: h, KeyID: 2, Model: "m", Requests: 3, ActualMicros: 2_000_000, AccountCostMicros: 900_000},
		{Hour: h, KeyID: 3, Model: "m", Requests: 1, ActualMicros: 500_000, AccountCostMicros: 300_000},
	}, 200); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertUsageKeyHours(ctx, 2, []UsageKeyHourRecord{
		{Hour: h, KeyID: 1, Model: "m", Requests: 1, ActualMicros: 600_000, AccountCostMicros: 200_000},
	}, 200); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RollupDayFromHours(ctx, 1, "2026-12-20", shanghai, 300); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RollupDayFromHours(ctx, 2, "2026-12-20", shanghai, 300); err != nil {
		t.Fatal(err)
	}

	// Empty site slice must fail closed with zero result instead of querying all sites.
	empty, err := s.AggregateProfitByDay(ctx, DayRangeQuery{SiteIDs: []int64{}, StartDay: "2026-12-20", EndDay: "2026-12-20", IncludeSelfCost: true})
	if err != nil || empty.RevenueMicros != 0 || empty.Requests != 0 {
		t.Fatalf("expected empty site scope to return zeros, got %+v err=%v", empty, err)
	}

	// Site 1 with self_cost=true: revenue=1M+2M=3M, cost=1.3M, self_cost=0.3M, profit=1.4M.
	withSelf, err := s.AggregateProfitByDay(ctx, DayRangeQuery{SiteIDs: []int64{1}, StartDay: "2026-12-20", EndDay: "2026-12-20", IncludeSelfCost: true})
	if err != nil {
		t.Fatal(err)
	}
	if withSelf.UsersMicros != 1_000_000 || withSelf.DownstreamMicros != 2_000_000 || withSelf.SelfMicros != 500_000 ||
		withSelf.RevenueMicros != 3_000_000 || withSelf.CostMicros != 1_300_000 || withSelf.SelfCostMicros != 300_000 ||
		withSelf.ProfitMicros != 1_400_000 {
		t.Fatalf("unexpected profit with self_cost=true: %+v", withSelf)
	}

	// Site 1 with self_cost=false: profit=3M-1.3M=1.7M.
	noSelf, err := s.AggregateProfitByHour(ctx, HourRangeQuery{SiteIDs: []int64{1}, StartHour: h, EndHour: h + SecondsPerHour, IncludeSelfCost: false})
	if err != nil {
		t.Fatal(err)
	}
	if noSelf.ProfitMicros != 1_700_000 || noSelf.SelfCostMicros != 300_000 {
		t.Fatalf("unexpected profit with self_cost=false: %+v", noSelf)
	}

	// All sites (SiteIDs=nil): Site 2 Key 1 is downstream (+600k downstream, +200k cost).
	all, err := s.AggregateProfitByDay(ctx, DayRangeQuery{SiteIDs: nil, StartDay: "2026-12-20", EndDay: "2026-12-20", IncludeSelfCost: true})
	if err != nil {
		t.Fatal(err)
	}
	if all.DownstreamMicros != 2_600_000 || all.ProfitMicros != 1_800_000 {
		t.Fatalf("unexpected all-site profit: %+v", all)
	}

	if MarginPPM(0, -100) != nil {
		t.Fatalf("expected nil margin when revenue <= 0")
	}
	if m := MarginPPM(4_000_000, 1_000_000); m == nil || *m != 250_000 {
		t.Fatalf("expected 250000 ppm margin, got %v", m)
	}
}

func TestRetentionPurgeBoundedAndIdleZeroWrite(t *testing.T) {
	ctx := context.Background()
	s := newMemStore()

	now := utcHour(2026, 12, 20, 12)
	oldBase := now - (DefaultHourRetentionDays+1)*SecondsPerDay
	fresh := now - (DefaultHourRetentionDays-1)*SecondsPerDay

	var hours []UsageHourRecord
	var keyHours []UsageKeyHourRecord
	for i := 0; i < 5; i++ {
		h := oldBase - int64(i)*SecondsPerHour
		hours = append(hours, UsageHourRecord{Hour: h, GroupID: 1, AccountID: 1, Model: fmt.Sprintf("m%d", i), Requests: 1})
		keyHours = append(keyHours, UsageKeyHourRecord{Hour: h, KeyID: 1, Model: fmt.Sprintf("m%d", i), Requests: 1})
	}
	hours = append(hours, UsageHourRecord{Hour: fresh, GroupID: 1, AccountID: 1, Model: "keep", Requests: 1})
	keyHours = append(keyHours, UsageKeyHourRecord{Hour: fresh, KeyID: 1, Model: "keep", Requests: 1})

	if _, err := s.UpsertUsageHours(ctx, 1, hours, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertUsageKeyHours(ctx, 1, keyHours, now); err != nil {
		t.Fatal(err)
	}

	// Pass 1: batchSize=2, maxBatches=2 -> deletes 4 from each table, marks Truncated=true.
	p1, err := s.PurgeExpiredHours(ctx, now, 0, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if p1.UsageHoursDeleted != 4 || p1.UsageKeyHoursDeleted != 4 || p1.Batches != 2 || !p1.Truncated {
		t.Fatalf("unexpected bounded purge pass 1: %+v", p1)
	}

	// Pass 2: cleans the remaining 1 expired row from each table, keeps fresh row.
	p2, err := s.PurgeExpiredHours(ctx, now, 0, 2, 5)
	if err != nil {
		t.Fatal(err)
	}
	if p2.UsageHoursDeleted != 1 || p2.UsageKeyHoursDeleted != 1 || p2.Truncated {
		t.Fatalf("unexpected bounded purge pass 2: %+v", p2)
	}
	if len(s.usageHours) != 1 || len(s.usageKeyHours) != 1 {
		t.Fatalf("expected 1 fresh row remaining per table, got %d / %d", len(s.usageHours), len(s.usageKeyHours))
	}

	// Pass 3: idle run performs zero deletes.
	s.resetCounts()
	p3, err := s.PurgeExpiredHours(ctx, now, 0, 2, 5)
	if err != nil || p3.UsageHoursDeleted != 0 || p3.UsageKeyHoursDeleted != 0 || p3.Batches != 0 || s.deletes != 0 {
		t.Fatalf("expected idle zero-write purge, got %+v deletes=%d err=%v", p3, s.deletes, err)
	}
}
