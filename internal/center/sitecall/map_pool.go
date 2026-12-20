package sitecall

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

func init() {
	RegisterPool(DefaultRegistry())
}

// PoolEmptyResult is returned by delete/ack pool endpoints so no unexpected
// official response payload ever leaves the mapper boundary.
type PoolEmptyResult struct{}

// PoolNamedItem is a minimal (id, name) pair.
type PoolNamedItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// PoolPage is a generic allowlisted pagination envelope.
type PoolPage[T any] struct {
	Items []T    `json:"items"`
	Pages *int   `json:"pages,omitempty"`
	Total *int64 `json:"total,omitempty"`
}

// PoolBalanceItem is a single currency entry inside an account balance snapshot.
type PoolBalanceItem struct {
	Currency string  `json:"currency"`
	Balance  float64 `json:"balance"`
}

// PoolAccountExtraView holds strictly allowlisted non-secret account extra fields.
type PoolAccountExtraView struct {
	Codex5h                 *float64          `json:"codex_5h_used_percent,omitempty"`
	Codex5hReset            *string           `json:"codex_5h_reset_at,omitempty"`
	Codex7d                 *float64          `json:"codex_7d_used_percent,omitempty"`
	Codex7dReset            *string           `json:"codex_7d_reset_at,omitempty"`
	Kimi5h                  *float64          `json:"kimi_5h_used_percent,omitempty"`
	Kimi5hReset             *string           `json:"kimi_5h_reset_at,omitempty"`
	KimiWeek                *float64          `json:"kimi_weekly_used_percent,omitempty"`
	KimiWeekReset           *string           `json:"kimi_weekly_reset_at,omitempty"`
	Zhipu5h                 *float64          `json:"zhipu_5h_used_percent,omitempty"`
	Zhipu5hReset            *string           `json:"zhipu_5h_reset_at,omitempty"`
	ZhipuWeek               *float64          `json:"zhipu_weekly_used_percent,omitempty"`
	ZhipuWeekReset          *string           `json:"zhipu_weekly_reset_at,omitempty"`
	MiniMax5h               *float64          `json:"minimax_5h_used_percent,omitempty"`
	MiniMax5hReset          *string           `json:"minimax_5h_reset_at,omitempty"`
	MiniMaxWeek             *float64          `json:"minimax_weekly_used_percent,omitempty"`
	MiniMaxWeekReset        *string           `json:"minimax_weekly_reset_at,omitempty"`
	DeepseekBalance         *float64          `json:"deepseek_balance,omitempty"`
	DeepseekCurrency        string            `json:"deepseek_balance_currency,omitempty"`
	DeepseekAvailable       *bool             `json:"deepseek_balance_available,omitempty"`
	DeepseekBalances        []PoolBalanceItem `json:"deepseek_balances,omitempty"`
	KimiBalance             *float64          `json:"kimi_balance,omitempty"`
	KimiCurrency            string            `json:"kimi_balance_currency,omitempty"`
	KimiAvailable           *bool             `json:"kimi_balance_available,omitempty"`
	KimiBalances            []PoolBalanceItem `json:"kimi_balances,omitempty"`
	WindowCostLimit         *float64          `json:"window_cost_limit,omitempty"`
	WindowCostStickyReserve *float64          `json:"window_cost_sticky_reserve,omitempty"`
	DailyQuota              *float64          `json:"daily_quota,omitempty"`
	TotalQuota              *float64          `json:"total_quota,omitempty"`
	MaxSessions             *int              `json:"max_sessions,omitempty"`
	RPMLimit                *int              `json:"rpm_limit,omitempty"`
	CodexCLIOnly            bool              `json:"codex_cli_only,omitempty"`
	TLSFingerprint          bool              `json:"tls_fingerprint,omitempty"`
	TLSProfileID            *int64            `json:"tls_fingerprint_profile_id,omitempty"`
	InterceptWarmup         bool              `json:"intercept_warmup,omitempty"`
	ModelAllowlist          []string          `json:"model_allowlist,omitempty"`
	PrivacyMode             string            `json:"privacy_mode,omitempty"`
}

// PoolCooldownRule is a non-secret temporary-unschedulable rule stored inside
// account credentials metadata.
type PoolCooldownRule struct {
	ErrorCode       int      `json:"error_code"`
	Keywords        []string `json:"keywords"`
	DurationMinutes int      `json:"duration_minutes"`
	Scope           string   `json:"scope,omitempty"`
	Description     string   `json:"description,omitempty"`
}

// PoolAccountView is the strictly allowlisted view for official account endpoints.
// Secret credentials (api_key, secret_access_key, session_token, refresh_token,
// access_token, service_account_json, raw custom_headers values) and raw error
// messages are NEVER populated.
type PoolAccountView struct {
	ID                       int64                `json:"id"`
	Name                     string               `json:"name"`
	Notes                    string               `json:"notes"`
	Platform                 string               `json:"platform"`
	Type                     string               `json:"type"`
	BaseURL                  string               `json:"base_url,omitempty"`
	ModelMapping             map[string]string    `json:"model_mapping,omitempty"`
	CustomHeaders            map[string]bool      `json:"custom_headers,omitempty"`
	Organization             string               `json:"organization,omitempty"`
	Project                  string               `json:"project,omitempty"`
	Region                   string               `json:"region,omitempty"`
	AccessKeyID              string               `json:"access_key_id,omitempty"`
	ProjectID                string               `json:"project_id,omitempty"`
	Location                 string               `json:"location,omitempty"`
	TempUnschedulableEnabled bool                 `json:"-"`
	TempUnschedulableRules   []PoolCooldownRule   `json:"-"`
	CredentialsStatus        map[string]bool      `json:"credentials_status"`
	ProxyFallbackID          *int64               `json:"proxy_fallback_origin_id,omitempty"`
	ProxyID                  *int64               `json:"proxy_id"`
	ProxyName                string               `json:"proxy_name,omitempty"`
	GroupIDs                 []int64              `json:"group_ids"`
	Groups                   []PoolNamedItem      `json:"groups"`
	Concurrency              int                  `json:"concurrency"`
	CurrentConcurrency       int                  `json:"current_concurrency"`
	Priority                 int                  `json:"priority"`
	RateMultiplier           float64              `json:"rate_multiplier"`
	Status                   string               `json:"status"`
	Schedulable              *bool                `json:"schedulable"`
	RateLimitedAt            *string              `json:"rate_limited_at,omitempty"`
	RateLimitResetAt         *string              `json:"rate_limit_reset_at,omitempty"`
	OverloadUntil            *string              `json:"overload_until,omitempty"`
	TempUnschedulableUntil   *string              `json:"temp_unschedulable_until,omitempty"`
	LastErrorCode            string               `json:"last_error_code,omitempty"`
	LastErrorKind            string               `json:"last_error_kind,omitempty"`
	LastUsedAt               *string              `json:"last_used_at,omitempty"`
	ExpiresAt                *int64               `json:"expires_at,omitempty"`
	AutoPauseOnExpired       bool                 `json:"auto_pause_on_expired"`
	CreatedAt                string               `json:"created_at"`
	UpdatedAt                string               `json:"updated_at"`
	Extra                    PoolAccountExtraView `json:"extra"`
}

