package sitecall

import (
	"encoding/json"
	"time"
)

// OpsRateView represents current/peak/avg QPS or TPS rates.
type OpsRateView struct {
	Current float64 `json:"current"`
	Peak    float64 `json:"peak"`
	Avg     float64 `json:"avg"`
}

// OpsPercentilesView represents latency percentiles in milliseconds.
type OpsPercentilesView struct {
	P50 *float64 `json:"p50_ms"`
	P90 *float64 `json:"p90_ms"`
	P95 *float64 `json:"p95_ms"`
	P99 *float64 `json:"p99_ms"`
	Avg *float64 `json:"avg_ms"`
	Max *float64 `json:"max_ms"`
}

// OpsSystemMetricsView captures non-secret system health metrics.
type OpsSystemMetricsView struct {
	CPUUsagePercent    *float64 `json:"cpu_usage_percent"`
	MemoryUsedMB       *float64 `json:"memory_used_mb"`
	MemoryTotalMB      *float64 `json:"memory_total_mb"`
	MemoryUsagePercent *float64 `json:"memory_usage_percent"`
	DBOK               *bool    `json:"db_ok"`
	RedisOK            *bool    `json:"redis_ok"`
	GoroutineCount     *int64   `json:"goroutine_count"`
	ConcurrencyQueue   *int64   `json:"concurrency_queue_depth"`
	AccountSwitchCount *int64   `json:"account_switch_count"`
}

// OpsPlatformConcurrencyItemView holds official platform concurrency info.
type OpsPlatformConcurrencyItemView struct {
	Platform       string  `json:"platform"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
}

// OpsGroupConcurrencyItemView holds official group concurrency info.
type OpsGroupConcurrencyItemView struct {
	GroupID        int64   `json:"group_id"`
	GroupName      string  `json:"group_name"`
	Platform       string  `json:"platform"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
}

// OpsAccountConcurrencyItemView holds official account concurrency info.
type OpsAccountConcurrencyItemView struct {
	AccountID      int64   `json:"account_id"`
	AccountName    string  `json:"account_name"`
	Platform       string  `json:"platform"`
	GroupID        int64   `json:"group_id"`
	GroupName      string  `json:"group_name"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
}

// OpsConcurrencyRawView wraps GET /api/v1/admin/ops/concurrency.
type OpsConcurrencyRawView struct {
	Enabled   bool                                      `json:"enabled"`
	Timestamp string                                    `json:"timestamp,omitempty"`
	Platform  map[string]OpsPlatformConcurrencyItemView `json:"platform"`
	Group     map[string]OpsGroupConcurrencyItemView    `json:"group"`
	Account   map[string]OpsAccountConcurrencyItemView  `json:"account"`
}

// OpsUserConcurrencyItemView holds official user concurrency info.
type OpsUserConcurrencyItemView struct {
	UserID         int64   `json:"user_id"`
	UserEmail      string  `json:"user_email"`
	Username       string  `json:"username"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
}

// OpsUserConcurrencyView wraps GET /api/v1/admin/ops/user-concurrency.
type OpsUserConcurrencyView struct {
	Enabled   bool                                  `json:"enabled"`
	Timestamp string                                `json:"timestamp,omitempty"`
	User      map[string]OpsUserConcurrencyItemView `json:"user"`
}

// OpsPlatformAvailItemView holds platform availability counts.
type OpsPlatformAvailItemView struct {
	Platform       string `json:"platform"`
	TotalAccounts  int64  `json:"total_accounts"`
	AvailableCount int64  `json:"available_count"`
	RateLimitCount int64  `json:"rate_limit_count"`
	ErrorCount     int64  `json:"error_count"`
}

// OpsGroupAvailItemView holds group availability counts.
type OpsGroupAvailItemView struct {
	GroupID        int64  `json:"group_id"`
	GroupName      string `json:"group_name"`
	Platform       string `json:"platform"`
	TotalAccounts  int64  `json:"total_accounts"`
	AvailableCount int64  `json:"available_count"`
	RateLimitCount int64  `json:"rate_limit_count"`
	ErrorCount     int64  `json:"error_count"`
}

