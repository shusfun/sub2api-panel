package pool

import (
	"encoding/json"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

var validAccountTypes = map[string]bool{
	"oauth": true, "setup-token": true, "apikey": true,
	"upstream": true, "bedrock": true, "service_account": true,
}

func validAccountType(t string) bool { return validAccountTypes[t] }

type AccountExtraView struct {
	WindowCostLimitMicros         *int64   `json:"window_cost_limit_micros,omitempty"`
	WindowCostStickyReserveMicros *int64   `json:"window_cost_sticky_reserve_micros,omitempty"`
	DailyQuotaMicros              *int64   `json:"daily_quota_micros,omitempty"`
	TotalQuotaMicros              *int64   `json:"total_quota_micros,omitempty"`
	MaxSessions                   *int     `json:"max_sessions,omitempty"`
	RPMLimit                      *int     `json:"rpm_limit,omitempty"`
	CodexCLIOnly                  bool     `json:"codex_cli_only,omitempty"`
	TLSFingerprint                bool     `json:"tls_fingerprint,omitempty"`
	TLSProfileID                  *int64   `json:"tls_fingerprint_profile_id,omitempty"`
	InterceptWarmup               bool     `json:"intercept_warmup,omitempty"`
	ModelAllowlist                []string `json:"model_allowlist,omitempty"`
	UpstreamBillingGroupSync      *bool    `json:"upstream_billing_group_sync_enabled,omitempty"`
}

type AccountExtraInput struct {
	WindowCostLimitMicros         *int64    `json:"window_cost_limit_micros,omitempty"`
	WindowCostStickyReserveMicros *int64    `json:"window_cost_sticky_reserve_micros,omitempty"`
	DailyQuotaMicros              *int64    `json:"daily_quota_micros,omitempty"`
	TotalQuotaMicros              *int64    `json:"total_quota_micros,omitempty"`
	MaxSessions                   *int      `json:"max_sessions,omitempty"`
	RPMLimit                      *int      `json:"rpm_limit,omitempty"`
	CodexCLIOnly                  *bool     `json:"codex_cli_only,omitempty"`
	TLSFingerprint                *bool     `json:"tls_fingerprint,omitempty"`
	TLSProfileID                  *int64    `json:"tls_fingerprint_profile_id,omitempty"`
	InterceptWarmup               *bool     `json:"intercept_warmup,omitempty"`
	ModelAllowlist                *[]string `json:"model_allowlist,omitempty"`
	// cleared 记录显式传 null 的可清空键，见 account_extra_clear.go。
	cleared []string `json:"-"`
}

func (in AccountExtraInput) valid() bool {
	if in.WindowCostLimitMicros != nil && *in.WindowCostLimitMicros < 0 ||
		in.WindowCostStickyReserveMicros != nil && *in.WindowCostStickyReserveMicros < 0 ||
		in.DailyQuotaMicros != nil && *in.DailyQuotaMicros < 0 ||
		in.TotalQuotaMicros != nil && *in.TotalQuotaMicros < 0 ||
		in.MaxSessions != nil && *in.MaxSessions < 0 ||
		in.RPMLimit != nil && *in.RPMLimit < 0 ||
		in.TLSProfileID != nil && *in.TLSProfileID < 1 {
		return false
	}
	return true
}

func (in AccountExtraInput) applyTo(dst map[string]any) {
	for _, key := range in.cleared {
		delete(dst, key)
	}
	if in.WindowCostLimitMicros != nil {
		dst["window_cost_limit_micros"] = *in.WindowCostLimitMicros
	}
	if in.WindowCostStickyReserveMicros != nil {
		dst["window_cost_sticky_reserve_micros"] = *in.WindowCostStickyReserveMicros
	}
	if in.DailyQuotaMicros != nil {
		dst["daily_quota_micros"] = *in.DailyQuotaMicros
	}
	if in.TotalQuotaMicros != nil {
		dst["total_quota_micros"] = *in.TotalQuotaMicros
	}
	if in.MaxSessions != nil {
		dst["max_sessions"] = *in.MaxSessions
	}
	if in.RPMLimit != nil {
		dst["rpm_limit"] = *in.RPMLimit
	}
	if in.CodexCLIOnly != nil {
		dst["codex_cli_only"] = *in.CodexCLIOnly
	}
	if in.TLSFingerprint != nil {
		dst["tls_fingerprint"] = *in.TLSFingerprint
	}
	if in.TLSProfileID != nil {
		dst["tls_fingerprint_profile_id"] = *in.TLSProfileID
	}
	if in.InterceptWarmup != nil {
		dst["intercept_warmup"] = *in.InterceptWarmup
	}
	if in.ModelAllowlist != nil {
		dst["model_allowlist"] = *in.ModelAllowlist
	}
}

func (in AccountExtraInput) applyToPatch(dst map[string]any) {
	in.applyTo(dst)
	for _, key := range in.cleared {
		dst[key] = nil
	}
}

type AccountExtraWire struct {
	Codex5h                       *float64                  `json:"codex_5h_used_percent"`
	Codex5hReset                  *string                   `json:"codex_5h_reset_at"`
	Codex7d                       *float64                  `json:"codex_7d_used_percent"`
	Codex7dReset                  *string                   `json:"codex_7d_reset_at"`
	Kimi5h                        *float64                  `json:"kimi_5h_used_percent"`
	Kimi5hReset                   *string                   `json:"kimi_5h_reset_at"`
	KimiWeek                      *float64                  `json:"kimi_weekly_used_percent"`
	KimiWeekReset                 *string                   `json:"kimi_weekly_reset_at"`
	Zhipu5h                       *float64                  `json:"zhipu_5h_used_percent"`
	Zhipu5hReset                  *string                   `json:"zhipu_5h_reset_at"`
	ZhipuWeek                     *float64                  `json:"zhipu_weekly_used_percent"`
	ZhipuWeekReset                *string                   `json:"zhipu_weekly_reset_at"`
	MiniMax5h                     *float64                  `json:"minimax_5h_used_percent"`
	MiniMax5hReset                *string                   `json:"minimax_5h_reset_at"`
	MiniMaxWeek                   *float64                  `json:"minimax_weekly_used_percent"`
	MiniMaxWeekReset              *string                   `json:"minimax_weekly_reset_at"`
	DeepseekBalanceMicros         *int64                    `json:"deepseek_balance_micros"`
	DeepseekCurrency              string                    `json:"deepseek_balance_currency"`
	DeepseekAvailable             *bool                     `json:"deepseek_balance_available"`
	DeepseekBalances              []core.AccountBalanceItem `json:"deepseek_balances"`
	KimiBalanceMicros             *int64                    `json:"kimi_balance_micros"`
	KimiCurrency                  string                    `json:"kimi_balance_currency"`
	KimiAvailable                 *bool                     `json:"kimi_balance_available"`
	KimiBalances                  []core.AccountBalanceItem `json:"kimi_balances"`
	WindowCostLimitMicros         *int64                    `json:"window_cost_limit_micros"`
	WindowCostStickyReserveMicros *int64                    `json:"window_cost_sticky_reserve_micros"`
	DailyQuotaMicros              *int64                    `json:"daily_quota_micros"`
	TotalQuotaMicros              *int64                    `json:"total_quota_micros"`
	MaxSessions                   *int                      `json:"max_sessions"`
	RPMLimit                      *int                      `json:"rpm_limit"`
	CodexCLIOnly                  bool                      `json:"codex_cli_only"`
	TLSFingerprint                bool                      `json:"tls_fingerprint"`
	TLSProfileID                  *int64                    `json:"tls_fingerprint_profile_id"`
	InterceptWarmup               bool                      `json:"intercept_warmup"`
	ModelAllowlist                []string                  `json:"model_allowlist"`
	UpstreamBillingGroupSync      *bool                     `json:"upstream_billing_group_sync_enabled"`
}

type AccountDetailWire struct {
	ProxyFallbackID   *int64                     `json:"proxy_fallback_origin_id"`
	Credentials       map[string]json.RawMessage `json:"credentials"`
	ID                int64                      `json:"id"`
	Name              string                     `json:"name"`
	Notes             *string                    `json:"notes"`
	Platform          string                     `json:"platform"`
	Type              string                     `json:"type"`
	CredentialsStatus map[string]bool            `json:"credentials_status"`
	ProxyID           *int64                     `json:"proxy_id"`
	Proxy             *struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Protocol string `json:"protocol"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
	} `json:"proxy"`
	GroupIDs               []int64              `json:"group_ids"`
	Groups                 []platform.NamedItem `json:"groups"`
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
	Extra                  AccountExtraWire     `json:"extra"`
}

type AccountAdminView struct {
	BaseURL                string                   `json:"base_url,omitempty"`
	ModelMapping           map[string]string        `json:"model_mapping,omitempty"`
	CustomHeaders          map[string]bool          `json:"custom_headers,omitempty"`
	Organization           string                   `json:"organization,omitempty"`
	Project                string                   `json:"project,omitempty"`
	Region                 string                   `json:"region,omitempty"`
	AccessKeyID            string                   `json:"access_key_id,omitempty"`
	ProjectID              string                   `json:"project_id,omitempty"`
	Location               string                   `json:"location,omitempty"`
	ID                     int64                    `json:"id"`
	Name                   string                   `json:"name"`
	Notes                  string                   `json:"notes"`
	Platform               string                   `json:"platform"`
	Type                   string                   `json:"type"`
	CredentialsStatus      map[string]bool          `json:"credentials_status"`
	ProxyFallbackID        *int64                   `json:"proxy_fallback_origin_id,omitempty"`
	ProxyID                *int64                   `json:"proxy_id"`
	ProxyName              string                   `json:"proxy_name,omitempty"`
	GroupIDs               []int64                  `json:"group_ids"`
	Groups                 []platform.NamedItem     `json:"groups"`
	Concurrency            int                      `json:"concurrency"`
	CurrentConcurrency     int                      `json:"current_concurrency"`
	ActivityKnown          *bool                    `json:"activity_known,omitempty"`
	Priority               int                      `json:"priority"`
	RateMultiplier         float64                  `json:"rate_multiplier"`
	Status                 string                   `json:"status"`
	Schedulable            bool                     `json:"schedulable"`
	Five                   *float64                 `json:"five_hours_used"`
	FiveResetAt            *string                  `json:"five_hours_reset_at,omitempty"`
	Week                   *float64                 `json:"week_used"`
	WeekResetAt            *string                  `json:"week_reset_at,omitempty"`
	RateLimitedAt          *string                  `json:"rate_limited_at,omitempty"`
	RateLimitResetAt       *string                  `json:"rate_limit_reset_at,omitempty"`
	OverloadUntil          *string                  `json:"overload_until,omitempty"`
	TempUnschedulableUntil *string                  `json:"temp_unschedulable_until,omitempty"`
	LastErrorCode          string                   `json:"last_error_code,omitempty"`
	LastErrorKind          string                   `json:"last_error_kind,omitempty"`
	LastUsedAt             *string                  `json:"last_used_at,omitempty"`
	ExpiresAt              *int64                   `json:"expires_at,omitempty"`
	AutoPauseOnExpired     bool                     `json:"auto_pause_on_expired"`
	Extra                  *AccountExtraView        `json:"extra,omitempty"`
	CreatedAt              string                   `json:"created_at"`
	UpdatedAt              string                   `json:"updated_at"`
	TodayRequests          *int64                   `json:"today_requests,omitempty"`
	TodayTokens            *int64                   `json:"today_tokens,omitempty"`
	TodayCostMicros        *int64                   `json:"today_cost_micros,omitempty"`
	TodayErrors            *int64                   `json:"today_errors,omitempty"`
	Balance                *core.AccountBalanceView `json:"balance,omitempty"`
	RPM5m                  *float64                 `json:"rpm_5m,omitempty"`
	AvgLatencyMs           *float64                 `json:"avg_latency_ms,omitempty"`
	Ledger                 *core.LedgerCardSummary  `json:"ledger,omitempty"`
	ConsoleURL             string                   `json:"console_url,omitempty"`
}

type accountWriteInput struct {
	Name               string             `json:"name,omitempty"`
	Notes              *string            `json:"notes,omitempty"`
	Platform           string             `json:"platform,omitempty"`
	Type               string             `json:"type,omitempty"`
	Credentials        map[string]any     `json:"credentials,omitempty"`
	Extra              *AccountExtraInput `json:"extra,omitempty"`
	ProxyID            *int64             `json:"proxy_id,omitempty"`
	ClearProxy         bool               `json:"clear_proxy,omitempty"`
	Concurrency        *int               `json:"concurrency,omitempty"`
	Priority           *int               `json:"priority,omitempty"`
	RateMultiplier     *float64           `json:"rate_multiplier,omitempty"`
	Status             string             `json:"status,omitempty"`
	Schedulable        *bool              `json:"schedulable,omitempty"`
	GroupIDs           *[]int64           `json:"group_ids,omitempty"`
	ExpiresAt          *int64             `json:"expires_at,omitempty"`
	ClearExpires       bool               `json:"clear_expires,omitempty"`
	AutoPauseOnExpired *bool              `json:"auto_pause_on_expired,omitempty"`
	GroupSyncEnabled   *bool              `json:"upstream_billing_group_sync_enabled,omitempty"`
	ConfirmMixedRisk   bool               `json:"confirm_mixed_channel_risk,omitempty"`
	ConsoleURL         *string            `json:"console_url,omitempty"`
}

func (in accountWriteInput) toBody(create bool, validPlatform func(string) bool) (map[string]any, error) {
	if in.ConsoleURL != nil {
		if _, err := normalizeAccountLink(*in.ConsoleURL); err != nil {
			return nil, err
		}
	}
	if create && (strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 || !validPlatform(in.Platform) || !validAccountType(in.Type) || len(in.Credentials) == 0) {
		return nil, platform.Fail(400, "invalid_input")
	}
	if in.Name != "" && (strings.TrimSpace(in.Name) == "" || len(in.Name) > 100) ||
		in.Platform != "" && !validPlatform(in.Platform) ||
		in.Type != "" && !validAccountType(in.Type) ||
		in.Status != "" && in.Status != "active" && in.Status != "inactive" ||
		in.Concurrency != nil && (*in.Concurrency < 0 || *in.Concurrency > 10000) ||
		in.Priority != nil && (*in.Priority < -1000 || *in.Priority > 10000) ||
		in.RateMultiplier != nil && *in.RateMultiplier < 0 ||
		in.ProxyID != nil && *in.ProxyID < 1 ||
		in.Extra != nil && !in.Extra.valid() {
		return nil, platform.Fail(400, "invalid_input")
	}
	body := map[string]any{}
	if in.Name != "" {
		body["name"] = strings.TrimSpace(in.Name)
	}
	if in.Notes != nil {
		body["notes"] = *in.Notes
	}
	if in.Platform != "" {
		body["platform"] = in.Platform
	}
	if in.Type != "" {
		body["type"] = in.Type
	}
	if len(in.Credentials) > 0 {
		body["credentials"] = in.Credentials
	}
	if in.Extra != nil {
		extraMap := map[string]any{}
		in.Extra.applyTo(extraMap)
		if len(extraMap) > 0 {
			body["extra"] = extraMap
		}
	}
	if in.ClearProxy {
		body["proxy_id"] = nil
	} else if in.ProxyID != nil {
		body["proxy_id"] = *in.ProxyID
	}
	if in.Concurrency != nil {
		body["concurrency"] = *in.Concurrency
	}
	if in.Priority != nil {
		body["priority"] = *in.Priority
	}
	if in.RateMultiplier != nil {
		body["rate_multiplier"] = *in.RateMultiplier
	}
	if in.Status != "" {
		body["status"] = in.Status
	}
	if in.Schedulable != nil {
		body["schedulable"] = *in.Schedulable
	}
	if in.GroupIDs != nil {
		body["group_ids"] = *in.GroupIDs
	}
	if in.ClearExpires {
		body["expires_at"] = nil
	} else if in.ExpiresAt != nil {
		body["expires_at"] = *in.ExpiresAt
	}
	if in.AutoPauseOnExpired != nil {
		body["auto_pause_on_expired"] = *in.AutoPauseOnExpired
	}
	if in.GroupSyncEnabled != nil {
		body["upstream_billing_group_sync_enabled"] = *in.GroupSyncEnabled
	}
	if in.ConfirmMixedRisk {
		body["confirm_mixed_channel_risk"] = true
	}
	if !create && len(body) == 0 {
		return nil, platform.Fail(400, "invalid_input")
	}
	return body, nil
}
