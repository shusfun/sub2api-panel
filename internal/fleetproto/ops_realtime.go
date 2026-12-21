package fleetproto

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"time"
)

const (
	// OpsSampleEvery bounds Gate real-time ops sampling and re-transmission frequency.
	OpsSampleEvery = 10 * time.Second
	// OpsRefreshEvery keeps the center real-time cache warm even when metrics are steady.
	OpsRefreshEvery = 2 * time.Minute
	// MaxOpsSampleBytes caps a serialized OpsRealtimeSample attached to a heartbeat.
	MaxOpsSampleBytes = 64 << 10

	MaxOpsPlatforms = 64
	MaxOpsGroups    = 128
	MaxOpsAccounts  = 256
	MaxOpsUsers     = 128
)

// OpsRateSample captures QPS/TPS rates without raw request logs.
type OpsRateSample struct {
	Current float64 `json:"current"`
	Peak    float64 `json:"peak"`
	Avg     float64 `json:"avg"`
}

// OpsPlatformSample holds bounded per-platform concurrency & availability counters.
type OpsPlatformSample struct {
	Platform       string  `json:"platform"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
	TotalAccounts  int64   `json:"total_accounts"`
	AvailableCount int64   `json:"available_count"`
	RateLimitCount int64   `json:"rate_limit_count"`
	ErrorCount     int64   `json:"error_count"`
}

// OpsGroupSample holds bounded per-group concurrency & availability counters.
type OpsGroupSample struct {
	GroupID        int64   `json:"group_id"`
	GroupName      string  `json:"group_name"`
	Platform       string  `json:"platform"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
	TotalAccounts  int64   `json:"total_accounts"`
	AvailableCount int64   `json:"available_count"`
	RateLimitCount int64   `json:"rate_limit_count"`
	ErrorCount     int64   `json:"error_count"`
}

// OpsAccountSample holds bounded per-account runtime counters (no credentials or raw errors).
type OpsAccountSample struct {
	AccountID              int64   `json:"account_id"`
	AccountName            string  `json:"account_name"`
	Platform               string  `json:"platform"`
	GroupID                int64   `json:"group_id"`
	GroupName              string  `json:"group_name"`
	Status                 string  `json:"status"`
	CurrentInUse           int64   `json:"current_in_use"`
	MaxCapacity            int64   `json:"max_capacity"`
	LoadPercentage         float64 `json:"load_percentage"`
	WaitingInQueue         int64   `json:"waiting_in_queue"`
	IsAvailable            bool    `json:"is_available"`
	IsRateLimited          bool    `json:"is_rate_limited"`
	RateLimitResetAt       string  `json:"rate_limit_reset_at,omitempty"`
	RateLimitRemainingSec  int64   `json:"rate_limit_remaining_sec,omitempty"`
	IsOverloaded           bool    `json:"is_overloaded"`
	OverloadUntil          string  `json:"overload_until,omitempty"`
	OverloadRemainingSec   int64   `json:"overload_remaining_sec,omitempty"`
	TempUnschedulableUntil string  `json:"temp_unschedulable_until,omitempty"`
	HasError               bool    `json:"has_error"`
}