// OpsAccountAvailItemView holds sanitized account availability (no raw error_message).
type OpsAccountAvailItemView struct {
	AccountID              int64      `json:"account_id"`
	AccountName            string     `json:"account_name"`
	Platform               string     `json:"platform"`
	GroupID                int64      `json:"group_id"`
	GroupName              string     `json:"group_name"`
	Status                 string     `json:"status"`
	IsAvailable            bool       `json:"is_available"`
	IsRateLimited          bool       `json:"is_rate_limited"`
	IsOverloaded           bool       `json:"is_overloaded"`
	HasError               bool       `json:"has_error"`
	RateLimitResetAt       *time.Time `json:"rate_limit_reset_at,omitempty"`
	RateLimitRemainingSec  *int64     `json:"rate_limit_remaining_sec,omitempty"`
	OverloadUntil          *time.Time `json:"overload_until,omitempty"`
	OverloadRemainingSec   *int64     `json:"overload_remaining_sec,omitempty"`
	TempUnschedulableUntil *time.Time `json:"temp_unschedulable_until,omitempty"`
}

// OpsAccountAvailabilityView wraps GET /api/v1/admin/ops/account-availability.
type OpsAccountAvailabilityView struct {
	Enabled   bool                                `json:"enabled"`
	Timestamp string                              `json:"timestamp,omitempty"`
	Platform  map[string]OpsPlatformAvailItemView `json:"platform"`
	Group     map[string]OpsGroupAvailItemView    `json:"group"`
	Account   map[string]OpsAccountAvailItemView  `json:"account"`
}

// OpsRealtimeTrafficSummaryView wraps the summary payload for realtime traffic.
type OpsRealtimeTrafficSummaryView struct {
	Window    string      `json:"window"`
	StartTime string      `json:"start_time"`
	EndTime   string      `json:"end_time"`
	Platform  string      `json:"platform"`
	GroupID   *int64      `json:"group_id"`
	QPS       OpsRateView `json:"qps"`
	TPS       OpsRateView `json:"tps"`
}

// OpsRealtimeTrafficView wraps GET /api/v1/admin/ops/realtime-traffic.
type OpsRealtimeTrafficView struct {
	Enabled   bool                          `json:"enabled"`
	Timestamp string                        `json:"timestamp,omitempty"`
	Summary   OpsRealtimeTrafficSummaryView `json:"summary"`
}

// OpsDashboardOverviewView holds allowlisted dashboard overview fields.
type OpsDashboardOverviewView struct {
	StartTime          string                `json:"start_time"`
	EndTime            string                `json:"end_time"`
	Platform           string                `json:"platform"`
	GroupID            *int64                `json:"group_id"`
	HealthScore        *float64              `json:"health_score"`
	SuccessCount       int64                 `json:"success_count"`
	ErrorCountTotal    int64                 `json:"error_count_total"`
	BusinessLimited    int64                 `json:"business_limited_count"`
	ErrorCountSLA      int64                 `json:"error_count_sla"`
	RequestCountTotal  int64                 `json:"request_count_total"`
	RequestCountSLA    int64                 `json:"request_count_sla"`
	TokenConsumed      int64                 `json:"token_consumed"`
	SLA                float64               `json:"sla"`
	ErrorRate          float64               `json:"error_rate"`
	UpstreamErrorRate  float64               `json:"upstream_error_rate"`
	UpstreamExcl429529 int64                 `json:"upstream_error_count_excl_429_529"`
	Upstream429Count   int64                 `json:"upstream_429_count"`
	Upstream529Count   int64                 `json:"upstream_529_count"`
	QPS                OpsRateView           `json:"qps"`
	TPS                OpsRateView           `json:"tps"`
	Duration           OpsPercentilesView    `json:"duration"`
	TTFT               OpsPercentilesView    `json:"ttft"`
	SystemMetrics      *OpsSystemMetricsView `json:"system_metrics"`
}

// OpsThroughputPointView holds a throughput trend point.
type OpsThroughputPointView struct {
	BucketStart   string  `json:"bucket_start"`
	RequestCount  int64   `json:"request_count"`
	TokenConsumed int64   `json:"token_consumed"`
	SwitchCount   int64   `json:"switch_count"`
	QPS           float64 `json:"qps"`
	TPS           float64 `json:"tps"`
}

// OpsThroughputPlatformBreakdownView holds platform breakdown totals.
type OpsThroughputPlatformBreakdownView struct {
	Platform      string `json:"platform"`
	RequestCount  int64  `json:"request_count"`
	TokenConsumed int64  `json:"token_consumed"`
}

// OpsThroughputGroupBreakdownView holds top group breakdown totals.
type OpsThroughputGroupBreakdownView struct {
	GroupID       int64  `json:"group_id"`
	GroupName     string `json:"group_name"`
	RequestCount  int64  `json:"request_count"`
	TokenConsumed int64  `json:"token_consumed"`
}

