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
	Currency      string `json:"currency"`
	BalanceMicros int64  `json:"balance_micros"`
}

// PoolAccountExtraView holds strictly allowlisted non-secret account extra fields.
type PoolAccountExtraView struct {
	Codex5h                       *float64          `json:"codex_5h_used_percent,omitempty"`
	Codex5hReset                  *string           `json:"codex_5h_reset_at,omitempty"`
	Codex7d                       *float64          `json:"codex_7d_used_percent,omitempty"`
	Codex7dReset                  *string           `json:"codex_7d_reset_at,omitempty"`
	Kimi5h                        *float64          `json:"kimi_5h_used_percent,omitempty"`
	Kimi5hReset                   *string           `json:"kimi_5h_reset_at,omitempty"`
	KimiWeek                      *float64          `json:"kimi_weekly_used_percent,omitempty"`
	KimiWeekReset                 *string           `json:"kimi_weekly_reset_at,omitempty"`
	Zhipu5h                       *float64          `json:"zhipu_5h_used_percent,omitempty"`
	Zhipu5hReset                  *string           `json:"zhipu_5h_reset_at,omitempty"`
	ZhipuWeek                     *float64          `json:"zhipu_weekly_used_percent,omitempty"`
	ZhipuWeekReset                *string           `json:"zhipu_weekly_reset_at,omitempty"`
	MiniMax5h                     *float64          `json:"minimax_5h_used_percent,omitempty"`
	MiniMax5hReset                *string           `json:"minimax_5h_reset_at,omitempty"`
	MiniMaxWeek                   *float64          `json:"minimax_weekly_used_percent,omitempty"`
	MiniMaxWeekReset              *string           `json:"minimax_weekly_reset_at,omitempty"`
	DeepseekBalanceMicros         *int64            `json:"deepseek_balance_micros,omitempty"`
	DeepseekCurrency              string            `json:"deepseek_balance_currency,omitempty"`
	DeepseekAvailable             *bool             `json:"deepseek_balance_available,omitempty"`
	DeepseekBalances              []PoolBalanceItem `json:"deepseek_balances,omitempty"`
	KimiBalanceMicros             *int64            `json:"kimi_balance_micros,omitempty"`
	KimiCurrency                  string            `json:"kimi_balance_currency,omitempty"`
	KimiAvailable                 *bool             `json:"kimi_balance_available,omitempty"`
	KimiBalances                  []PoolBalanceItem `json:"kimi_balances,omitempty"`
	WindowCostLimitMicros         *int64            `json:"window_cost_limit_micros,omitempty"`
	WindowCostStickyReserveMicros *int64            `json:"window_cost_sticky_reserve_micros,omitempty"`
	DailyQuotaMicros              *int64            `json:"daily_quota_micros,omitempty"`
	TotalQuotaMicros              *int64            `json:"total_quota_micros,omitempty"`
	MaxSessions                   *int              `json:"max_sessions,omitempty"`
	RPMLimit                      *int              `json:"rpm_limit,omitempty"`
	CodexCLIOnly                  bool              `json:"codex_cli_only,omitempty"`
	TLSFingerprint                bool              `json:"tls_fingerprint,omitempty"`
	TLSProfileID                  *int64            `json:"tls_fingerprint_profile_id,omitempty"`
	InterceptWarmup               bool              `json:"intercept_warmup,omitempty"`
	ModelAllowlist                []string          `json:"model_allowlist,omitempty"`
	PrivacyMode                   string            `json:"privacy_mode,omitempty"`
	UpstreamBillingGroupSync      *bool             `json:"upstream_billing_group_sync_enabled,omitempty"`
}

// PoolUpstreamGroupPreviewView holds the allowlisted upstream billing group preview.
type PoolUpstreamGroupPreviewView struct {
	GroupName        string `json:"group_name,omitempty"`
	GroupDescription string `json:"group_description,omitempty"`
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
	Requests       int64 `json:"requests"`
	Tokens         int64 `json:"tokens"`
	CostMicros     int64 `json:"cost_micros"`
	UserCostMicros int64 `json:"user_cost_micros"`
}

// PoolAccountTodayStatsBatchView wraps batch today-stats.
type PoolAccountTodayStatsBatchView struct {
	Stats map[string]PoolAccountTodayStat `json:"stats"`
}

