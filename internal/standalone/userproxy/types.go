package userproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// FlexID unmarshals a positive or non-negative integer JSON ID (or numeric string)
// and always marshals back as a JSON string.
type FlexID string

func (id *FlexID) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*id = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*id = ""
			return nil
		}
		if _, err := parseIDString(s, true); err != nil {
			return err
		}
		*id = FlexID(s)
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return err
	}
	raw := num.String()
	if strings.ContainsAny(raw, ".eE+-") {
		return errors.New("userproxy: id must be a non-negative integer")
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return errors.New("userproxy: id out of range")
	}
	*id = FlexID(strconv.FormatInt(n, 10))
	return nil
}

func (id FlexID) String() string { return string(id) }

func flexIDPtr(id FlexID) *string {
	if id == "" {
		return nil
	}
	s := string(id)
	return &s
}

func flexIDSliceToStrings(ids []FlexID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			out = append(out, string(id))
		}
	}
	return out
}

func parseIDString(raw string, allowZero bool) (int64, error) {
	if raw == "" || len(raw) > 19 {
		return 0, errors.New("userproxy: invalid id")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, errors.New("userproxy: invalid id")
		}
	}
	if len(raw) > 1 && raw[0] == '0' {
		return 0, errors.New("userproxy: invalid id leading zero")
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, errors.New("userproxy: invalid id overflow")
	}
	if !allowZero && n <= 0 {
		return 0, errors.New("userproxy: id must be positive")
	}
	return n, nil
}

// maskAPIKey hides API key plaintext, keeping at most the trailing 4 bytes when longer than 12 bytes.
func maskAPIKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) > 12 {
		return "••••••••" + trimmed[len(trimmed)-4:]
	}
	return "••••••••"
}

// maskRedeemCode hides redeem code plaintext, keeping at most the trailing 4 runes when longer than 8 runes.
func maskRedeemCode(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) > 8 {
		return "••••••••" + string(runes[len(runes)-4:])
	}
	return "••••••••"
}

// MessageView is returned by ack-style official endpoints such as password change, delete key, and mark announcement read.
type MessageView struct {
	Message string `json:"message"`
}

// SuccessView is returned by TOTP enable/disable endpoints.
type SuccessView struct {
	Success bool `json:"success"`
}

// UserProfileView is the strictly projected view for GET /api/user/profile and PUT /api/user/profile.
type UserProfileView struct {
	ID                        string   `json:"id"`
	Email                     string   `json:"email"`
	Username                  string   `json:"username"`
	Role                      string   `json:"role"`
	AvatarURL                 string   `json:"avatar_url,omitempty"`
	Balance                   float64  `json:"balance"`
	FrozenBalance             float64  `json:"frozen_balance"`
	Concurrency               int      `json:"concurrency"`
	RPMLimit                  int      `json:"rpm_limit"`
	Status                    string   `json:"status"`
	AllowedGroups             []string `json:"allowed_groups"`
	BalanceNotifyEnabled      bool     `json:"balance_notify_enabled"`
	BalanceNotifyThresholdType string  `json:"balance_notify_threshold_type,omitempty"`
	BalanceNotifyThreshold    *float64 `json:"balance_notify_threshold"`
	BalanceNotifyExtraEmails  []string `json:"balance_notify_extra_emails"`
	TotalRecharged            float64  `json:"total_recharged"`
	LastActiveAt              *string  `json:"last_active_at,omitempty"`
	CreatedAt                 string   `json:"created_at"`
	UpdatedAt                 string   `json:"updated_at"`
}

// APIKeyGroupView is the allowlisted group summary nested on API keys and usage items.
type APIKeyGroupView struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Platform         string  `json:"platform,omitempty"`
	SubscriptionType string  `json:"subscription_type,omitempty"`
	RateMultiplier   float64 `json:"rate_multiplier,omitempty"`
	IsExclusive      bool    `json:"is_exclusive,omitempty"`
}

