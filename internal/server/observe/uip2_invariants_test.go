package observe

import (
	"context"
	"fmt"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestUsageHourResolvesGroupAndAccountNames(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "observe_usage_hour_names")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	s := &core.Server{Database: db}
	now := time.Now().UTC().Truncate(time.Hour)
	nowUnix := now.Unix()

	st, err := db.Site.Create().
		SetSiteKey("names-site").
		SetName("Names Site").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	if _, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(3).SetName("GPT-主分组").SetPlatform("openai").
		SetStatus("active").SetRateMicros(1_000_000).SetUpdatedAt(nowUnix).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteGroup.Create().
		SetSiteID(siteID).SetGroupID(4).SetName("旧分组").SetPlatform("openai").
		SetStatus("deleted").SetRateMicros(1_000_000).SetUpdatedAt(nowUnix).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SiteAccount.Create().
		SetSiteID(siteID).SetAccountID(33).SetName("上游主力号").SetPlatform("openai").
		SetStatus("active").SetSchedulable(true).SetPriority(1).SetConcurrency(5).SetRateMicros(1_000_000).SetUpdatedAt(nowUnix).Save(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := db.UsageHour.Create().
		SetSiteID(siteID).SetHour(nowUnix).SetGroupID(3).SetAccountID(33).SetModel("gpt-5").
		SetRequests(10).SetInputTokens(100).SetOutputTokens(50).SetActualMicros(1000).SetAccountCostMicros(500).SetUpdatedAt(nowUnix).Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UsageHour.Create().
		SetSiteID(siteID).SetHour(nowUnix + 1).SetGroupID(4).SetAccountID(999).SetModel("gpt-5").
		SetRequests(1).SetInputTokens(10).SetOutputTokens(5).SetActualMicros(100).SetAccountCostMicros(50).SetUpdatedAt(nowUnix).Save(ctx); err != nil {
		t.Fatal(err)
	}

	filter := UsageFilter{Timezone: "UTC"}
	res, err := queryRollupRecords(ctx, s, false, []int64{siteID}, 0, filter, 1)
	if err != nil {
		t.Fatalf("queryRollupRecords failed: %v", err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(res.Items))
	}
	if res.Items[0].GroupName != "GPT-主分组" || res.Items[0].AccountName != "上游主力号" {
		t.Fatalf("expected resolved names, got group=%q account=%q", res.Items[0].GroupName, res.Items[0].AccountName)
	}
	if res.Items[1].GroupName != "旧分组（已删除）" || res.Items[1].AccountName != "" {
		t.Fatalf("expected deleted group marker and empty unknown account, got group=%q account=%q", res.Items[1].GroupName, res.Items[1].AccountName)
	}
}

func TestComputeUserRankingAndTotalsInvariant(t *testing.T) {
	dbURL := pgtest.IsolatedURL(t, "observe_user_ranking_invariant")
	ctx := context.Background()
	db, err := platform.OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	s := &core.Server{Database: db}
	day := "2026-12-20"
	nowUnix := time.Now().UTC().Unix()

	st, err := db.Site.Create().
		SetSiteKey("rank-site").
		SetName("Rank Site").
		SetCreatedAt(nowUnix).
		SetUpdatedAt(nowUnix).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	siteID := int64(st.ID)

	var wantReqs, wantTokens, wantCost int64
	// Seed 17 users so top-12 truncation would drop users 13..17 without totals.
	for i := int64(1); i <= 17; i++ {
		if _, err := db.SiteUser.Create().
			SetSiteID(siteID).SetUserID(i).
			SetEmail(fmt.Sprintf("u%d@example.test", i)).
			SetUsername(fmt.Sprintf("u%d", i)).
			SetStatus("active").SetUpdatedAt(nowUnix).Save(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SiteAPIKey.Create().
			SetSiteID(siteID).SetKeyID(100 + i).SetUserID(i).
			SetName(fmt.Sprintf("k%d", i)).SetMask("sk-...").
			SetStatus("active").SetUpdatedAt(nowUnix).Save(ctx); err != nil {
			t.Fatal(err)
		}
		reqs := i * 3
		inTok := i * 10
		outTok := i * 5
		cost := (18 - i) * 1000
		if _, err := db.UsageDay.Create().
			SetSiteID(siteID).SetDay(day).SetDimension("key").SetRefID(100 + i).SetModel("gpt-5").
			SetRequests(reqs).SetInputTokens(inTok).SetOutputTokens(outTok).
			SetActualMicros(cost).SetAccountCostMicros(cost / 2).SetUpdatedAt(nowUnix).Save(ctx); err != nil {
			t.Fatal(err)
		}
		wantReqs += reqs
		wantTokens += inTok + outTok
		wantCost += cost
	}

	top, totals, err := computeUserRankingAndTotals(ctx, s, false, []int64{siteID}, day, day, 12)
	if err != nil {
		t.Fatalf("computeUserRankingAndTotals failed: %v", err)
	}
	if len(top) != 12 {
		t.Fatalf("expected top 12, got %d", len(top))
	}
	if totals.Requests != wantReqs || totals.Tokens != wantTokens || totals.CostMicros != wantCost {
		t.Fatalf("totals=%+v, want reqs=%d tokens=%d cost=%d", totals, wantReqs, wantTokens, wantCost)
	}
	// Verify invariant: sum(top 6) + (totals - sum(top 6)) === totals (and tail > sum(top[6:12])).
	var top6Reqs, top6Cost, top12Cost int64
	for i, u := range top {
		top12Cost += u.CostMicros
		if i < 6 {
			top6Reqs += u.Requests
			top6Cost += u.CostMicros
		}
	}
	if top12Cost >= totals.CostMicros {
		t.Fatalf("expected users 13..17 to contribute non-zero tail cost: top12=%d total=%d", top12Cost, totals.CostMicros)
	}
	otherReqs := totals.Requests - top6Reqs
	otherCost := totals.CostMicros - top6Cost
	if top6Reqs+otherReqs != wantReqs || top6Cost+otherCost != wantCost {
		t.Fatalf("invariant violated: reqs %d+%d != %d, cost %d+%d != %d", top6Reqs, otherReqs, wantReqs, top6Cost, otherCost, wantCost)
	}
}
