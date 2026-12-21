package sitecall

import (
	"encoding/json"
	"time"
)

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

// PoolAccountBatchCreateItemView holds one allowlisted result from accounts/batch.
// Raw upstream error messages are redacted into controlled categories.
type PoolAccountBatchCreateItemView struct {
	Name    string `json:"name"`
	ID      *int64 `json:"id,omitempty"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// PoolAccountBatchCreateView summarizes batch account creation outcomes.
type PoolAccountBatchCreateView struct {
	Success int                              `json:"success"`
	Failed  int                              `json:"failed"`
	Results []PoolAccountBatchCreateItemView `json:"results"`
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
	DailyLimitMicros          *int64              `json:"daily_limit_micros"`
	WeeklyLimitMicros         *int64              `json:"weekly_limit_micros"`
	MonthlyLimitMicros        *int64              `json:"monthly_limit_micros"`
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
	GroupID         int64 `json:"group_id"`
	TodayCostMicros int64 `json:"today_cost_micros"`
	TotalCostMicros int64 `json:"total_cost_micros"`
}

// PoolGroupKeyView holds a strictly masked group API key row (never raw key!).
type PoolGroupKeyView struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Masked          string `json:"masked"`
	Status          string `json:"status"`
	UserID          int64  `json:"user_id"`
	UserEmail       string `json:"user_email,omitempty"`
	QuotaMicros     int64  `json:"quota_micros"`
	QuotaUsedMicros int64  `json:"quota_used_micros"`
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

func registerPoolGroups(r *Registry) {
	// Groups & composite routes
	r.MustRegister("pool.groups.list", mapPoolGroupsList)
	r.MustRegister("pool.groups.all", mapPoolGroupsAll)
	r.MustRegister("pool.groups.capacity", mapData[[]PoolGroupCapacityView])
	r.MustRegister("pool.groups.usage_summary", mapPoolGroupUsageSummary)
	r.MustRegister("pool.groups.sort_order", mapPoolEmpty)
	r.MustRegister("pool.group.get", ubMapData(mapPoolGroupItem))
	r.MustRegister("pool.group.create", ubMapData(mapPoolGroupItem))
	r.MustRegister("pool.group.update", ubMapData(mapPoolGroupItem))
	r.MustRegister("pool.group.delete", mapPoolEmpty)
	r.MustRegister("pool.group.duplicate", ubMapData(mapPoolGroupItem))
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
	r.MustRegister("pool.groups.live_capability", mapData[PoolGroupLiveCapabilityView])
	r.MustRegister("pool.group.rpm_overrides.set", mapPoolEmpty)
	r.MustRegister("pool.group.rpm_overrides.clear", mapPoolEmpty)
}

// PoolGroupLiveCapabilityView reports whether live attestation is supported on the site.
type PoolGroupLiveCapabilityView struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

func mapPoolAccountBatchCreate(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Success int `json:"success"`
		Failed  int `json:"failed"`
		Results []struct {
			Name    string  `json:"name"`
			ID      *int64  `json:"id"`
			Success bool    `json:"success"`
			Error   *string `json:"error"`
		} `json:"results"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if src.Success < 0 || src.Failed < 0 {
		return nil, ErrInvalidPayload
	}
	results := make([]PoolAccountBatchCreateItemView, 0, len(src.Results))
	for _, item := range src.Results {
		row := PoolAccountBatchCreateItemView{
			Name:    item.Name,
			Success: item.Success,
		}
		if item.ID != nil && *item.ID > 0 {
			id := *item.ID
			row.ID = &id
		}
		if !item.Success {
			code, _ := redactPoolError("", "", item.Error)
			if code == "" || code == "upstream_error" {
				code = "create_failed"
			}
			row.Error = code
		}
		results = append(results, row)
	}
	return PoolAccountBatchCreateView{
		Success: src.Success,
		Failed:  src.Failed,
		Results: results,
	}, nil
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
		quota, err := FloatToMicros(k.Quota)
		if err != nil {
			return nil, err
		}
		quotaUsed, err := FloatToMicros(k.QuotaUsed)
		if err != nil {
			return nil, err
		}
		masked := "••••••••"
		if len(k.Key) > 12 {
			masked += k.Key[len(k.Key)-4:]
		}
		email := ""
		if k.User != nil {
			email = k.User.Email
		}
		items = append(items, PoolGroupKeyView{
			ID:              k.ID,
			Name:            k.Name,
			Masked:          masked,
			Status:          k.Status,
			UserID:          k.UserID,
			UserEmail:       email,
			QuotaMicros:     quota,
			QuotaUsedMicros: quotaUsed,
		})
	}
	return PoolPage[PoolGroupKeyView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}