// APIKeyView exposes API key metadata strictly with a masked key (never plaintext).
type APIKeyView struct {
	ID                 string           `json:"id"`
	UserID             string           `json:"user_id"`
	KeyMasked          string           `json:"key_masked"`
	Name               string           `json:"name"`
	GroupID            *string          `json:"group_id"`
	Status             string           `json:"status"`
	IPWhitelist        []string         `json:"ip_whitelist"`
	IPBlacklist        []string         `json:"ip_blacklist"`
	LastUsedAt         *string          `json:"last_used_at"`
	LastUsedIP         *string          `json:"last_used_ip"`
	Quota              float64          `json:"quota"`
	QuotaUsed          float64          `json:"quota_used"`
	ExpiresAt          *string          `json:"expires_at"`
	CreatedAt          string           `json:"created_at"`
	UpdatedAt          string           `json:"updated_at"`
	CurrentConcurrency int              `json:"current_concurrency"`
	RateLimit5h        float64          `json:"rate_limit_5h"`
	RateLimit1d        float64          `json:"rate_limit_1d"`
	RateLimit7d        float64          `json:"rate_limit_7d"`
	Usage5h            float64          `json:"usage_5h"`
	Usage1d            float64          `json:"usage_1d"`
	Usage7d            float64          `json:"usage_7d"`
	Window5hStart      *string          `json:"window_5h_start"`
	Window1dStart      *string          `json:"window_1d_start"`
	Window7dStart      *string          `json:"window_7d_start"`
	Reset5hAt          *string          `json:"reset_5h_at,omitempty"`
	Reset1dAt          *string          `json:"reset_1d_at,omitempty"`
	Reset7dAt          *string          `json:"reset_7d_at,omitempty"`
	Group              *APIKeyGroupView `json:"group,omitempty"`
}

// APIKeyCreatedView is returned exclusively by POST /api/user/keys and includes the one-time plaintext key.
type APIKeyCreatedView struct {
	APIKeyView
	Key string `json:"key"`
}

// APIKeyPageView wraps paginated API keys.
type APIKeyPageView struct {
	Items    []APIKeyView `json:"items"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
	Pages    int          `json:"pages"`
}

// UsageKeyRefView is the safe masked API key reference nested inside a usage log item.
type UsageKeyRefView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	KeyMasked string `json:"key_masked"`
}

// UsageLogView is the strictly projected end-user usage log item.
// Operator/provider internals (account_id, upstream_endpoint, ip_address, session_id) are omitted.
type UsageLogView struct {
	ID                        string           `json:"id"`
	APIKeyID                  *string          `json:"api_key_id"`
	RequestID                 string           `json:"request_id"`
	Model                     string           `json:"model"`
	ServiceTier               string           `json:"service_tier,omitempty"`
	ReasoningEffort           string           `json:"reasoning_effort,omitempty"`
	InboundEndpoint           string           `json:"inbound_endpoint,omitempty"`
	GroupID                   *string          `json:"group_id"`
	SubscriptionID            *string          `json:"subscription_id"`
	InputTokens               int64            `json:"input_tokens"`
	OutputTokens              int64            `json:"output_tokens"`
	CacheCreationTokens       int64            `json:"cache_creation_tokens"`
	CacheReadTokens           int64            `json:"cache_read_tokens"`
	CacheCreation5mTokens     int64            `json:"cache_creation_5m_tokens"`
	CacheCreation1hTokens     int64            `json:"cache_creation_1h_tokens"`
	InputCost                 float64          `json:"input_cost"`
	OutputCost                float64          `json:"output_cost"`
	CacheCreationCost         float64          `json:"cache_creation_cost"`
	CacheReadCost             float64          `json:"cache_read_cost"`
	TotalCost                 float64          `json:"total_cost"`
	ActualCost                float64          `json:"actual_cost"`
	RateMultiplier            float64          `json:"rate_multiplier"`
	LongContextBillingApplied bool             `json:"long_context_billing_applied"`
	BillingType               int              `json:"billing_type"`
	RequestType               int              `json:"request_type"`
	Stream                    bool             `json:"stream"`
	DurationMs                *int64           `json:"duration_ms"`
	FirstTokenMs              *int64           `json:"first_token_ms"`
	ImageCount                int              `json:"image_count"`
	ImageSize                 string           `json:"image_size,omitempty"`
	BillingMode               string           `json:"billing_mode,omitempty"`
	CreatedAt                 string           `json:"created_at"`
	APIKey                    *UsageKeyRefView `json:"api_key,omitempty"`
	Group                     *APIKeyGroupView `json:"group,omitempty"`
}

// UsagePageView wraps paginated user usage logs.
type UsagePageView struct {
	Items    []UsageLogView `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Pages    int            `json:"pages"`
}

// UsageStatsView is the strictly projected view for GET /api/user/usage/stats.
// Account-cost and upstream-endpoint fields are never exposed to terminal users.
type UsageStatsView struct {
	TotalRequests            int64   `json:"total_requests"`
	TotalInputTokens         int64   `json:"total_input_tokens"`
	TotalOutputTokens        int64   `json:"total_output_tokens"`
	TotalCacheTokens         int64   `json:"total_cache_tokens"`
	TotalCacheCreationTokens int64   `json:"total_cache_creation_tokens"`
	TotalCacheReadTokens     int64   `json:"total_cache_read_tokens"`
	TotalTokens              int64   `json:"total_tokens"`
	TotalCost                float64 `json:"total_cost"`
	TotalActualCost          float64 `json:"total_actual_cost"`
	AverageDurationMs        float64 `json:"average_duration_ms"`
}

