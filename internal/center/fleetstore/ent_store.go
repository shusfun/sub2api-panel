package fleetstore

import (
	"fmt"

	"sub2api-panel/ent"
)

// EntStore implements Store strictly via Ent queries with bounded chunked
// lookups and no-op suppression when business fields are unchanged.
type EntStore struct {
	db        *ent.Client
	chunkSize int
}

// NewEntStore constructs an Ent-backed fleetstore repository.
func NewEntStore(db *ent.Client) *EntStore {
	return &EntStore{
		db:        db,
		chunkSize: DefaultLookupChunk,
	}
}

func (s *EntStore) lookupChunk() int {
	if s.chunkSize <= 0 {
		return DefaultLookupChunk
	}
	return s.chunkSize
}

func requireSiteID(siteID int64) error {
	if siteID <= 0 {
		return fmt.Errorf("%w: site_id must be positive", ErrInvalidInput)
	}
	return nil
}

func requirePositiveID(name string, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w: %s must be positive", ErrInvalidInput, name)
	}
	return nil
}

func requireNonNegativeID(name string, id int64) error {
	if id < 0 {
		return fmt.Errorf("%w: %s must be non-negative", ErrInvalidInput, name)
	}
	return nil
}

func uniqueInt64s(in []int64) []int64 {
	seen := make(map[int64]struct{}, len(in))
	out := make([]int64, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func toSiteUserRecord(row *ent.SiteUser) SiteUserRecord {
	return SiteUserRecord{
		SiteID:        row.SiteID,
		UserID:        row.UserID,
		Email:         row.Email,
		Username:      row.Username,
		Role:          row.Role,
		BalanceMicros: row.BalanceMicros,
		Status:        row.Status,
		Concurrency:   row.Concurrency,
		SiteUpdatedAt: row.SiteUpdatedAt,
		Deleted:       row.Deleted,
		UpdatedAt:     row.UpdatedAt,
	}
}

func toSiteAPIKeyRecord(row *ent.SiteAPIKey) SiteAPIKeyRecord {
	return SiteAPIKeyRecord{
		SiteID:          row.SiteID,
		KeyID:           row.KeyID,
		UserID:          row.UserID,
		Name:            row.Name,
		Prefix:          row.Prefix,
		Mask:            row.Mask,
		GroupID:         cloneInt64Ptr(row.GroupID),
		Status:          row.Status,
		QuotaMicros:     row.QuotaMicros,
		QuotaUsedMicros: row.QuotaUsedMicros,
		ExpiresAt:       cloneInt64Ptr(row.ExpiresAt),
		UpdatedAt:       row.UpdatedAt,
	}
}

func toSiteAccountRecord(row *ent.SiteAccount) SiteAccountRecord {
	return SiteAccountRecord{
		SiteID:             row.SiteID,
		AccountID:          row.AccountID,
		Name:               row.Name,
		Platform:           row.Platform,
		AccountType:        row.AccountType,
		Official:           row.Official,
		Status:             row.Status,
		Schedulable:        row.Schedulable,
		Priority:           row.Priority,
		Concurrency:        row.Concurrency,
		RateMicros:         row.RateMicros,
		UpstreamRateMicros: cloneInt64Ptr(row.UpstreamRateMicros),
		RateSyncEnabled:    row.RateSyncEnabled,
		UpstreamHost:       cloneStringPtr(row.UpstreamHost),
		SiteUpdatedAt:      row.SiteUpdatedAt,
		UpdatedAt:          row.UpdatedAt,
	}
}

func toSiteGroupRecord(row *ent.SiteGroup) SiteGroupRecord {
	return SiteGroupRecord{
		SiteID:     row.SiteID,
		GroupID:    row.GroupID,
		Name:       row.Name,
		Platform:   row.Platform,
		RateMicros: row.RateMicros,
		Status:     row.Status,
		IsPrivate:  row.IsPrivate,
		UpdatedAt:  row.UpdatedAt,
	}
}

func toSiteAccountGroupRecord(row *ent.SiteAccountGroup) SiteAccountGroupRecord {
	return SiteAccountGroupRecord{
		SiteID:    row.SiteID,
		AccountID: row.AccountID,
		GroupID:   row.GroupID,
		Priority:  row.Priority,
		UpdatedAt: row.UpdatedAt,
	}
}

func toUsageHourRecord(row *ent.UsageHour) UsageHourRecord {
	return UsageHourRecord{
		SiteID:            row.SiteID,
		Hour:              row.Hour,
		GroupID:           row.GroupID,
		AccountID:         row.AccountID,
		Model:             row.Model,
		Requests:          row.Requests,
		InputTokens:       row.InputTokens,
		OutputTokens:      row.OutputTokens,
		CacheReadTokens:   row.CacheReadTokens,
		CacheWriteTokens:  row.CacheWriteTokens,
		StdMicros:         row.StdMicros,
		ActualMicros:      row.ActualMicros,
		AccountCostMicros: row.AccountCostMicros,
		Sealed:            row.Sealed,
		UpdatedAt:         row.UpdatedAt,
	}
}

func toUsageKeyHourRecord(row *ent.UsageKeyHour) UsageKeyHourRecord {
	return UsageKeyHourRecord{
		SiteID:            row.SiteID,
		Hour:              row.Hour,
		KeyID:             row.KeyID,
		Model:             row.Model,
		Requests:          row.Requests,
		InputTokens:       row.InputTokens,
		OutputTokens:      row.OutputTokens,
		CacheReadTokens:   row.CacheReadTokens,
		CacheWriteTokens:  row.CacheWriteTokens,
		StdMicros:         row.StdMicros,
		ActualMicros:      row.ActualMicros,
		AccountCostMicros: row.AccountCostMicros,
		Sealed:            row.Sealed,
		UpdatedAt:         row.UpdatedAt,
	}
}

func toUsageDayRecord(row *ent.UsageDay) UsageDayRecord {
	return UsageDayRecord{
		SiteID:            row.SiteID,
		Day:               row.Day,
		Dimension:         string(row.Dimension),
		RefID:             row.RefID,
		Model:             row.Model,
		Requests:          row.Requests,
		InputTokens:       row.InputTokens,
		OutputTokens:      row.OutputTokens,
		CacheReadTokens:   row.CacheReadTokens,
		CacheWriteTokens:  row.CacheWriteTokens,
		StdMicros:         row.StdMicros,
		ActualMicros:      row.ActualMicros,
		AccountCostMicros: row.AccountCostMicros,
		UpdatedAt:         row.UpdatedAt,
	}
}

func toSupplierRecord(row *ent.Supplier) *SupplierRecord {
	return &SupplierRecord{
		Host:             row.Host,
		DisplayName:      row.DisplayName,
		Kind:             string(row.Kind),
		MonthlyFeeMicros: cloneInt64Ptr(row.MonthlyFeeMicros),
		BillingDay:       cloneIntPtr(row.BillingDay),
		Note:             row.Note,
		UpdatedAt:        row.UpdatedAt,
	}
}
