package billing

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgeralert"
	"sub2api-panel/ent/ledgerday"
	"sub2api-panel/ent/ledgerevent"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/ledgersample"
	"sub2api-panel/ent/runtimesetting"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

// 小时汇总、日汇总与过期清理。金额聚合统一在 int64 微单位（1e-6）内计算。

const (
	LedgerSettingsKey       = "ledger_settings"
	ledgerRollupEvery       = 10 * time.Minute
	ledgerRollupWindow      = 3 * time.Hour
	ledgerAlertRetentionDay = 90
	ledgerSourceKeyDelta    = "usage_delta"
	ledgerSourceBalance     = "balance_delta"
)

// LoadLedgerSettings 读取 runtime_settings 的 ledger_settings 键，缺失或损坏时返回默认值。
func LoadLedgerSettings(ctx context.Context, db *ent.Client) LedgerSettings {
	settings := DefaultLedgerSettings()
	if db == nil {
		return settings
	}
	row, err := db.RuntimeSetting.Query().Where(runtimesetting.KeyEQ(LedgerSettingsKey)).Only(ctx)
	if err != nil {
		return settings
	}
	loaded := settings
	if json.Unmarshal([]byte(row.Value), &loaded) != nil || loaded.HourRetentionDays < 1 || loaded.SampleRetentionDays < 1 || !validExcludedSelfUserIDs(loaded.ExcludedSelfUserIDs) {
		return settings
	}
	return loaded
}

