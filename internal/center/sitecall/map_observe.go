package sitecall

import (
	"encoding/json"
	"time"
)

// RiskEngineView holds non-secret risk control engine config.
type RiskEngineView struct {
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	KeysConfigured bool   `json:"api_key_configured"`
	Timeout        int    `json:"timeout_ms"`
}

// RiskExcludedAccountView is the allowlisted account summary excluded from risk control.
type RiskExcludedAccountView struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Type     string `json:"type"`
}

// RiskConfigView holds non-secret risk control settings.
type RiskConfigView struct {
	Enabled            bool                      `json:"enabled"`
	Engine             string                    `json:"engine"`
	Mode               string                    `json:"mode"`
	Model              string                    `json:"model"`
	SampleRate         int                       `json:"sample_rate"`
	AllGroups          bool                      `json:"all_groups"`
	GroupIDs           []int64                   `json:"group_ids"`
	ExcludedAccountIDs []int64                   `json:"excluded_account_ids"`
	ExcludedAccounts   []RiskExcludedAccountView `json:"excluded_accounts"`
	AutoBan            bool                      `json:"auto_ban_enabled"`
	BanThreshold       int                       `json:"ban_threshold"`
	KeysConfigured     bool                      `json:"api_key_configured"`
	BaseURL            string                    `json:"base_url"`
	Timeout            int                       `json:"timeout_ms"`
	RecordNonHits      bool                      `json:"record_non_hits"`
	BlockStatus        int                       `json:"block_status"`
	BlockMessage       string                    `json:"block_message"`
	HitRetention       int                       `json:"hit_retention_days"`
	OtherRetention     int                       `json:"non_hit_retention_days"`
	OpenAI             RiskEngineView            `json:"openai"`
	Profiles           map[string]RiskEngineView `json:"engine_configs,omitempty"`
}

// RiskLogRowView is the allowlisted risk control log row.
type RiskLogRowView struct {
	ID        int64     `json:"id"`
	UserID    *int64    `json:"user_id"`
	Email     string    `json:"user_email"`
	RequestID string    `json:"request_id"`
	Model     string    `json:"model"`
	Group     string    `json:"group_name"`
	Action    string    `json:"action"`
	Flagged   bool      `json:"flagged"`
	Category  string    `json:"highest_category"`
	Score     float64   `json:"highest_score"`
	Banned    bool      `json:"auto_banned"`
	UserState string    `json:"user_status"`
	Created   time.Time `json:"created_at"`
}

// RiskKeyStatusView is the allowlisted key probe status (masked only).
type RiskKeyStatusView struct {
	Index          int        `json:"index"`
	KeyHash        string     `json:"key_hash"`
	Masked         string     `json:"masked"`
	Status         string     `json:"status"`
	FailureCount   int        `json:"failure_count"`
	SuccessCount   int64      `json:"success_count"`
	LastCheckedAt  *time.Time `json:"last_checked_at,omitempty"`
	FrozenUntil    *time.Time `json:"frozen_until,omitempty"`
	LastLatencyMS  int        `json:"last_latency_ms"`
	LastHTTPStatus int        `json:"last_http_status"`
}

// RiskStatusView is the allowlisted risk control runtime view.
type RiskStatusView struct {
	Engine            string              `json:"engine"`
	Enabled           bool                `json:"enabled"`
	RiskEnabled       bool                `json:"risk_control_enabled"`
	Mode              string              `json:"mode"`
	WorkerCount       int                 `json:"worker_count"`
	ActiveWorkers     int                 `json:"active_workers"`
	QueueSize         int                 `json:"queue_size"`
	QueueLength       int                 `json:"queue_length"`
	QueueUsage        float64             `json:"queue_usage_percent"`
	Dropped           int64               `json:"dropped"`
	Processed         int64               `json:"processed"`
	Errors            int64               `json:"errors"`
	PreBlockChecked   int64               `json:"pre_block_checked"`
	PreBlockBlocked   int64               `json:"pre_block_blocked"`
	PreBlockErrors    int64               `json:"pre_block_errors"`
	PreBlockLatencyMS int64               `json:"pre_block_avg_latency_ms"`
	FlaggedHashCount  int64               `json:"flagged_hash_count"`
	LastCleanupAt     *time.Time          `json:"last_cleanup_at,omitempty"`
	Keys              []RiskKeyStatusView `json:"api_key_statuses"`
}