// PoolAccountStatsView is the allowlisted view for account stats.
type PoolAccountStatsView struct {
	Summary struct {
		TotalRequests   int64 `json:"total_requests"`
		TotalTokens     int64 `json:"total_tokens"`
		TotalCostMicros int64 `json:"total_cost_micros"`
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
	Success       bool              `json:"success"`
	BalanceMicros int64             `json:"balance_micros"`
	Currency      string            `json:"currency"`
	Balances      []PoolBalanceItem `json:"balances"`
	Available     bool              `json:"available"`
	FetchedAt     int64             `json:"fetched_at"`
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
	r.MustRegister("pool.account.upstream_billing_group_preview", mapData[PoolUpstreamGroupPreviewView])
	r.MustRegister("pool.account.schedule", mapPoolEmpty)
	r.MustRegister("pool.account.recover", mapPoolAccount)
	r.MustRegister("pool.account.clear_error", mapPoolAccount)
	r.MustRegister("pool.account.clear_rate_limit", mapPoolAccount)
	r.MustRegister("pool.account.reset_quota", mapPoolAccount)
	r.MustRegister("pool.account.refresh", mapPoolEmpty)
	r.MustRegister("pool.account.clear_temp_unsched", mapPoolEmpty)
	r.MustRegister("pool.account.usage", mapData[PoolAccountQuotaView])
	r.MustRegister("pool.account.usage_batch", mapData[PoolAccountQuotaBatchView])
	r.MustRegister("pool.account.today_stats_batch", mapPoolAccountTodayStatsBatch)
	r.MustRegister("pool.account.stats", mapPoolAccountStats)
	r.MustRegister("pool.account.models", mapData[[]PoolModelOption])
	r.MustRegister("pool.account.models_sync", mapData[PoolModelsListView])
	r.MustRegister("pool.account.balance", mapPoolAccountBalance)
	r.MustRegister("pool.account.revert_proxy", mapPoolEmpty)
	r.MustRegister("pool.account.privacy", mapPoolAccountPrivacy)
	r.MustRegister("pool.account.shadow", mapData[PoolAccountShadowView])
	r.MustRegister("pool.account.batch_create", mapPoolAccountBatchCreate)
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

	// OAuth complete & cookie auth (closed-loop inside Gate, returns AccountView without secrets)
	r.MustRegister("pool.oauth.complete.openai", mapPoolAccount)
	r.MustRegister("pool.oauth.complete.anthropic", mapPoolAccount)
	r.MustRegister("pool.oauth.complete.anthropic_setup", mapPoolAccount)
	r.MustRegister("pool.oauth.complete.gemini", mapPoolAccount)
	r.MustRegister("pool.oauth.complete.antigravity", mapPoolAccount)
	r.MustRegister("pool.oauth.complete.grok", mapPoolAccount)
	r.MustRegister("pool.oauth.cookie_auth.anthropic", mapPoolAccount)
	r.MustRegister("pool.oauth.cookie_auth.anthropic_setup", mapPoolAccount)

	registerPoolGroups(r)
	registerPoolInfra(r)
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
	GroupIDs               []int64                  `json:"group_ids"`
	Groups                 []PoolNamedItem          `json:"groups"`
	Concurrency            int                      `json:"concurrency"`
	CurrentConcurrency     int                      `json:"current_concurrency"`
	Priority               int                      `json:"priority"`
	RateMultiplier         float64                  `json:"rate_multiplier"`
	Status                 string                   `json:"status"`
	Schedulable            *bool                    `json:"schedulable"`
	RateLimitedAt          *string                  `json:"rate_limited_at"`
	RateLimitResetAt       *string                  `json:"rate_limit_reset_at"`
	OverloadUntil          *string                  `json:"overload_until"`
	TempUnschedulableUntil *string                  `json:"temp_unschedulable_until"`
	LastErrorCode          string                   `json:"last_error_code"`
	LastErrorKind          string                   `json:"last_error_kind"`
	ErrorMessage           *string                  `json:"error_message"`
	LastUsedAt             *string                  `json:"last_used_at"`
	ExpiresAt              *int64                   `json:"expires_at"`
	AutoPauseOnExpired     bool                     `json:"auto_pause_on_expired"`
	CreatedAt              string                   `json:"created_at"`
	UpdatedAt              string                   `json:"updated_at"`
	Extra                  officialPoolAccountExtra `json:"extra"`
}

func convertOfficialAccount(a officialAccountWire) (PoolAccountView, error) {
	extra, err := mapPoolAccountExtra(a.Extra)
	if err != nil {
		return PoolAccountView{}, err
	}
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
		Extra:                    extra,
	}, nil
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
	return convertOfficialAccount(src)
}

func mapPoolAccountsPage(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[PoolPage[officialAccountWire]](raw)
	if err != nil {
		return nil, err
	}
	items := make([]PoolAccountView, 0, len(src.Items))
	for _, item := range src.Items {
		mapped, mErr := convertOfficialAccount(item)
		if mErr != nil {
			return nil, mErr
		}
		items = append(items, mapped)
	}
	return PoolPage[PoolAccountView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}