// OpsThroughputTrendView wraps GET /api/v1/admin/ops/dashboard/throughput-trend.
type OpsThroughputTrendView struct {
	Bucket     string                               `json:"bucket"`
	Points     []OpsThroughputPointView             `json:"points"`
	ByPlatform []OpsThroughputPlatformBreakdownView `json:"by_platform,omitempty"`
	TopGroups  []OpsThroughputGroupBreakdownView    `json:"top_groups,omitempty"`
}

// OpsErrorTrendPointView holds an error trend point.
type OpsErrorTrendPointView struct {
	BucketStart        string `json:"bucket_start"`
	ErrorCountTotal    int64  `json:"error_count_total"`
	BusinessLimited    int64  `json:"business_limited_count"`
	ErrorCountSLA      int64  `json:"error_count_sla"`
	UpstreamExcl429529 int64  `json:"upstream_error_count_excl_429_529"`
	Upstream429Count   int64  `json:"upstream_429_count"`
	Upstream529Count   int64  `json:"upstream_529_count"`
}

// OpsErrorTrendView wraps GET /api/v1/admin/ops/dashboard/error-trend.
type OpsErrorTrendView struct {
	Bucket string                   `json:"bucket"`
	Points []OpsErrorTrendPointView `json:"points"`
}

// OpsLatencyBucketView holds a latency histogram bucket.
type OpsLatencyBucketView struct {
	Range string `json:"range"`
	Count int64  `json:"count"`
}

// OpsLatencyHistogramView wraps GET /api/v1/admin/ops/dashboard/latency-histogram.
type OpsLatencyHistogramView struct {
	StartTime     string                 `json:"start_time"`
	EndTime       string                 `json:"end_time"`
	Platform      string                 `json:"platform"`
	GroupID       *int64                 `json:"group_id"`
	TotalRequests int64                  `json:"total_requests"`
	Buckets       []OpsLatencyBucketView `json:"buckets"`
}

// OpsErrorDistItemView holds a status code error distribution row.
type OpsErrorDistItemView struct {
	StatusCode      int   `json:"status_code"`
	Total           int64 `json:"total"`
	SLA             int64 `json:"sla"`
	BusinessLimited int64 `json:"business_limited"`
}

// OpsErrorDistributionView wraps GET /api/v1/admin/ops/dashboard/error-distribution.
type OpsErrorDistributionView struct {
	Total int64                  `json:"total"`
	Items []OpsErrorDistItemView `json:"items"`
}

// OpsDashboardSnapshotV2View wraps GET /api/v1/admin/ops/dashboard/snapshot-v2.
type OpsDashboardSnapshotV2View struct {
	GeneratedAt     string                   `json:"generated_at"`
	Overview        OpsDashboardOverviewView `json:"overview"`
	ThroughputTrend OpsThroughputTrendView   `json:"throughput_trend"`
	ErrorTrend      OpsErrorTrendView        `json:"error_trend"`
}

// OpsTokenStatsItemView holds a single model row in token stats.
type OpsTokenStatsItemView struct {
	Model                  string   `json:"model"`
	RequestCount           int64    `json:"request_count"`
	AvgTokensPerSec        *float64 `json:"avg_tokens_per_sec"`
	AvgFirstTokenMs        *float64 `json:"avg_first_token_ms"`
	TotalOutputTokens      int64    `json:"total_output_tokens"`
	AvgDurationMs          int64    `json:"avg_duration_ms"`
	RequestsWithFirstToken int64    `json:"requests_with_first_token"`
}

// OpsTokenStatsView wraps GET /api/v1/admin/ops/dashboard/openai-token-stats.
type OpsTokenStatsView struct {
	TimeRange string                  `json:"time_range"`
	StartTime string                  `json:"start_time"`
	EndTime   string                  `json:"end_time"`
	Platform  string                  `json:"platform,omitempty"`
	GroupID   *int64                  `json:"group_id,omitempty"`
	Items     []OpsTokenStatsItemView `json:"items"`
	Total     int64                   `json:"total"`
	Page      int                     `json:"page,omitempty"`
	PageSize  int                     `json:"page_size,omitempty"`
	TopN      *int                    `json:"top_n,omitempty"`
}

