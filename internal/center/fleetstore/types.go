// Package fleetstore provides Ent-backed persistence and pure aggregation
// helpers for multi-site catalog snapshots, usage rollups, and profit metrics.
package fleetstore

import (
	"context"
	"errors"
	"time"
)

const (
	// DefaultHourRetentionDays is the retention window for hourly usage buckets.
	DefaultHourRetentionDays = 95
	// DefaultPurgeBatchSize caps the number of rows deleted per purge batch.
	DefaultPurgeBatchSize = 500
	// DefaultMaxPurgeBatches caps the number of batches processed in one purge pass.
	DefaultMaxPurgeBatches = 20
	// DefaultLookupChunk bounds the number of keys queried per chunked lookup.
	DefaultLookupChunk = 500
	// DefaultTimezone is the fallback local timezone for daily usage rollups.
	DefaultTimezone = "Asia/Shanghai"
	// MicroScale represents 1.0 in integer micro-units (1e-6).
	MicroScale int64 = 1_000_000
	// SecondsPerHour is the number of seconds in one UTC hour bucket.
	SecondsPerHour int64 = 3600
	// SecondsPerDay is the number of seconds in a nominal 24-hour retention day.
	SecondsPerDay int64 = 86400
)

const (
	// PurposeUser attributes key revenue to normal end users.
	PurposeUser = "user"
	// PurposeDownstream attributes key revenue to downstream resellers.
	PurposeDownstream = "downstream"
	// PurposeSelf marks internal self-use keys excluded from revenue.
	PurposeSelf = "self"

	// DimensionAccount identifies per-account daily usage rows.
	DimensionAccount = "account"
	// DimensionKey identifies per-key daily usage rows.
	DimensionKey = "key"

	// SupplierKindRelay identifies third-party relay suppliers.
	SupplierKindRelay = "relay"
	// SupplierKindOfficial identifies official subscription suppliers.
	SupplierKindOfficial = "official"
)

var (
	// ErrInvalidInput indicates a caller supplied an invalid identifier, range, or enum value.
	ErrInvalidInput = errors.New("fleetstore: invalid input")
	// ErrNotFound indicates the requested record does not exist.
	ErrNotFound = errors.New("fleetstore: not found")
)

// SiteUserRecord represents a sanitized site user directory snapshot.
type SiteUserRecord struct {
	SiteID        int64
	UserID        int64
	Email         string
	Username      string
	Role          string
	BalanceMicros int64
	Status        string
	Concurrency   int
	SiteUpdatedAt int64
	Deleted       bool
	UpdatedAt     int64
}

// SiteAPIKeyRecord represents a sanitized site API key directory snapshot.
// Plaintext keys are forbidden; only prefix and mask are persisted.
type SiteAPIKeyRecord struct {
	SiteID          int64
	KeyID           int64
	UserID          int64
	Name            string
	Prefix          string
	Mask            string
	GroupID         *int64
	Status          string
	QuotaMicros     int64
	QuotaUsedMicros int64
	ExpiresAt       *int64
	UpdatedAt       int64
}

// KeyPurposeRecord represents the operator-assigned revenue attribution for a key.
type KeyPurposeRecord struct {
	SiteID         int64
	KeyID          int64
	Purpose        string
	DownstreamName string
	UpdatedAt      int64
}

// SiteAccountRecord represents a sanitized upstream account snapshot for a site.
type SiteAccountRecord struct {
	SiteID             int64
	AccountID          int64
	Name               string
	Platform           string
	AccountType        string
	Official           bool
	Status             string
	Schedulable        bool
	Priority           int
	Concurrency        int
	RateMicros         int64
	UpstreamRateMicros *int64
	RateSyncEnabled    bool
	UpstreamHost       *string
	SiteUpdatedAt      int64
	UpdatedAt          int64
}

// SiteGroupRecord represents a site group snapshot.
type SiteGroupRecord struct {
	SiteID     int64
	GroupID    int64
	Name       string
	Platform   string
	RateMicros int64
	Status     string
	IsPrivate  bool
	UpdatedAt  int64
}

// SiteAccountGroupRecord represents a site account-to-group membership snapshot.
type SiteAccountGroupRecord struct {
	SiteID    int64
	AccountID int64
	GroupID   int64
	Priority  int
	UpdatedAt int64
}

// UsageHourRecord represents a (site_id, hour, group_id, account_id, model) bucket.
type UsageHourRecord struct {
	SiteID            int64
	Hour              int64
	GroupID           int64
	AccountID         int64
	Model             string
	Requests          int64
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheWriteTokens  int64
	StdMicros         int64
	ActualMicros      int64
	AccountCostMicros int64
	Sealed            bool
	UpdatedAt         int64
}