// PoolQuotaWindow represents a single utilization window.
type PoolQuotaWindow struct {
	Utilization        *float64   `json:"utilization"`
	UtilizationUnknown bool       `json:"utilization_unknown"`
	ResetsAt           *time.Time `json:"resets_at"`
}

// PoolAccountQuotaView is the allowlisted view for account quota endpoints.
type PoolAccountQuotaView struct {
	FiveHour         *PoolQuotaWindow `json:"five_hour"`
	SevenDay         *PoolQuotaWindow `json:"seven_day"`
	SevenDaySonnet   *PoolQuotaWindow `json:"seven_day_sonnet"`
	GeminiDaily      *PoolQuotaWindow `json:"gemini_shared_daily"`
	GeminiProDaily   *PoolQuotaWindow `json:"gemini_pro_daily"`
	GeminiFlashDaily *PoolQuotaWindow `json:"gemini_flash_daily"`
	ThirtyDay        *PoolQuotaWindow `json:"thirty_day"`
	SubscriptionTier string           `json:"subscription_tier"`
	NeedsReauth      bool             `json:"needs_reauth"`
	IsBanned         bool             `json:"is_banned"`
	NeedsVerify      bool             `json:"needs_verify"`
}

// PoolAccountQuotaBatchView is the allowlisted view for batch usage/quota queries.
type PoolAccountQuotaBatchView struct {
	Usage  map[string]PoolAccountQuotaView `json:"usage"`
	Errors map[string]string               `json:"errors"`
}

// PoolAccountTodayStat holds one account's today summary from upstream.
type PoolAccountTodayStat struct {
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	Cost     float64 `json:"cost"`
	UserCost float64 `json:"user_cost"`
}

// PoolAccountTodayStatsBatchView wraps batch today-stats.
type PoolAccountTodayStatsBatchView struct {
	Stats map[string]PoolAccountTodayStat `json:"stats"`
}

// PoolAccountStatsView is the allowlisted view for account stats.
type PoolAccountStatsView struct {
	Summary struct {
		TotalRequests int64   `json:"total_requests"`
		TotalTokens   int64   `json:"total_tokens"`
		TotalCost     float64 `json:"total_cost"`
	} `json:"summary"`
}

// PoolModelOption is an allowlisted upstream model entry.
type PoolModelOption struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// PoolModelsListView wraps a list of model names.
type PoolModelsListView struct {
	Models []string `json:"models"`
}

// PoolAccountBalanceView is the allowlisted view for CN provider account balance.
type PoolAccountBalanceView struct {
	Success   bool              `json:"success"`
	Balance   float64           `json:"balance"`
	Currency  string            `json:"currency"`
	Balances  []PoolBalanceItem `json:"balances"`
	Available bool              `json:"available"`
	FetchedAt int64             `json:"fetched_at"`
}

// PoolAccountPrivacyView returns only the final privacy_mode string.
type PoolAccountPrivacyView struct {
	PrivacyMode string `json:"privacy_mode"`
}

// PoolAccountShadowView returns only basic identifiers of a created shadow account.
type PoolAccountShadowView struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Type     string `json:"type"`
}

// PoolMixedChannelView reports mixed-channel risk check outcome.
type PoolMixedChannelView struct {
	HasRisk bool   `json:"has_risk"`
	Message string `json:"message,omitempty"`
}

// PoolBatchCountView reports success/failed counts for batch actions.
type PoolBatchCountView struct {
	Success int `json:"success"`
	Failed  int `json:"failed"`
}

// PoolBatchDeleteAccountsView reports deleted count.
type PoolBatchDeleteAccountsView struct {
	Deleted int `json:"deleted"`
}

// PoolAccountExportRow holds strictly sanitized metadata for account export.
type PoolAccountExportRow struct {
	Name         string            `json:"name"`
	Notes        *string           `json:"notes,omitempty"`
	Platform     string            `json:"platform"`
	Type         string            `json:"type"`
	BaseURL      string            `json:"base_url,omitempty"`
	ModelMapping map[string]string `json:"model_mapping,omitempty"`
	Concurrency  int               `json:"concurrency"`
	Priority     int               `json:"priority"`
	Rate         *float64          `json:"rate_multiplier,omitempty"`
	Expires      *int64            `json:"expires_at,omitempty"`
	AutoPause    *bool             `json:"auto_pause_on_expired,omitempty"`
}

// PoolAccountExportView is the allowlisted export bundle view.
type PoolAccountExportView struct {
	Type           string                 `json:"type"`
	Version        int                    `json:"version"`
	ExportedAt     string                 `json:"exported_at"`
	Accounts       []PoolAccountExportRow `json:"accounts"`
	SkippedShadows int                    `json:"skipped_shadows,omitempty"`
}

// PoolAccountImportView summarizes account data import results without raw error traces.
type PoolAccountImportView struct {
	Created int `json:"account_created"`
	Failed  int `json:"account_failed"`
	Errors  []struct {
		Name string `json:"name"`
	} `json:"errors,omitempty"`
}

