package fleetstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type pairKey struct {
	siteID int64
	id     int64
}

type agKey struct {
	siteID    int64
	accountID int64
	groupID   int64
}

type usageHourKey struct {
	siteID    int64
	hour      int64
	groupID   int64
	accountID int64
	model     string
}

type usageKeyHourKey struct {
	siteID int64
	hour   int64
	keyID  int64
	model  string
}

type usageDayKey struct {
	siteID    int64
	day       string
	dimension string
	refID     int64
	model     string
}

type memStore struct {
	mu            sync.Mutex
	users         map[pairKey]SiteUserRecord
	keys          map[pairKey]SiteAPIKeyRecord
	accounts      map[pairKey]SiteAccountRecord
	groups        map[pairKey]SiteGroupRecord
	accountGroups map[agKey]SiteAccountGroupRecord
	purposes      map[KeyRef]KeyPurposeRecord
	suppliers     map[string]SupplierRecord
	usageHours    map[usageHourKey]UsageHourRecord
	usageKeyHours map[usageKeyHourKey]UsageKeyHourRecord
	usageDays     map[usageDayKey]UsageDayRecord

	writes  int
	deletes int
}

var _ Store = (*memStore)(nil)
var _ Store = (*EntStore)(nil)

func newMemStore() *memStore {
	return &memStore{
		users:         map[pairKey]SiteUserRecord{},
		keys:          map[pairKey]SiteAPIKeyRecord{},
		accounts:      map[pairKey]SiteAccountRecord{},
		groups:        map[pairKey]SiteGroupRecord{},
		accountGroups: map[agKey]SiteAccountGroupRecord{},
		purposes:      map[KeyRef]KeyPurposeRecord{},
		suppliers:     map[string]SupplierRecord{},
		usageHours:    map[usageHourKey]UsageHourRecord{},
		usageKeyHours: map[usageKeyHourKey]UsageKeyHourRecord{},
		usageDays:     map[usageDayKey]UsageDayRecord{},
	}
}

func (m *memStore) resetCounts() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = 0
	m.deletes = 0
}

