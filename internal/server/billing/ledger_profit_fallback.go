package billing

import (
	"context"
	"sort"
	"strconv"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgerday"
	"sub2api-panel/ent/ledgerevent"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/ledgersample"
)

func (h *handler) ledgerProfitFallback(ctx context.Context, db *ent.Client, startRaw string, end time.Time, loc *time.Location, view *LedgerProfitSummary) error {
	view.ExcludeSelf = false
	start, _ := time.ParseInLocation("2006-01-02", startRaw, loc)
	startUnix, endUnix := start.Unix(), end.Unix()
	hours, err := db.LedgerHour.Query().Where(ledgerhour.BucketGTE(ledgerHourStart(start, loc)), ledgerhour.BucketLT(endUnix)).All(ctx)
	if err != nil {
		return err
	}
	if len(hours) == 0 {
		days, err := db.LedgerDay.Query().Where(ledgerday.BucketGTE(ledgerDayStart(start, loc).Unix()), ledgerday.BucketLT(endUnix)).All(ctx)
		if err != nil {
			return err
		}
		accountRows := make(map[int64]*LedgerProfitAccountRow)
		actualUsed, estimatedUsed := false, false
		for _, day := range days {
			row := accountRows[day.AccountID]
			if row == nil {
				row = &LedgerProfitAccountRow{AccountID: day.AccountID}
				accountRows[day.AccountID] = row
			}
			stdCost := day.ExpectedBalanceCostUsd + day.ExpectedSubscriptionCostUsd
			row.Requests += day.Requests
			row.ExternalRevenueUSD += day.RevenueUsd
			row.StdCostUSD += stdCost
			cost := stdCost
			if day.ActualCostUsd != nil {
				cost = *day.ActualCostUsd
				actualUsed = true
			} else {
				estimatedUsed = true
			}
			row.UpstreamCostUSD += cost
		}
		for _, row := range accountRows {
			row.NetProfitUSD = row.ExternalRevenueUSD - row.UpstreamCostUSD
			view.ByAccount = append(view.ByAccount, *row)
			view.ExternalRevenueUSD += row.ExternalRevenueUSD
			view.ExternalStdCostUSD += row.StdCostUSD
			view.UpstreamCostUSD += row.UpstreamCostUSD
		}
		view.UpstreamCostSource = ledgerProfitSource(actualUsed, estimatedUsed)
		if err := h.ledgerProfitAccountDetails(ctx, db, loc, view); err != nil {
			return err
		}
		return h.ledgerProfitTopups(ctx, db, startUnix, endUnix, view)
	}
	accounts, err := db.LedgerAccount.Query().All(ctx)
	if err != nil {
		return err
	}
	accountByID := make(map[int64]*ent.LedgerAccount, len(accounts))
	accountRows := make(map[int64]*LedgerProfitAccountRow)
	for _, account := range accounts {
		accountByID[account.AccountID] = account
	}
	actualUsed, estimatedUsed := false, false
	for _, hour := range hours {
		row := accountRows[hour.AccountID]
		if row == nil {
			row = &LedgerProfitAccountRow{AccountID: hour.AccountID, AccountName: "上游账号 " + strconv.FormatInt(hour.AccountID, 10)}
			if account := accountByID[hour.AccountID]; account != nil {
				if account.Name != "" {
					row.AccountName = account.Name
				}
				row.Platform = account.Platform
			}
			accountRows[hour.AccountID] = row
		}
		row.Requests += hour.Requests
		row.ExternalRevenueUSD += hour.RevenueUsd
		row.StdCostUSD += hour.ExpectedBalanceCostUsd + hour.ExpectedSubscriptionCostUsd
		cost := hour.ExpectedBalanceCostUsd + hour.ExpectedSubscriptionCostUsd
		if hour.ActualCostUsd != nil {
			cost = *hour.ActualCostUsd
			actualUsed = true
		} else {
			estimatedUsed = true
		}
		row.UpstreamCostUSD += cost
	}
	for _, row := range accountRows {
		row.NetProfitUSD = row.ExternalRevenueUSD - row.UpstreamCostUSD
		view.ByAccount = append(view.ByAccount, *row)
		view.ExternalRevenueUSD += row.ExternalRevenueUSD
		view.ExternalStdCostUSD += row.StdCostUSD
		view.UpstreamCostUSD += row.UpstreamCostUSD
	}
	view.UpstreamCostSource = ledgerProfitSource(actualUsed, estimatedUsed)
	if err := h.ledgerProfitAccountDetails(ctx, db, loc, view); err != nil {
		return err
	}
	return h.ledgerProfitTopups(ctx, db, startUnix, endUnix, view)
}

func ledgerProfitSource(actualUsed, estimatedUsed bool) string {
	switch {
	case actualUsed && estimatedUsed:
		return "mixed"
	case actualUsed:
		return "actual"
	default:
		return "estimated"
	}
}

func (h *handler) ledgerProfitAccountDetails(ctx context.Context, db *ent.Client, loc *time.Location, view *LedgerProfitSummary) error {
	if len(view.ByAccount) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(view.ByAccount))
	for _, row := range view.ByAccount {
		ids = append(ids, row.AccountID)
	}
	accounts, err := db.LedgerAccount.Query().Where(ledgeraccount.AccountIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	accountByID := make(map[int64]*ent.LedgerAccount, len(accounts))
	for _, account := range accounts {
		accountByID[account.AccountID] = account
	}
	samples, err := db.LedgerSample.Query().Where(ledgersample.AccountIDIn(ids...)).
		Order(ent.Asc(ledgersample.FieldLastSeen), ent.Asc(ledgersample.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for i := range view.ByAccount {
		row := &view.ByAccount[i]
		if row.AccountName == "" {
			row.AccountName = "上游账号 " + strconv.FormatInt(row.AccountID, 10)
		}
		if account := accountByID[row.AccountID]; account != nil {
			if account.Name != "" {
				row.AccountName = account.Name
			}
			row.Platform = account.Platform
		}
		for _, sample := range samples {
			if sample.AccountID != row.AccountID || sample.Kind == ledgerKindFailure {
				continue
			}
			if sample.BalanceUsd != nil {
				row.BalanceUSD = sample.BalanceUsd
			}
			if sample.Multiplier != nil {
				row.EffectiveMultiplier = sample.Multiplier
			}
		}
		if row.BalanceUSD != nil {
			hourly, err := ledgerRecentHourlySpend(ctx, db, row.AccountID, time.Now(), loc)
			if err != nil {
				return err
			}
			row.RunwayHours = ledgerRunwayHours(*row.BalanceUSD, hourly)
		}
	}
	sort.Slice(view.ByAccount, func(i, j int) bool { return view.ByAccount[i].AccountID < view.ByAccount[j].AccountID })
	return nil
}

func (h *handler) ledgerProfitTopups(ctx context.Context, db *ent.Client, start, end int64, view *LedgerProfitSummary) error {
	rows, err := db.LedgerEvent.Query().Where(ledgerevent.KindEQ("recharge"), ledgerevent.StatusEQ("confirmed"),
		ledgerevent.OccurredAtGTE(start), ledgerevent.OccurredAtLT(end)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		view.RedeemTopupUSD += row.AmountUsd
	}
	return nil
}
