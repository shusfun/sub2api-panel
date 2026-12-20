package billing

import (
	"context"
	"sort"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
)

func ledgerReconcilable(provider string) bool {
	return provider == "sub2api" || provider == "newapi" || provider == "oneapi"
}

func ledgerTime(unix int64, loc *time.Location) string {
	return time.Unix(unix, 0).In(loc).Format(time.RFC3339)
}

func ledgerRevenueToday(ctx context.Context, lc ledgerCtx, accountID int64) (float64, error) {
	dayStart := ledgerDayStart(lc.now, lc.loc).Unix()
	rows, err := lc.db.LedgerHour.Query().Where(ledgerhour.AccountIDEQ(accountID), ledgerhour.BucketGTE(dayStart)).All(ctx)
	if err != nil {
		return 0, err
	}
	if len(rows) > 0 {
		var sumMicros int64
		for _, r := range rows {
			sumMicros += usdToMicros(r.RevenueUsd)
		}
		return microsToUSD(sumMicros), nil
	}
	q := lc.db.UsageHour.Query().Where(usagehour.AccountIDEQ(accountID), usagehour.HourGTE(dayStart))
	if lc.siteID > 0 {
		q = q.Where(usagehour.SiteIDEQ(lc.siteID))
	}
	usageRows, err := q.All(ctx)
	if err != nil {
		return 0, err
	}
	var sumMicros int64
	for _, r := range usageRows {
		sumMicros += r.ActualMicros
	}
	return microsToUSD(sumMicros), nil
}

func parseLedgerTime(raw string, loc *time.Location) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func ledgerPointsFromUsageHour(ctx context.Context, db *ent.Client, siteIDs []int64, allSites bool, accountID, startUnix, endUnix int64, loc *time.Location, showProfit bool) []LedgerPointView {
	q := db.UsageHour.Query().Where(
		usagehour.AccountIDEQ(accountID),
		usagehour.HourGTE(startUnix),
		usagehour.HourLTE(endUnix),
	)
	if !allSites {
		if len(siteIDs) == 0 {
			return []LedgerPointView{}
		}
		q = q.Where(usagehour.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil || len(rows) == 0 {
		return []LedgerPointView{}
	}
	type bucketAgg struct {
		reqs      int64
		revMicros int64
		expMicros int64
	}
	buckets := make(map[int64]*bucketAgg)
	for _, r := range rows {
		b := ledgerHourStart(time.Unix(r.Hour, 0), loc)
		agg := buckets[b]
		if agg == nil {
			agg = &bucketAgg{}
			buckets[b] = agg
		}
		agg.reqs += r.Requests
		agg.revMicros += r.ActualMicros
		agg.expMicros += r.AccountCostMicros
	}
	keys := make([]int64, 0, len(buckets))
	for b := range buckets {
		keys = append(keys, b)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]LedgerPointView, 0, len(keys))
	for _, b := range keys {
		agg := buckets[b]
		p := LedgerPointView{
			Bucket:                 ledgerTime(b, loc),
			Requests:               agg.reqs,
			ExpectedBalanceCostUSD: microsToUSD(agg.expMicros),
		}
		if showProfit {
			rev := microsToUSD(agg.revMicros)
			p.RevenueUSD = &rev
		}
		out = append(out, p)
	}
	return out
}

func ledgerPointsFromUsageDay(ctx context.Context, db *ent.Client, siteIDs []int64, allSites bool, accountID int64, startDay, endDay time.Time, loc *time.Location, showProfit bool) []LedgerPointView {
	q := db.UsageDay.Query().Where(
		usageday.DimensionEQ(usageday.DimensionAccount),
		usageday.RefIDEQ(accountID),
		usageday.DayGTE(startDay.Format("2006-01-02")),
		usageday.DayLTE(endDay.Format("2006-01-02")),
	)
	if !allSites {
		if len(siteIDs) == 0 {
			return []LedgerPointView{}
		}
		q = q.Where(usageday.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil || len(rows) == 0 {
		return []LedgerPointView{}
	}
	type dayAgg struct {
		reqs      int64
		revMicros int64
		expMicros int64
	}
	days := make(map[string]*dayAgg)
	for _, r := range rows {
		agg := days[r.Day]
		if agg == nil {
			agg = &dayAgg{}
			days[r.Day] = agg
		}
		agg.reqs += r.Requests
		agg.revMicros += r.ActualMicros
		agg.expMicros += r.AccountCostMicros
	}
	keys := make([]string, 0, len(days))
	for d := range days {
		keys = append(keys, d)
	}
	sort.Strings(keys)
	out := make([]LedgerPointView, 0, len(keys))
	for _, d := range keys {
		t, err := time.ParseInLocation("2006-01-02", d, loc)
		if err != nil {
			continue
		}
		agg := days[d]
		p := LedgerPointView{
			Bucket:                 ledgerTime(t.Unix(), loc),
			Requests:               agg.reqs,
			ExpectedBalanceCostUSD: microsToUSD(agg.expMicros),
		}
		if showProfit {
			rev := microsToUSD(agg.revMicros)
			p.RevenueUSD = &rev
		}
		out = append(out, p)
	}
	return out
}

func validLedgerSettings(s LedgerSettings) bool {
	return s.DeviationPct >= 0 && s.DeviationPct <= 1000 &&
		s.DeviationMinUSD >= 0 && s.DeviationMinUSD <= 1_000_000 &&
		s.RunwayHours >= 0 && s.RunwayHours <= 8760 &&
		s.FailureThreshold >= 1 && s.FailureThreshold <= 100 &&
		s.HourRetentionDays >= 7 && s.HourRetentionDays <= 3650 &&
		s.SampleRetentionDays >= 1 && s.SampleRetentionDays <= 365 && validExcludedSelfUserIDs(s.ExcludedSelfUserIDs)
}