func (m *memStore) UpsertSiteUsers(_ context.Context, siteID int64, items []SiteUserRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	dedup := map[int64]SiteUserRecord{}
	for _, it := range items {
		if err := requirePositiveID("user_id", it.UserID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		dedup[it.UserID] = it
	}
	for id, it := range dedup {
		k := pairKey{siteID: siteID, id: id}
		cur, ok := m.users[k]
		if !ok {
			m.users[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if siteUserEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.users[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) UpsertSiteAPIKeys(_ context.Context, siteID int64, items []SiteAPIKeyRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	dedup := map[int64]SiteAPIKeyRecord{}
	for _, it := range items {
		if err := requirePositiveID("key_id", it.KeyID); err != nil {
			return UpsertResult{}, err
		}
		if err := requirePositiveID("user_id", it.UserID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.GroupID = cloneInt64Ptr(it.GroupID)
		it.ExpiresAt = cloneInt64Ptr(it.ExpiresAt)
		it.UpdatedAt = now
		dedup[it.KeyID] = it
	}
	for id, it := range dedup {
		k := pairKey{siteID: siteID, id: id}
		cur, ok := m.keys[k]
		if !ok {
			m.keys[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if siteAPIKeyEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.keys[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) UpsertSiteAccounts(_ context.Context, siteID int64, items []SiteAccountRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	dedup := map[int64]SiteAccountRecord{}
	for _, it := range items {
		if err := requirePositiveID("account_id", it.AccountID); err != nil {
			return UpsertResult{}, err
		}
		if it.UpstreamHost != nil {
			trimmed := strings.TrimSpace(*it.UpstreamHost)
			if trimmed == "" {
				it.UpstreamHost = nil
			} else {
				h, err := NormalizeHost(trimmed)
				if err != nil {
					return UpsertResult{}, err
				}
				it.UpstreamHost = &h
			}
		}
		it.SiteID = siteID
		it.UpstreamRateMicros = cloneInt64Ptr(it.UpstreamRateMicros)
		it.UpdatedAt = now
		dedup[it.AccountID] = it
	}
	for id, it := range dedup {
		k := pairKey{siteID: siteID, id: id}
		cur, ok := m.accounts[k]
		if !ok {
			m.accounts[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if siteAccountEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.accounts[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) UpsertSiteGroups(_ context.Context, siteID int64, items []SiteGroupRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	dedup := map[int64]SiteGroupRecord{}
	for _, it := range items {
		if err := requirePositiveID("group_id", it.GroupID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		dedup[it.GroupID] = it
	}
	for id, it := range dedup {
		k := pairKey{siteID: siteID, id: id}
		cur, ok := m.groups[k]
		if !ok {
			m.groups[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if siteGroupEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.groups[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) UpsertSiteAccountGroups(_ context.Context, siteID int64, items []SiteAccountGroupRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	dedup := map[agKey]SiteAccountGroupRecord{}
	for _, it := range items {
		if err := requirePositiveID("account_id", it.AccountID); err != nil {
			return UpsertResult{}, err
		}
		if err := requirePositiveID("group_id", it.GroupID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		dedup[agKey{siteID: siteID, accountID: it.AccountID, groupID: it.GroupID}] = it
	}
	for k, it := range dedup {
		cur, ok := m.accountGroups[k]
		if !ok {
			m.accountGroups[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if siteAccountGroupEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.accountGroups[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) UpsertKeyPurpose(_ context.Context, item KeyPurposeRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(item.SiteID); err != nil {
		return UpsertResult{}, err
	}
	if err := requirePositiveID("key_id", item.KeyID); err != nil {
		return UpsertResult{}, err
	}
	purpose, err := NormalizePurpose(item.Purpose)
	if err != nil {
		return UpsertResult{}, err
	}
	item.Purpose = purpose
	item.DownstreamName = strings.TrimSpace(item.DownstreamName)
	item.UpdatedAt = normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	k := KeyRef{SiteID: item.SiteID, KeyID: item.KeyID}
	cur, ok := m.purposes[k]
	if !ok {
		m.purposes[k] = item
		m.writes++
		return UpsertResult{Inserted: 1}, nil
	}
	if keyPurposeEqual(cur, item) {
		return UpsertResult{Unchanged: 1}, nil
	}
	m.purposes[k] = item
	m.writes++
	return UpsertResult{Updated: 1}, nil
}

func (m *memStore) ListKeyPurposes(_ context.Context, siteIDs []int64) (map[KeyRef]string, error) {
	out := map[KeyRef]string{}
	if siteIDs != nil && len(siteIDs) == 0 {
		return out, nil
	}
	allow := siteSet(siteIDs)
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.purposes {
		if allow != nil {
			if _, ok := allow[k.SiteID]; !ok {
				continue
			}
		}
		out[k] = v.Purpose
	}
	return out, nil
}

func (m *memStore) UpsertSupplier(_ context.Context, item SupplierRecord, nowUnix int64) (UpsertResult, error) {
	host, err := NormalizeHost(item.Host)
	if err != nil {
		return UpsertResult{}, err
	}
	kind, err := NormalizeSupplierKind(item.Kind)
	if err != nil {
		return UpsertResult{}, err
	}
	if item.BillingDay != nil && (*item.BillingDay < 1 || *item.BillingDay > 31) {
		return UpsertResult{}, fmt.Errorf("%w: billing_day must be between 1 and 31", ErrInvalidInput)
	}
	item.Host = host
	item.Kind = kind
	item.DisplayName = strings.TrimSpace(item.DisplayName)
	item.MonthlyFeeMicros = cloneInt64Ptr(item.MonthlyFeeMicros)
	item.BillingDay = cloneIntPtr(item.BillingDay)
	item.UpdatedAt = normalizeNow(nowUnix)
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.suppliers[host]
	if !ok {
		m.suppliers[host] = item
		m.writes++
		return UpsertResult{Inserted: 1}, nil
	}
	if supplierEqual(cur, item) {
		return UpsertResult{Unchanged: 1}, nil
	}
	m.suppliers[host] = item
	m.writes++
	return UpsertResult{Updated: 1}, nil
}

func (m *memStore) GetSupplier(_ context.Context, host string) (*SupplierRecord, error) {
	normalized, err := NormalizeHost(host)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.suppliers[normalized]
	if !ok {
		return nil, ErrNotFound
	}
	copyRec := rec
	copyRec.MonthlyFeeMicros = cloneInt64Ptr(rec.MonthlyFeeMicros)
	copyRec.BillingDay = cloneIntPtr(rec.BillingDay)
	return &copyRec, nil
}

func (m *memStore) UpsertUsageHours(_ context.Context, siteID int64, items []UsageHourRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	dedup := map[usageHourKey]UsageHourRecord{}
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
		dedup[usageHourKey{siteID: siteID, hour: h, groupID: it.GroupID, accountID: it.AccountID, model: it.Model}] = it
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	for k, it := range dedup {
		cur, ok := m.usageHours[k]
		if !ok {
			m.usageHours[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if usageHourEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.usageHours[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) UpsertUsageKeyHours(_ context.Context, siteID int64, items []UsageKeyHourRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	dedup := map[usageKeyHourKey]UsageKeyHourRecord{}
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
		dedup[usageKeyHourKey{siteID: siteID, hour: h, keyID: it.KeyID, model: it.Model}] = it
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var res UpsertResult
	for k, it := range dedup {
		cur, ok := m.usageKeyHours[k]
		if !ok {
			m.usageKeyHours[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if usageKeyHourEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.usageKeyHours[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) RollupDayFromHours(_ context.Context, siteID int64, day string, loc *time.Location, nowUnix int64) (UpsertResult, error) {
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

	m.mu.Lock()
	defer m.mu.Unlock()
	var accountRows []UsageHourRecord
	for _, r := range m.usageHours {
		if r.SiteID == siteID && r.Hour >= startHour && r.Hour < endHour {
			accountRows = append(accountRows, r)
		}
	}
	var keyRows []UsageKeyHourRecord
	for _, r := range m.usageKeyHours {
		if r.SiteID == siteID && r.Hour >= startHour && r.Hour < endHour {
			keyRows = append(keyRows, r)
		}
	}
	desired := RollupDayRecords(siteID, normDay, accountRows, keyRows, now)
	var res UpsertResult
	for _, it := range desired {
		k := usageDayKey{siteID: it.SiteID, day: it.Day, dimension: it.Dimension, refID: it.RefID, model: it.Model}
		cur, ok := m.usageDays[k]
		if !ok {
			m.usageDays[k] = it
			m.writes++
			res.Inserted++
			continue
		}
		if usageDayEqual(cur, it) {
			res.Unchanged++
			continue
		}
		m.usageDays[k] = it
		m.writes++
		res.Updated++
	}
	return res, nil
}

func (m *memStore) PurgeExpiredHours(ctx context.Context, nowUnix int64, retentionDays int, batchSize int, maxBatches int) (PurgeResult, error) {
	cutoff, err := CutoffHour(nowUnix, retentionDays)
	if err != nil {
		return PurgeResult{}, err
	}
	if cutoff <= 0 {
		return PurgeResult{}, nil
	}
	delHours := func(_ context.Context, limit int) (int, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		var victims []usageHourKey
		for k := range m.usageHours {
			if k.hour < cutoff {
				victims = append(victims, k)
			}
		}
		sort.Slice(victims, func(i, j int) bool { return victims[i].hour < victims[j].hour })
		if len(victims) > limit {
			victims = victims[:limit]
		}
		for _, k := range victims {
			delete(m.usageHours, k)
			m.deletes++
		}
		return len(victims), nil
	}
	delKeyHours := func(_ context.Context, limit int) (int, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		var victims []usageKeyHourKey
		for k := range m.usageKeyHours {
			if k.hour < cutoff {
				victims = append(victims, k)
			}
		}
		sort.Slice(victims, func(i, j int) bool { return victims[i].hour < victims[j].hour })
		if len(victims) > limit {
			victims = victims[:limit]
		}
		for _, k := range victims {
			delete(m.usageKeyHours, k)
			m.deletes++
		}
		return len(victims), nil
	}
	return RunBoundedPurge(ctx, batchSize, maxBatches, delHours, delKeyHours)
}

func (m *memStore) AggregateProfitByHour(ctx context.Context, q HourRangeQuery) (ProfitSummary, error) {
	if q.StartHour <= 0 || q.EndHour <= q.StartHour {
		return ProfitSummary{}, fmt.Errorf("%w: invalid hour range", ErrInvalidInput)
	}
	if q.SiteIDs != nil && len(q.SiteIDs) == 0 {
		return ProfitSummary{IncludeSelfCost: q.IncludeSelfCost}, nil
	}
	allow := siteSet(q.SiteIDs)
	m.mu.Lock()
	var rows []KeyUsageRow
	for _, r := range m.usageKeyHours {
		if r.Hour < q.StartHour || r.Hour >= q.EndHour {
			continue
		}
		if allow != nil {
			if _, ok := allow[r.SiteID]; !ok {
				continue
			}
		}
		rows = append(rows, KeyUsageRow{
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
		})
	}
	m.mu.Unlock()
	purposes, err := m.ListKeyPurposes(ctx, q.SiteIDs)
	if err != nil {
		return ProfitSummary{}, err
	}
	return ComputeProfit(rows, purposes, q.IncludeSelfCost), nil
}

func (m *memStore) AggregateProfitByDay(ctx context.Context, q DayRangeQuery) (ProfitSummary, error) {
	startDay, err := NormalizeDay(q.StartDay)
	if err != nil {
		return ProfitSummary{}, err
	}
	endDay, err := NormalizeDay(q.EndDay)
	if err != nil {
		return ProfitSummary{}, err
	}
	if endDay < startDay {
		return ProfitSummary{}, fmt.Errorf("%w: end_day precedes start_day", ErrInvalidInput)
	}
	if q.SiteIDs != nil && len(q.SiteIDs) == 0 {
		return ProfitSummary{IncludeSelfCost: q.IncludeSelfCost}, nil
	}
	allow := siteSet(q.SiteIDs)
	m.mu.Lock()
	var rows []KeyUsageRow
	for _, r := range m.usageDays {
		if r.Dimension != DimensionKey || r.Day < startDay || r.Day > endDay {
			continue
		}
		if allow != nil {
			if _, ok := allow[r.SiteID]; !ok {
				continue
			}
		}
		rows = append(rows, KeyUsageRow{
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
		})
	}
	m.mu.Unlock()
	purposes, err := m.ListKeyPurposes(ctx, q.SiteIDs)
	if err != nil {
		return ProfitSummary{}, err
	}
	return ComputeProfit(rows, purposes, q.IncludeSelfCost), nil
}

func siteSet(siteIDs []int64) map[int64]struct{} {
	if siteIDs == nil {
		return nil
	}
	out := make(map[int64]struct{}, len(siteIDs))
	for _, id := range siteIDs {
		out[id] = struct{}{}
	}
	return out
}