// PoolCRSCandidate is an allowlisted CRS sync candidate account.
type PoolCRSCandidate struct {
	ID       string `json:"crs_account_id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Type     string `json:"type"`
}

// PoolCRSPreviewView wraps CRS preview candidates.
type PoolCRSPreviewView struct {
	New      []PoolCRSCandidate `json:"new_accounts"`
	Existing []PoolCRSCandidate `json:"existing_accounts"`
}

// PoolCRSSyncResultView wraps CRS sync results.
type PoolCRSSyncResultView struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
	Items   []struct {
		ID     string `json:"crs_account_id"`
		Name   string `json:"name"`
		Action string `json:"action"`
	} `json:"items"`
}

// PoolImportSummaryView summarizes codex-session / grok-sso imports.
type PoolImportSummaryView struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// PoolConcurrencyView maps account ID -> current in-use concurrency count.
type PoolConcurrencyView struct {
	Counts map[int64]int `json:"counts"`
}

// PoolTestPlanView is an allowlisted scheduled test plan.
type PoolTestPlanView struct {
	ID          int64      `json:"id"`
	AccountID   int64      `json:"account_id"`
	ModelID     string     `json:"model_id"`
	Cron        string     `json:"cron_expression"`
	Enabled     bool       `json:"enabled"`
	MaxResults  int        `json:"max_results"`
	AutoRecover bool       `json:"auto_recover"`
	LastRun     *time.Time `json:"last_run_at"`
	NextRun     *time.Time `json:"next_run_at"`
}

// PoolTestResultView is an allowlisted scheduled test execution result.
type PoolTestResultView struct {
	ID        int64     `json:"id"`
	Status    string    `json:"status"`
	LatencyMs int64     `json:"latency_ms"`
	Started   time.Time `json:"started_at"`
}

// PoolOAuthStartView returns only authorization URL parameters.
type PoolOAuthStartView struct {
	AuthURL   string `json:"auth_url"`
	SessionID string `json:"session_id"`
	State     string `json:"state"`
}

// PoolModelAllowlist holds group model allowlist settings.
type PoolModelAllowlist struct {
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
}

// PoolPricingInterval holds a token pricing tier.
type PoolPricingInterval struct {
	ID                   int64    `json:"id,omitempty"`
	MinTokens            int      `json:"min_tokens"`
	MaxTokens            *int     `json:"max_tokens,omitempty"`
	TierLabel            string   `json:"tier_label,omitempty"`
	InputPrice           *float64 `json:"input_price,omitempty"`
	OutputPrice          *float64 `json:"output_price,omitempty"`
	CacheWritePrice      *float64 `json:"cache_write_price,omitempty"`
	CacheReadPrice       *float64 `json:"cache_read_price,omitempty"`
	InputMultiplier      *float64 `json:"input_multiplier,omitempty"`
	OutputMultiplier     *float64 `json:"output_multiplier,omitempty"`
	CacheWriteMultiplier *float64 `json:"cache_write_multiplier,omitempty"`
	CacheReadMultiplier  *float64 `json:"cache_read_multiplier,omitempty"`
	PerRequestPrice      *float64 `json:"per_request_price,omitempty"`
	SortOrder            int      `json:"sort_order"`
}

// PoolTimePeriod holds a time-of-day pricing multiplier window.
type PoolTimePeriod struct {
	StartTime  string  `json:"start_time"`
	EndTime    string  `json:"end_time"`
	Multiplier float64 `json:"multiplier"`
}

// PoolTimePricing holds time-based pricing config.
type PoolTimePricing struct {
	Timezone     string           `json:"timezone"`
	WeekdaysOnly bool             `json:"weekdays_only,omitempty"`
	Periods      []PoolTimePeriod `json:"periods"`
}

// PoolModelPricing holds channel/group model pricing rules.
type PoolModelPricing struct {
	ID              int64                 `json:"id,omitempty"`
	Platform        string                `json:"platform"`
	Models          []string              `json:"models"`
	BillingMode     string                `json:"billing_mode"`
	InputPrice      *float64              `json:"input_price,omitempty"`
	OutputPrice     *float64              `json:"output_price,omitempty"`
	CacheWritePrice *float64              `json:"cache_write_price,omitempty"`
	CacheReadPrice  *float64              `json:"cache_read_price,omitempty"`
	ImageInputPrice *float64              `json:"image_input_price,omitempty"`
	ImageOutPrice   *float64              `json:"image_output_price,omitempty"`
	PerRequestPrice *float64              `json:"per_request_price,omitempty"`
	Intervals       []PoolPricingInterval `json:"intervals,omitempty"`
	TimePricing     *PoolTimePricing      `json:"time_pricing,omitempty"`
}

// PoolGroupView is the allowlisted official group view.
type PoolGroupView struct {
	ID                        int64               `json:"id"`
	Name                      string              `json:"name"`
	Description               *string             `json:"description"`
	Platform                  string              `json:"platform"`
	RateMultiplier            float64             `json:"rate_multiplier"`
	RPMLimit                  int                 `json:"rpm_limit"`
	IsExclusive               bool                `json:"is_exclusive"`
	Status                    string              `json:"status"`
	SubscriptionType          string              `json:"subscription_type"`
	DailyLimitUSD             *float64            `json:"daily_limit_usd"`
	WeeklyLimitUSD            *float64            `json:"weekly_limit_usd"`
	MonthlyLimitUSD           *float64            `json:"monthly_limit_usd"`
	LongContextPricing        bool                `json:"long_context_pricing_enabled"`
	PeakRateEnabled           bool                `json:"peak_rate_enabled"`
	PeakStart                 string              `json:"peak_start"`
	PeakEnd                   string              `json:"peak_end"`
	PeakRateMultiplier        float64             `json:"peak_rate_multiplier"`
	FallbackGroupID           *int64              `json:"fallback_group_id"`
	InvalidFallbackGroupID    *int64              `json:"fallback_group_id_on_invalid_request"`
	ClaudeCodeOnly            bool                `json:"claude_code_only"`
	RequireOAuthOnly          bool                `json:"require_oauth_only"`
	AllowMessagesDispatch     bool                `json:"allow_messages_dispatch"`
	AllowBatchImageGeneration bool                `json:"allow_batch_image_generation"`
	DefaultMappedModel        string              `json:"default_mapped_model"`
	MaxReasoningEffort        string              `json:"max_reasoning_effort"`
	ModelAllowlist            *PoolModelAllowlist `json:"model_allowlist"`
	ModelPricing              []PoolModelPricing  `json:"model_pricing"`
	AccountCount              int64               `json:"account_count"`
	ActiveAccountCount        int64               `json:"active_account_count"`
	RateLimitedAccountCount   int64               `json:"rate_limited_account_count"`
	SortOrder                 int                 `json:"sort_order"`
	CreatedAt                 string              `json:"created_at"`
	UpdatedAt                 string              `json:"updated_at"`
}

// PoolGroupCapacityView holds group concurrency/RPM summary.
type PoolGroupCapacityView struct {
	GroupID         int64 `json:"group_id"`
	ConcurrencyUsed int   `json:"concurrency_used"`
	ConcurrencyMax  int   `json:"concurrency_max"`
	RPMUsed         int   `json:"rpm_used"`
	RPMMax          int   `json:"rpm_max"`
}

// PoolGroupUsageView holds group cost summary.
type PoolGroupUsageView struct {
	GroupID   int64   `json:"group_id"`
	TodayCost float64 `json:"today_cost"`
	TotalCost float64 `json:"total_cost"`
}

// PoolGroupKeyView holds a strictly masked group API key row (never raw key!).
type PoolGroupKeyView struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Masked    string  `json:"masked"`
	Status    string  `json:"status"`
	UserID    int64   `json:"user_id"`
	UserEmail string  `json:"user_email,omitempty"`
	Quota     float64 `json:"quota"`
	QuotaUsed float64 `json:"quota_used"`
}

// PoolGroupRateMultiplierRow holds per-user rate multiplier override.
type PoolGroupRateMultiplierRow struct {
	UserID         int64    `json:"user_id"`
	UserName       string   `json:"user_name"`
	UserEmail      string   `json:"user_email"`
	UserStatus     string   `json:"user_status"`
	RateMultiplier *float64 `json:"rate_multiplier"`
	RPMOverride    *int     `json:"rpm_override"`
}

// PoolCompositeRouteView holds a composite routing rule.
type PoolCompositeRouteView struct {
	ID             int64  `json:"id"`
	GroupID        int64  `json:"group_id"`
	PublicModel    string `json:"public_model"`
	MatchType      string `json:"match_type"`
	TargetPlatform string `json:"target_platform"`
	UpstreamModel  string `json:"upstream_model"`
	Endpoint       string `json:"endpoint"`
	Priority       int    `json:"priority"`
	Enabled        bool   `json:"enabled"`
	Notes          string `json:"notes"`
}

// PoolCompositePreviewView holds composite route preview decision.
type PoolCompositePreviewView struct {
	Matched        bool                    `json:"matched"`
	Source         string                  `json:"source"`
	GroupID        int64                   `json:"group_id"`
	PublicModel    string                  `json:"public_model"`
	TargetPlatform string                  `json:"target_platform"`
	UpstreamModel  string                  `json:"upstream_model"`
	Endpoint       string                  `json:"endpoint"`
	Route          *PoolCompositeRouteView `json:"route,omitempty"`
	Reason         string                  `json:"reason,omitempty"`
}

// PoolChannelView holds an allowlisted channel record.
type PoolChannelView struct {
	ID                 int64                        `json:"id"`
	Name               string                       `json:"name"`
	Description        string                       `json:"description"`
	Status             string                       `json:"status"`
	BillingModelSource string                       `json:"billing_model_source"`
	RestrictModels     bool                         `json:"restrict_models"`
	GroupIDs           []int64                      `json:"group_ids"`
	ModelPricing       []PoolModelPricing           `json:"model_pricing"`
	ModelMapping       map[string]map[string]string `json:"model_mapping"`
	ApplyToAccountStat bool                         `json:"apply_pricing_to_account_stats"`
	CreatedAt          string                       `json:"created_at"`
	UpdatedAt          string                       `json:"updated_at"`
}

// PoolChannelModelPricingView holds default pricing lookup for one model.
type PoolChannelModelPricingView struct {
	Found           bool     `json:"found"`
	InputPrice      *float64 `json:"input_price,omitempty"`
	OutputPrice     *float64 `json:"output_price,omitempty"`
	CacheWritePrice *float64 `json:"cache_write_price,omitempty"`
	CacheReadPrice  *float64 `json:"cache_read_price,omitempty"`
}

// PoolMonitorSummaryView holds a public/admin channel monitor summary.
type PoolMonitorSummaryView struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Provider     string  `json:"provider"`
	GroupName    string  `json:"group_name"`
	PrimaryModel string  `json:"primary_model"`
	Status       string  `json:"primary_status"`
	Latency      *int    `json:"primary_latency_ms"`
	Uptime       float64 `json:"availability_7d"`
}

// PoolMonitorRuleView holds an admin channel monitor rule (masked api_key only).
type PoolMonitorRuleView struct {
	PoolMonitorSummaryView
	APIMode  string   `json:"api_mode"`
	Endpoint string   `json:"endpoint"`
	Key      string   `json:"api_key_masked"`
	Models   []string `json:"extra_models"`
	Enabled  bool     `json:"enabled"`
	Interval int      `json:"interval_seconds"`
	Jitter   int      `json:"jitter_seconds"`
	Check    string   `json:"check_mode"`
	Account  *int64   `json:"account_id"`
}

// PoolMonitorHealthItem holds a single matrix health record.
type PoolMonitorHealthItem struct {
	Platform string `json:"platform"`
	GroupID  *int64 `json:"group_id,omitempty"`
	Group    string `json:"group_name"`
	Health   struct {
		Overall string   `json:"overall"`
		Score   *float64 `json:"score"`
	} `json:"health"`
}

// PoolMonitorMatrixView wraps monitor v2 matrix items.
type PoolMonitorMatrixView struct {
	Items []PoolMonitorHealthItem `json:"items"`
}

// PoolMonitorPublicListView wraps public v1 monitor items.
type PoolMonitorPublicListView struct {
	Items []PoolMonitorSummaryView `json:"items"`
}

// PoolPublicSettingsView exposes only monitor feature flags from /settings/public.
type PoolPublicSettingsView struct {
	ChannelMonitor bool   `json:"channel_monitor_enabled"`
	MonitorMode    string `json:"channel_monitor_mode"`
}

// PoolProxyView holds a sanitized proxy record (never username/password!).
type PoolProxyView struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Protocol       string     `json:"protocol"`
	Host           string     `json:"host"`
	Port           int        `json:"port"`
	HasAuth        bool       `json:"has_auth"`
	Status         string     `json:"status"`
	AccountCount   int64      `json:"account_count"`
	Latency        *float64   `json:"latency_ms"`
	LatencyStatus  string     `json:"latency_status"`
	IPAddress      string     `json:"ip_address"`
	Country        string     `json:"country"`
	CountryCode    string     `json:"country_code"`
	Region         string     `json:"region"`
	City           string     `json:"city"`
	QualityStatus  string     `json:"quality_status"`
	QualityScore   *float64   `json:"quality_score"`
	QualityGrade   string     `json:"quality_grade"`
	QualitySummary string     `json:"quality_summary"`
	QualityChecked int64      `json:"quality_checked"`
	Expires        *time.Time `json:"expires_at"`
	Fallback       string     `json:"fallback_mode"`
	BackupProxyID  *int64     `json:"backup_proxy_id"`
	ExpiryWarnDays int        `json:"expiry_warn_days"`
	Created        time.Time  `json:"created_at"`
	Updated        time.Time  `json:"updated_at"`
}

// PoolProxyTestView holds proxy test outcome.
type PoolProxyTestView struct {
	Success   bool   `json:"success"`
	Message   string `json:"message"`
	Latency   *int64 `json:"latency_ms,omitempty"`
	IPAddress string `json:"ip_address,omitempty"`
	City      string `json:"city,omitempty"`
	Region    string `json:"region,omitempty"`
	Country   string `json:"country,omitempty"`
	Code      string `json:"country_code,omitempty"`
}

// PoolProxyQualityView holds proxy quality check outcome.
type PoolProxyQualityView struct {
	ProxyID     int64   `json:"proxy_id"`
	Score       float64 `json:"score"`
	Grade       string  `json:"grade"`
	Summary     string  `json:"summary"`
	ExitIP      string  `json:"exit_ip,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	Passed      int     `json:"passed_count"`
	Warnings    int     `json:"warn_count"`
	Failed      int     `json:"failed_count"`
	Message     string  `json:"message,omitempty"`
}