// UsageTrendPointView represents one point in GET /api/user/usage/trend.
type UsageTrendPointView struct {
	Date                string  `json:"date"`
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	TotalTokens         int64   `json:"total_tokens"`
	Cost                float64 `json:"cost"`
	ActualCost          float64 `json:"actual_cost"`
}

// UsageTrendView wraps the trend series returned by GET /api/user/usage/trend.
type UsageTrendView struct {
	Trend       []UsageTrendPointView `json:"trend"`
	StartDate   string                `json:"start_date"`
	EndDate     string                `json:"end_date"`
	Granularity string                `json:"granularity"`
}

// RedeemCodeView masks redeem code plaintext on both redeem execution and history responses.
type RedeemCodeView struct {
	ID           string           `json:"id"`
	CodeMasked   string           `json:"code_masked"`
	Type         string           `json:"type"`
	Value        float64          `json:"value"`
	Status       string           `json:"status"`
	UsedAt       *string          `json:"used_at"`
	CreatedAt    string           `json:"created_at"`
	ExpiresAt    *string          `json:"expires_at,omitempty"`
	GroupID      *string          `json:"group_id,omitempty"`
	ValidityDays int              `json:"validity_days,omitempty"`
	Notes        string           `json:"notes,omitempty"`
	Group        *APIKeyGroupView `json:"group,omitempty"`
}

// RedeemHistoryView wraps redeem history items.
type RedeemHistoryView struct {
	Items []RedeemCodeView `json:"items"`
}

// SubscriptionView is the allowlisted view of one user subscription.
type SubscriptionView struct {
	ID                 string           `json:"id"`
	UserID             string           `json:"user_id"`
	GroupID            string           `json:"group_id"`
	StartsAt           string           `json:"starts_at"`
	ExpiresAt          string           `json:"expires_at"`
	Status             string           `json:"status"`
	DailyWindowStart   *string          `json:"daily_window_start"`
	WeeklyWindowStart  *string          `json:"weekly_window_start"`
	MonthlyWindowStart *string          `json:"monthly_window_start"`
	DailyUsageUSD      float64          `json:"daily_usage_usd"`
	WeeklyUsageUSD     float64          `json:"weekly_usage_usd"`
	MonthlyUsageUSD    float64          `json:"monthly_usage_usd"`
	CreatedAt          string           `json:"created_at"`
	UpdatedAt          string           `json:"updated_at"`
	RevokedAt          *string          `json:"revoked_at,omitempty"`
	Group              *APIKeyGroupView `json:"group,omitempty"`
}

// SubscriptionsListView wraps GET /api/user/subscriptions.
type SubscriptionsListView struct {
	Items []SubscriptionView `json:"items"`
}

// UsageWindowProgressView describes one rolling limit window (daily/weekly/monthly).
type UsageWindowProgressView struct {
	LimitUSD        float64 `json:"limit_usd"`
	UsedUSD         float64 `json:"used_usd"`
	RemainingUSD    float64 `json:"remaining_usd"`
	Percentage      float64 `json:"percentage"`
	WindowStart     string  `json:"window_start"`
	ResetsAt        string  `json:"resets_at"`
	ResetsInSeconds int64   `json:"resets_in_seconds"`
}

// SubscriptionProgressDetailView matches official SubscriptionProgress.
type SubscriptionProgressDetailView struct {
	ID            string                   `json:"id"`
	GroupName     string                   `json:"group_name"`
	ExpiresAt     string                   `json:"expires_at"`
	ExpiresInDays int                      `json:"expires_in_days"`
	Daily         *UsageWindowProgressView `json:"daily,omitempty"`
	Weekly        *UsageWindowProgressView `json:"weekly,omitempty"`
	Monthly       *UsageWindowProgressView `json:"monthly,omitempty"`
}

// SubscriptionProgressItemView pairs a subscription with its computed window progress.
type SubscriptionProgressItemView struct {
	Subscription SubscriptionView               `json:"subscription"`
	Progress     SubscriptionProgressDetailView `json:"progress"`
}

// SubscriptionProgressListView wraps GET /api/user/subscriptions/progress.
type SubscriptionProgressListView struct {
	Items []SubscriptionProgressItemView `json:"items"`
}

