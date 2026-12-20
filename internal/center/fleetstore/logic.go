package fleetstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// NormalizePurpose validates a key purpose value. Empty input defaults to "user".
func NormalizePurpose(raw string) (string, error) {
	p := strings.TrimSpace(strings.ToLower(raw))
	if p == "" {
		return PurposeUser, nil
	}
	switch p {
	case PurposeUser, PurposeDownstream, PurposeSelf:
		return p, nil
	default:
		return "", fmt.Errorf("%w: invalid key purpose %q", ErrInvalidInput, raw)
	}
}

// EffectivePurpose maps an optional purpose string to its effective attribution.
func EffectivePurpose(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case PurposeDownstream:
		return PurposeDownstream
	case PurposeSelf:
		return PurposeSelf
	default:
		return PurposeUser
	}
}

// NormalizeSupplierKind validates a supplier kind value.
func NormalizeSupplierKind(raw string) (string, error) {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case SupplierKindRelay:
		return SupplierKindRelay, nil
	case SupplierKindOfficial:
		return SupplierKindOfficial, nil
	default:
		return "", fmt.Errorf("%w: invalid supplier kind %q", ErrInvalidInput, raw)
	}
}

// NormalizeHost validates and lowercases a bare supplier hostname.
func NormalizeHost(raw string) (string, error) {
	h := strings.TrimSpace(strings.ToLower(raw))
	if h == "" {
		return "", fmt.Errorf("%w: host must not be empty", ErrInvalidInput)
	}
	if strings.ContainsAny(h, "/\\ \t\r\n?#") || strings.Contains(h, "://") {
		return "", fmt.Errorf("%w: host must be a bare hostname: %q", ErrInvalidInput, raw)
	}
	return h, nil
}

// NormalizeHour validates that hourUnix is positive and aligned to a UTC hour boundary.
func NormalizeHour(hourUnix int64) (int64, error) {
	if hourUnix <= 0 {
		return 0, fmt.Errorf("%w: hour must be positive", ErrInvalidInput)
	}
	if hourUnix%SecondsPerHour != 0 {
		return 0, fmt.Errorf("%w: hour %d must be aligned to UTC hour boundary", ErrInvalidInput, hourUnix)
	}
	return hourUnix, nil
}

// TruncateUTCHour returns the UTC hour bucket start as Unix seconds.
func TruncateUTCHour(t time.Time) int64 {
	return t.UTC().Truncate(time.Hour).Unix()
}

// NormalizeDay validates a YYYY-MM-DD local date string.
func NormalizeDay(raw string) (string, error) {
	day := strings.TrimSpace(raw)
	if len(day) != 10 {
		return "", fmt.Errorf("%w: invalid day %q", ErrInvalidInput, raw)
	}
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil || parsed.Format("2006-01-02") != day {
		return "", fmt.Errorf("%w: invalid day %q", ErrInvalidInput, raw)
	}
	return day, nil
}

// DayUTCHourRange computes the UTC hour bucket range [startHour, endHour) that
// covers the given local calendar day in loc (nil defaults to Asia/Shanghai).
func DayUTCHourRange(day string, loc *time.Location) (int64, int64, error) {
	normalized, err := NormalizeDay(day)
	if err != nil {
		return 0, 0, err
	}
	if loc == nil {
		loc, err = time.LoadLocation(DefaultTimezone)
		if err != nil {
			return 0, 0, fmt.Errorf("fleetstore: load timezone %s: %w", DefaultTimezone, err)
		}
	}
	parsed, err := time.ParseInLocation("2006-01-02", normalized, loc)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: parse day %q: %v", ErrInvalidInput, rawOrEmpty(day), err)
	}
	nextDay := time.Date(parsed.Year(), parsed.Month(), parsed.Day()+1, 0, 0, 0, 0, loc)
	return parsed.UTC().Unix(), nextDay.UTC().Unix(), nil
}

func rawOrEmpty(s string) string { return strings.TrimSpace(s) }