// OpsAlertRuntimeSettingsView holds alert evaluator runtime config.
type OpsAlertRuntimeSettingsView struct {
	EvaluationIntervalSeconds int `json:"evaluation_interval_seconds"`
	DistributedLock           struct {
		Enabled    bool   `json:"enabled"`
		Key        string `json:"key"`
		TTLSeconds int    `json:"ttl_seconds"`
	} `json:"distributed_lock"`
	Silencing struct {
		Enabled            bool   `json:"enabled"`
		GlobalUntilRFC3339 string `json:"global_until_rfc3339"`
		GlobalReason       string `json:"global_reason"`
		Entries            []struct {
			RuleID       *int64   `json:"rule_id,omitempty"`
			Severities   []string `json:"severities,omitempty"`
			UntilRFC3339 string   `json:"until_rfc3339"`
			Reason       string   `json:"reason"`
		} `json:"entries,omitempty"`
	} `json:"silencing"`
	Thresholds OpsMetricThresholdsView `json:"thresholds"`
}

// OpsSystemLogRowView is the allowlisted system log row (without raw extra map).
type OpsSystemLogRowView struct {
	ID              int64  `json:"id"`
	CreatedAt       string `json:"created_at"`
	Host            string `json:"host"`
	Level           string `json:"level"`
	Component       string `json:"component"`
	Message         string `json:"message"`
	RequestID       string `json:"request_id"`
	ClientRequestID string `json:"client_request_id"`
	UserID          *int64 `json:"user_id"`
	APIKeyID        *int64 `json:"api_key_id"`
	AccountID       *int64 `json:"account_id"`
	Platform        string `json:"platform"`
	Model           string `json:"model"`
}

// OpsSystemLogHealthView holds system log sink health counters.
type OpsSystemLogHealthView struct {
	QueueDepth      int64  `json:"queue_depth"`
	QueueCapacity   int64  `json:"queue_capacity"`
	DroppedCount    uint64 `json:"dropped_count"`
	WriteFailed     uint64 `json:"write_failed_count"`
	WrittenCount    uint64 `json:"written_count"`
	AvgWriteDelayMs uint64 `json:"avg_write_delay_ms"`
	LastError       string `json:"last_error"`
}

// OpsIngressRejectItemView holds a bounded ingress rejection aggregate row.
type OpsIngressRejectItemView struct {
	ID           int64  `json:"id"`
	BucketStart  string `json:"bucket_start"`
	RejectReason string `json:"reject_reason"`
	RouteFamily  string `json:"route_family"`
	Protocol     string `json:"protocol"`
	ClientIP     string `json:"client_ip"`
	UserID       *int64 `json:"user_id,omitempty"`
	APIKeyID     *int64 `json:"api_key_id,omitempty"`
	RequestCount int64  `json:"request_count"`
	FirstSeen    string `json:"first_seen"`
	LastSeen     string `json:"last_seen"`
}

// OpsIngressRejectListView wraps GET /api/v1/admin/ops/ingress-rejections.
type OpsIngressRejectListView struct {
	Items    []OpsIngressRejectItemView `json:"items"`
	Total    int                        `json:"total"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"page_size"`
}

// OpsIngressRejectHealthView holds ingress reject collector health counters.
type OpsIngressRejectHealthView struct {
	Cardinality    int64  `json:"cardinality"`
	Capacity       int    `json:"capacity"`
	PendingBatches int    `json:"pending_batches"`
	PendingRows    int    `json:"pending_rows"`
	Overflowed     uint64 `json:"overflowed_count"`
	Dropped        uint64 `json:"dropped_count"`
	Flushed        uint64 `json:"flushed_request_count"`
	FlushFailures  uint64 `json:"flush_failure_count"`
	Accepting      bool   `json:"accepting"`
	LastError      string `json:"last_error,omitempty"`
}