// PoolProxyStatsView holds proxy stats.
type PoolProxyStatsView struct {
	Accounts       int64   `json:"total_accounts"`
	ActiveAccounts int64   `json:"active_accounts"`
	Requests       int64   `json:"total_requests"`
	SuccessRate    float64 `json:"success_rate"`
	Latency        float64 `json:"average_latency"`
}

// PoolProxyAccountView holds minimal account info bound to a proxy.
type PoolProxyAccountView struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Platform string  `json:"platform"`
	Type     string  `json:"type"`
	Notes    *string `json:"notes"`
}

// PoolProxyBatchDeleteView holds batch proxy deletion outcome.
type PoolProxyBatchDeleteView struct {
	Deleted []int64 `json:"deleted_ids"`
	Skipped []struct {
		ID     int64  `json:"id"`
		Reason string `json:"reason"`
	} `json:"skipped"`
}

// PoolProxyBatchCreateView holds batch proxy creation counts.
type PoolProxyBatchCreateView struct {
	Created int `json:"created"`
	Skipped int `json:"skipped"`
}

// PoolPassthroughRuleView holds an allowlisted error passthrough rule.
type PoolPassthroughRuleView struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Enabled         bool     `json:"enabled"`
	Priority        int      `json:"priority"`
	ErrorCodes      []int    `json:"error_codes"`
	Keywords        []string `json:"keywords"`
	MatchMode       string   `json:"match_mode"`
	Platforms       []string `json:"platforms"`
	PassthroughCode bool     `json:"passthrough_code"`
	ResponseCode    *int     `json:"response_code"`
	PassthroughBody bool     `json:"passthrough_body"`
	CustomMessage   *string  `json:"custom_message"`
	SkipMonitoring  bool     `json:"skip_monitoring"`
	Description     *string  `json:"description"`
	UpdatedAt       string   `json:"updated_at"`
}

