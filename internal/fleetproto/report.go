// Package fleetproto defines the strongly typed wire contract shared between
// site Gates and the multi-site center console.
package fleetproto

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
)

const (
	// ReportSchemaVersion is the current wire schema version for Gate reports.
	ReportSchemaVersion = 1

	// MicroScale represents 1.0 in micro-units (1e-6).
	// All monetary amounts (USD) and rate multipliers in reports are stored as
	// int64 values scaled by MicroScale to avoid floating-point drift.
	MicroScale int64 = 1_000_000

	// PaymentTopUsersLimit caps the number of top users per site per day surfaced
	// by the center payment dashboard.
	PaymentTopUsersLimit = 20

	// PaymentHourUsersLimit caps the number of distinct paying users carried in
	// one UTC hourly payment bucket so center daily Top N rollups stay accurate
	// while keeping heartbeat payloads strictly bounded.
	PaymentHourUsersLimit = 500

	// CollectorState values reported on SiteStatus.
	CollectorStateActive       = "active"
	CollectorStateUnconfigured = "unconfigured"
	CollectorStateIncompatible = "incompatible"
	CollectorStateError        = "error"
)

var (
	// ErrInvalidMicroFloat is returned when a floating-point value cannot be
	// safely converted to int64 micro-units.
	ErrInvalidMicroFloat = errors.New("fleetproto: invalid non-finite or out-of-range float")

	bigMicroScale = big.NewInt(MicroScale)
	bigHalfScale  = big.NewInt(MicroScale / 2)
)

// Report is the incremental payload produced by a site Gate collector.
// Raw usage_logs rows and plaintext API keys or upstream credentials never
// appear in this structure.
type Report struct {
	SchemaVersion     int                        `json:"schema_version"`
	GeneratedAt       time.Time                  `json:"generated_at"`
	FullSync          bool                       `json:"full_sync,omitempty"`
	Status            *SiteStatus                `json:"status,omitempty"`
	UsageBuckets      []UsageAccountHourBucket   `json:"usage_buckets,omitempty"`
	KeyUsageBuckets   []UsageKeyHourBucket       `json:"key_usage_buckets,omitempty"`
	Catalog           *CatalogDelta              `json:"catalog,omitempty"`
	RedeemActivations []RedeemActivationSnapshot `json:"redeem_activations,omitempty"`
	PromoUsages       []PromoUsageSnapshot       `json:"promo_usages,omitempty"`
	PaymentHours      []PaymentHourSnapshot      `json:"payment_hours,omitempty"`
	Cursor            *ReportCursor              `json:"cursor,omitempty"`
}

// HasChanges reports whether the report contains any state, usage, catalog,
// balance-source, or payment-summary updates to transmit or persist.
func (r Report) HasChanges() bool {
	if r.Status != nil || r.Cursor != nil || len(r.UsageBuckets) > 0 || len(r.KeyUsageBuckets) > 0 ||
		len(r.RedeemActivations) > 0 || len(r.PromoUsages) > 0 || len(r.PaymentHours) > 0 {
		return true
	}
	return r.Catalog != nil && r.Catalog.HasChanges()
}