// OpsUserSample holds bounded per-user active concurrency counters.
type OpsUserSample struct {
	UserID         int64   `json:"user_id"`
	UserEmail      string  `json:"user_email"`
	Username       string  `json:"username"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
}

// OpsRealtimeSample carries ephemeral aggregate real-time ops telemetry from a site Gate.
// Raw request logs, error messages, and credentials must never be included.
type OpsRealtimeSample struct {
	ObservedAt time.Time `json:"observed_at"`
	Enabled    bool      `json:"enabled"`

	QPS OpsRateSample `json:"qps"`
	TPS OpsRateSample `json:"tps"`

	HealthScore        *float64 `json:"health_score,omitempty"`
	SuccessCount       int64    `json:"success_count,omitempty"`
	ErrorCountTotal    int64    `json:"error_count_total,omitempty"`
	BusinessLimited    int64    `json:"business_limited_count,omitempty"`
	ErrorCountSLA      int64    `json:"error_count_sla,omitempty"`
	RequestCountTotal  int64    `json:"request_count_total,omitempty"`
	RequestCountSLA    int64    `json:"request_count_sla,omitempty"`
	TokenConsumed      int64    `json:"token_consumed,omitempty"`
	SLA                float64  `json:"sla,omitempty"`
	ErrorRate          float64  `json:"error_rate,omitempty"`
	UpstreamErrorRate  float64  `json:"upstream_error_rate,omitempty"`
	UpstreamExcl429529 int64    `json:"upstream_error_count_excl_429_529,omitempty"`
	Upstream429Count   int64    `json:"upstream_429_count,omitempty"`
	Upstream529Count   int64    `json:"upstream_529_count,omitempty"`

	DurationP50MS *float64 `json:"duration_p50_ms,omitempty"`
	DurationP90MS *float64 `json:"duration_p90_ms,omitempty"`
	DurationP95MS *float64 `json:"duration_p95_ms,omitempty"`
	DurationP99MS *float64 `json:"duration_p99_ms,omitempty"`
	DurationAvgMS *float64 `json:"duration_avg_ms,omitempty"`
	DurationMaxMS *float64 `json:"duration_max_ms,omitempty"`
	TTFTP50MS     *float64 `json:"ttft_p50_ms,omitempty"`
	TTFTP90MS     *float64 `json:"ttft_p90_ms,omitempty"`
	TTFTP95MS     *float64 `json:"ttft_p95_ms,omitempty"`
	TTFTP99MS     *float64 `json:"ttft_p99_ms,omitempty"`
	TTFTAvgMS     *float64 `json:"ttft_avg_ms,omitempty"`
	TTFTMaxMS     *float64 `json:"ttft_max_ms,omitempty"`

	CPUUsagePercent    *float64 `json:"cpu_usage_percent,omitempty"`
	MemoryUsedMB       *float64 `json:"memory_used_mb,omitempty"`
	MemoryTotalMB      *float64 `json:"memory_total_mb,omitempty"`
	MemoryUsagePercent *float64 `json:"memory_usage_percent,omitempty"`
	DBOK               *bool    `json:"db_ok,omitempty"`
	RedisOK            *bool    `json:"redis_ok,omitempty"`
	GoroutineCount     *int64   `json:"goroutine_count,omitempty"`
	ConcurrencyQueue   *int64   `json:"concurrency_queue_depth,omitempty"`
	AccountSwitchCount *int64   `json:"account_switch_count,omitempty"`

	Platforms []OpsPlatformSample `json:"platforms,omitempty"`
	Groups    []OpsGroupSample    `json:"groups,omitempty"`
	Accounts  []OpsAccountSample  `json:"accounts,omitempty"`
	Users     []OpsUserSample     `json:"users,omitempty"`
}

// OpsSampleDigest computes a deterministic SHA-256 hex digest ignoring ObservedAt
// so unchanged real-time samples can be skipped during idle periods.
func OpsSampleDigest(s *OpsRealtimeSample) string {
	if s == nil {
		return ""
	}
	cp := *s
	cp.ObservedAt = time.Time{}
	raw, err := json.Marshal(cp)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func validNonNegFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

func validOptNonNegFinite(v *float64) bool {
	return v == nil || validNonNegFinite(*v)
}

func validLoadPct(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1000
}

// ValidateOpsRealtimeSample enforces strict bounds and finite numbers on incoming Gate ops telemetry.
func ValidateOpsRealtimeSample(s *OpsRealtimeSample, now time.Time) error {
	if s == nil {
		return nil
	}
	if s.ObservedAt.IsZero() || now.Sub(s.ObservedAt) > 2*time.Minute || s.ObservedAt.After(now.Add(time.Minute)) {
		return errors.New("invalid ops sample timestamp")
	}
	if !validNonNegFinite(s.QPS.Current) || !validNonNegFinite(s.QPS.Peak) || !validNonNegFinite(s.QPS.Avg) ||
		!validNonNegFinite(s.TPS.Current) || !validNonNegFinite(s.TPS.Peak) || !validNonNegFinite(s.TPS.Avg) {
		return errors.New("invalid ops rate sample")
	}
	if s.SuccessCount < 0 || s.ErrorCountTotal < 0 || s.BusinessLimited < 0 || s.ErrorCountSLA < 0 ||
		s.RequestCountTotal < 0 || s.RequestCountSLA < 0 || s.TokenConsumed < 0 ||
		s.UpstreamExcl429529 < 0 || s.Upstream429Count < 0 || s.Upstream529Count < 0 {
		return errors.New("invalid ops counter sample")
	}
	if !validNonNegFinite(s.SLA) || !validNonNegFinite(s.ErrorRate) || !validNonNegFinite(s.UpstreamErrorRate) ||
		!validOptNonNegFinite(s.HealthScore) ||
		!validOptNonNegFinite(s.DurationP50MS) || !validOptNonNegFinite(s.DurationP90MS) ||
		!validOptNonNegFinite(s.DurationP95MS) || !validOptNonNegFinite(s.DurationP99MS) ||
		!validOptNonNegFinite(s.DurationAvgMS) || !validOptNonNegFinite(s.DurationMaxMS) ||
		!validOptNonNegFinite(s.TTFTP50MS) || !validOptNonNegFinite(s.TTFTP90MS) ||
		!validOptNonNegFinite(s.TTFTP95MS) || !validOptNonNegFinite(s.TTFTP99MS) ||
		!validOptNonNegFinite(s.TTFTAvgMS) || !validOptNonNegFinite(s.TTFTMaxMS) ||
		!validOptNonNegFinite(s.CPUUsagePercent) || !validOptNonNegFinite(s.MemoryUsedMB) ||
		!validOptNonNegFinite(s.MemoryTotalMB) || !validOptNonNegFinite(s.MemoryUsagePercent) {
		return errors.New("invalid ops metric sample")
	}
	if len(s.Platforms) > MaxOpsPlatforms || len(s.Groups) > MaxOpsGroups ||
		len(s.Accounts) > MaxOpsAccounts || len(s.Users) > MaxOpsUsers {
		return errors.New("ops sample slice exceeds limit")
	}
	for _, p := range s.Platforms {
		if len(p.Platform) > 64 || p.CurrentInUse < 0 || p.MaxCapacity < 0 || p.WaitingInQueue < 0 ||
			p.TotalAccounts < 0 || p.AvailableCount < 0 || p.RateLimitCount < 0 || p.ErrorCount < 0 || !validLoadPct(p.LoadPercentage) {
			return errors.New("invalid ops platform sample")
		}
	}
	for _, g := range s.Groups {
		if g.GroupID < 0 || len(g.GroupName) > 120 || len(g.Platform) > 64 ||
			g.CurrentInUse < 0 || g.MaxCapacity < 0 || g.WaitingInQueue < 0 ||
			g.TotalAccounts < 0 || g.AvailableCount < 0 || g.RateLimitCount < 0 || g.ErrorCount < 0 || !validLoadPct(g.LoadPercentage) {
			return errors.New("invalid ops group sample")
		}
	}
	for _, a := range s.Accounts {
		if a.AccountID <= 0 || len(a.AccountName) > 120 || len(a.Platform) > 64 || len(a.GroupName) > 120 ||
			len(a.Status) > 40 || a.CurrentInUse < 0 || a.MaxCapacity < 0 || a.WaitingInQueue < 0 ||
			a.RateLimitRemainingSec < 0 || a.OverloadRemainingSec < 0 || !validLoadPct(a.LoadPercentage) {
			return errors.New("invalid ops account sample")
		}
	}
	for _, u := range s.Users {
		if u.UserID <= 0 || len(u.UserEmail) > 120 || len(u.Username) > 80 ||
			u.CurrentInUse < 0 || u.MaxCapacity < 0 || u.WaitingInQueue < 0 || !validLoadPct(u.LoadPercentage) {
			return errors.New("invalid ops user sample")
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return errors.New("invalid ops sample encoding")
	}
	if len(raw) > MaxOpsSampleBytes {
		return errors.New("ops sample exceeds size limit")
	}
	return nil
}