// StartLedgerRollup 启动后台汇总：立即跑一次，之后每 10 分钟重算最近 3 小时，每小时清理一次过期数据。
func StartLedgerRollup(ctx context.Context, s *core.Server) {
	if s == nil || s.Database == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(ledgerRollupEvery)
		defer ticker.Stop()
		var lastCleanup time.Time
		for {
			runCtx, end := platform.BackgroundFlow(ctx, "汇总上游账本")
			_ = RollupLedger(runCtx, s, time.Now())
			if time.Since(lastCleanup) >= time.Hour {
				if CleanupLedger(runCtx, s, time.Now()) == nil {
					lastCleanup = time.Now()
				}
			}
			end()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

type ledgerHourAggMicros struct {
	requests int64
	revenue  int64
	expBal   int64
	expSub   int64
}

func ledgerEffectiveMultiplier(samples []*ent.LedgerSample, bucketEnd int64) *float64 {
	for i := len(samples) - 1; i >= 0; i-- {
		if samples[i].LastSeen <= bucketEnd && samples[i].Multiplier != nil {
			return samples[i].Multiplier
		}
	}
	for i := len(samples) - 1; i >= 0; i-- {
		if samples[i].Multiplier != nil {
			return samples[i].Multiplier
		}
	}
	return nil
}

func ledgerHourStart(t time.Time, loc *time.Location) int64 {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc).Unix()
}

func ledgerDayStart(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

// RollupLedger recomputes recent hourly ledger rows from center DB UsageHour
// snapshots and refreshes today/yesterday daily rollups.
func RollupLedger(ctx context.Context, s *core.Server, now time.Time) error {
	if s == nil || s.Database == nil {
		return nil
	}
	loc := s.UsageZone()
	window := time.Unix(ledgerHourStart(now.Add(-ledgerRollupWindow), loc), 0)
	if err := rollupLedgerUsage(ctx, s, window, loc); err != nil {
		return err
	}
	if err := rollupLedgerActual(ctx, s, window.Unix(), loc); err != nil {
		return err
	}
	for _, day := range []time.Time{ledgerDayStart(now, loc), ledgerDayStart(now.AddDate(0, 0, -1), loc)} {
		if err := rollupLedgerDay(ctx, s.Database, day, loc); err != nil {
			return err
		}
	}
	return nil
}

func applyMultiplierMicros(costMicros int64, multiplierMicros int64) int64 {
	if costMicros == 0 || multiplierMicros == microScaleInt {
		return costMicros
	}
	return int64(math.Round(float64(costMicros) * float64(multiplierMicros) / microScaleF64))
}

// rollupLedgerUsage aggregates center DB UsageHour rows in exact int64 micro-units
// and writes LedgerHour only when values change (idle zero-write).
func rollupLedgerUsage(ctx context.Context, s *core.Server, window time.Time, loc *time.Location) error {
	windowUnix := window.Unix()
	rows, err := s.Database.UsageHour.Query().
		Where(usagehour.HourGTE(windowUnix), usagehour.AccountIDGT(0)).
		All(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	accountIDs := make([]int64, 0)
	seenAccounts := map[int64]bool{}
	for _, row := range rows {
		if row.AccountID > 0 && !seenAccounts[row.AccountID] {
			seenAccounts[row.AccountID] = true
			accountIDs = append(accountIDs, row.AccountID)
		}
	}

	sampleRows, err := s.Database.LedgerSample.Query().
		Where(ledgersample.AccountIDIn(accountIDs...)).
		Order(ent.Asc(ledgersample.FieldLastSeen), ent.Asc(ledgersample.FieldID)).
		All(ctx)
	if err != nil {
		return err
	}
	samplesByAccount := make(map[int64][]*ent.LedgerSample, len(accountIDs))
	for _, sample := range sampleRows {
		if sample.Kind != ledgerKindFailure {
			samplesByAccount[sample.AccountID] = append(samplesByAccount[sample.AccountID], sample)
		}
	}

	// Load local multiplier overrides from SiteAccount as fallback when upstream sample multiplier is absent.
	// catalog:history
	localRateByAccount := make(map[int64]int64, len(accountIDs))
	if acctRows, err := s.Database.SiteAccount.Query().
		Where(siteaccount.AccountIDIn(accountIDs...)).
		Order(ent.Desc(siteaccount.FieldUpdatedAt), ent.Desc(siteaccount.FieldID)).
		All(ctx); err == nil {
		for _, a := range acctRows {
			if _, ok := localRateByAccount[a.AccountID]; !ok {
				localRateByAccount[a.AccountID] = a.RateMicros
			}
		}
	}

	agg := map[int64]map[int64]*ledgerHourAggMicros{}
	for _, r := range rows {
		if r.AccountID <= 0 {
			continue
		}
		buckets := agg[r.AccountID]
		if buckets == nil {
			buckets = map[int64]*ledgerHourAggMicros{}
			agg[r.AccountID] = buckets
		}
		b := ledgerHourStart(time.Unix(r.Hour, 0), loc)
		cell := buckets[b]
		if cell == nil {
			cell = &ledgerHourAggMicros{}
			buckets[b] = cell
		}
		cell.requests += r.Requests
		cell.revenue += r.ActualMicros

		costMicros := r.AccountCostMicros
		if costMicros == 0 && r.StdMicros > 0 {
			costMicros = r.StdMicros
			if localRate, ok := localRateByAccount[r.AccountID]; ok && localRate > 0 {
				costMicros = applyMultiplierMicros(costMicros, localRate)
			}
		}
		if mult := ledgerEffectiveMultiplier(samplesByAccount[r.AccountID], b+ledgerHourSeconds-1); mult != nil && r.AccountCostMicros == 0 {
			costMicros = usdToMicros(microsToUSD(r.StdMicros) * *mult)
		}
		cell.expBal += costMicros
	}

	now := time.Now().Unix()
	for accountID, buckets := range agg {
		for bucket, cell := range buckets {
			revUSD := microsToUSD(cell.revenue)
			expBalUSD := microsToUSD(cell.expBal)
			expSubUSD := microsToUSD(cell.expSub)

			row, err := s.Database.LedgerHour.Query().
				Where(ledgerhour.AccountIDEQ(accountID), ledgerhour.BucketEQ(bucket)).
				Only(ctx)
			if ent.IsNotFound(err) {
				err = s.Database.LedgerHour.Create().
					SetAccountID(accountID).
					SetBucket(bucket).
					SetRequests(cell.requests).
					SetRevenueUsd(revUSD).
					SetExpectedBalanceCostUsd(expBalUSD).
					SetExpectedSubscriptionCostUsd(expSubUSD).
					SetUpdated(now).
					Exec(ctx)
				if ent.IsConstraintError(err) {
					continue
				}
				if err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			// Idle zero-write: skip DB update when values have not changed.
			if row.Requests == cell.requests &&
				math.Abs(row.RevenueUsd-revUSD) < 1e-9 &&
				math.Abs(row.ExpectedBalanceCostUsd-expBalUSD) < 1e-9 &&
				math.Abs(row.ExpectedSubscriptionCostUsd-expSubUSD) < 1e-9 {
				continue
			}
			if err := row.Update().
				SetRequests(cell.requests).
				SetRevenueUsd(revUSD).
				SetExpectedBalanceCostUsd(expBalUSD).
				SetExpectedSubscriptionCostUsd(expSubUSD).
				SetUpdated(now).
				Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// ledgerSpendOf 取一对相邻采样之间的实际花费：优先 Key 累计已用，其次仅在钱包只有这一个账号时用钱包累计已用；
// 累计值回退时用“余额变化 + 期间充值”兜底。
func ledgerSpendOf(prev, cur *ent.LedgerSample, walletUsable bool, recharged float64) (float64, string, bool) {
	delta, reset, ok := ledgerUsedDelta(prev.KeyUsedUsd, cur.KeyUsedUsd)
	if !ok && walletUsable {
		delta, reset, ok = ledgerUsedDelta(prev.WalletUsedUsd, cur.WalletUsedUsd)
	}
	if !ok {
		return 0, "", false
	}
	if !reset {
		return delta, ledgerSourceKeyDelta, true
	}
	if prev.BalanceUsd == nil || cur.BalanceUsd == nil {
		return 0, "", false
	}
	return ledgerResetSpend(*prev.BalanceUsd, *cur.BalanceUsd, recharged), ledgerSourceBalance, true
}

// rollupLedgerActual 把相邻采样间的实际花费按预计花费比例摊到小时桶。
func rollupLedgerActual(ctx context.Context, s *core.Server, windowUnix int64, loc *time.Location) error {
	db := s.Database
	accounts, err := db.LedgerAccount.Query().Where(ledgeraccount.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	walletSize := map[int64]int{}
	for _, a := range accounts {
		walletSize[a.WalletID]++
	}
	for _, a := range accounts {
		samples, err := db.LedgerSample.Query().
			Where(ledgersample.AccountIDEQ(a.AccountID), ledgersample.KindNEQ(ledgerKindFailure), ledgersample.LastSeenGTE(windowUnix)).
			Order(ent.Asc(ledgersample.FieldLastSeen)).All(ctx)
		if err != nil {
			return err
		}
		anchor, err := db.LedgerSample.Query().
			Where(ledgersample.AccountIDEQ(a.AccountID), ledgersample.KindNEQ(ledgerKindFailure), ledgersample.LastSeenLT(windowUnix)).
			Order(ent.Desc(ledgersample.FieldLastSeen)).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if anchor != nil {
			samples = append([]*ent.LedgerSample{anchor}, samples...)
		}
		if len(samples) < 2 {
			continue
		}
		actuals, sources := map[int64]float64{}, map[int64]string{}
		for i := 1; i < len(samples); i++ {
			prev, cur := samples[i-1], samples[i]
			from, to := prev.LastSeen, cur.FirstSeen
			if to <= from || prev.WalletID != cur.WalletID {
				continue
			}
			recharged := ledgerRechargedBetween(ctx, db, cur.WalletID, from, to)
			spend, source, ok := ledgerSpendOf(prev, cur, walletSize[cur.WalletID] <= 1, recharged)
			if !ok {
				continue
			}
			weights, err := ledgerHourWeights(ctx, db, a.AccountID, from, to, loc)
			if err != nil {
				return err
			}
			spread := ledgerSpread(spend, from, to, weights)
			for bucket, value := range spread {
				if bucket >= windowUnix {
					actuals[bucket] += value
					sources[bucket] = source
				}
			}
			for _, w := range weights {
				if _, seen := actuals[w.Bucket]; !seen && w.Bucket >= windowUnix && w.Bucket+ledgerHourSeconds <= cur.FirstSeen {
					actuals[w.Bucket], sources[w.Bucket] = 0, source
				}
			}
		}
		for bucket, value := range actuals {
			if err := saveLedgerActual(ctx, db, a.AccountID, bucket, value, sources[bucket]); err != nil {
				return err
			}
		}
	}
	return nil
}

func ledgerRechargedBetween(ctx context.Context, db *ent.Client, walletID, from, to int64) float64 {
	rows, err := db.LedgerEvent.Query().Where(
		ledgerevent.WalletIDEQ(walletID), ledgerevent.StatusEQ("confirmed"),
		ledgerevent.KindIn("recharge", "recharge_inferred"),
		ledgerevent.OccurredAtGTE(from), ledgerevent.OccurredAtLTE(to)).All(ctx)
	if err != nil {
		return 0
	}
	var sumMicros int64
	for _, r := range rows {
		sumMicros += usdToMicros(r.AmountUsd)
	}
	return microsToUSD(sumMicros)
}

func ledgerHourWeights(ctx context.Context, db *ent.Client, accountID, from, to int64, loc *time.Location) ([]ledgerHourWeight, error) {
	first := ledgerHourStart(time.Unix(from, 0), loc)
	rows, err := db.LedgerHour.Query().Where(ledgerhour.AccountIDEQ(accountID), ledgerhour.BucketGTE(first), ledgerhour.BucketLT(to)).All(ctx)
	if err != nil {
		return nil, err
	}
	expected := map[int64]float64{}
	for _, r := range rows {
		expected[r.Bucket] = r.ExpectedBalanceCostUsd + r.ExpectedSubscriptionCostUsd
	}
	var out []ledgerHourWeight
	for b := first; b < to; b += ledgerHourSeconds {
		out = append(out, ledgerHourWeight{Bucket: b, Expected: expected[b]})
	}
	return out, nil
}

func saveLedgerActual(ctx context.Context, db *ent.Client, accountID, bucket int64, value float64, source string) error {
	now := time.Now().Unix()
	row, err := db.LedgerHour.Query().Where(ledgerhour.AccountIDEQ(accountID), ledgerhour.BucketEQ(bucket)).Only(ctx)
	if ent.IsNotFound(err) {
		err = db.LedgerHour.Create().SetAccountID(accountID).SetBucket(bucket).SetActualCostUsd(value).SetActualSource(source).SetUpdated(now).Exec(ctx)
		if ent.IsConstraintError(err) {
			return nil
		}
		return err
	}
	if err != nil {
		return err
	}
	if row.ActualCostUsd != nil && math.Abs(*row.ActualCostUsd-value) < 1e-9 && row.ActualSource == source {
		return nil
	}
	return row.Update().SetActualCostUsd(value).SetActualSource(source).SetUpdated(now).Exec(ctx)
}

// rollupLedgerDay aggregates LedgerHour rows into LedgerDay using exact int64 micro-units.
func rollupLedgerDay(ctx context.Context, db *ent.Client, day time.Time, loc *time.Location) error {
	start := day.Unix()
	end := ledgerDayStart(day.AddDate(0, 0, 1), loc).Unix()
	rows, err := db.LedgerHour.Query().Where(ledgerhour.BucketGTE(start), ledgerhour.BucketLT(end)).All(ctx)
	if err != nil {
		return err
	}
	type dayAgg struct {
		ledgerHourAggMicros
		actual    int64
		hasActual bool
		source    string
	}
	byAccount := map[int64]*dayAgg{}
	for _, r := range rows {
		cell := byAccount[r.AccountID]
		if cell == nil {
			cell = &dayAgg{}
			byAccount[r.AccountID] = cell
		}
		cell.requests += r.Requests
		cell.revenue += usdToMicros(r.RevenueUsd)
		cell.expBal += usdToMicros(r.ExpectedBalanceCostUsd)
		cell.expSub += usdToMicros(r.ExpectedSubscriptionCostUsd)
		if r.ActualCostUsd != nil {
			cell.actual += usdToMicros(*r.ActualCostUsd)
			cell.hasActual = true
			if cell.source == "" {
				cell.source = r.ActualSource
			}
		}
	}
	now := time.Now().Unix()
	for accountID, cell := range byAccount {
		revUSD := microsToUSD(cell.revenue)
		expBalUSD := microsToUSD(cell.expBal)
		expSubUSD := microsToUSD(cell.expSub)
		actualUSD := microsToUSD(cell.actual)

		row, err := db.LedgerDay.Query().Where(ledgerday.AccountIDEQ(accountID), ledgerday.BucketEQ(start)).Only(ctx)
		if ent.IsNotFound(err) {
			create := db.LedgerDay.Create().SetAccountID(accountID).SetBucket(start).SetRequests(cell.requests).SetRevenueUsd(revUSD).
				SetExpectedBalanceCostUsd(expBalUSD).SetExpectedSubscriptionCostUsd(expSubUSD).SetActualSource(cell.source).SetUpdated(now)
			if cell.hasActual {
				create.SetActualCostUsd(actualUSD)
			}
			if err := create.Exec(ctx); err != nil && !ent.IsConstraintError(err) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		sameActual := (!cell.hasActual && row.ActualCostUsd == nil) ||
			(cell.hasActual && row.ActualCostUsd != nil && math.Abs(*row.ActualCostUsd-actualUSD) < 1e-9)
		if row.Requests == cell.requests &&
			math.Abs(row.RevenueUsd-revUSD) < 1e-9 &&
			math.Abs(row.ExpectedBalanceCostUsd-expBalUSD) < 1e-9 &&
			math.Abs(row.ExpectedSubscriptionCostUsd-expSubUSD) < 1e-9 &&
			sameActual &&
			row.ActualSource == cell.source {
			continue
		}
		update := row.Update().SetRequests(cell.requests).SetRevenueUsd(revUSD).SetExpectedBalanceCostUsd(expBalUSD).
			SetExpectedSubscriptionCostUsd(expSubUSD).SetActualSource(cell.source).SetUpdated(now)
		if cell.hasActual {
			update.SetActualCostUsd(actualUSD)
		} else {
			update.ClearActualCostUsd()
		}
		if err := update.Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// CleanupLedger 只删除过期数据：小时行、采样行与已结束的告警；事件、日表、钱包与账号永久保留。
func CleanupLedger(ctx context.Context, s *core.Server, now time.Time) error {
	if s == nil || s.Database == nil {
		return nil
	}
	settings := LoadLedgerSettings(ctx, s.Database)
	day := 24 * time.Hour
	if _, err := s.Database.LedgerHour.Delete().Where(ledgerhour.BucketLT(now.Add(-time.Duration(settings.HourRetentionDays) * day).Unix())).Exec(ctx); err != nil {
		return err
	}
	if _, err := s.Database.LedgerSample.Delete().Where(ledgersample.LastSeenLT(now.Add(-time.Duration(settings.SampleRetentionDays) * day).Unix())).Exec(ctx); err != nil {
		return err
	}
	_, err := s.Database.LedgerAlert.Delete().Where(
		ledgeralert.StatusNEQ("open"),
		ledgeralert.ResolvedAtLT(now.Add(-ledgerAlertRetentionDay*day).Unix())).Exec(ctx)
	return err
}