// GroupView is the strictly projected view of an available user group.
type GroupView struct {
	ID                           string   `json:"id"`
	Name                         string   `json:"name"`
	Description                  string   `json:"description"`
	Platform                     string   `json:"platform"`
	RateMultiplier               float64  `json:"rate_multiplier"`
	IsExclusive                  bool     `json:"is_exclusive"`
	Status                       string   `json:"status"`
	SubscriptionType             string   `json:"subscription_type"`
	DailyLimitUSD                *float64 `json:"daily_limit_usd"`
	WeeklyLimitUSD               *float64 `json:"weekly_limit_usd"`
	MonthlyLimitUSD              *float64 `json:"monthly_limit_usd"`
	LongContextPricingEnabled    bool     `json:"long_context_pricing_enabled"`
	AllowImageGeneration         bool     `json:"allow_image_generation"`
	AllowBatchImageGeneration    bool     `json:"allow_batch_image_generation"`
	ImageRateIndependent         bool     `json:"image_rate_independent"`
	ImageRateMultiplier          float64  `json:"image_rate_multiplier"`
	PeakRateEnabled              bool     `json:"peak_rate_enabled"`
	PeakStart                    string   `json:"peak_start"`
	PeakEnd                      string   `json:"peak_end"`
	PeakRateMultiplier           float64  `json:"peak_rate_multiplier"`
	ClaudeCodeOnly               bool     `json:"claude_code_only"`
	RPMLimit                     int      `json:"rpm_limit"`
	MaxReasoningEffort           string   `json:"max_reasoning_effort,omitempty"`
	AllowMessagesDispatch        bool     `json:"allow_messages_dispatch"`
	AllowLive                    bool     `json:"allow_live"`
	CreatedAt                    string   `json:"created_at"`
	UpdatedAt                    string   `json:"updated_at"`
}

// GroupsListView wraps GET /api/user/groups.
type GroupsListView struct {
	Items []GroupView `json:"items"`
}