// RiskKeyTestView is the allowlisted view for risk key testing.
type RiskKeyTestView struct {
	Items []RiskKeyStatusView `json:"items"`
	Audit *struct {
		Flagged        bool               `json:"flagged"`
		Category       string             `json:"highest_category"`
		Score          float64            `json:"highest_score"`
		Composite      float64            `json:"composite_score"`
		CategoryScores map[string]float64 `json:"category_scores"`
		Thresholds     map[string]float64 `json:"thresholds"`
	} `json:"audit_result,omitempty"`
}

// DeletedBoolView wraps a boolean deletion result.
type DeletedBoolView struct {
	Deleted bool `json:"deleted"`
}

// UsageCleanupFiltersView is the allowlisted filter projection on a cleanup task.
type UsageCleanupFiltersView struct {
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	UserID      *int64    `json:"user_id,omitempty"`
	APIKeyID    *int64    `json:"api_key_id,omitempty"`
	AccountID   *int64    `json:"account_id,omitempty"`
	GroupID     *int64    `json:"group_id,omitempty"`
	Model       *string   `json:"model,omitempty"`
	Stream      *bool     `json:"stream,omitempty"`
	BillingType *int8     `json:"billing_type,omitempty"`
}

// UsageCleanupTaskView is the allowlisted usage cleanup task projection.
type UsageCleanupTaskView struct {
	ID          int64                   `json:"id"`
	Status      string                  `json:"status"`
	Filters     UsageCleanupFiltersView `json:"filters"`
	DeletedRows int64                   `json:"deleted_rows"`
	StartedAt   *time.Time              `json:"started_at,omitempty"`
	FinishedAt  *time.Time              `json:"finished_at,omitempty"`
	CreatedAt   time.Time               `json:"created_at"`
}

// UsageCleanupCancelView is the allowlisted cancel response.
type UsageCleanupCancelView struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// OpsRequestRowView is the allowlisted ops request log row.
type OpsRequestRowView struct {
	Kind         string `json:"kind"`
	CreatedAt    string `json:"created_at"`
	RequestID    string `json:"request_id"`
	Platform     string `json:"platform"`
	Model        string `json:"model"`
	DurationMs   *int64 `json:"duration_ms"`
	FirstTokenMs *int64 `json:"first_token_ms"`
	StatusCode   *int   `json:"status_code"`
	ErrorID      *int64 `json:"error_id"`
	Phase        string `json:"phase"`
	Severity     string `json:"severity"`
	UserID       *int64 `json:"user_id"`
	APIKeyID     *int64 `json:"api_key_id"`
	AccountID    *int64 `json:"account_id"`
	GroupID      *int64 `json:"group_id"`
	Stream       bool   `json:"stream"`
}

// OpsErrorRowView is the allowlisted ops error row (without raw messages/details).
type OpsErrorRowView struct {
	ID                 int64   `json:"id"`
	CreatedAt          string  `json:"created_at"`
	Phase              string  `json:"phase"`
	Type               string  `json:"type"`
	ErrorOwner         string  `json:"error_owner"`
	ErrorSource        string  `json:"error_source"`
	Severity           string  `json:"severity"`
	StatusCode         int     `json:"status_code"`
	UpstreamStatusCode *int    `json:"upstream_status_code,omitempty"`
	Platform           string  `json:"platform"`
	Model              string  `json:"model"`
	RequestedModel     string  `json:"requested_model,omitempty"`
	UpstreamModel      string  `json:"upstream_model,omitempty"`
	InboundEndpoint    string  `json:"inbound_endpoint,omitempty"`
	UpstreamEndpoint   string  `json:"upstream_endpoint,omitempty"`
	Resolved           bool    `json:"resolved"`
	ResolvedAt         *string `json:"resolved_at,omitempty"`
	IsBusinessLimited  bool    `json:"is_business_limited"`
	ClientRequestID    string  `json:"client_request_id,omitempty"`
	RequestID          string  `json:"request_id"`
	UserID             *int64  `json:"user_id"`
	UserEmail          string  `json:"user_email"`
	APIKeyID           *int64  `json:"api_key_id"`
	APIKeyName         string  `json:"api_key_name"`
	AccountID          *int64  `json:"account_id"`
	AccountName        string  `json:"account_name"`
	GroupID            *int64  `json:"group_id"`
	GroupName          string  `json:"group_name"`
	Stream             bool    `json:"stream"`
	AuthLatencyMs      *int64  `json:"auth_latency_ms"`
	RoutingLatencyMs   *int64  `json:"routing_latency_ms"`
	UpstreamLatencyMs  *int64  `json:"upstream_latency_ms"`
	ResponseLatencyMs  *int64  `json:"response_latency_ms"`
	TTFTMs             *int64  `json:"time_to_first_token_ms"`
}