// ValidateReport enforces schema version, size limits, and non-negative counters
// on incoming Gate reports at the transport boundary.
func ValidateReport(r *Report) error {
	if r == nil {
		return nil
	}
	if r.SchemaVersion != ReportSchemaVersion {
		return errors.New("unsupported report schema_version")
	}
	if r.GeneratedAt.IsZero() {
		return errors.New("report generated_at is required")
	}
	if len(r.UsageBuckets) > 50_000 || len(r.KeyUsageBuckets) > 50_000 {
		return errors.New("report usage buckets exceed limit")
	}
	for _, b := range r.UsageBuckets {
		if b.HourStart.IsZero() || b.GroupID < 0 || b.AccountID < 0 || b.Requests < 0 || b.InputTokens < 0 || b.OutputTokens < 0 || b.CacheReadTokens < 0 || b.CacheCreationTokens < 0 {
			return errors.New("invalid usage bucket")
		}
		if len(b.Model) > 160 {
			return errors.New("usage bucket model too long")
		}
	}
	for _, b := range r.KeyUsageBuckets {
		if b.HourStart.IsZero() || b.APIKeyID < 0 || b.Requests < 0 || b.InputTokens < 0 || b.OutputTokens < 0 || b.CacheReadTokens < 0 || b.CacheCreationTokens < 0 {
			return errors.New("invalid key usage bucket")
		}
		if len(b.Model) > 160 {
			return errors.New("key usage bucket model too long")
		}
	}
	if r.Catalog != nil {
		if len(r.Catalog.Users) > 10_000 || len(r.Catalog.APIKeys) > 10_000 || len(r.Catalog.Accounts) > 10_000 || len(r.Catalog.Groups) > 10_000 || len(r.Catalog.AccountGroups) > 50_000 {
			return errors.New("report catalog delta exceeds limit")
		}
		for _, u := range r.Catalog.Users {
			if u.ID <= 0 {
				return errors.New("invalid user snapshot id")
			}
		}
		for _, k := range r.Catalog.APIKeys {
			if k.ID <= 0 || k.UserID <= 0 {
				return errors.New("invalid api key snapshot id")
			}
			// Defense-in-depth: refuse any key snapshot that looks like it carries a raw secret.
			if len(k.Prefix) > 24 || len(k.Mask) > 48 {
				return errors.New("api key snapshot mask exceeds limit")
			}
		}
		for _, a := range r.Catalog.Accounts {
			if a.ID <= 0 {
				return errors.New("invalid account snapshot id")
			}
		}
		for _, g := range r.Catalog.Groups {
			if g.ID <= 0 {
				return errors.New("invalid group snapshot id")
			}
		}
	}
	if len(r.RedeemActivations) > 10_000 || len(r.PromoUsages) > 10_000 {
		return errors.New("report balance source delta exceeds limit")
	}
	for _, rc := range r.RedeemActivations {
		if rc.ID <= 0 || rc.UsedAt.IsZero() {
			return errors.New("invalid redeem activation snapshot")
		}
		if rc.Type != "balance" && rc.Type != "invitation" && rc.Type != "admin_balance" {
			return errors.New("invalid redeem activation type")
		}
		if rc.Status != "used" {
			return errors.New("invalid redeem activation status")
		}
		if len(rc.Notes) > 255 {
			return errors.New("redeem activation notes too long")
		}
	}
	for _, pu := range r.PromoUsages {
		if pu.ID <= 0 || pu.PromoCodeID <= 0 || pu.UserID <= 0 || pu.UsedAt.IsZero() {
			return errors.New("invalid promo usage snapshot")
		}
		if pu.BonusAmountMicros < 0 {
			return errors.New("invalid promo usage bonus_amount_micros")
		}
	}
	if r.Status != nil {
		if !validCollectorState(r.Status.CollectorState) {
			return errors.New("invalid collector_state")
		}
		if len(r.Status.RejectReason) > 1000 {
			return errors.New("status reject_reason too long")
		}
	}
	if len(r.PaymentHours) > 2000 {
		return errors.New("report payment_hours exceeds limit")
	}
	for _, ph := range r.PaymentHours {
		if ph.HourStart.IsZero() || !ph.HourStart.UTC().Truncate(time.Hour).Equal(ph.HourStart.UTC()) {
			return errors.New("invalid payment hour_start")
		}
		if ph.OrderCount < 0 || ph.AmountMicros < 0 || ph.BonusAmountMicros < 0 || ph.PayAmountMicros < 0 || ph.RefundAmountMicros < 0 {
			return errors.New("invalid negative payment hour aggregate")
		}
		if len(ph.PaymentMethods) > 64 {
			return errors.New("payment hour methods exceed limit")
		}
		for _, m := range ph.PaymentMethods {
			if len(m.Type) > 64 || m.Count < 0 || m.AmountMicros < 0 || m.BonusAmountMicros < 0 || m.PayAmountMicros < 0 {
				return errors.New("invalid payment hour method stat")
			}
		}
		if len(ph.Users) > PaymentHourUsersLimit {
			return errors.New("payment hour users exceed limit")
		}
		for _, u := range ph.Users {
			if u.UserID <= 0 || u.Count < 0 || u.AmountMicros < 0 {
				return errors.New("invalid payment hour user stat")
			}
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return errors.New("invalid report encoding")
	}
	if len(raw) > MaxHeartbeatBytes {
		return errors.New("heartbeat report exceeds size limit")
	}
	return nil
}

// SiteStatus describes the official Sub2API instance observed by the Gate.
type SiteStatus struct {
	OfficialVersion       string    `json:"official_version"`
	OfficialVersionSource string    `json:"official_version_source,omitempty"`
	MinSupportedVersion   string    `json:"min_supported_version"`
	Compatible            bool      `json:"compatible"`
	RejectReason          string    `json:"reject_reason,omitempty"`
	CollectorState        string    `json:"collector_state,omitempty"`
	DeployMode            string    `json:"deploy_mode,omitempty"`
	Health                string    `json:"health"`
	ObservedAt            time.Time `json:"observed_at"`
}

func validCollectorState(s string) bool {
	switch s {
	case "", CollectorStateActive, CollectorStateUnconfigured, CollectorStateIncompatible, CollectorStateError:
		return true
	default:
		return false
	}
}

// UsageAccountHourBucket aggregates usage_logs by (hour, group, account, model).
// Monetary fields are int64 micro-USD (1e-6 USD).
type UsageAccountHourBucket struct {
	HourStart           time.Time `json:"hour_start"`
	GroupID             int64     `json:"group_id"`
	AccountID           int64     `json:"account_id"`
	Model               string    `json:"model"`
	Requests            int64     `json:"requests"`
	InputTokens         int64     `json:"input_tokens"`
	OutputTokens        int64     `json:"output_tokens"`
	CacheReadTokens     int64     `json:"cache_read_tokens"`
	CacheCreationTokens int64     `json:"cache_creation_tokens"`
	TotalCostMicros     int64     `json:"total_cost_micros"`
	ActualCostMicros    int64     `json:"actual_cost_micros"`
	AccountCostMicros   int64     `json:"account_cost_micros"`
	Sealed              bool      `json:"sealed,omitempty"`
}

// UsageKeyHourBucket aggregates usage_logs by (hour, api_key, model).
// Monetary fields are int64 micro-USD (1e-6 USD).
type UsageKeyHourBucket struct {
	HourStart           time.Time `json:"hour_start"`
	APIKeyID            int64     `json:"api_key_id"`
	UserID              int64     `json:"user_id"`
	GroupID             int64     `json:"group_id"`
	Model               string    `json:"model"`
	Requests            int64     `json:"requests"`
	InputTokens         int64     `json:"input_tokens"`
	OutputTokens        int64     `json:"output_tokens"`
	CacheReadTokens     int64     `json:"cache_read_tokens"`
	CacheCreationTokens int64     `json:"cache_creation_tokens"`
	TotalCostMicros     int64     `json:"total_cost_micros"`
	ActualCostMicros    int64     `json:"actual_cost_micros"`
	AccountCostMicros   int64     `json:"account_cost_micros"`
	Sealed              bool      `json:"sealed,omitempty"`
}

// CatalogDelta carries incremental directory snapshots ordered by (updated_at, id).
type CatalogDelta struct {
	Users         []UserSnapshot         `json:"users,omitempty"`
	APIKeys       []APIKeySnapshot       `json:"api_keys,omitempty"`
	Accounts      []AccountSnapshot      `json:"accounts,omitempty"`
	Groups        []GroupSnapshot        `json:"groups,omitempty"`
	AccountGroups []AccountGroupSnapshot `json:"account_groups,omitempty"`
}

// HasChanges reports whether any catalog collection contains entries.
func (c CatalogDelta) HasChanges() bool {
	return len(c.Users) > 0 ||
		len(c.APIKeys) > 0 ||
		len(c.Accounts) > 0 ||
		len(c.Groups) > 0 ||
		len(c.AccountGroups) > 0
}

// UserSnapshot is a sanitized snapshot of an official users row.
// Password hashes, TOTP secrets, and auth tokens are never included.
type UserSnapshot struct {
	ID                  int64      `json:"id"`
	Email               string     `json:"email"`
	Username            string     `json:"username"`
	Role                string     `json:"role"`
	Status              string     `json:"status"`
	BalanceMicros       int64      `json:"balance_micros"`
	FrozenBalanceMicros int64      `json:"frozen_balance_micros"`
	TotalRechargedMicro int64      `json:"total_recharged_micros"`
	Concurrency         int        `json:"concurrency"`
	RPMLimit            int        `json:"rpm_limit"`
	UpdatedAt           time.Time  `json:"updated_at"`
	DeletedAt           *time.Time `json:"deleted_at,omitempty"`
}

// APIKeySnapshot is a sanitized snapshot of an official api_keys row.
// By design it contains only Prefix and Mask; plaintext keys are forbidden.
type APIKeySnapshot struct {
	ID              int64      `json:"id"`
	UserID          int64      `json:"user_id"`
	GroupID         *int64     `json:"group_id,omitempty"`
	Name            string     `json:"name"`
	Prefix          string     `json:"prefix"`
	Mask            string     `json:"mask"`
	Status          string     `json:"status"`
	QuotaMicros     int64      `json:"quota_micros"`
	QuotaUsedMicros int64      `json:"quota_used_micros"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at,omitempty"`
}

// AccountGroupPriority records an account's priority inside a specific group.
type AccountGroupPriority struct {
	GroupID  int64 `json:"group_id"`
	Priority int   `json:"priority"`
}

// AccountSnapshot is a sanitized snapshot of an official accounts row.
// Upstream credentials and raw extra maps never leave the site host.
type AccountSnapshot struct {
	ID                                   int64                  `json:"id"`
	Name                                 string                 `json:"name"`
	Platform                             string                 `json:"platform"`
	Type                                 string                 `json:"type"`
	Status                               string                 `json:"status"`
	Schedulable                          bool                   `json:"schedulable"`
	Priority                             int                    `json:"priority"`
	Concurrency                          int                    `json:"concurrency"`
	RateMultiplierMicros                 int64                  `json:"rate_multiplier_micros"`
	UpstreamProbeStatus                  string                 `json:"upstream_probe_status,omitempty"`
	UpstreamRateMultiplierMicros         *int64                 `json:"upstream_rate_multiplier_micros,omitempty"`
	UpstreamEffectiveRateMultiplierMicro *int64                 `json:"upstream_effective_rate_multiplier_micros,omitempty"`
	UpstreamSyncedRateMultiplierMicros   *int64                 `json:"upstream_synced_rate_multiplier_micros,omitempty"`
	UpstreamRateSyncEnabled              bool                   `json:"upstream_rate_sync_enabled"`
	UpstreamProbeReceivedAt              *time.Time             `json:"upstream_probe_received_at,omitempty"`
	GroupIDs                             []int64                `json:"group_ids,omitempty"`
	GroupPriorities                      []AccountGroupPriority `json:"group_priorities,omitempty"`
	LastUsedAt                           *time.Time             `json:"last_used_at,omitempty"`
	ExpiresAt                            *time.Time             `json:"expires_at,omitempty"`
	UpdatedAt                            time.Time              `json:"updated_at"`
	DeletedAt                            *time.Time             `json:"deleted_at,omitempty"`
}

// GroupSnapshot is a sanitized snapshot of an official groups row.
type GroupSnapshot struct {
	ID                       int64      `json:"id"`
	Name                     string     `json:"name"`
	Platform                 string     `json:"platform"`
	Status                   string     `json:"status"`
	IsExclusive              bool       `json:"is_exclusive"`
	RateMultiplierMicros     int64      `json:"rate_multiplier_micros"`
	PeakRateEnabled          bool       `json:"peak_rate_enabled"`
	PeakStart                string     `json:"peak_start,omitempty"`
	PeakEnd                  string     `json:"peak_end,omitempty"`
	PeakRateMultiplierMicros int64      `json:"peak_rate_multiplier_micros"`
	UpdatedAt                time.Time  `json:"updated_at"`
	DeletedAt                *time.Time `json:"deleted_at,omitempty"`
}

// AccountGroupSnapshot represents a row in official account_groups.
type AccountGroupSnapshot struct {
	AccountID int64     `json:"account_id"`
	GroupID   int64     `json:"group_id"`
	Priority  int       `json:"priority"`
	CreatedAt time.Time `json:"created_at"`
}

// RedeemActivationSnapshot captures a used official redeem_codes row for
// balance, invitation, or admin_balance types. Plaintext codes never leave the site.
type RedeemActivationSnapshot struct {
	ID          int64     `json:"id"`
	Type        string    `json:"type"`
	ValueMicros int64     `json:"value_micros"`
	Status      string    `json:"status"`
	UsedBy      *int64    `json:"used_by,omitempty"`
	UsedAt      time.Time `json:"used_at"`
	CreatedAt   time.Time `json:"created_at"`
	Notes       string    `json:"notes,omitempty"`
}

// PromoUsageSnapshot captures a single official promo_code_usages bonus grant.
type PromoUsageSnapshot struct {
	ID                int64     `json:"id"`
	PromoCodeID       int64     `json:"promo_code_id"`
	UserID            int64     `json:"user_id"`
	BonusAmountMicros int64     `json:"bonus_amount_micros"`
	UsedAt            time.Time `json:"used_at"`
}

// PaymentMethodHourSnapshot aggregates successful payment orders by method for one UTC hour.
type PaymentMethodHourSnapshot struct {
	Type              string `json:"type"`
	AmountMicros      int64  `json:"amount_micros"`
	BonusAmountMicros int64  `json:"bonus_amount_micros"`
	PayAmountMicros   int64  `json:"pay_amount_micros"`
	Count             int64  `json:"count"`
}

// PaymentUserHourSnapshot aggregates successful payment orders for one paying user in one UTC hour.
type PaymentUserHourSnapshot struct {
	UserID       int64 `json:"user_id"`
	AmountMicros int64 `json:"amount_micros"`
	Count        int64 `json:"count"`
}

// PaymentHourSnapshot carries one UTC hour's complete credited-amount rollup for a site.
// Center aggregates UTC hours into local calendar days using its configured timezone.
// Raw payment_orders rows never leave the site host.
type PaymentHourSnapshot struct {
	HourStart          time.Time                   `json:"hour_start"`
	AmountMicros       int64                       `json:"amount_micros"`
	BonusAmountMicros  int64                       `json:"bonus_amount_micros"`
	PayAmountMicros    int64                       `json:"pay_amount_micros"`
	RefundAmountMicros int64                       `json:"refund_amount_micros"`
	OrderCount         int64                       `json:"order_count"`
	PaymentMethods     []PaymentMethodHourSnapshot `json:"payment_methods,omitempty"`
	Users              []PaymentUserHourSnapshot   `json:"users,omitempty"`
}

// ReportCursor stores strictly monotonic incremental cursors persisted locally
// on the Gate host. Catalog entities and payment orders use (updated_at, id) to
// break timestamp ties; redeem activations and promo usages use (used_at, id).
type ReportCursor struct {
	UsageLogID        int64     `json:"usage_log_id"`
	UsersUpdatedAt    time.Time `json:"users_updated_at,omitempty"`
	UsersID           int64     `json:"users_id,omitempty"`
	UsersReady        bool      `json:"users_ready,omitempty"`
	APIKeysUpdatedAt  time.Time `json:"api_keys_updated_at,omitempty"`
	APIKeysID         int64     `json:"api_keys_id,omitempty"`
	APIKeysReady      bool      `json:"api_keys_ready,omitempty"`
	AccountsUpdatedAt time.Time `json:"accounts_updated_at,omitempty"`
	AccountsID        int64     `json:"accounts_id,omitempty"`
	AccountsReady     bool      `json:"accounts_ready,omitempty"`
	GroupsUpdatedAt   time.Time `json:"groups_updated_at,omitempty"`
	GroupsID          int64     `json:"groups_id,omitempty"`
	GroupsReady       bool      `json:"groups_ready,omitempty"`
	RedeemUsedAt      time.Time `json:"redeem_used_at,omitempty"`
	RedeemID          int64     `json:"redeem_id,omitempty"`
	PromoUsedAt       time.Time `json:"promo_used_at,omitempty"`
	PromoID           int64     `json:"promo_id,omitempty"`
	PaymentUpdatedAt  time.Time `json:"payment_updated_at,omitempty"`
	PaymentID         int64     `json:"payment_id,omitempty"`
}

// AccountCostMicros computes the official Sub2API account cost formula:
//
//	COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)
//
// All inputs and the output are int64 values scaled by MicroScale (1e-6).
// An explicit zero multiplier yields 0; a nil multiplier defaults to 1.0 (MicroScale).
// Uses arbitrary-precision integer arithmetic to prevent overflow on large values
// and rounds half away from zero.
func AccountCostMicros(totalCostMicros int64, accountStatsCostMicros *int64, accountRateMultiplierMicros *int64) int64 {
	base := totalCostMicros
	if accountStatsCostMicros != nil {
		base = *accountStatsCostMicros
	}
	mult := MicroScale
	if accountRateMultiplierMicros != nil {
		mult = *accountRateMultiplierMicros
	}
	if base == 0 || mult == 0 {
		return 0
	}
	if mult == MicroScale {
		return base
	}

	prod := new(big.Int).Mul(big.NewInt(base), big.NewInt(mult))
	neg := prod.Sign() < 0
	if neg {
		prod.Neg(prod)
	}
	prod.Add(prod, bigHalfScale)
	quot := new(big.Int).Quo(prod, bigMicroScale)
	if neg {
		quot.Neg(quot)
	}
	if !quot.IsInt64() {
		if neg {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return quot.Int64()
}

// FloatToMicros converts a decimal value read at the database boundary into
// int64 micro-units (1e-6). Non-finite or out-of-range values fail closed.
func FloatToMicros(v float64) (int64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, ErrInvalidMicroFloat
	}
	scaled := math.Round(v * float64(MicroScale))
	if scaled >= float64(math.MaxInt64) || scaled <= float64(math.MinInt64) {
		return 0, ErrInvalidMicroFloat
	}
	return int64(scaled), nil
}

// FloatToMicrosOrZero converts a decimal value to int64 micro-units, returning 0
// when the value is non-finite or out of range.
func FloatToMicrosOrZero(v float64) int64 {
	out, err := FloatToMicros(v)
	if err != nil {
		return 0
	}
	return out
}

// MicrosToDecimalNumber formats an int64 micro-unit value as an exact decimal
// json.Number without using floating-point arithmetic.
func MicrosToDecimalNumber(v int64) json.Number {
	neg := v < 0
	abs := uint64(v)
	if neg {
		abs = uint64(^v) + 1
	}
	scale := uint64(MicroScale)
	whole := abs / scale
	frac := abs % scale
	var b strings.Builder
	b.Grow(24)
	if neg {
		b.WriteByte('-')
	}
	b.WriteString(strconv.FormatUint(whole, 10))
	if frac == 0 {
		return json.Number(b.String())
	}
	fracBuf := strconv.FormatUint(frac, 10)
	b.WriteByte('.')
	for i := len(fracBuf); i < 6; i++ {
		b.WriteByte('0')
	}
	b.WriteString(strings.TrimRight(fracBuf, "0"))
	return json.Number(b.String())
}

// MaskAPIKey returns a short display prefix and a redacted mask for an API key.
// It never returns the plaintext key regardless of input length.
func MaskAPIKey(raw string) (prefix, mask string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "****"
	}
	runes := []rune(trimmed)
	n := len(runes)
	if n <= 6 {
		return "", "****"
	}
	if n <= 12 {
		p := string(runes[:2])
		return p, p + "****" + string(runes[n-2:])
	}
	prefixLen := 7
	if strings.HasPrefix(trimmed, "sk-") && n >= 16 {
		prefixLen = 8
	}
	if prefixLen >= n-4 {
		prefixLen = n - 5
	}
	if prefixLen < 2 {
		prefixLen = 2
	}
	p := string(runes[:prefixLen])
	suffix := string(runes[n-4:])
	return p, p + "..." + suffix
}