// OpsAuthCacheHealthView holds auth cache invalidation outbox & subscriber health.
type OpsAuthCacheHealthView struct {
	Outbox struct {
		Running     bool   `json:"running"`
		Processed   uint64 `json:"processed"`
		Failures    uint64 `json:"failures"`
		Pending     int64  `json:"pending"`
		OldestLag   int64  `json:"oldest_lag"`
		LastError   string `json:"last_error,omitempty"`
		StatsError  string `json:"stats_error,omitempty"`
		HealthySLA  int64  `json:"healthy_sla"`
		RecoverySLA int64  `json:"recovery_sla"`
		MaxAttempts int    `json:"max_attempts"`
	} `json:"outbox"`
	Subscriber struct {
		Connected bool   `json:"connected"`
		Failures  uint64 `json:"failures"`
	} `json:"subscriber"`
	Lookup struct {
		Total    uint64 `json:"total"`
		Rejected uint64 `json:"rejected"`
		InFlight int64  `json:"in_flight"`
		Capacity int    `json:"capacity"`
	} `json:"lookup"`
	InvalidAbuse struct {
		Enabled       bool   `json:"enabled"`
		Tracked       int64  `json:"tracked"`
		Capacity      int64  `json:"capacity"`
		Recorded      uint64 `json:"recorded"`
		Blocks        uint64 `json:"blocks"`
		Rejected      uint64 `json:"rejected"`
		Expired       uint64 `json:"expired"`
		Overflowed    uint64 `json:"overflowed"`
		GlobalBlocked uint64 `json:"global_blocked"`
	} `json:"invalid_abuse"`
}

func registerOpsExtended(r *Registry) {
	r.MustRegister("observe.ops.concurrency", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsConcurrencyRawView](raw)
		if err != nil {
			return nil, err
		}
		if v.Platform == nil {
			v.Platform = map[string]OpsPlatformConcurrencyItemView{}
		}
		if v.Group == nil {
			v.Group = map[string]OpsGroupConcurrencyItemView{}
		}
		if v.Account == nil {
			v.Account = map[string]OpsAccountConcurrencyItemView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.user_concurrency", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsUserConcurrencyView](raw)
		if err != nil {
			return nil, err
		}
		if v.User == nil {
			v.User = map[string]OpsUserConcurrencyItemView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.account_availability", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsAccountAvailabilityView](raw)
		if err != nil {
			return nil, err
		}
		if v.Platform == nil {
			v.Platform = map[string]OpsPlatformAvailItemView{}
		}
		if v.Group == nil {
			v.Group = map[string]OpsGroupAvailItemView{}
		}
		if v.Account == nil {
			v.Account = map[string]OpsAccountAvailItemView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.realtime_traffic", mapOfficialData[OpsRealtimeTrafficView])
	r.MustRegister("observe.ops.dashboard.snapshot_v2", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsDashboardSnapshotV2View](raw)
		if err != nil {
			return nil, err
		}
		if v.ThroughputTrend.Points == nil {
			v.ThroughputTrend.Points = []OpsThroughputPointView{}
		}
		if v.ErrorTrend.Points == nil {
			v.ErrorTrend.Points = []OpsErrorTrendPointView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.dashboard.overview", mapOfficialData[OpsDashboardOverviewView])
	r.MustRegister("observe.ops.dashboard.throughput_trend", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsThroughputTrendView](raw)
		if err != nil {
			return nil, err
		}
		if v.Points == nil {
			v.Points = []OpsThroughputPointView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.dashboard.latency_histogram", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsLatencyHistogramView](raw)
		if err != nil {
			return nil, err
		}
		if v.Buckets == nil {
			v.Buckets = []OpsLatencyBucketView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.dashboard.error_trend", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsErrorTrendView](raw)
		if err != nil {
			return nil, err
		}
		if v.Points == nil {
			v.Points = []OpsErrorTrendPointView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.dashboard.error_distribution", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsErrorDistributionView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []OpsErrorDistItemView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.dashboard.openai_token_stats", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsTokenStatsView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []OpsTokenStatsItemView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.alert_events.get", mapOfficialData[OpsAlertEventView])
	r.MustRegister("observe.ops.alert_runtime.get", mapOfficialData[OpsAlertRuntimeSettingsView])
	r.MustRegister("observe.ops.alert_runtime.update", mapOfficialData[OpsAlertRuntimeSettingsView])
	r.MustRegister("observe.ops.system_logs.list", mapOfficialPage[OpsSystemLogRowView])
	r.MustRegister("observe.ops.system_logs.cleanup", mapOfficialData[DeletedCountView])
	r.MustRegister("observe.ops.system_logs.health", mapOfficialData[OpsSystemLogHealthView])
	r.MustRegister("observe.ops.ingress_rejections.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[OpsIngressRejectListView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []OpsIngressRejectItemView{}
		}
		return v, nil
	})
	r.MustRegister("observe.ops.ingress_rejections.health", mapOfficialData[OpsIngressRejectHealthView])
	r.MustRegister("observe.ops.auth_cache.health", mapOfficialData[OpsAuthCacheHealthView])
}