// CutoffHour computes the exclusive UTC hour cutoff for retentionDays before nowUnix.
// Zero or negative retentionDays falls back to DefaultHourRetentionDays.
func CutoffHour(nowUnix int64, retentionDays int) (int64, error) {
	if nowUnix <= 0 {
		return 0, fmt.Errorf("%w: nowUnix must be positive", ErrInvalidInput)
	}
	if retentionDays <= 0 {
		retentionDays = DefaultHourRetentionDays
	}
	cutoff := nowUnix - int64(retentionDays)*SecondsPerDay
	if cutoff <= 0 {
		return 0, nil
	}
	return cutoff, nil
}

func normalizeBatchSize(batchSize int) int {
	if batchSize <= 0 {
		return DefaultPurgeBatchSize
	}
	return batchSize
}

func normalizeMaxBatches(maxBatches int) int {
	if maxBatches <= 0 {
		return DefaultMaxPurgeBatches
	}
	return maxBatches
}

func normalizeNow(nowUnix int64) int64 {
	if nowUnix > 0 {
		return nowUnix
	}
	return time.Now().Unix()
}

// RunBoundedPurge deletes expired rows in bounded batches using the supplied
// callbacks. Each callback receives the remaining batch limit and returns the
// number of deleted rows. It stops early when nothing is deleted (idle zero-write)
// or when maxBatches is reached.
func RunBoundedPurge(
	ctx context.Context,
	batchSize int,
	maxBatches int,
	deleteUsageHours func(context.Context, int) (int, error),
	deleteUsageKeyHours func(context.Context, int) (int, error),
) (PurgeResult, error) {
	bs := normalizeBatchSize(batchSize)
	mb := normalizeMaxBatches(maxBatches)
	var res PurgeResult

	for res.Batches < mb {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		deletedAny := false
		if deleteUsageHours != nil {
			n, err := deleteUsageHours(ctx, bs)
			if err != nil {
				return res, err
			}
			if n > 0 {
				res.UsageHoursDeleted += n
				deletedAny = true
			}
		}
		if deleteUsageKeyHours != nil {
			n, err := deleteUsageKeyHours(ctx, bs)
			if err != nil {
				return res, err
			}
			if n > 0 {
				res.UsageKeyHoursDeleted += n
				deletedAny = true
			}
		}
		if !deletedAny {
			return res, nil
		}
		res.Batches++
	}
	res.Truncated = true
	return res, nil
}