// UsageKeyHourRecord represents a (site_id, hour, key_id, model) bucket.
type UsageKeyHourRecord struct {
	SiteID            int64
	Hour              int64
	KeyID             int64
	Model             string
	Requests          int64
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheWriteTokens  int64
	StdMicros         int64
	ActualMicros      int64
	AccountCostMicros int64
	Sealed            bool
	UpdatedAt         int64
}

// UsageDayRecord represents a (site_id, day, dimension, ref_id, model) rollup row.
type UsageDayRecord struct {
	SiteID            int64
	Day               string
	Dimension         string
	RefID             int64
	Model             string
	Requests          int64
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheWriteTokens  int64
	StdMicros         int64
	ActualMicros      int64
	AccountCostMicros int64
	UpdatedAt         int64
}

// SupplierRecord represents a cross-site upstream supplier profile keyed by host.
type SupplierRecord struct {
	Host             string
	DisplayName      string
	Kind             string
	MonthlyFeeMicros *int64
	BillingDay       *int
	Note             string
	UpdatedAt        int64
}

// KeyRef uniquely identifies an API key across sites.
type KeyRef struct {
	SiteID int64
	KeyID  int64
}

// KeyUsageRow is the minimal projection used for KeyPurpose-attributed profit aggregation.
type KeyUsageRow struct {
	SiteID            int64
	KeyID             int64
	Requests          int64
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheWriteTokens  int64
	StdMicros         int64
	ActualMicros      int64
	AccountCostMicros int64
}

// UpsertResult reports how many rows were inserted, modified, or skipped as unchanged.
type UpsertResult struct {
	Inserted  int
	Updated   int
	Unchanged int
}

// PurgeResult summarizes one bounded hourly-bucket retention cleanup pass.
type PurgeResult struct {
	UsageHoursDeleted    int
	UsageKeyHoursDeleted int
	Batches              int
	Truncated            bool
}

// HourRangeQuery filters hourly usage buckets by site scope and [StartHour, EndHour).
// A nil SiteIDs means all sites; a non-nil empty SiteIDs matches no sites.
type HourRangeQuery struct {
	SiteIDs         []int64
	StartHour       int64
	EndHour         int64
	IncludeSelfCost bool
}

// DayRangeQuery filters daily usage rollups by site scope and [StartDay, EndDay].
// A nil SiteIDs means all sites; a non-nil empty SiteIDs matches no sites.
type DayRangeQuery struct {
	SiteIDs         []int64
	StartDay        string
	EndDay          string
	IncludeSelfCost bool
}

// ProfitSummary holds exact int64 micro-unit revenue, cost, and profit totals.
type ProfitSummary struct {
	UsersMicros       int64
	DownstreamMicros  int64
	SelfMicros        int64
	RevenueMicros     int64
	CostMicros        int64
	SelfCostMicros    int64
	TotalCostMicros   int64
	ProfitMicros      int64
	Requests          int64
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheWriteTokens  int64
	StdMicros         int64
	IncludeSelfCost   bool
}

// Store defines the persistence contract for center catalog snapshots, usage
// rollups, retention pruning, and profit queries.
type Store interface {
	UpsertSiteUsers(ctx context.Context, siteID int64, items []SiteUserRecord, nowUnix int64) (UpsertResult, error)
	UpsertSiteAPIKeys(ctx context.Context, siteID int64, items []SiteAPIKeyRecord, nowUnix int64) (UpsertResult, error)
	UpsertSiteAccounts(ctx context.Context, siteID int64, items []SiteAccountRecord, nowUnix int64) (UpsertResult, error)
	UpsertSiteGroups(ctx context.Context, siteID int64, items []SiteGroupRecord, nowUnix int64) (UpsertResult, error)
	UpsertSiteAccountGroups(ctx context.Context, siteID int64, items []SiteAccountGroupRecord, nowUnix int64) (UpsertResult, error)

	UpsertKeyPurpose(ctx context.Context, item KeyPurposeRecord, nowUnix int64) (UpsertResult, error)
	ListKeyPurposes(ctx context.Context, siteIDs []int64) (map[KeyRef]string, error)

	UpsertSupplier(ctx context.Context, item SupplierRecord, nowUnix int64) (UpsertResult, error)
	GetSupplier(ctx context.Context, host string) (*SupplierRecord, error)

	UpsertUsageHours(ctx context.Context, siteID int64, items []UsageHourRecord, nowUnix int64) (UpsertResult, error)
	UpsertUsageKeyHours(ctx context.Context, siteID int64, items []UsageKeyHourRecord, nowUnix int64) (UpsertResult, error)
	RollupDayFromHours(ctx context.Context, siteID int64, day string, loc *time.Location, nowUnix int64) (UpsertResult, error)
	PurgeExpiredHours(ctx context.Context, nowUnix int64, retentionDays int, batchSize int, maxBatches int) (PurgeResult, error)

	AggregateProfitByHour(ctx context.Context, q HourRangeQuery) (ProfitSummary, error)
	AggregateProfitByDay(ctx context.Context, q DayRangeQuery) (ProfitSummary, error)
}
