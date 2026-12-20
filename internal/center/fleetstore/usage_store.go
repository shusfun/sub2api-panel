package fleetstore

import (
	"context"
	"fmt"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
)

func (s *EntStore) UpsertUsageHours(ctx context.Context, siteID int64, items []UsageHourRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	type hourKey struct {
		hour      int64
		groupID   int64
		accountID int64
		model     string
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[hourKey]UsageHourRecord, len(items))
	order := make([]hourKey, 0, len(items))
	for _, it := range items {
		h, err := NormalizeHour(it.Hour)
		if err != nil {
			return UpsertResult{}, err
		}
		if err := requireNonNegativeID("group_id", it.GroupID); err != nil {
			return UpsertResult{}, err
		}
		if err := requireNonNegativeID("account_id", it.AccountID); err != nil {
			return UpsertResult{}, err
		}
		if err := validateNonNegUsage(it.Requests, it.InputTokens, it.OutputTokens, it.CacheReadTokens, it.CacheWriteTokens); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.Hour = h
		it.UpdatedAt = now
		k := hourKey{hour: h, groupID: it.GroupID, accountID: it.AccountID, model: it.Model}
		if _, ok := dedup[k]; !ok {
			order = append(order, k)
		}
		dedup[k] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		keys := order[start:end]
		hours := make([]int64, len(keys))
		for i, k := range keys {
			hours[i] = k.hour
		}
		rows, err := s.db.UsageHour.Query().
			Where(usagehour.SiteIDEQ(siteID), usagehour.HourIn(uniqueInt64s(hours)...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[hourKey]*ent.UsageHour, len(rows))
		for _, r := range rows {
			existing[hourKey{hour: r.Hour, groupID: r.GroupID, accountID: r.AccountID, model: r.Model}] = r
		}
		for _, k := range keys {
			it := dedup[k]
			cur, ok := existing[k]
			if !ok {
				if _, err := s.db.UsageHour.Create().
					SetSiteID(it.SiteID).
					SetHour(it.Hour).
					SetGroupID(it.GroupID).
					SetAccountID(it.AccountID).
					SetModel(it.Model).
					SetRequests(it.Requests).
					SetInputTokens(it.InputTokens).
					SetOutputTokens(it.OutputTokens).
					SetCacheReadTokens(it.CacheReadTokens).
					SetCacheWriteTokens(it.CacheWriteTokens).
					SetStdMicros(it.StdMicros).
					SetActualMicros(it.ActualMicros).
					SetAccountCostMicros(it.AccountCostMicros).
					SetSealed(it.Sealed).
					SetUpdatedAt(now).
					Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			// Corrections are allowed even after sealed=true; skip writes when unchanged.
			if usageHourEqual(toUsageHourRecord(cur), it) {
				res.Unchanged++
				continue
			}
			if _, err := s.db.UsageHour.UpdateOneID(cur.ID).
				SetRequests(it.Requests).
				SetInputTokens(it.InputTokens).
				SetOutputTokens(it.OutputTokens).
				SetCacheReadTokens(it.CacheReadTokens).
				SetCacheWriteTokens(it.CacheWriteTokens).
				SetStdMicros(it.StdMicros).
				SetActualMicros(it.ActualMicros).
				SetAccountCostMicros(it.AccountCostMicros).
				SetSealed(it.Sealed).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}

func (s *EntStore) UpsertUsageKeyHours(ctx context.Context, siteID int64, items []UsageKeyHourRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	type keyHourKey struct {
		hour  int64
		keyID int64
		model string
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[keyHourKey]UsageKeyHourRecord, len(items))
	order := make([]keyHourKey, 0, len(items))
	for _, it := range items {
		h, err := NormalizeHour(it.Hour)
		if err != nil {
			return UpsertResult{}, err
		}
		if err := requireNonNegativeID("key_id", it.KeyID); err != nil {
			return UpsertResult{}, err
		}
		if err := validateNonNegUsage(it.Requests, it.InputTokens, it.OutputTokens, it.CacheReadTokens, it.CacheWriteTokens); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.Hour = h
		it.UpdatedAt = now
		k := keyHourKey{hour: h, keyID: it.KeyID, model: it.Model}
		if _, ok := dedup[k]; !ok {
			order = append(order, k)
		}
		dedup[k] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		keys := order[start:end]
		hours := make([]int64, len(keys))
		for i, k := range keys {
			hours[i] = k.hour
		}
		rows, err := s.db.UsageKeyHour.Query().
			Where(usagekeyhour.SiteIDEQ(siteID), usagekeyhour.HourIn(uniqueInt64s(hours)...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[keyHourKey]*ent.UsageKeyHour, len(rows))
		for _, r := range rows {
			existing[keyHourKey{hour: r.Hour, keyID: r.KeyID, model: r.Model}] = r
		}
		for _, k := range keys {
			it := dedup[k]
			cur, ok := existing[k]
			if !ok {
				if _, err := s.db.UsageKeyHour.Create().
					SetSiteID(it.SiteID).
					SetHour(it.Hour).
					SetKeyID(it.KeyID).
					SetModel(it.Model).
					SetRequests(it.Requests).
					SetInputTokens(it.InputTokens).
					SetOutputTokens(it.OutputTokens).
					SetCacheReadTokens(it.CacheReadTokens).
					SetCacheWriteTokens(it.CacheWriteTokens).
					SetStdMicros(it.StdMicros).
					SetActualMicros(it.ActualMicros).
					SetAccountCostMicros(it.AccountCostMicros).
					SetSealed(it.Sealed).
					SetUpdatedAt(now).
					Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			// Corrections are allowed even after sealed=true; skip writes when unchanged.
			if usageKeyHourEqual(toUsageKeyHourRecord(cur), it) {
				res.Unchanged++
				continue
			}
			if _, err := s.db.UsageKeyHour.UpdateOneID(cur.ID).
				SetRequests(it.Requests).
				SetInputTokens(it.InputTokens).
				SetOutputTokens(it.OutputTokens).
				SetCacheReadTokens(it.CacheReadTokens).
				SetCacheWriteTokens(it.CacheWriteTokens).
				SetStdMicros(it.StdMicros).
				SetActualMicros(it.ActualMicros).
				SetAccountCostMicros(it.AccountCostMicros).
				SetSealed(it.Sealed).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}

func (s *EntStore) RollupDayFromHours(ctx context.Context, siteID int64, day string, loc *time.Location, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	normDay, err := NormalizeDay(day)
	if err != nil {
		return UpsertResult{}, err
	}
	startHour, endHour, err := DayUTCHourRange(normDay, loc)
	if err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)

	hourEntities, err := s.db.UsageHour.Query().
		Where(usagehour.SiteIDEQ(siteID), usagehour.HourGTE(startHour), usagehour.HourLT(endHour)).
		All(ctx)
	if err != nil {
		return UpsertResult{}, err
	}
	keyEntities, err := s.db.UsageKeyHour.Query().
		Where(usagekeyhour.SiteIDEQ(siteID), usagekeyhour.HourGTE(startHour), usagekeyhour.HourLT(endHour)).
		All(ctx)
	if err != nil {
		return UpsertResult{}, err
	}

	accountRows := make([]UsageHourRecord, len(hourEntities))
	for i, r := range hourEntities {
		accountRows[i] = toUsageHourRecord(r)
	}
	keyRows := make([]UsageKeyHourRecord, len(keyEntities))
	for i, r := range keyEntities {
		keyRows[i] = toUsageKeyHourRecord(r)
	}
	desired := RollupDayRecords(siteID, normDay, accountRows, keyRows, now)
	if len(desired) == 0 {
		return UpsertResult{}, nil
	}

	type dayKey struct {
		dimension string
		refID     int64
		model     string
	}
	existingEntities, err := s.db.UsageDay.Query().
		Where(usageday.SiteIDEQ(siteID), usageday.DayEQ(normDay)).
		All(ctx)
	if err != nil {
		return UpsertResult{}, err
	}
	existing := make(map[dayKey]*ent.UsageDay, len(existingEntities))
	for _, r := range existingEntities {
		existing[dayKey{dimension: string(r.Dimension), refID: r.RefID, model: r.Model}] = r
	}

	var res UpsertResult
	for _, it := range desired {
		k := dayKey{dimension: it.Dimension, refID: it.RefID, model: it.Model}
		cur, ok := existing[k]
		if !ok {
			if _, err := s.db.UsageDay.Create().
				SetSiteID(it.SiteID).
				SetDay(it.Day).
				SetDimension(usageday.Dimension(it.Dimension)).
				SetRefID(it.RefID).
				SetModel(it.Model).
				SetRequests(it.Requests).
				SetInputTokens(it.InputTokens).
				SetOutputTokens(it.OutputTokens).
				SetCacheReadTokens(it.CacheReadTokens).
				SetCacheWriteTokens(it.CacheWriteTokens).
				SetStdMicros(it.StdMicros).
				SetActualMicros(it.ActualMicros).
				SetAccountCostMicros(it.AccountCostMicros).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return res, err
			}
			res.Inserted++
			continue
		}
		if usageDayEqual(toUsageDayRecord(cur), it) {
			res.Unchanged++
			continue
		}
		if _, err := s.db.UsageDay.UpdateOneID(cur.ID).
			SetRequests(it.Requests).
			SetInputTokens(it.InputTokens).
			SetOutputTokens(it.OutputTokens).
			SetCacheReadTokens(it.CacheReadTokens).
			SetCacheWriteTokens(it.CacheWriteTokens).
			SetStdMicros(it.StdMicros).
			SetActualMicros(it.ActualMicros).
			SetAccountCostMicros(it.AccountCostMicros).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			return res, err
		}
		res.Updated++
	}
	return res, nil
}

func (s *EntStore) PurgeExpiredHours(ctx context.Context, nowUnix int64, retentionDays int, batchSize int, maxBatches int) (PurgeResult, error) {
	cutoff, err := CutoffHour(nowUnix, retentionDays)
	if err != nil {
		return PurgeResult{}, err
	}
	if cutoff <= 0 {
		return PurgeResult{}, nil
	}
	deleteHours := func(ctx context.Context, limit int) (int, error) {
		ids, err := s.db.UsageHour.Query().
			Where(usagehour.HourLT(cutoff)).
			Order(ent.Asc(usagehour.FieldHour), ent.Asc(usagehour.FieldID)).
			Limit(limit).
			IDs(ctx)
		if err != nil || len(ids) == 0 {
			return 0, err
		}
		return s.db.UsageHour.Delete().Where(usagehour.IDIn(ids...)).Exec(ctx)
	}
	deleteKeyHours := func(ctx context.Context, limit int) (int, error) {
		ids, err := s.db.UsageKeyHour.Query().
			Where(usagekeyhour.HourLT(cutoff)).
			Order(ent.Asc(usagekeyhour.FieldHour), ent.Asc(usagekeyhour.FieldID)).
			Limit(limit).
			IDs(ctx)
		if err != nil || len(ids) == 0 {
			return 0, err
		}
		return s.db.UsageKeyHour.Delete().Where(usagekeyhour.IDIn(ids...)).Exec(ctx)
	}
	return RunBoundedPurge(ctx, batchSize, maxBatches, deleteHours, deleteKeyHours)
}

func (s *EntStore) AggregateProfitByHour(ctx context.Context, q HourRangeQuery) (ProfitSummary, error) {
	if q.StartHour <= 0 || q.EndHour <= q.StartHour {
		return ProfitSummary{}, fmt.Errorf("%w: invalid hour range [%d, %d)", ErrInvalidInput, q.StartHour, q.EndHour)
	}
	if q.SiteIDs != nil && len(q.SiteIDs) == 0 {
		return ProfitSummary{IncludeSelfCost: q.IncludeSelfCost}, nil
	}
	query := s.db.UsageKeyHour.Query().
		Where(usagekeyhour.HourGTE(q.StartHour), usagekeyhour.HourLT(q.EndHour))
	if q.SiteIDs != nil {
		query = query.Where(usagekeyhour.SiteIDIn(uniqueInt64s(q.SiteIDs)...))
	}
	entities, err := query.All(ctx)
	if err != nil {
		return ProfitSummary{}, err
	}
	purposes, err := s.ListKeyPurposes(ctx, q.SiteIDs)
	if err != nil {
		return ProfitSummary{}, err
	}
	rows := make([]KeyUsageRow, len(entities))
	for i, r := range entities {
		rows[i] = KeyUsageRow{
			SiteID:            r.SiteID,
			KeyID:             r.KeyID,
			Requests:          r.Requests,
			InputTokens:       r.InputTokens,
			OutputTokens:      r.OutputTokens,
			CacheReadTokens:   r.CacheReadTokens,
			CacheWriteTokens:  r.CacheWriteTokens,
			StdMicros:         r.StdMicros,
			ActualMicros:      r.ActualMicros,
			AccountCostMicros: r.AccountCostMicros,
		}
	}
	return ComputeProfit(rows, purposes, q.IncludeSelfCost), nil
}

func (s *EntStore) AggregateProfitByDay(ctx context.Context, q DayRangeQuery) (ProfitSummary, error) {
	startDay, err := NormalizeDay(q.StartDay)
	if err != nil {
		return ProfitSummary{}, err
	}
	endDay, err := NormalizeDay(q.EndDay)
	if err != nil {
		return ProfitSummary{}, err
	}
	if endDay < startDay {
		return ProfitSummary{}, fmt.Errorf("%w: end_day %s precedes start_day %s", ErrInvalidInput, endDay, startDay)
	}
	if q.SiteIDs != nil && len(q.SiteIDs) == 0 {
		return ProfitSummary{IncludeSelfCost: q.IncludeSelfCost}, nil
	}
	query := s.db.UsageDay.Query().
		Where(
			usageday.DimensionEQ(usageday.DimensionKey),
			usageday.DayGTE(startDay),
			usageday.DayLTE(endDay),
		)
	if q.SiteIDs != nil {
		query = query.Where(usageday.SiteIDIn(uniqueInt64s(q.SiteIDs)...))
	}
	entities, err := query.All(ctx)
	if err != nil {
		return ProfitSummary{}, err
	}
	purposes, err := s.ListKeyPurposes(ctx, q.SiteIDs)
	if err != nil {
		return ProfitSummary{}, err
	}
	rows := make([]KeyUsageRow, len(entities))
	for i, r := range entities {
		rows[i] = KeyUsageRow{
			SiteID:            r.SiteID,
			KeyID:             r.RefID,
			Requests:          r.Requests,
			InputTokens:       r.InputTokens,
			OutputTokens:      r.OutputTokens,
			CacheReadTokens:   r.CacheReadTokens,
			CacheWriteTokens:  r.CacheWriteTokens,
			StdMicros:         r.StdMicros,
			ActualMicros:      r.ActualMicros,
			AccountCostMicros: r.AccountCostMicros,
		}
	}
	return ComputeProfit(rows, purposes, q.IncludeSelfCost), nil
}
