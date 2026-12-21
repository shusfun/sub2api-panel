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
	type acctMicros struct {
		accountID int64
		name      string
		platform  string
		requests  int64
		revenue   int64
		stdCost   int64
		upstream  int64
	}
	accountRows := make(map[int64]*acctMicros)
	actualUsed, estimatedUsed := false, false
	if len(hours) == 0 {
		days, err := db.LedgerDay.Query().Where(ledgerday.BucketGTE(ledgerDayStart(start, loc).Unix()), ledgerday.BucketLT(endUnix)).All(ctx)
		if err != nil {
			return err
		}
		for _, day := range days {
			row := accountRows[day.AccountID]
			if row == nil {
				row = &acctMicros{accountID: day.AccountID}
				accountRows[day.AccountID] = row
			}
			stdMicros := usdToMicros(day.ExpectedBalanceCostUsd) + usdToMicros(day.ExpectedSubscriptionCostUsd)
			row.requests += day.Requests
			row.revenue += usdToMicros(day.RevenueUsd)
			row.stdCost += stdMicros
			costMicros := stdMicros
			if day.ActualCostUsd != nil {
				costMicros = usdToMicros(*day.ActualCostUsd)
				actualUsed = true
			} else {
				estimatedUsed = true
			}
			row.upstream += costMicros
		}
	} else {
		accounts, err := db.LedgerAccount.Query().All(ctx)
		if err != nil {
			return err
		}
		accountByID := make(map[int64]*ent.LedgerAccount, len(accounts))
		for _, account := range accounts {
			accountByID[account.AccountID] = account
		}
		for _, hour := range hours {
			row := accountRows[hour.AccountID]
			if row == nil {
				row = &acctMicros{
					accountID: hour.AccountID,
					name:      "上游账号 " + strconv.FormatInt(hour.AccountID, 10),
				}
				if account := accountByID[hour.AccountID]; account != nil {
					if account.Name != "" {
						row.name = account.Name
					}
					row.platform = account.Platform
				}
				accountRows[hour.AccountID] = row
			}
			stdMicros := usdToMicros(hour.ExpectedBalanceCostUsd) + usdToMicros(hour.ExpectedSubscriptionCostUsd)
			row.requests += hour.Requests
			row.revenue += usdToMicros(hour.RevenueUsd)
			row.stdCost += stdMicros
			costMicros := stdMicros
			if hour.ActualCostUsd != nil {
				costMicros = usdToMicros(*hour.ActualCostUsd)
				actualUsed = true
			} else {
				estimatedUsed = true
			}
			row.upstream += costMicros
		}
	}
	var totalRevMicros, totalStdMicros, totalUpMicros int64
	for _, row := range accountRows {
		netMicros := row.revenue - row.upstream
		view.ByAccount = append(view.ByAccount, LedgerProfitAccountRow{
			AccountID:             row.accountID,
			AccountName:           row.name,
			Platform:              row.platform,
			Requests:              row.requests,
			StdCostMicros:         row.stdCost,
			ExternalRevenueMicros: row.revenue,
			UpstreamCostMicros:    row.upstream,
			NetProfitMicros:       netMicros,
		})
		totalRevMicros += row.revenue
		totalStdMicros += row.stdCost
		totalUpMicros += row.upstream
	}
	view.ExternalRevenueMicros = totalRevMicros
	view.ExternalStdCostMicros = totalStdMicros
	view.UpstreamCostMicros = totalUpMicros
	view.GrossProfitMicros = totalRevMicros - totalUpMicros
	view.NetProfitMicros = totalRevMicros - totalUpMicros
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
				bm := usdToMicros(*sample.BalanceUsd)
				row.BalanceMicros = &bm
			}
			if sample.Multiplier != nil {
				row.EffectiveMultiplier = sample.Multiplier
			}
		}
		if row.BalanceMicros != nil {
			hourly, err := ledgerRecentHourlySpend(ctx, db, row.AccountID, time.Now(), loc)
			if err != nil {
				return err
			}
			row.RunwayHours = ledgerRunwayHours(microsToUSD(*row.BalanceMicros), hourly)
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
	var sumMicros int64
	for _, row := range rows {
		sumMicros += usdToMicros(row.AmountUsd)
	}
	view.RedeemTopupMicros = sumMicros
	return nil
}