// RollupDayRecords aggregates hourly account and key usage rows belonging to the
// target local day into deterministic UsageDayRecord entries.
func RollupDayRecords(
	siteID int64,
	day string,
	accountRows []UsageHourRecord,
	keyRows []UsageKeyHourRecord,
	updatedAt int64,
) []UsageDayRecord {
	type dayKey struct {
		dimension string
		refID     int64
		model     string
	}
	agg := make(map[dayKey]*UsageDayRecord, len(accountRows)+len(keyRows))
	add := func(dim string, refID int64, model string, req, inTok, outTok, crTok, cwTok, std, act, cost int64) {
		k := dayKey{dimension: dim, refID: refID, model: model}
		cur, ok := agg[k]
		if !ok {
			cur = &UsageDayRecord{
				SiteID:    siteID,
				Day:       day,
				Dimension: dim,
				RefID:     refID,
				Model:     model,
				UpdatedAt: updatedAt,
			}
			agg[k] = cur
		}
		cur.Requests += req
		cur.InputTokens += inTok
		cur.OutputTokens += outTok
		cur.CacheReadTokens += crTok
		cur.CacheWriteTokens += cwTok
		cur.StdMicros += std
		cur.ActualMicros += act
		cur.AccountCostMicros += cost
	}
	for _, r := range accountRows {
		add(DimensionAccount, r.AccountID, r.Model, r.Requests, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, r.StdMicros, r.ActualMicros, r.AccountCostMicros)
	}
	for _, r := range keyRows {
		add(DimensionKey, r.KeyID, r.Model, r.Requests, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, r.StdMicros, r.ActualMicros, r.AccountCostMicros)
	}

	out := make([]UsageDayRecord, 0, len(agg))
	for _, v := range agg {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dimension != out[j].Dimension {
			return out[i].Dimension < out[j].Dimension
		}
		if out[i].RefID != out[j].RefID {
			return out[i].RefID < out[j].RefID
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// ComputeProfit computes revenue, cost, and profit using KeyPurpose attribution.
// Keys missing from purposes default to "user". Self-use keys never count toward
// revenue; their account cost is deducted only when includeSelfCost is true.
func ComputeProfit(rows []KeyUsageRow, purposes map[KeyRef]string, includeSelfCost bool) ProfitSummary {
	out := ProfitSummary{IncludeSelfCost: includeSelfCost}
	for _, r := range rows {
		out.Requests += r.Requests
		out.InputTokens += r.InputTokens
		out.OutputTokens += r.OutputTokens
		out.CacheReadTokens += r.CacheReadTokens
		out.CacheWriteTokens += r.CacheWriteTokens
		out.StdMicros += r.StdMicros

		switch EffectivePurpose(purposes[KeyRef{SiteID: r.SiteID, KeyID: r.KeyID}]) {
		case PurposeDownstream:
			out.DownstreamMicros += r.ActualMicros
			out.CostMicros += r.AccountCostMicros
		case PurposeSelf:
			out.SelfMicros += r.ActualMicros
			out.SelfCostMicros += r.AccountCostMicros
		default:
			out.UsersMicros += r.ActualMicros
			out.CostMicros += r.AccountCostMicros
		}
	}
	out.RevenueMicros = out.UsersMicros + out.DownstreamMicros
	out.TotalCostMicros = out.CostMicros + out.SelfCostMicros
	if includeSelfCost {
		out.ProfitMicros = out.RevenueMicros - out.TotalCostMicros
	} else {
		out.ProfitMicros = out.RevenueMicros - out.CostMicros
	}
	return out
}

// MarginPPM returns gross margin in parts per million (1e6 = 100%) using pure
// integer arithmetic, or nil when revenueMicros <= 0.
func MarginPPM(revenueMicros, profitMicros int64) *int64 {
	if revenueMicros <= 0 {
		return nil
	}
	ppm := (profitMicros * MicroScale) / revenueMicros
	return &ppm
}

func validateNonNegUsage(requests, inTok, outTok, crTok, cwTok int64) error {
	if requests < 0 || inTok < 0 || outTok < 0 || crTok < 0 || cwTok < 0 {
		return fmt.Errorf("%w: usage counts and tokens must be non-negative", ErrInvalidInput)
	}
	return nil
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func stringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func siteUserEqual(a, b SiteUserRecord) bool {
	return a.SiteID == b.SiteID &&
		a.UserID == b.UserID &&
		a.Email == b.Email &&
		a.Username == b.Username &&
		a.Role == b.Role &&
		a.BalanceMicros == b.BalanceMicros &&
		a.Status == b.Status &&
		a.Concurrency == b.Concurrency &&
		a.SiteUpdatedAt == b.SiteUpdatedAt &&
		a.Deleted == b.Deleted
}

func siteAPIKeyEqual(a, b SiteAPIKeyRecord) bool {
	return a.SiteID == b.SiteID &&
		a.KeyID == b.KeyID &&
		a.UserID == b.UserID &&
		a.Name == b.Name &&
		a.Prefix == b.Prefix &&
		a.Mask == b.Mask &&
		int64PtrEqual(a.GroupID, b.GroupID) &&
		a.Status == b.Status &&
		a.QuotaMicros == b.QuotaMicros &&
		a.QuotaUsedMicros == b.QuotaUsedMicros &&
		int64PtrEqual(a.ExpiresAt, b.ExpiresAt)
}

func keyPurposeEqual(a, b KeyPurposeRecord) bool {
	return a.SiteID == b.SiteID &&
		a.KeyID == b.KeyID &&
		a.Purpose == b.Purpose &&
		a.DownstreamName == b.DownstreamName
}

func siteAccountEqual(a, b SiteAccountRecord) bool {
	return a.SiteID == b.SiteID &&
		a.AccountID == b.AccountID &&
		a.Name == b.Name &&
		a.Platform == b.Platform &&
		a.AccountType == b.AccountType &&
		a.Official == b.Official &&
		a.Status == b.Status &&
		a.Schedulable == b.Schedulable &&
		a.Priority == b.Priority &&
		a.Concurrency == b.Concurrency &&
		a.RateMicros == b.RateMicros &&
		int64PtrEqual(a.UpstreamRateMicros, b.UpstreamRateMicros) &&
		a.RateSyncEnabled == b.RateSyncEnabled &&
		stringPtrEqual(a.UpstreamHost, b.UpstreamHost) &&
		a.SiteUpdatedAt == b.SiteUpdatedAt
}

func siteGroupEqual(a, b SiteGroupRecord) bool {
	return a.SiteID == b.SiteID &&
		a.GroupID == b.GroupID &&
		a.Name == b.Name &&
		a.Platform == b.Platform &&
		a.RateMicros == b.RateMicros &&
		a.Status == b.Status &&
		a.IsPrivate == b.IsPrivate
}

func siteAccountGroupEqual(a, b SiteAccountGroupRecord) bool {
	return a.SiteID == b.SiteID &&
		a.AccountID == b.AccountID &&
		a.GroupID == b.GroupID &&
		a.Priority == b.Priority
}

func usageHourEqual(a, b UsageHourRecord) bool {
	return a.SiteID == b.SiteID &&
		a.Hour == b.Hour &&
		a.GroupID == b.GroupID &&
		a.AccountID == b.AccountID &&
		a.Model == b.Model &&
		a.Requests == b.Requests &&
		a.InputTokens == b.InputTokens &&
		a.OutputTokens == b.OutputTokens &&
		a.CacheReadTokens == b.CacheReadTokens &&
		a.CacheWriteTokens == b.CacheWriteTokens &&
		a.StdMicros == b.StdMicros &&
		a.ActualMicros == b.ActualMicros &&
		a.AccountCostMicros == b.AccountCostMicros &&
		a.Sealed == b.Sealed
}

func usageKeyHourEqual(a, b UsageKeyHourRecord) bool {
	return a.SiteID == b.SiteID &&
		a.Hour == b.Hour &&
		a.KeyID == b.KeyID &&
		a.Model == b.Model &&
		a.Requests == b.Requests &&
		a.InputTokens == b.InputTokens &&
		a.OutputTokens == b.OutputTokens &&
		a.CacheReadTokens == b.CacheReadTokens &&
		a.CacheWriteTokens == b.CacheWriteTokens &&
		a.StdMicros == b.StdMicros &&
		a.ActualMicros == b.ActualMicros &&
		a.AccountCostMicros == b.AccountCostMicros &&
		a.Sealed == b.Sealed
}

func usageDayEqual(a, b UsageDayRecord) bool {
	return a.SiteID == b.SiteID &&
		a.Day == b.Day &&
		a.Dimension == b.Dimension &&
		a.RefID == b.RefID &&
		a.Model == b.Model &&
		a.Requests == b.Requests &&
		a.InputTokens == b.InputTokens &&
		a.OutputTokens == b.OutputTokens &&
		a.CacheReadTokens == b.CacheReadTokens &&
		a.CacheWriteTokens == b.CacheWriteTokens &&
		a.StdMicros == b.StdMicros &&
		a.ActualMicros == b.ActualMicros &&
		a.AccountCostMicros == b.AccountCostMicros
}

func supplierEqual(a, b SupplierRecord) bool {
	return a.Host == b.Host &&
		a.DisplayName == b.DisplayName &&
		a.Kind == b.Kind &&
		int64PtrEqual(a.MonthlyFeeMicros, b.MonthlyFeeMicros) &&
		intPtrEqual(a.BillingDay, b.BillingDay) &&
		a.Note == b.Note
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
