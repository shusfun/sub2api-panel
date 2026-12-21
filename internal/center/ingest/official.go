package ingest

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
)

var officialPlatforms = map[string]bool{
	"anthropic": true,
	"claude":    true,
	"openai":    true,
	"codex":     true,
	"gemini":    true,
	"google":    true,
}

// IsOfficialAccount classifies whether a site account represents a direct
// official subscription rather than a third-party relay endpoint.
func IsOfficialAccount(platform, accountType string) bool {
	t := strings.TrimSpace(strings.ToLower(accountType))
	if t != "oauth" && t != "setup-token" {
		return false
	}
	p := strings.TrimSpace(strings.ToLower(platform))
	return p == "" || officialPlatforms[p]
}

// affectedLocalDays maps UTC hour bucket timestamps to sorted unique local
// calendar day strings (YYYY-MM-DD) in loc. Checking both the start and final
// minute of each UTC hour keeps non-integer-hour time zones accurate.
func affectedLocalDays(hours []int64, loc *time.Location) []string {
	if len(hours) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(hours))
	for _, h := range hours {
		if h <= 0 {
			continue
		}
		start := time.Unix(h, 0).UTC().In(loc)
		seen[start.Format("2006-01-02")] = struct{}{}
		end := time.Unix(h+3599, 0).UTC().In(loc)
		seen[end.Format("2006-01-02")] = struct{}{}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func cloneInt64Ptr(p *int64) *int64 {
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

func unixPtr(t *time.Time) *int64 {
	if t == nil || t.IsZero() {
		return nil
	}
	v := t.UTC().Unix()
	return &v
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UTC().Unix()
}

// mergeUsageAccountBuckets sums any duplicate (hour, group_id, account_id, model)
// entries in a report payload so fleetstore upserts never silently overwrite totals.
func mergeUsageAccountBuckets(siteID int64, buckets []fleetproto.UsageAccountHourBucket) ([]fleetstore.UsageHourRecord, []int64, error) {
	type k struct {
		hour      int64
		groupID   int64
		accountID int64
		model     string
	}
	merged := make(map[k]int, len(buckets))
	rows := make([]fleetstore.UsageHourRecord, 0, len(buckets))
	hours := make([]int64, 0, len(buckets))
	for _, b := range buckets {
		if b.HourStart.IsZero() {
			return nil, nil, fmt.Errorf("%w: usage bucket hour_start is required", fleetstore.ErrInvalidInput)
		}
		h := fleetstore.TruncateUTCHour(b.HourStart)
		model := strings.TrimSpace(b.Model)
		groupID := b.GroupID
		if groupID < 0 {
			groupID = 0
		}
		accountID := b.AccountID
		if accountID < 0 {
			accountID = 0
		}
		key := k{hour: h, groupID: groupID, accountID: accountID, model: model}
		if idx, exists := merged[key]; exists {
			rows[idx].Requests += b.Requests
			rows[idx].InputTokens += b.InputTokens
			rows[idx].OutputTokens += b.OutputTokens
			rows[idx].CacheReadTokens += b.CacheReadTokens
			rows[idx].CacheWriteTokens += b.CacheCreationTokens
			rows[idx].StdMicros += b.TotalCostMicros
			rows[idx].ActualMicros += b.ActualCostMicros
			rows[idx].AccountCostMicros += b.AccountCostMicros
			rows[idx].Sealed = rows[idx].Sealed && b.Sealed
			continue
		}
		merged[key] = len(rows)
		rows = append(rows, fleetstore.UsageHourRecord{
			SiteID:            siteID,
			Hour:              h,
			GroupID:           groupID,
			AccountID:         accountID,
			Model:             model,
			Requests:          b.Requests,
			InputTokens:       b.InputTokens,
			OutputTokens:      b.OutputTokens,
			CacheReadTokens:   b.CacheReadTokens,
			CacheWriteTokens:  b.CacheCreationTokens,
			StdMicros:         b.TotalCostMicros,
			ActualMicros:      b.ActualCostMicros,
			AccountCostMicros: b.AccountCostMicros,
			Sealed:            b.Sealed,
		})
		hours = append(hours, h)
	}
	return rows, hours, nil
}

// mergeUsageKeyBuckets sums any duplicate (hour, key_id, model) entries in a
// report payload so fleetstore upserts never silently overwrite totals.
func mergeUsageKeyBuckets(siteID int64, buckets []fleetproto.UsageKeyHourBucket) ([]fleetstore.UsageKeyHourRecord, []int64, error) {
	type k struct {
		hour  int64
		keyID int64
		model string
	}
	merged := make(map[k]int, len(buckets))
	rows := make([]fleetstore.UsageKeyHourRecord, 0, len(buckets))
	hours := make([]int64, 0, len(buckets))
	for _, b := range buckets {
		if b.HourStart.IsZero() {
			return nil, nil, fmt.Errorf("%w: key usage bucket hour_start is required", fleetstore.ErrInvalidInput)
		}
		h := fleetstore.TruncateUTCHour(b.HourStart)
		model := strings.TrimSpace(b.Model)
		keyID := b.APIKeyID
		if keyID < 0 {
			keyID = 0
		}
		key := k{hour: h, keyID: keyID, model: model}
		if idx, exists := merged[key]; exists {
			rows[idx].Requests += b.Requests
			rows[idx].InputTokens += b.InputTokens
			rows[idx].OutputTokens += b.OutputTokens
			rows[idx].CacheReadTokens += b.CacheReadTokens
			rows[idx].CacheWriteTokens += b.CacheCreationTokens
			rows[idx].StdMicros += b.TotalCostMicros
			rows[idx].ActualMicros += b.ActualCostMicros
			rows[idx].AccountCostMicros += b.AccountCostMicros
			rows[idx].Sealed = rows[idx].Sealed && b.Sealed
			continue
		}
		merged[key] = len(rows)
		rows = append(rows, fleetstore.UsageKeyHourRecord{
			SiteID:            siteID,
			Hour:              h,
			KeyID:             keyID,
			Model:             model,
			Requests:          b.Requests,
			InputTokens:       b.InputTokens,
			OutputTokens:      b.OutputTokens,
			CacheReadTokens:   b.CacheReadTokens,
			CacheWriteTokens:  b.CacheCreationTokens,
			StdMicros:         b.TotalCostMicros,
			ActualMicros:      b.ActualCostMicros,
			AccountCostMicros: b.AccountCostMicros,
			Sealed:            b.Sealed,
		})
		hours = append(hours, h)
	}
	return rows, hours, nil
}