// OpsErrorDetailRawView captures diagnostic text fields solely for handler-side redaction.
type OpsErrorDetailRawView struct {
	OpsErrorRowView
	Message              string `json:"message"`
	UpstreamErrorMessage string `json:"upstream_error_message"`
	UpstreamErrorDetail  string `json:"upstream_error_detail"`
}

// OpsAlertFilterView is the allowlisted filter scope for an ops alert rule.
type OpsAlertFilterView struct {
	Platform  string `json:"platform,omitempty"`
	GroupID   *int64 `json:"group_id,omitempty"`
	AccountID *int64 `json:"account_id,omitempty"`
	Model     string `json:"model,omitempty"`
}

// OpsAlertDimensionView is the allowlisted dimension metadata for an ops alert event.
type OpsAlertDimensionView struct {
	Platform  string `json:"platform,omitempty"`
	GroupID   *int64 `json:"group_id,omitempty"`
	GroupName string `json:"group_name,omitempty"`
	AccountID *int64 `json:"account_id,omitempty"`
	Model     string `json:"model,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}

// OpsAlertRuleView is the allowlisted ops alert rule view.
type OpsAlertRuleView struct {
	ID               int64               `json:"id,omitempty"`
	Name             string              `json:"name"`
	Description      string              `json:"description,omitempty"`
	Enabled          bool                `json:"enabled"`
	MetricType       string              `json:"metric_type"`
	Operator         string              `json:"operator"`
	Threshold        float64             `json:"threshold"`
	WindowMinutes    int                 `json:"window_minutes"`
	SustainedMinutes int                 `json:"sustained_minutes"`
	Severity         string              `json:"severity"`
	CooldownMinutes  int                 `json:"cooldown_minutes"`
	NotifyEmail      bool                `json:"notify_email"`
	Filters          *OpsAlertFilterView `json:"filters,omitempty"`
	LastTriggeredAt  *string             `json:"last_triggered_at,omitempty"`
	CreatedAt        string              `json:"created_at,omitempty"`
	UpdatedAt        string              `json:"updated_at,omitempty"`
}

// OpsAlertEventView is the allowlisted ops alert event view.
type OpsAlertEventView struct {
	ID             int64                  `json:"id"`
	RuleID         int64                  `json:"rule_id"`
	Severity       string                 `json:"severity"`
	Status         string                 `json:"status"`
	Title          string                 `json:"title"`
	Description    string                 `json:"description"`
	MetricValue    *float64               `json:"metric_value"`
	ThresholdValue *float64               `json:"threshold_value"`
	Dimensions     *OpsAlertDimensionView `json:"dimensions,omitempty"`
	FiredAt        string                 `json:"fired_at"`
	ResolvedAt     *string                `json:"resolved_at"`
	EmailSent      bool                   `json:"email_sent"`
	CreatedAt      string                 `json:"created_at"`
}

// OpsMetricThresholdsView is the allowlisted metric thresholds config.
type OpsMetricThresholdsView struct {
	SLAPercentMin    *float64 `json:"sla_percent_min"`
	TTFTP99MsMax     *float64 `json:"ttft_p99_ms_max"`
	RequestErrorMax  *float64 `json:"request_error_rate_percent_max"`
	UpstreamErrorMax *float64 `json:"upstream_error_rate_percent_max"`
}

// OpsEmailNotificationView is the allowlisted email notification config.
type OpsEmailNotificationView struct {
	Alert struct {
		Enabled               bool     `json:"enabled"`
		Recipients            []string `json:"recipients"`
		MinSeverity           string   `json:"min_severity"`
		RateLimitPerHour      int      `json:"rate_limit_per_hour"`
		BatchingWindowSeconds int      `json:"batching_window_seconds"`
		IncludeResolvedAlerts bool     `json:"include_resolved_alerts"`
	} `json:"alert"`
	Report struct {
		Enabled                     bool     `json:"enabled"`
		Recipients                  []string `json:"recipients"`
		DailySummaryEnabled         bool     `json:"daily_summary_enabled"`
		DailySummarySchedule        string   `json:"daily_summary_schedule"`
		WeeklySummaryEnabled        bool     `json:"weekly_summary_enabled"`
		WeeklySummarySchedule       string   `json:"weekly_summary_schedule"`
		ErrorDigestEnabled          bool     `json:"error_digest_enabled"`
		ErrorDigestSchedule         string   `json:"error_digest_schedule"`
		ErrorDigestMinCount         int      `json:"error_digest_min_count"`
		AccountHealthEnabled        bool     `json:"account_health_enabled"`
		AccountHealthSchedule       string   `json:"account_health_schedule"`
		AccountHealthErrorThreshold float64  `json:"account_health_error_rate_threshold"`
	} `json:"report"`
}

// OpsRuntimeLogConfigView is the allowlisted runtime log configuration.
type OpsRuntimeLogConfigView struct {
	Level                string `json:"level"`
	PersistAccessLogs    bool   `json:"persist_access_logs"`
	EnableSampling       bool   `json:"enable_sampling"`
	SamplingInitial      int    `json:"sampling_initial"`
	SamplingThereafter   int    `json:"sampling_thereafter"`
	Caller               bool   `json:"caller"`
	StacktraceLevel      string `json:"stacktrace_level"`
	RetentionDays        int    `json:"retention_days"`
	RequestRetentionDays int    `json:"request_retention_days"`
}

// OpsAdvancedConfigView is the allowlisted ops advanced settings view.
type OpsAdvancedConfigView struct {
	DataRetention struct {
		CleanupEnabled             bool   `json:"cleanup_enabled"`
		CleanupSchedule            string `json:"cleanup_schedule"`
		ErrorLogRetentionDays      int    `json:"error_log_retention_days"`
		MinuteMetricsRetentionDays int    `json:"minute_metrics_retention_days"`
		HourlyMetricsRetentionDays int    `json:"hourly_metrics_retention_days"`
	} `json:"data_retention"`
	Aggregation struct {
		AggregationEnabled bool `json:"aggregation_enabled"`
	} `json:"aggregation"`
	OpenAIQuotaAutoPause struct {
		DefaultThreshold5h float64 `json:"default_threshold_5h"`
		DefaultThreshold7d float64 `json:"default_threshold_7d"`
	} `json:"openai_account_quota_auto_pause"`
	IgnoreCountTokensErrors    bool `json:"ignore_count_tokens_errors"`
	IgnoreContextCanceled      bool `json:"ignore_context_canceled"`
	IgnoreNoAvailableAccounts  bool `json:"ignore_no_available_accounts"`
	IgnoreInvalidAPIKeyErrors  bool `json:"ignore_invalid_api_key_errors"`
	IgnoreInsufficientBalance  bool `json:"ignore_insufficient_balance_errors"`
	DisplayOpenAITokenStats    bool `json:"display_openai_token_stats"`
	DisplayAlertEvents         bool `json:"display_alert_events"`
	AutoRefreshEnabled         bool `json:"auto_refresh_enabled"`
	AutoRefreshIntervalSeconds int  `json:"auto_refresh_interval_seconds"`
}

func registerObserve(r *Registry) {
	// Risk control.
	r.MustRegister("system.risk.config.get", mapRiskConfig)
	r.MustRegister("system.risk.config.update", mapRiskConfig)
	r.MustRegister("system.risk.accounts.search", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[[]RiskExcludedAccountView](raw)
		if err != nil {
			return nil, err
		}
		if v == nil {
			v = []RiskExcludedAccountView{}
		}
		return v, nil
	})
	r.MustRegister("system.risk.logs.list", mapOfficialPage[RiskLogRowView])
	r.MustRegister("system.risk.user_unban", mapAck)
	r.MustRegister("system.risk.status.get", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[RiskStatusView](raw)
		if err != nil {
			return nil, err
		}
		if v.Keys == nil {
			v.Keys = []RiskKeyStatusView{}
		}
		return v, nil
	})
	r.MustRegister("system.risk.api_keys.test", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[RiskKeyTestView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []RiskKeyStatusView{}
		}
		return v, nil
	})
	r.MustRegister("system.risk.hashes.delete", mapOfficialData[DeletedBoolView])
	r.MustRegister("system.risk.hashes.clear", mapOfficialData[DeletedCountView])

	// Observe: usage cleanup tasks.
	r.MustRegister("observe.usage.cleanup.list", mapOfficialPage[UsageCleanupTaskView])
	r.MustRegister("observe.usage.cleanup.create", mapOfficialData[UsageCleanupTaskView])
	r.MustRegister("observe.usage.cleanup.cancel", mapOfficialData[UsageCleanupCancelView])

	// Observe: ops requests & error logs.
	r.MustRegister("observe.ops.requests.list", mapOfficialPage[OpsRequestRowView])
	r.MustRegister("observe.ops.request_errors.list", mapOfficialPage[OpsErrorRowView])
	r.MustRegister("observe.ops.request_errors.get", mapOfficialData[OpsErrorDetailRawView])
	r.MustRegister("observe.ops.request_errors.upstream", mapOfficialPage[OpsErrorRowView])
	r.MustRegister("observe.ops.request_errors.resolve", mapAck)
	r.MustRegister("observe.ops.upstream_errors.list", mapOfficialPage[OpsErrorRowView])
	r.MustRegister("observe.ops.upstream_errors.get", mapOfficialData[OpsErrorDetailRawView])
	r.MustRegister("observe.ops.upstream_errors.resolve", mapAck)

	// Observe: ops alert rules, events, silences & settings.
	r.MustRegister("observe.ops.alert_rules.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[[]OpsAlertRuleView](raw)
		if err != nil {
			return nil, err
		}
		if v == nil {
			v = []OpsAlertRuleView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.alert_rules.create", mapOfficialData[OpsAlertRuleView])
	r.MustRegister("observe.ops.alert_rules.update", mapOfficialData[OpsAlertRuleView])
	r.MustRegister("observe.ops.alert_rules.delete", mapAck)
	r.MustRegister("observe.ops.alert_events.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[[]OpsAlertEventView](raw)
		if err != nil {
			return nil, err
		}
		if v == nil {
			v = []OpsAlertEventView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.alert_events.status", mapAck)
	r.MustRegister("observe.ops.alert_silences.create", mapAck)
	r.MustRegister("observe.ops.thresholds.get", mapOfficialData[OpsMetricThresholdsView])
	r.MustRegister("observe.ops.thresholds.update", mapAck)
	r.MustRegister("observe.ops.email.get", mapEmailConfig)
	r.MustRegister("observe.ops.email.update", mapEmailConfig)
	r.MustRegister("observe.ops.logging.get", mapOfficialData[OpsRuntimeLogConfigView])
	r.MustRegister("observe.ops.logging.update", mapOfficialData[OpsRuntimeLogConfigView])
	r.MustRegister("observe.ops.logging.reset", mapOfficialData[OpsRuntimeLogConfigView])
	r.MustRegister("observe.ops.advanced.get", mapOfficialData[OpsAdvancedConfigView])
	r.MustRegister("observe.ops.advanced.update", mapOfficialData[OpsAdvancedConfigView])

	// Observe: dashboard user breakdown & aggregation backfill.
	r.MustRegister("observe.dashboard.user_breakdown", mapDashboardUserBreakdown)
	r.MustRegister("observe.dashboard.aggregation.backfill", mapOfficialData[DashboardBackfillResultView])

	registerOpsExtended(r)
}

func mapRiskConfig(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[RiskConfigView](raw)
	if err != nil {
		return nil, err
	}
	if profile, ok := v.Profiles["openai"]; ok {
		v.OpenAI = profile
	} else if v.Engine == "openai" {
		v.OpenAI = RiskEngineView{
			BaseURL:        v.BaseURL,
			Model:          v.Model,
			KeysConfigured: v.KeysConfigured,
			Timeout:        v.Timeout,
		}
	}
	v.Profiles = nil
	if v.GroupIDs == nil {
		v.GroupIDs = []int64{}
	}
	if v.ExcludedAccountIDs == nil {
		v.ExcludedAccountIDs = []int64{}
	}
	if v.ExcludedAccounts == nil {
		v.ExcludedAccounts = []RiskExcludedAccountView{}
	}
	return v, nil
}

func mapEmailConfig(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[OpsEmailNotificationView](raw)
	if err != nil {
		return nil, err
	}
	if v.Alert.Recipients == nil {
		v.Alert.Recipients = []string{}
	}
	if v.Report.Recipients == nil {
		v.Report.Recipients = []string{}
	}
	return v, nil
}

// DashboardUserBreakdownItemView is a per-user aggregated usage item from dashboard/user-breakdown.
type DashboardUserBreakdownItemView struct {
	UserID            int64  `json:"user_id"`
	Email             string `json:"email"`
	Requests          int64  `json:"requests"`
	InputTokens       int64  `json:"input_tokens"`
	OutputTokens      int64  `json:"output_tokens"`
	CacheTokens       int64  `json:"cache_tokens"`
	TotalTokens       int64  `json:"total_tokens"`
	CostMicros        int64  `json:"cost_micros"`
	ActualCostMicros  int64  `json:"actual_cost_micros"`
	AccountCostMicros int64  `json:"account_cost_micros"`
}

// DashboardUserBreakdownView wraps the dashboard/user-breakdown response.
type DashboardUserBreakdownView struct {
	Users     []DashboardUserBreakdownItemView `json:"users"`
	StartDate string                           `json:"start_date"`
	EndDate   string                           `json:"end_date"`
}

// DashboardBackfillResultView wraps the dashboard/aggregation/backfill response.
type DashboardBackfillResultView struct {
	Status string `json:"status"`
}

func mapDashboardUserBreakdown(raw json.RawMessage) (any, error) {
	type wireItem struct {
		UserID       int64   `json:"user_id"`
		Email        string  `json:"email"`
		Requests     int64   `json:"requests"`
		InputTokens  int64   `json:"input_tokens"`
		OutputTokens int64   `json:"output_tokens"`
		CacheTokens  int64   `json:"cache_tokens"`
		TotalTokens  int64   `json:"total_tokens"`
		Cost         float64 `json:"cost"`
		ActualCost   float64 `json:"actual_cost"`
		AccountCost  float64 `json:"account_cost"`
	}
	w, err := DecodeOfficialData[struct {
		Users     []wireItem `json:"users"`
		StartDate string     `json:"start_date"`
		EndDate   string     `json:"end_date"`
	}](raw)
	if err != nil {
		return nil, err
	}
	users := make([]DashboardUserBreakdownItemView, 0, len(w.Users))
	for _, item := range w.Users {
		cost, err := FloatToMicros(item.Cost)
		if err != nil {
			return nil, err
		}
		actual, err := FloatToMicros(item.ActualCost)
		if err != nil {
			return nil, err
		}
		account, err := FloatToMicros(item.AccountCost)
		if err != nil {
			return nil, err
		}
		users = append(users, DashboardUserBreakdownItemView{
			UserID:            item.UserID,
			Email:             item.Email,
			Requests:          item.Requests,
			InputTokens:       item.InputTokens,
			OutputTokens:      item.OutputTokens,
			CacheTokens:       item.CacheTokens,
			TotalTokens:       item.TotalTokens,
			CostMicros:        cost,
			ActualCostMicros:  actual,
			AccountCostMicros: account,
		})
	}
	return DashboardUserBreakdownView{
		Users:     users,
		StartDate: w.StartDate,
		EndDate:   w.EndDate,
	}, nil
}