// PoolTLSProfileView holds an allowlisted TLS fingerprint profile.
type PoolTLSProfileView struct {
	ID                  int64    `json:"id"`
	Name                string   `json:"name"`
	Description         *string  `json:"description"`
	EnableGREASE        bool     `json:"enable_grease"`
	CipherSuites        []uint16 `json:"cipher_suites"`
	Curves              []uint16 `json:"curves"`
	PointFormats        []uint16 `json:"point_formats"`
	SignatureAlgorithms []uint16 `json:"signature_algorithms"`
	ALPNProtocols       []string `json:"alpn_protocols"`
	SupportedVersions   []uint16 `json:"supported_versions"`
	KeyShareGroups      []uint16 `json:"key_share_groups"`
	PSKModes            []uint16 `json:"psk_modes"`
	Extensions          []uint16 `json:"extensions"`
	UpdatedAt           string   `json:"updated_at"`
}

// RegisterPool registers strict allowlisted response mappers for all pool.* endpoints.
func RegisterPool(r *Registry) {
	if r == nil {
		return
	}

	// Accounts
	r.MustRegister("pool.accounts.list", mapPoolAccountsPage)
	r.MustRegister("pool.account.get", mapPoolAccount)
	r.MustRegister("pool.account.create", mapPoolAccount)
	r.MustRegister("pool.account.update", mapPoolAccount)
	r.MustRegister("pool.account.delete", mapPoolEmpty)
	r.MustRegister("pool.account.duplicate", mapPoolAccount)
	r.MustRegister("pool.account.check_mixed", mapData[PoolMixedChannelView])
	r.MustRegister("pool.account.schedule", mapPoolEmpty)
	r.MustRegister("pool.account.recover", mapPoolAccount)
	r.MustRegister("pool.account.clear_error", mapPoolAccount)
	r.MustRegister("pool.account.clear_rate_limit", mapPoolAccount)
	r.MustRegister("pool.account.reset_quota", mapPoolAccount)
	r.MustRegister("pool.account.refresh", mapPoolEmpty)
	r.MustRegister("pool.account.clear_temp_unsched", mapPoolEmpty)
	r.MustRegister("pool.account.usage", mapData[PoolAccountQuotaView])
	r.MustRegister("pool.account.usage_batch", mapData[PoolAccountQuotaBatchView])
	r.MustRegister("pool.account.today_stats_batch", mapData[PoolAccountTodayStatsBatchView])
	r.MustRegister("pool.account.stats", mapData[PoolAccountStatsView])
	r.MustRegister("pool.account.models", mapData[[]PoolModelOption])
	r.MustRegister("pool.account.models_sync", mapData[PoolModelsListView])
	r.MustRegister("pool.account.balance", mapData[PoolAccountBalanceView])
	r.MustRegister("pool.account.revert_proxy", mapPoolEmpty)
	r.MustRegister("pool.account.privacy", mapPoolAccountPrivacy)
	r.MustRegister("pool.account.shadow", mapData[PoolAccountShadowView])
	r.MustRegister("pool.account.bulk_update", mapData[PoolBatchCountView])
	r.MustRegister("pool.account.batch_delete", mapData[PoolBatchDeleteAccountsView])
	r.MustRegister("pool.account.batch_clear_error", mapData[PoolBatchCountView])
	r.MustRegister("pool.account.batch_refresh", mapData[PoolBatchCountView])
	r.MustRegister("pool.account.data_export", mapPoolAccountExport)
	r.MustRegister("pool.account.data_import", mapData[PoolAccountImportView])
	r.MustRegister("pool.account.sync_crs_preview", mapData[PoolCRSPreviewView])
	r.MustRegister("pool.account.sync_crs", mapData[PoolCRSSyncResultView])
	r.MustRegister("pool.account.import_codex_session", mapData[PoolImportSummaryView])
	r.MustRegister("pool.account.create_codex_pat", mapPoolEmpty)
	r.MustRegister("pool.account.import_grok_sso", mapPoolGrokSSOImport)
	r.MustRegister("pool.ops.concurrency", mapPoolConcurrency)

	// Scheduled test plans (some official versions omit the code/data envelope)
	r.MustRegister("pool.account.test_plans.list", mapRawOrData[[]PoolTestPlanView])
	r.MustRegister("pool.test_plans.create", mapRawOrData[PoolTestPlanView])
	r.MustRegister("pool.test_plans.results", mapRawOrData[[]PoolTestResultView])
	r.MustRegister("pool.test_plans.update", mapRawOrData[PoolTestPlanView])
	r.MustRegister("pool.test_plans.delete", mapPoolEmpty)

	// OAuth start
	r.MustRegister("pool.oauth.start.openai", mapData[PoolOAuthStartView])
	r.MustRegister("pool.oauth.start.anthropic", mapData[PoolOAuthStartView])
	r.MustRegister("pool.oauth.start.anthropic_setup", mapData[PoolOAuthStartView])
	r.MustRegister("pool.oauth.start.gemini", mapData[PoolOAuthStartView])
	r.MustRegister("pool.oauth.start.antigravity", mapData[PoolOAuthStartView])
	r.MustRegister("pool.oauth.start.grok", mapData[PoolOAuthStartView])

	// Groups & composite routes
	r.MustRegister("pool.groups.list", mapData[PoolPage[PoolGroupView]])
	r.MustRegister("pool.groups.all", mapData[[]PoolGroupView])
	r.MustRegister("pool.groups.capacity", mapData[[]PoolGroupCapacityView])
	r.MustRegister("pool.groups.usage_summary", mapData[[]PoolGroupUsageView])
	r.MustRegister("pool.groups.sort_order", mapPoolEmpty)
	r.MustRegister("pool.group.get", mapData[PoolGroupView])
	r.MustRegister("pool.group.create", mapData[PoolGroupView])
	r.MustRegister("pool.group.update", mapData[PoolGroupView])
	r.MustRegister("pool.group.delete", mapPoolEmpty)
	r.MustRegister("pool.group.duplicate", mapData[PoolGroupView])
	r.MustRegister("pool.group.keys", mapPoolGroupKeysPage)
	r.MustRegister("pool.group.model_candidates", mapData[PoolModelsListView])
	r.MustRegister("pool.group.rate_multipliers.get", mapData[[]PoolGroupRateMultiplierRow])
	r.MustRegister("pool.group.rate_multipliers.set", mapPoolEmpty)
	r.MustRegister("pool.group.rate_multipliers.clear", mapPoolEmpty)
	r.MustRegister("pool.group.composite.list", mapData[[]PoolCompositeRouteView])
	r.MustRegister("pool.group.composite.create", mapData[PoolCompositeRouteView])
	r.MustRegister("pool.group.composite.update", mapData[PoolCompositeRouteView])
	r.MustRegister("pool.group.composite.delete", mapPoolEmpty)
	r.MustRegister("pool.group.composite.preview", mapData[PoolCompositePreviewView])

	// Channels & monitors
	r.MustRegister("pool.channels.list", mapData[PoolPage[PoolChannelView]])
	r.MustRegister("pool.channel.get", mapData[PoolChannelView])
	r.MustRegister("pool.channel.create", mapData[PoolChannelView])
	r.MustRegister("pool.channel.update", mapData[PoolChannelView])
	r.MustRegister("pool.channel.delete", mapPoolEmpty)
	r.MustRegister("pool.channel.model_pricing", mapData[PoolChannelModelPricingView])
	r.MustRegister("pool.channel.sync_models", mapData[PoolModelsListView])
	r.MustRegister("pool.monitor.rules.list", mapData[PoolPage[PoolMonitorSummaryView]])
	r.MustRegister("pool.monitor.rule.get", mapData[PoolMonitorRuleView])
	r.MustRegister("pool.monitor.rule.create", mapData[PoolMonitorRuleView])
	r.MustRegister("pool.monitor.rule.update", mapData[PoolMonitorRuleView])
	r.MustRegister("pool.monitor.rule.delete", mapPoolEmpty)
	r.MustRegister("pool.monitor.matrix", mapData[PoolMonitorMatrixView])
	r.MustRegister("pool.monitor.public", mapData[PoolMonitorPublicListView])
	r.MustRegister("pool.settings.public", mapData[PoolPublicSettingsView])

	// Proxies
	r.MustRegister("pool.proxies.list", mapPoolProxiesPage)
	r.MustRegister("pool.proxy.get", mapPoolProxy)
	r.MustRegister("pool.proxy.create", mapPoolProxy)
	r.MustRegister("pool.proxy.update", mapPoolProxy)
	r.MustRegister("pool.proxy.delete", mapPoolEmpty)
	r.MustRegister("pool.proxy.test", mapData[PoolProxyTestView])
	r.MustRegister("pool.proxy.quality_check", mapData[PoolProxyQualityView])
	r.MustRegister("pool.proxy.stats", mapData[PoolProxyStatsView])
	r.MustRegister("pool.proxy.accounts", mapData[[]PoolProxyAccountView])
	r.MustRegister("pool.proxies.batch_delete", mapData[PoolProxyBatchDeleteView])
	r.MustRegister("pool.proxies.batch_create", mapData[PoolProxyBatchCreateView])

	// Upstream rules & TLS profiles
	r.MustRegister("pool.passthrough.list", mapData[[]PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.get", mapData[PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.create", mapData[PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.update", mapData[PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.delete", mapPoolEmpty)
	r.MustRegister("pool.tls_profiles.list", mapData[[]PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.get", mapData[PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.create", mapData[PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.update", mapData[PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.delete", mapPoolEmpty)
}

func mapData[T any](raw json.RawMessage) (any, error) {
	return DecodeOfficialData[T](raw)
}

func mapRawOrData[T any](raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, ErrInvalidPayload
	}
	if trimmed[0] == '{' {
		var env struct {
			Code *int            `json:"code"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(trimmed, &env); err == nil && env.Code != nil {
			if *env.Code != 0 {
				return nil, ErrUpstreamEnvelope
			}
			data := bytes.TrimSpace(env.Data)
			if len(data) == 0 || bytes.Equal(data, []byte("null")) {
				return nil, ErrInvalidPayload
			}
			var out T
			if err := json.Unmarshal(data, &out); err != nil {
				return nil, ErrInvalidPayload
			}
			return out, nil
		}
	}
	var out T
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return nil, ErrInvalidPayload
	}
	return out, nil
}

func mapPoolEmpty(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return PoolEmptyResult{}, nil
	}
	var env struct {
		Code *int `json:"code"`
	}
	if err := json.Unmarshal(trimmed, &env); err == nil && env.Code != nil && *env.Code != 0 {
		return nil, ErrUpstreamEnvelope
	}
	return PoolEmptyResult{}, nil
}

type officialAccountWire struct {
	ID                int64                      `json:"id"`
	Name              string                     `json:"name"`
	Notes             *string                    `json:"notes"`
	Platform          string                     `json:"platform"`
	Type              string                     `json:"type"`
	Credentials       map[string]json.RawMessage `json:"credentials"`
	CredentialsStatus map[string]bool            `json:"credentials_status"`
	ProxyFallbackID   *int64                     `json:"proxy_fallback_origin_id"`
	ProxyID           *int64                     `json:"proxy_id"`
	Proxy             *struct {
		Name string `json:"name"`
	} `json:"proxy"`
	GroupIDs               []int64              `json:"group_ids"`
	Groups                 []PoolNamedItem      `json:"groups"`
	Concurrency            int                  `json:"concurrency"`
	CurrentConcurrency     int                  `json:"current_concurrency"`
	Priority               int                  `json:"priority"`
	RateMultiplier         float64              `json:"rate_multiplier"`
	Status                 string               `json:"status"`
	Schedulable            *bool                `json:"schedulable"`
	RateLimitedAt          *string              `json:"rate_limited_at"`
	RateLimitResetAt       *string              `json:"rate_limit_reset_at"`
	OverloadUntil          *string              `json:"overload_until"`
	TempUnschedulableUntil *string              `json:"temp_unschedulable_until"`
	LastErrorCode          string               `json:"last_error_code"`
	LastErrorKind          string               `json:"last_error_kind"`
	ErrorMessage           *string              `json:"error_message"`
	LastUsedAt             *string              `json:"last_used_at"`
	ExpiresAt              *int64               `json:"expires_at"`
	AutoPauseOnExpired     bool                 `json:"auto_pause_on_expired"`
	CreatedAt              string               `json:"created_at"`
	UpdatedAt              string               `json:"updated_at"`
	Extra                  PoolAccountExtraView `json:"extra"`
}

func convertOfficialAccount(a officialAccountWire) PoolAccountView {
	var baseURL, org, proj, region, accessKeyID, projectID, location string
	var modelMapping map[string]string
	var rawHeaders map[string]string
	var tempUnschedEnabled bool
	var tempRules []PoolCooldownRule

	if len(a.Credentials) > 0 {
		_ = json.Unmarshal(a.Credentials["base_url"], &baseURL)
		_ = json.Unmarshal(a.Credentials["model_mapping"], &modelMapping)
		_ = json.Unmarshal(a.Credentials["custom_headers"], &rawHeaders)
		_ = json.Unmarshal(a.Credentials["organization"], &org)
		_ = json.Unmarshal(a.Credentials["project"], &proj)
		_ = json.Unmarshal(a.Credentials["region"], &region)
		_ = json.Unmarshal(a.Credentials["access_key_id"], &accessKeyID)
		_ = json.Unmarshal(a.Credentials["project_id"], &projectID)
		_ = json.Unmarshal(a.Credentials["location"], &location)
		_ = json.Unmarshal(a.Credentials["temp_unschedulable_enabled"], &tempUnschedEnabled)
		_ = json.Unmarshal(a.Credentials["temp_unschedulable_rules"], &tempRules)
	}
	baseURL = sanitizeBaseURL(baseURL)

	var customHeaders map[string]bool
	if len(rawHeaders) > 0 {
		customHeaders = make(map[string]bool, len(rawHeaders))
		for k := range rawHeaders {
			if strings.TrimSpace(k) != "" {
				customHeaders[k] = true
			}
		}
	}

	notes := ""
	if a.Notes != nil {
		notes = *a.Notes
	}
	credStatus := a.CredentialsStatus
	if credStatus == nil {
		credStatus = map[string]bool{}
	}
	// Derive api_key presence flag without ever exposing secret value.
	if _, exists := credStatus["api_key"]; !exists && len(a.Credentials) > 0 {
		var keyVal string
		if err := json.Unmarshal(a.Credentials["api_key"], &keyVal); err == nil && strings.TrimSpace(keyVal) != "" {
			credStatus["api_key"] = true
		}
	}

	groupIDs := a.GroupIDs
	if groupIDs == nil {
		groupIDs = []int64{}
	}
	groups := a.Groups
	if groups == nil {
		groups = []PoolNamedItem{}
	}
	if len(groupIDs) == 0 && len(groups) > 0 {
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}
	}
	proxyName := ""
	if a.Proxy != nil {
		proxyName = a.Proxy.Name
	}

	errCode, errKind := redactPoolError(a.LastErrorCode, a.LastErrorKind, a.ErrorMessage)
	return PoolAccountView{
		ID:                       a.ID,
		Name:                     a.Name,
		Notes:                    notes,
		Platform:                 a.Platform,
		Type:                     a.Type,
		BaseURL:                  baseURL,
		ModelMapping:             modelMapping,
		CustomHeaders:            customHeaders,
		Organization:             org,
		Project:                  proj,
		Region:                   region,
		AccessKeyID:              accessKeyID,
		ProjectID:                projectID,
		Location:                 location,
		TempUnschedulableEnabled: tempUnschedEnabled,
		TempUnschedulableRules:   tempRules,
		CredentialsStatus:        credStatus,
		ProxyFallbackID:          a.ProxyFallbackID,
		ProxyID:                  a.ProxyID,
		ProxyName:                proxyName,
		GroupIDs:                 groupIDs,
		Groups:                   groups,
		Concurrency:              a.Concurrency,
		CurrentConcurrency:       a.CurrentConcurrency,
		Priority:                 a.Priority,
		RateMultiplier:           a.RateMultiplier,
		Status:                   a.Status,
		Schedulable:              a.Schedulable,
		RateLimitedAt:            a.RateLimitedAt,
		RateLimitResetAt:         a.RateLimitResetAt,
		OverloadUntil:            a.OverloadUntil,
		TempUnschedulableUntil:   a.TempUnschedulableUntil,
		LastErrorCode:            errCode,
		LastErrorKind:            errKind,
		LastUsedAt:               a.LastUsedAt,
		ExpiresAt:                a.ExpiresAt,
		AutoPauseOnExpired:       a.AutoPauseOnExpired,
		CreatedAt:                a.CreatedAt,
		UpdatedAt:                a.UpdatedAt,
		Extra:                    a.Extra,
	}
}

func sanitizeBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return u.String()
}

func redactPoolError(code, kind string, rawMsg *string) (string, string) {
	code = strings.TrimSpace(code)
	kind = strings.TrimSpace(kind)
	if code == "" && kind == "" && rawMsg != nil && strings.TrimSpace(*rawMsg) != "" {
		msg := strings.ToLower(*rawMsg)
		switch {
		case strings.Contains(msg, "429") || strings.Contains(msg, "rate limit"):
			return "429", "rate_limit"
		case strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized") || strings.Contains(msg, "invalid_api_key"):
			return "401", "auth_failed"
		case strings.Contains(msg, "403") || strings.Contains(msg, "forbidden"):
			return "403", "forbidden"
		case strings.Contains(msg, "529") || strings.Contains(msg, "overload"):
			return "529", "overloaded"
		case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
			return "504", "timeout"
		default:
			return "upstream_error", "error"
		}
	}
	return code, kind
}

func mapPoolAccount(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[officialAccountWire](raw)
	if err != nil {
		return nil, err
	}
	return convertOfficialAccount(src), nil
}

func mapPoolAccountsPage(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[PoolPage[officialAccountWire]](raw)
	if err != nil {
		return nil, err
	}
	items := make([]PoolAccountView, 0, len(src.Items))
	for _, item := range src.Items {
		items = append(items, convertOfficialAccount(item))
	}
	return PoolPage[PoolAccountView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}

func mapPoolAccountPrivacy(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Extra struct {
			PrivacyMode string `json:"privacy_mode"`
		} `json:"extra"`
	}](raw)
	if err != nil {
		return nil, err
	}
	return PoolAccountPrivacyView{PrivacyMode: src.Extra.PrivacyMode}, nil
}

func mapPoolAccountExport(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		ExportedAt     string `json:"exported_at"`
		SkippedShadows int    `json:"skipped_shadows"`
		Accounts       []struct {
			Name        string   `json:"name"`
			Notes       *string  `json:"notes"`
			Platform    string   `json:"platform"`
			Type        string   `json:"type"`
			Concurrency int      `json:"concurrency"`
			Priority    int      `json:"priority"`
			Rate        *float64 `json:"rate_multiplier"`
			Expires     *int64   `json:"expires_at"`
			AutoPause   *bool    `json:"auto_pause_on_expired"`
			Credentials struct {
				BaseURL      string            `json:"base_url"`
				ModelMapping map[string]string `json:"model_mapping"`
			} `json:"credentials"`
		} `json:"accounts"`
	}](raw)
	if err != nil {
		return nil, err
	}
	rows := make([]PoolAccountExportRow, 0, len(src.Accounts))
	for _, a := range src.Accounts {
		rows = append(rows, PoolAccountExportRow{
			Name:         a.Name,
			Notes:        a.Notes,
			Platform:     a.Platform,
			Type:         a.Type,
			BaseURL:      sanitizeBaseURL(a.Credentials.BaseURL),
			ModelMapping: a.Credentials.ModelMapping,
			Concurrency:  a.Concurrency,
			Priority:     a.Priority,
			Rate:         a.Rate,
			Expires:      a.Expires,
			AutoPause:    a.AutoPause,
		})
	}
	return PoolAccountExportView{
		Type:           "sub2api-data",
		Version:        1,
		ExportedAt:     src.ExportedAt,
		Accounts:       rows,
		SkippedShadows: src.SkippedShadows,
	}, nil
}

func mapPoolGrokSSOImport(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Created []json.RawMessage `json:"created"`
		Failed  []json.RawMessage `json:"failed"`
	}](raw)
	if err != nil {
		return nil, err
	}
	return PoolImportSummaryView{
		Created: len(src.Created),
		Failed:  len(src.Failed),
	}, nil
}

func mapPoolConcurrency(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Account map[string]struct {
			ID    int64 `json:"account_id"`
			InUse *int  `json:"current_in_use"`
		} `json:"account"`
	}](raw)
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]int, len(src.Account))
	for _, item := range src.Account {
		if item.ID > 0 && item.InUse != nil && *item.InUse >= 0 {
			counts[item.ID] = *item.InUse
		}
	}
	return PoolConcurrencyView{Counts: counts}, nil
}

func mapPoolGroupKeysPage(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[PoolPage[struct {
		ID        int64   `json:"id"`
		Name      string  `json:"name"`
		Key       string  `json:"key"`
		Status    string  `json:"status"`
		UserID    int64   `json:"user_id"`
		Quota     float64 `json:"quota"`
		QuotaUsed float64 `json:"quota_used"`
		User      *struct {
			Email string `json:"email"`
		} `json:"user"`
	}]](raw)
	if err != nil {
		return nil, err
	}
	items := make([]PoolGroupKeyView, 0, len(src.Items))
	for _, k := range src.Items {
		masked := "••••••••"
		if len(k.Key) > 12 {
			masked += k.Key[len(k.Key)-4:]
		}
		email := ""
		if k.User != nil {
			email = k.User.Email
		}
		items = append(items, PoolGroupKeyView{
			ID:        k.ID,
			Name:      k.Name,
			Masked:    masked,
			Status:    k.Status,
			UserID:    k.UserID,
			UserEmail: email,
			Quota:     k.Quota,
			QuotaUsed: k.QuotaUsed,
		})
	}
	return PoolPage[PoolGroupKeyView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}

type officialProxyWire struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Protocol       string     `json:"protocol"`
	Host           string     `json:"host"`
	Port           int        `json:"port"`
	Username       *string    `json:"username"`
	Password       *string    `json:"password"`
	Status         string     `json:"status"`
	AccountCount   int64      `json:"account_count"`
	Latency        *float64   `json:"latency_ms"`
	LatencyStatus  string     `json:"latency_status"`
	IPAddress      string     `json:"ip_address"`
	Country        string     `json:"country"`
	CountryCode    string     `json:"country_code"`
	Region         string     `json:"region"`
	City           string     `json:"city"`
	QualityStatus  string     `json:"quality_status"`
	QualityScore   *float64   `json:"quality_score"`
	QualityGrade   string     `json:"quality_grade"`
	QualitySummary string     `json:"quality_summary"`
	QualityChecked int64      `json:"quality_checked"`
	Expires        *time.Time `json:"expires_at"`
	Fallback       string     `json:"fallback_mode"`
	BackupProxyID  *int64     `json:"backup_proxy_id"`
	ExpiryWarnDays int        `json:"expiry_warn_days"`
	Created        time.Time  `json:"created_at"`
	Updated        time.Time  `json:"updated_at"`
}

func convertOfficialProxy(p officialProxyWire) PoolProxyView {
	hasAuth := (p.Username != nil && *p.Username != "") || (p.Password != nil && *p.Password != "")
	return PoolProxyView{
		ID:             p.ID,
		Name:           p.Name,
		Protocol:       p.Protocol,
		Host:           p.Host,
		Port:           p.Port,
		HasAuth:        hasAuth,
		Status:         p.Status,
		AccountCount:   p.AccountCount,
		Latency:        p.Latency,
		LatencyStatus:  p.LatencyStatus,
		IPAddress:      p.IPAddress,
		Country:        p.Country,
		CountryCode:    p.CountryCode,
		Region:         p.Region,
		City:           p.City,
		QualityStatus:  p.QualityStatus,
		QualityScore:   p.QualityScore,
		QualityGrade:   p.QualityGrade,
		QualitySummary: p.QualitySummary,
		QualityChecked: p.QualityChecked,
		Expires:        p.Expires,
		Fallback:       p.Fallback,
		BackupProxyID:  p.BackupProxyID,
		ExpiryWarnDays: p.ExpiryWarnDays,
		Created:        p.Created,
		Updated:        p.Updated,
	}
}

func mapPoolProxy(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[officialProxyWire](raw)
	if err != nil {
		return nil, err
	}
	return convertOfficialProxy(src), nil
}

func mapPoolProxiesPage(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[PoolPage[officialProxyWire]](raw)
	if err != nil {
		return nil, err
	}
	items := make([]PoolProxyView, 0, len(src.Items))
	for _, p := range src.Items {
		items = append(items, convertOfficialProxy(p))
	}
	return PoolPage[PoolProxyView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}