// AnnouncementView is the strictly projected view of one announcement.
type AnnouncementView struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Content    string  `json:"content"`
	NotifyMode string  `json:"notify_mode"`
	StartsAt   *string `json:"starts_at,omitempty"`
	EndsAt     *string `json:"ends_at,omitempty"`
	ReadAt     *string `json:"read_at,omitempty"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
}

// AnnouncementsListView wraps GET /api/user/announcements.
type AnnouncementsListView struct {
	Items []AnnouncementView `json:"items"`
}

// TOTPStatusView models GET /api/user/totp/status.
type TOTPStatusView struct {
	Enabled        bool   `json:"enabled"`
	EnabledAt      string `json:"enabled_at,omitempty"`
	FeatureEnabled bool   `json:"feature_enabled"`
}

// TOTPSetupView models POST /api/user/totp/setup.
type TOTPSetupView struct {
	Secret     string `json:"secret"`
	QRCodeURL  string `json:"qr_code_url"`
	SetupToken string `json:"setup_token"`
	Countdown  int    `json:"countdown"`
}

// PricingIntervalView describes one tiered pricing interval.
type PricingIntervalView struct {
	MinTokens            int      `json:"min_tokens"`
	MaxTokens            *int     `json:"max_tokens"`
	TierLabel            string   `json:"tier_label,omitempty"`
	InputPrice           *float64 `json:"input_price"`
	OutputPrice          *float64 `json:"output_price"`
	CacheWritePrice      *float64 `json:"cache_write_price"`
	CacheWrite1hPrice    *float64 `json:"cache_write_1h_price"`
	CacheReadPrice       *float64 `json:"cache_read_price"`
	InputMultiplier      *float64 `json:"input_multiplier"`
	OutputMultiplier     *float64 `json:"output_multiplier"`
	CacheWriteMultiplier *float64 `json:"cache_write_multiplier"`
	CacheReadMultiplier  *float64 `json:"cache_read_multiplier"`
	PerRequestPrice      *float64 `json:"per_request_price"`
}

// ModelPricingView describes model pricing inside channels and model plaza.
type ModelPricingView struct {
	BillingMode                  string                `json:"billing_mode"`
	InputPrice                   *float64              `json:"input_price"`
	OutputPrice                  *float64              `json:"output_price"`
	CacheWritePrice              *float64              `json:"cache_write_price"`
	CacheWrite1hPrice            *float64              `json:"cache_write_1h_price"`
	CacheReadPrice               *float64              `json:"cache_read_price"`
	MaxReasoningEffortMultiplier *float64              `json:"max_reasoning_effort_multiplier,omitempty"`
	ImageInputPrice              *float64              `json:"image_input_price"`
	ImageOutputPrice             *float64              `json:"image_output_price"`
	PerRequestPrice              *float64              `json:"per_request_price"`
	Intervals                    []PricingIntervalView `json:"intervals"`
}

// ChannelGroupView describes a group exposed inside an available channel section.
type ChannelGroupView struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Platform           string  `json:"platform"`
	SubscriptionType   string  `json:"subscription_type"`
	RateMultiplier     float64 `json:"rate_multiplier"`
	PeakRateEnabled    bool    `json:"peak_rate_enabled"`
	PeakStart          string  `json:"peak_start"`
	PeakEnd            string  `json:"peak_end"`
	PeakRateMultiplier float64 `json:"peak_rate_multiplier"`
	IsExclusive        bool    `json:"is_exclusive"`
}

// ChannelModelView describes a supported model inside a channel platform section.
type ChannelModelView struct {
	Name     string            `json:"name"`
	Platform string            `json:"platform"`
	Pricing  *ModelPricingView `json:"pricing"`
}

// ChannelPlatformView groups supported models and groups by platform.
type ChannelPlatformView struct {
	Platform        string             `json:"platform"`
	Groups          []ChannelGroupView `json:"groups"`
	SupportedModels []ChannelModelView `json:"supported_models"`
}

// ChannelView describes one available channel returned by GET /api/user/channels.
type ChannelView struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Platforms   []ChannelPlatformView `json:"platforms"`
}

// ChannelsListView wraps GET /api/user/channels.
type ChannelsListView struct {
	Items []ChannelView `json:"items"`
}

// ModelPlazaOfficialPricingView describes official reference pricing.
type ModelPlazaOfficialPricingView struct {
	InputPrice        *float64              `json:"input_price"`
	OutputPrice       *float64              `json:"output_price"`
	CacheWritePrice   *float64              `json:"cache_write_price"`
	CacheWrite1hPrice *float64              `json:"cache_write_1h_price,omitempty"`
	CacheReadPrice    *float64              `json:"cache_read_price"`
	Intervals         []PricingIntervalView `json:"intervals,omitempty"`
}

// ModelPlazaTimePeriodView describes one time-based pricing window.
type ModelPlazaTimePeriodView struct {
	StartTime  string  `json:"start_time"`
	EndTime    string  `json:"end_time"`
	Multiplier float64 `json:"multiplier"`
}

// ModelPlazaTimePricingView describes schedule-based pricing rules.
type ModelPlazaTimePricingView struct {
	Timezone     string                     `json:"timezone"`
	WeekdaysOnly bool                       `json:"weekdays_only,omitempty"`
	Periods      []ModelPlazaTimePeriodView `json:"periods"`
}

// ModelPlazaModelView describes one model entry in the plaza.
type ModelPlazaModelView struct {
	Name             string                         `json:"name"`
	Platform         string                         `json:"platform"`
	Pricing          *ModelPricingView              `json:"pricing"`
	OfficialPricing  *ModelPlazaOfficialPricingView `json:"official_pricing"`
	LongContextBasis string                         `json:"long_context_basis,omitempty"`
	TimePricing      *ModelPlazaTimePricingView     `json:"time_pricing,omitempty"`
}

// ModelPlazaGroupView describes one group in the model plaza.
type ModelPlazaGroupView struct {
	ID                        string                `json:"id"`
	Name                      string                `json:"name"`
	Description               string                `json:"description"`
	Platform                  string                `json:"platform"`
	SubscriptionType          string                `json:"subscription_type"`
	RateMultiplier            float64               `json:"rate_multiplier"`
	UserRateMultiplier        *float64              `json:"user_rate_multiplier,omitempty"`
	PeakRateEnabled           bool                  `json:"peak_rate_enabled"`
	PeakStart                 string                `json:"peak_start"`
	PeakEnd                   string                `json:"peak_end"`
	PeakRateMultiplier        float64               `json:"peak_rate_multiplier"`
	IsExclusive               bool                  `json:"is_exclusive"`
	ImageRateIndependent      bool                  `json:"image_rate_independent"`
	ImageRateMultiplier       float64               `json:"image_rate_multiplier"`
	LongContextPricingEnabled bool                  `json:"long_context_pricing_enabled"`
	Models                    []ModelPlazaModelView `json:"models"`
}

// ModelPlazaView models GET /api/user/models.
type ModelPlazaView struct {
	Description string                `json:"description"`
	Groups      []ModelPlazaGroupView `json:"groups"`
}
