package sitecall

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

func init() {
	RegisterSystemObserve(DefaultRegistry())
}

// AckView represents a sanitized acknowledgement response from a mutating endpoint.
type AckView struct {
	OK bool `json:"ok"`
}

// OfficialPageView is the allowlisted pagination wrapper returned by list mappers.
type OfficialPageView[T any] struct {
	Items []T    `json:"items"`
	Total *int64 `json:"total,omitempty"`
	Pages *int   `json:"pages,omitempty"`
}

// SettingsMapView holds allowlisted non-secret setting values (plus *_configured flags).
type SettingsMapView map[string]json.RawMessage

// MailTemplatesListView is the allowlisted view for "system.mail.templates.list".
type MailTemplatesListView struct {
	Events []struct {
		Value    string `json:"value"`
		Label    string `json:"label"`
		Category string `json:"category"`
	} `json:"events"`
	Locales   []string `json:"locales"`
	Templates []struct {
		Event   string `json:"event"`
		Locale  string `json:"locale"`
		Subject string `json:"subject"`
	} `json:"templates"`
}

// MailTemplateView is the allowlisted view for "system.mail.templates.get".
type MailTemplateView struct {
	Subject      string   `json:"subject"`
	HTML         string   `json:"html"`
	Placeholders []string `json:"placeholders"`
}

// MailTemplatePreviewView is the allowlisted view for "system.mail.templates.preview".
type MailTemplatePreviewView struct {
	Subject string `json:"subject"`
	HTML    string `json:"html"`
}

// AdminKeyStatusView is the allowlisted view for "system.admin_key.get".
type AdminKeyStatusView struct {
	Exists bool   `json:"exists"`
	Masked string `json:"masked_key"`
}

// PlainKeyView is returned ONLY on creation/rotation responses for admin keys.
type PlainKeyView struct {
	Key string `json:"key"`
}

// SystemVersionCheckView is the allowlisted view for "system.check_updates".
type SystemVersionCheckView struct {
	Current   string `json:"current_version"`
	Latest    string `json:"latest_version"`
	HasUpdate bool   `json:"has_update"`
	BuildType string `json:"build_type"`
}

// SystemActionResultView is the allowlisted view for system update/rollback/restart.
type SystemActionResultView struct {
	NeedRestart bool `json:"need_restart"`
}

// ScopedAccessRuleView is the allowlisted policy rule inside ScopedAdminKeyView.
type ScopedAccessRuleView struct {
	Permissions      []string `json:"permissions"`
	GroupIDs         []int64  `json:"group_ids"`
	AllGroups        bool     `json:"all_groups"`
	IncludeUngrouped bool     `json:"include_ungrouped"`
	AccountTypes     []string `json:"account_types"`
	Platforms        []string `json:"platforms"`
}

// ScopedAccessPolicyView is the allowlisted policy inside ScopedAdminKeyView.
type ScopedAccessPolicyView struct {
	FullAccess        bool                   `json:"full_access,omitempty"`
	Rules             []ScopedAccessRuleView `json:"rules"`
	GlobalPermissions []string               `json:"global_permissions"`
}

// ScopedAdminKeyView is the allowlisted view for scoped admin API keys (no plaintext secret).
type ScopedAdminKeyView struct {
	ID          string                 `json:"id"`
	Prefix      string                 `json:"key_prefix"`
	RevokedAt   *time.Time             `json:"revoked_at"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Enabled     bool                   `json:"enabled"`
	Expires     *time.Time             `json:"expires_at"`
	AllowedIPs  []string               `json:"allowed_ips"`
	Policy      ScopedAccessPolicyView `json:"policy"`
}

// ScopedAdminKeysListView is the allowlisted view for "system.access_keys.list".
type ScopedAdminKeysListView struct {
	Items       []ScopedAdminKeyView `json:"items"`
	Permissions []struct {
		ID       string `json:"id"`
		Label    string `json:"label"`
		Category string `json:"category"`
		Scope    string `json:"scope"`
	} `json:"permissions"`
}

// ScopedAdminKeyCreatedView is returned only on creation/rotation of a scoped admin key.
type ScopedAdminKeyCreatedView struct {
	Key  string             `json:"key"`
	Item ScopedAdminKeyView `json:"item"`
}

// ComplianceView is the allowlisted view for "system.compliance.*".
type ComplianceView struct {
	Required bool   `json:"required"`
	Version  string `json:"version"`
	Document string `json:"document_url_zh"`
	Phrase   string `json:"ack_phrase_zh"`
}

// BackupRowView is the allowlisted view for backup list/create/restore items.
type BackupRowView struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	File          string `json:"file_name"`
	Size          int64  `json:"size_bytes"`
	Started       string `json:"started_at"`
	Expires       string `json:"expires_at"`
	Progress      string `json:"progress"`
	RestoreStatus string `json:"restore_status"`
}

// BackupListView wraps allowlisted backup rows.
type BackupListView struct {
	Items []BackupRowView `json:"items"`
}

// BackupDownloadView is the allowlisted view for "system.backups.download_url".
type BackupDownloadView struct {
	URL   string `json:"url,omitempty"`
	Parts []struct {
		Index int    `json:"index"`
		Size  int64  `json:"size_bytes"`
		URL   string `json:"url"`
	} `json:"parts,omitempty"`
}

// BackupStorageView is the allowlisted non-secret S3 config view.
type BackupStorageView struct {
	Endpoint       string `json:"endpoint"`
	Region         string `json:"region"`
	Bucket         string `json:"bucket"`
	AccessKeyID    string `json:"access_key_id"`
	Prefix         string `json:"prefix"`
	ForcePathStyle bool   `json:"force_path_style"`
}

// TestOKView is a minimal boolean probe result.
type TestOKView struct {
	OK bool `json:"ok"`
}

// TestOKMessageView is a minimal probe result with a bounded message.
type TestOKMessageView struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// BackupScheduleView is the allowlisted view for backup schedule.
type BackupScheduleView struct {
	Enabled    bool   `json:"enabled"`
	Cron       string `json:"cron_expr"`
	RetainDays int    `json:"retain_days"`
	Retain     int    `json:"retain_count"`
	Archive    *struct {
		Enabled  bool  `json:"enabled"`
		Days     []int `json:"days"`
		MonthEnd bool  `json:"include_month_end"`
		Retain   int   `json:"retain_count"`
	} `json:"monthly_archive,omitempty"`
}

// ImageStorageView is the allowlisted non-secret image storage config.
type ImageStorageView struct {
	Enabled          bool   `json:"enabled"`
	ReuseBackupS3    bool   `json:"reuse_backup_s3"`
	Bucket           string `json:"bucket"`
	Prefix           string `json:"prefix"`
	PublicBaseURL    string `json:"public_base_url"`
	PresignExpiry    int    `json:"presign_expiry_hours"`
	MaxDownloadBytes int64  `json:"max_download_bytes"`
	Endpoint         string `json:"endpoint"`
	Region           string `json:"region"`
	AccessKeyID      string `json:"access_key_id"`
	ForcePathStyle   bool   `json:"force_path_style"`
}

// ImageStorageStateView wraps image storage config with a configured flag only.
type ImageStorageStateView struct {
	Config           ImageStorageView `json:"config"`
	SecretConfigured bool             `json:"secret_configured"`
}

// AnnouncementSummaryView is the allowlisted announcement list row.
type AnnouncementSummaryView struct {
	ID         int64      `json:"id"`
	Title      string     `json:"title"`
	Status     string     `json:"status"`
	NotifyMode string     `json:"notify_mode"`
	StartsAt   *time.Time `json:"starts_at,omitempty"`
	EndsAt     *time.Time `json:"ends_at,omitempty"`
}

// AnnouncementConditionView is one targeting condition.
type AnnouncementConditionView struct {
	Type     string  `json:"type"`
	Operator string  `json:"operator"`
	GroupIDs []int64 `json:"group_ids,omitempty"`
	Value    float64 `json:"value,omitempty"`
}

// AnnouncementTargetingView describes announcement targeting rules.
type AnnouncementTargetingView struct {
	AnyOf []struct {
		AllOf []AnnouncementConditionView `json:"all_of"`
	} `json:"any_of,omitempty"`
}

// AnnouncementDetailView is the allowlisted detail view for an announcement.
type AnnouncementDetailView struct {
	AnnouncementSummaryView
	Content   string                    `json:"content"`
	Targeting AnnouncementTargetingView `json:"targeting"`
}

// AnnouncementReadStatusView is the allowlisted read-status row.
type AnnouncementReadStatusView struct {
	UserID   int64      `json:"user_id"`
	Email    string     `json:"email"`
	Username string     `json:"username"`
	Eligible bool       `json:"eligible"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
}

// PromoSummaryView holds non-secret promo code metadata.
type PromoSummaryView struct {
	ID          int64      `json:"id"`
	BonusAmount float64    `json:"bonus_amount"`
	MaxUses     int        `json:"max_uses"`
	UsedCount   int        `json:"used_count"`
	Status      string     `json:"status"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Notes       string     `json:"notes"`
}

// PromoListRowView always stores a masked promo code.
type PromoListRowView struct {
	PromoSummaryView
	Code string `json:"code"`
}

// PromoCreatedView exposes plaintext code strictly on creation response.
type PromoCreatedView struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
}

// PromoUsageRowView is the allowlisted promo usage row.
type PromoUsageRowView struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	UserEmail   string    `json:"user_email,omitempty"`
	BonusAmount float64   `json:"bonus_amount"`
	UsedAt      time.Time `json:"used_at"`
}

// RiskEngineView holds non-secret risk control engine config.
type RiskEngineView struct {
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	KeysConfigured bool   `json:"api_key_configured"`
	Timeout        int    `json:"timeout_ms"`
}

// RiskConfigView holds non-secret risk control settings.
type RiskConfigView struct {
	Enabled        bool                      `json:"enabled"`
	Engine         string                    `json:"engine"`
	Mode           string                    `json:"mode"`
	Model          string                    `json:"model"`
	SampleRate     int                       `json:"sample_rate"`
	AllGroups      bool                      `json:"all_groups"`
	GroupIDs       []int64                   `json:"group_ids"`
	AutoBan        bool                      `json:"auto_ban_enabled"`
	BanThreshold   int                       `json:"ban_threshold"`
	KeysConfigured bool                      `json:"api_key_configured"`
	BaseURL        string                    `json:"base_url"`
	Timeout        int                       `json:"timeout_ms"`
	RecordNonHits  bool                      `json:"record_non_hits"`
	BlockStatus    int                       `json:"block_status"`
	BlockMessage   string                    `json:"block_message"`
	HitRetention   int                       `json:"hit_retention_days"`
	OtherRetention int                       `json:"non_hit_retention_days"`
	OpenAI         RiskEngineView            `json:"openai"`
	Profiles       map[string]RiskEngineView `json:"engine_configs,omitempty"`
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

// DeletedCountView wraps an integer deletion count.
type DeletedCountView struct {
	Deleted int64 `json:"deleted"`
}

// PromptEndpointView holds non-secret prompt audit endpoint metadata.
type PromptEndpointView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	BaseURL     string `json:"base_url"`
	Model       string `json:"model"`
	TimeoutMS   int    `json:"timeout_ms"`
	InputLimit  int    `json:"input_limit"`
	Enabled     bool   `json:"enabled"`
	HasToken    bool   `json:"has_token"`
	TokenStatus string `json:"token_status"`
}

// PromptConfigView holds non-secret prompt audit configuration.
type PromptConfigView struct {
	Enabled                bool                 `json:"enabled"`
	BlockingEnabled        bool                 `json:"blocking_enabled"`
	BlockingLatestTurnOnly bool                 `json:"blocking_latest_turn_only"`
	StorePassEvents        bool                 `json:"store_pass_events"`
	EffectiveMode          string               `json:"effective_mode"`
	Strategy               string               `json:"strategy"`
	WorkerCount            int                  `json:"worker_count"`
	QueueCapacity          int                  `json:"queue_capacity"`
	Scanners               []string             `json:"scanners"`
	AllGroups              bool                 `json:"all_groups"`
	GroupIDs               []int64              `json:"group_ids"`
	Endpoints              []PromptEndpointView `json:"endpoints"`
	ConfigVersion          int64                `json:"config_version"`
	UpdatedAt              time.Time            `json:"updated_at"`
	ChangeSummary          string               `json:"change_summary"`
}

// PromptProbeResultView holds prompt endpoint probe status.
type PromptProbeResultView struct {
	OK           bool      `json:"ok"`
	Status       string    `json:"status"`
	ErrorCode    string    `json:"error_code,omitempty"`
	Message      string    `json:"message"`
	LatencyMS    int       `json:"latency_ms"`
	HTTPStatus   int       `json:"http_status"`
	Retryable    bool      `json:"retryable"`
	CheckedAt    time.Time `json:"checked_at"`
	TokenApplied bool      `json:"token_applied"`
}

// PromptRuntimeView holds prompt audit runtime telemetry.
type PromptRuntimeView struct {
	ProcessStatus         string                           `json:"process_status"`
	EffectiveMode         string                           `json:"effective_mode"`
	ExpectedConfigVersion int64                            `json:"expected_config_version"`
	ActiveConfigVersion   int64                            `json:"active_config_version"`
	WorkerTotal           int                              `json:"worker_total"`
	WorkerActive          int64                            `json:"worker_active"`
	WorkerHeartbeatAt     *time.Time                       `json:"worker_heartbeat_at,omitempty"`
	QueueCapacity         int                              `json:"queue_capacity"`
	Queue                 map[string]int64                 `json:"queue"`
	ProcessedTotal        int64                            `json:"processed_total"`
	FailedTotal           int64                            `json:"failed_total"`
	EnqueuedTotal         int64                            `json:"enqueued_total"`
	DroppedTotal          int64                            `json:"dropped_total"`
	LastProcessedAt       *time.Time                       `json:"last_processed_at,omitempty"`
	LastErrorCode         string                           `json:"last_error_code,omitempty"`
	DatabaseStatus        string                           `json:"database_status"`
	RedisStatus           string                           `json:"redis_status"`
	Endpoints             map[string]PromptProbeResultView `json:"endpoints"`
	GuardMetrics          map[string]int64                 `json:"guard_metrics"`
}

// PromptIssueView holds redacted prompt audit issue metadata.
type PromptIssueView struct {
	Category      string  `json:"category"`
	ScannerID     string  `json:"scanner_id"`
	Title         string  `json:"title"`
	Severity      string  `json:"severity"`
	SeverityLabel string  `json:"severity_label"`
	Action        string  `json:"action"`
	ActionLabel   string  `json:"action_label"`
	Code          string  `json:"code"`
	Score         float64 `json:"score"`
}

// PromptEventView omits full_prompt, redacted_preview, and raw evidence fields.
type PromptEventView struct {
	ID       int64 `json:"id"`
	Snapshot struct {
		RequestID    string `json:"request_id"`
		UserID       int64  `json:"user_id"`
		UserEmail    string `json:"user_email"`
		APIKeyID     int64  `json:"api_key_id"`
		APIKeyName   string `json:"api_key_name"`
		GroupID      *int64 `json:"group_id,omitempty"`
		GroupName    string `json:"group_name"`
		Provider     string `json:"provider"`
		Endpoint     string `json:"endpoint"`
		Model        string `json:"model"`
		PromptHash   string `json:"prompt_hash"`
		PromptLength int    `json:"prompt_length"`
		MessageCount int    `json:"message_count"`
		Stage        string `json:"stage"`
	} `json:"snapshot"`
	Decision        string             `json:"decision"`
	RiskLevel       string             `json:"risk_level"`
	Action          string             `json:"action"`
	Categories      []string           `json:"categories"`
	MatchedScanners []string           `json:"matched_scanners"`
	ScannerScores   map[string]float64 `json:"scanner_scores"`
	GuardEndpointID string             `json:"guard_endpoint_id"`
	ChunkTotal      int                `json:"chunk_total"`
	LatencyMS       int                `json:"latency_ms"`
	IssueSummaries  []PromptIssueView  `json:"issue_summaries"`
	CreatedAt       time.Time          `json:"created_at"`
}

// PromptEventFilterView holds filter metadata for preview/deletion.
type PromptEventFilterView struct {
	Decision   string     `json:"decision,omitempty"`
	RiskLevel  string     `json:"risk_level,omitempty"`
	Endpoint   string     `json:"endpoint,omitempty"`
	GroupID    *int64     `json:"group_id,omitempty"`
	UserID     *int64     `json:"user_id,omitempty"`
	APIKeyID   *int64     `json:"api_key_id,omitempty"`
	RequestID  string     `json:"request_id,omitempty"`
	PromptHash string     `json:"prompt_hash,omitempty"`
	Keyword    string     `json:"keyword,omitempty"`
	StartAt    *time.Time `json:"start_at,omitempty"`
	EndAt      *time.Time `json:"end_at,omitempty"`
}

// PromptDeletePreviewView is the allowlisted delete-preview view.
type PromptDeletePreviewView struct {
	MatchedCount      int64                 `json:"matched_count"`
	FilterSummary     PromptEventFilterView `json:"filter_summary"`
	SnapshotMaxID     int64                 `json:"snapshot_max_id"`
	FilterHash        string                `json:"filter_hash"`
	ConfirmationToken string                `json:"confirmation_token,omitempty"`
	ExpiresAt         time.Time             `json:"expires_at"`
}

// PromptDeleteResultView reports deleted event/job counts.
type PromptDeleteResultView struct {
	DeletedEvents int64 `json:"deleted_events"`
	DeletedJobs   int64 `json:"deleted_jobs"`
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

// OpsAlertRuleView is the allowlisted ops alert rule view.
type OpsAlertRuleView struct {
	ID               int64          `json:"id,omitempty"`
	Name             string         `json:"name"`
	Description      string         `json:"description,omitempty"`
	Enabled          bool           `json:"enabled"`
	MetricType       string         `json:"metric_type"`
	Operator         string         `json:"operator"`
	Threshold        float64        `json:"threshold"`
	WindowMinutes    int            `json:"window_minutes"`
	SustainedMinutes int            `json:"sustained_minutes"`
	Severity         string         `json:"severity"`
	CooldownMinutes  int            `json:"cooldown_minutes"`
	NotifyEmail      bool           `json:"notify_email"`
	Filters          map[string]any `json:"filters,omitempty"`
	LastTriggeredAt  *string        `json:"last_triggered_at,omitempty"`
	CreatedAt        string         `json:"created_at,omitempty"`
	UpdatedAt        string         `json:"updated_at,omitempty"`
}

// OpsAlertEventView is the allowlisted ops alert event view.
type OpsAlertEventView struct {
	ID             int64          `json:"id"`
	RuleID         int64          `json:"rule_id"`
	Severity       string         `json:"severity"`
	Status         string         `json:"status"`
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	MetricValue    *float64       `json:"metric_value"`
	ThresholdValue *float64       `json:"threshold_value"`
	Dimensions     map[string]any `json:"dimensions,omitempty"`
	FiredAt        string         `json:"fired_at"`
	ResolvedAt     *string        `json:"resolved_at"`
	EmailSent      bool           `json:"email_sent"`
	CreatedAt      string         `json:"created_at"`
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

// mainSettingsReadableKeys lists ONLY non-secret setting keys and *_configured booleans.
var mainSettingsReadableKeys = map[string]struct{}{
	"account_quota_notify_emails": {}, "account_quota_notify_enabled": {}, "account_scheduling_thresholds": {},
	"affiliate_admin_recharge_enabled": {}, "affiliate_enabled": {}, "affiliate_rebate_duration_days": {},
	"affiliate_rebate_freeze_hours": {}, "affiliate_rebate_per_invitee_cap": {}, "affiliate_rebate_rate": {},
	"aliyun_captcha_access_key_id": {}, "aliyun_captcha_access_key_secret_configured": {}, "aliyun_captcha_enabled": {},
	"aliyun_captcha_prefix": {}, "aliyun_captcha_region": {}, "aliyun_captcha_scene_id": {},
	"allow_ungrouped_key_scheduling": {}, "allow_user_view_error_requests": {}, "antigravity_user_agent_version": {},
	"api_base_url": {}, "api_key_acl_trust_forwarded_ip": {}, "audit_log_retention_days": {},
	"auth_source_default_dingtalk_balance": {}, "auth_source_default_dingtalk_concurrency": {},
	"auth_source_default_dingtalk_grant_on_first_bind": {}, "auth_source_default_dingtalk_grant_on_signup": {},
	"auth_source_default_dingtalk_platform_quotas": {}, "auth_source_default_dingtalk_subscriptions": {},
	"auth_source_default_email_balance": {}, "auth_source_default_email_concurrency": {},
	"auth_source_default_email_grant_on_first_bind": {}, "auth_source_default_email_grant_on_signup": {},
	"auth_source_default_email_platform_quotas": {}, "auth_source_default_email_subscriptions": {},
	"auth_source_default_github_balance": {}, "auth_source_default_github_concurrency": {},
	"auth_source_default_github_grant_on_first_bind": {}, "auth_source_default_github_grant_on_signup": {},
	"auth_source_default_github_platform_quotas": {}, "auth_source_default_github_subscriptions": {},
	"auth_source_default_google_balance": {}, "auth_source_default_google_concurrency": {},
	"auth_source_default_google_grant_on_first_bind": {}, "auth_source_default_google_grant_on_signup": {},
	"auth_source_default_google_platform_quotas": {}, "auth_source_default_google_subscriptions": {},
	"auth_source_default_linuxdo_balance": {}, "auth_source_default_linuxdo_concurrency": {},
	"auth_source_default_linuxdo_grant_on_first_bind": {}, "auth_source_default_linuxdo_grant_on_signup": {},
	"auth_source_default_linuxdo_platform_quotas": {}, "auth_source_default_linuxdo_subscriptions": {},
	"auth_source_default_oidc_balance": {}, "auth_source_default_oidc_concurrency": {},
	"auth_source_default_oidc_grant_on_first_bind": {}, "auth_source_default_oidc_grant_on_signup": {},
	"auth_source_default_oidc_platform_quotas": {}, "auth_source_default_oidc_subscriptions": {},
	"auth_source_default_wechat_balance": {}, "auth_source_default_wechat_concurrency": {},
	"auth_source_default_wechat_grant_on_first_bind": {}, "auth_source_default_wechat_grant_on_signup": {},
	"auth_source_default_wechat_platform_quotas": {}, "auth_source_default_wechat_subscriptions": {},
	"available_channels_enabled": {}, "backend_mode_enabled": {}, "balance_low_notify_enabled": {},
	"balance_low_notify_recharge_url": {}, "balance_low_notify_threshold": {},
	"channel_monitor_default_interval_seconds": {}, "channel_monitor_enabled": {},
	"channel_monitor_hide_throughput": {}, "channel_monitor_hide_user_ranking": {},
	"channel_monitor_mode": {}, "channel_monitor_show_quota": {},
	"claude_code_client_version": {}, "claude_code_client_version_synced": {}, "claude_code_version_auto_sync_enabled": {},
	"claude_oauth_system_prompt": {}, "claude_oauth_system_prompt_blocks": {},
	"codex_cli_only_allow_app_server_clients": {}, "codex_cli_only_blacklist": {},
	"codex_cli_only_engine_fingerprint_signals": {}, "codex_cli_only_whitelist": {},
	"compact_home_enabled": {}, "contact_info": {}, "custom_endpoints": {}, "custom_menu_items": {},
	"cyber_policy_user_allowlist": {}, "cyber_session_block_enabled": {}, "cyber_session_block_ttl_seconds": {},
	"default_balance": {}, "default_concurrency": {}, "default_platform_quotas": {}, "default_subscriptions": {},
	"default_user_rpm_limit": {},
	"dingtalk_connect_bypass_registration": {}, "dingtalk_connect_client_id": {}, "dingtalk_connect_client_secret_configured": {},
	"dingtalk_connect_corp_restriction_policy": {}, "dingtalk_connect_enabled": {}, "dingtalk_connect_internal_corp_id": {},
	"dingtalk_connect_redirect_url": {}, "dingtalk_connect_sync_corp_email": {}, "dingtalk_connect_sync_corp_email_attr_key": {},
	"dingtalk_connect_sync_corp_email_attr_name": {}, "dingtalk_connect_sync_dept": {}, "dingtalk_connect_sync_dept_attr_key": {},
	"dingtalk_connect_sync_dept_attr_name": {}, "dingtalk_connect_sync_display_name": {}, "dingtalk_connect_sync_display_name_attr_key": {},
	"dingtalk_connect_sync_display_name_attr_name": {}, "doc_url": {}, "email_verify_enabled": {},
	"enable_anthropic_cache_ttl_1h_injection": {}, "enable_cch_signing": {}, "enable_claude_oauth_system_prompt_injection": {},
	"enable_client_dateline_normalization": {}, "enable_fingerprint_unification": {}, "enable_identity_patch": {},
	"enable_metadata_passthrough": {}, "enable_model_fallback": {}, "fallback_model_anthropic": {},
	"fallback_model_antigravity": {}, "fallback_model_gemini": {}, "fallback_model_openai": {},
	"force_email_on_third_party_signup": {}, "forwarded_client_ip_headers": {}, "frontend_url": {},
	"github_oauth_client_id": {}, "github_oauth_client_secret_configured": {}, "github_oauth_enabled": {},
	"github_oauth_frontend_redirect_url": {}, "github_oauth_redirect_url": {},
	"google_oauth_client_id": {}, "google_oauth_client_secret_configured": {}, "google_oauth_enabled": {},
	"google_oauth_frontend_redirect_url": {}, "google_oauth_redirect_url": {},
	"grok_cross_client_model_map_enabled": {}, "grok_default_base_url_mode": {}, "grok_default_text_model": {},
	"hide_ccs_import_button": {}, "home_content": {}, "identity_patch_prompt": {}, "invitation_code_enabled": {},
	"linuxdo_connect_client_id": {}, "linuxdo_connect_client_secret_configured": {}, "linuxdo_connect_enabled": {},
	"linuxdo_connect_redirect_url": {}, "login_agreement_documents": {}, "login_agreement_enabled": {},
	"login_agreement_mode": {}, "login_agreement_updated_at": {},
	"max_claude_code_version": {}, "max_codex_version": {}, "min_claude_code_version": {}, "min_codex_version": {},
	"model_plaza_description": {}, "model_plaza_enabled": {}, "model_plaza_require_auth": {},
	"oidc_connect_allowed_signing_algs": {}, "oidc_connect_authorize_url": {}, "oidc_connect_client_id": {},
	"oidc_connect_client_secret_configured": {}, "oidc_connect_clock_skew_seconds": {}, "oidc_connect_discovery_url": {},
	"oidc_connect_enabled": {}, "oidc_connect_frontend_redirect_url": {}, "oidc_connect_issuer_url": {},
	"oidc_connect_jwks_url": {}, "oidc_connect_provider_name": {}, "oidc_connect_redirect_url": {},
	"oidc_connect_require_email_verified": {}, "oidc_connect_scopes": {}, "oidc_connect_token_auth_method": {},
	"oidc_connect_token_url": {}, "oidc_connect_use_pkce": {}, "oidc_connect_userinfo_email_path": {},
	"oidc_connect_userinfo_id_path": {}, "oidc_connect_userinfo_url": {}, "oidc_connect_userinfo_username_path": {},
	"oidc_connect_validate_id_token": {},
	"openai_advanced_scheduler_enabled": {}, "openai_advanced_scheduler_lb_top_k": {},
	"openai_advanced_scheduler_sticky_weighted_enabled": {}, "openai_advanced_scheduler_subscription_priority_enabled": {},
	"openai_advanced_scheduler_weight_error_rate": {}, "openai_advanced_scheduler_weight_load": {},
	"openai_advanced_scheduler_weight_previous_response": {}, "openai_advanced_scheduler_weight_priority": {},
	"openai_advanced_scheduler_weight_queue": {}, "openai_advanced_scheduler_weight_quota_headroom": {},
	"openai_advanced_scheduler_weight_reset": {}, "openai_advanced_scheduler_weight_session_sticky": {},
	"openai_advanced_scheduler_weight_ttft": {}, "openai_advanced_scheduler_weight_upstream_cost": {},
	"openai_codex_client_version": {}, "openai_codex_client_version_synced": {}, "openai_codex_user_agent": {},
	"openai_codex_version_auto_sync_enabled": {}, "openai_fast_policy_settings": {},
	"openai_low_upstream_rate_priority_enabled": {}, "openai_oauth_scheduling_rate_multiplier": {},
	"openai_ttft_mode": {}, "ops_metrics_interval_seconds": {}, "ops_monitoring_enabled": {},
	"ops_query_mode_default": {}, "ops_realtime_monitoring_enabled": {},
	"passkey_configured": {}, "passkey_enabled": {}, "passkey_rp_id": {}, "passkey_rp_origins": {},
	"password_reset_enabled": {},
	"payment_alipay_force_qrcode": {}, "payment_alipay_mobile_precreate_deep_link": {},
	"payment_balance_disabled": {}, "payment_balance_recharge_multiplier": {},
	"payment_cancel_rate_limit_enabled": {}, "payment_cancel_rate_limit_max": {},
	"payment_cancel_rate_limit_unit": {}, "payment_cancel_rate_limit_window": {},
	"payment_cancel_rate_limit_window_mode": {}, "payment_daily_limit": {}, "payment_enabled": {},
	"payment_enabled_types": {}, "payment_help_image_url": {}, "payment_help_text": {},
	"payment_load_balance_strategy": {}, "payment_max_amount": {}, "payment_max_pending_orders": {},
	"payment_min_amount": {}, "payment_order_timeout_minutes": {}, "payment_product_name_prefix": {},
	"payment_product_name_suffix": {}, "payment_recharge_bonus_mode": {}, "payment_recharge_bonus_notice": {},
	"payment_recharge_bonus_tiers": {}, "payment_recharge_fee_rate": {}, "payment_subscription_usd_to_cny_rate": {},
	"payment_visible_method_alipay_enabled": {}, "payment_visible_method_alipay_source": {},
	"payment_visible_method_wxpay_enabled": {}, "payment_visible_method_wxpay_source": {},
	"plugin_management_enabled": {}, "promo_code_enabled": {}, "purchase_subscription_enabled": {},
	"purchase_subscription_url": {}, "registration_email_domain_quota_enabled": {},
	"registration_email_suffix_whitelist": {}, "registration_enabled": {}, "rewrite_message_cache_control": {},
	"risk_control_enabled": {}, "session_binding_enabled": {}, "site_logo": {}, "site_name": {}, "site_subtitle": {},
	"smtp_from_email": {}, "smtp_from_name": {}, "smtp_host": {}, "smtp_password_configured": {},
	"smtp_port": {}, "smtp_use_tls": {}, "smtp_username": {},
	"step_up_enabled": {}, "subscription_enabled": {}, "subscription_expiry_notify_enabled": {},
	"table_default_page_size": {}, "table_page_size_options": {},
	"tencent_captcha_app_id": {}, "tencent_captcha_app_secret_key_configured": {},
	"tencent_captcha_cloud_secret_id_configured": {}, "tencent_captcha_cloud_secret_key_configured": {},
	"tencent_captcha_enabled": {}, "tencent_captcha_region": {},
	"totp_enabled": {}, "totp_encryption_key_configured": {},
	"turnstile_enabled": {}, "turnstile_secret_key_configured": {}, "turnstile_site_key": {},
	"web_search_emulation_enabled": {},
	"wechat_connect_app_id": {}, "wechat_connect_app_secret_configured": {}, "wechat_connect_enabled": {},
	"wechat_connect_frontend_redirect_url": {}, "wechat_connect_mobile_app_id": {},
	"wechat_connect_mobile_app_secret_configured": {}, "wechat_connect_mobile_enabled": {},
	"wechat_connect_mode": {}, "wechat_connect_mp_app_id": {}, "wechat_connect_mp_app_secret_configured": {},
	"wechat_connect_mp_enabled": {}, "wechat_connect_open_app_id": {}, "wechat_connect_open_app_secret_configured": {},
	"wechat_connect_open_enabled": {}, "wechat_connect_redirect_url": {}, "wechat_connect_scopes": {},
}

var subSourceReadableKeys = map[string]map[string]struct{}{
	"blacklist":       {"emails": {}},
	"console_limit":   {"enabled": {}, "user_rpm": {}, "heavy_rpm": {}, "public_ip_rpm": {}, "exempt_admin": {}},
	"overload":        {"enabled": {}, "cooldown_minutes": {}},
	"cooldown_429":    {"enabled": {}, "cooldown_seconds": {}},
	"images_cooldown": {"cooldown_minutes": {}},
	"stream_timeout":  {"enabled": {}, "action": {}, "temp_unsched_minutes": {}, "threshold_count": {}, "threshold_window_minutes": {}},
	"rectifier":       {"enabled": {}, "thinking_signature_enabled": {}, "thinking_budget_enabled": {}, "apikey_signature_enabled": {}, "apikey_signature_patterns": {}},
	"beta":            {"rules": {}},
	"web_search":      {"enabled": {}, "providers": {}},
}

func maskPromoCode(raw string) string {
	runes := []rune(strings.TrimSpace(raw))
	if len(runes) > 8 {
		return "••••••••" + string(runes[len(runes)-4:])
	}
	return "••••••••"
}

func mapAck(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) {
		return AckView{OK: true}, nil
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, ErrInvalidPayload
	}
	if env.Code != nil && *env.Code != 0 {
		return nil, ErrUpstreamEnvelope
	}
	return AckView{OK: true}, nil
}

func mapFilteredSettings(allowed map[string]struct{}, stripProviderSecrets bool) MapperFunc {
	return func(raw json.RawMessage) (any, error) {
		src, err := DecodeOfficialData[map[string]json.RawMessage](raw)
		if err != nil {
			return nil, err
		}
		out := make(SettingsMapView, len(allowed))
		for k, v := range src {
			if _, ok := allowed[k]; !ok {
				continue
			}
			if stripProviderSecrets && k == "providers" {
				v = stripWebSearchProviderSecrets(v)
			}
			out[k] = v
		}
		return out, nil
	}
}

func stripWebSearchProviderSecrets(raw json.RawMessage) json.RawMessage {
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw, &rows) != nil {
		return json.RawMessage("[]")
	}
	cleaned := make([]map[string]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		out := make(map[string]json.RawMessage, len(row))
		for k, v := range row {
			if k == "api_key" || k == "secret" || k == "token" {
				continue
			}
			out[k] = v
		}
		cleaned = append(cleaned, out)
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return json.RawMessage("[]")
	}
	return encoded
}

func mapOfficialData[T any](raw json.RawMessage) (any, error) {
	return DecodeOfficialData[T](raw)
}

func mapOfficialPage[T any](raw json.RawMessage) (any, error) {
	page, err := DecodeOfficialData[OfficialPageView[T]](raw)
	if err != nil {
		return nil, err
	}
	if page.Items == nil {
		page.Items = []T{}
	}
	return page, nil
}

// RegisterSystemObserve installs response mappers for all system & observe endpoints.
func RegisterSystemObserve(r *Registry) {
	if r == nil {
		return
	}
	// Settings & custom menu.
	r.MustRegister("system.settings.get", mapFilteredSettings(mainSettingsReadableKeys, false))
	r.MustRegister("system.settings.update", mapAck)
	for key, allowed := range subSourceReadableKeys {
		r.MustRegister("system.settings."+key+".get", mapFilteredSettings(allowed, key == "web_search"))
		r.MustRegister("system.settings."+key+".update", mapAck)
	}

	// Mail probe & templates.
	r.MustRegister("system.mail.test_smtp", mapAck)
	r.MustRegister("system.mail.send_test", mapAck)
	r.MustRegister("system.mail.templates.list", mapOfficialData[MailTemplatesListView])
	r.MustRegister("system.mail.templates.get", mapOfficialData[MailTemplateView])
	r.MustRegister("system.mail.templates.save", mapAck)
	r.MustRegister("system.mail.templates.preview", mapOfficialData[MailTemplatePreviewView])
	r.MustRegister("system.mail.templates.restore", mapAck)

	// Legacy admin key & official system lifecycle.
	r.MustRegister("system.admin_key.get", mapOfficialData[AdminKeyStatusView])
	r.MustRegister("system.admin_key.rotate", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[PlainKeyView](raw)
		if err != nil || v.Key == "" {
			return nil, ErrInvalidPayload
		}
		return v, nil
	})
	r.MustRegister("system.admin_key.delete", mapAck)
	r.MustRegister("system.check_updates", mapOfficialData[SystemVersionCheckView])
	for _, action := range []string{"update", "rollback", "restart"} {
		r.MustRegister("system.action."+action, mapOfficialData[SystemActionResultView])
	}

	// Scoped admin access keys.
	r.MustRegister("system.access_keys.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[ScopedAdminKeysListView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []ScopedAdminKeyView{}
		}
		return v, nil
	})
	r.MustRegister("system.access_keys.create", mapOfficialData[ScopedAdminKeyCreatedView])
	r.MustRegister("system.access_keys.update", mapOfficialData[ScopedAdminKeyView])
	r.MustRegister("system.access_keys.delete", mapAck)
	r.MustRegister("system.access_keys.rotate", mapOfficialData[ScopedAdminKeyCreatedView])
	r.MustRegister("system.access_keys.delete_record", mapAck)

	// Compliance.
	r.MustRegister("system.compliance.get", mapOfficialData[ComplianceView])
	r.MustRegister("system.compliance.accept", mapOfficialData[ComplianceView])

	// Backups & image storage.
	r.MustRegister("system.backups.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[BackupListView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []BackupRowView{}
		}
		return v, nil
	})
	r.MustRegister("system.backups.create", mapOfficialData[BackupRowView])
	r.MustRegister("system.backups.delete", mapAck)
	r.MustRegister("system.backups.download_url", mapOfficialData[BackupDownloadView])
	r.MustRegister("system.backups.restore", mapOfficialData[BackupRowView])
	r.MustRegister("system.backups.s3.get", mapOfficialData[BackupStorageView])
	r.MustRegister("system.backups.s3.update", mapOfficialData[BackupStorageView])
	r.MustRegister("system.backups.s3.test", mapOfficialData[TestOKView])
	r.MustRegister("system.backups.schedule.get", mapOfficialData[BackupScheduleView])
	r.MustRegister("system.backups.schedule.update", mapOfficialData[BackupScheduleView])
	r.MustRegister("system.backups.image_storage.get", mapOfficialData[ImageStorageStateView])
	r.MustRegister("system.backups.image_storage.update", mapOfficialData[ImageStorageView])
	r.MustRegister("system.backups.image_storage.test", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[TestOKMessageView](raw)
		if err != nil {
			return nil, err
		}
		if len(v.Message) > 200 {
			v.Message = v.Message[:200]
		}
		return v, nil
	})

	// Announcements & promo codes.
	r.MustRegister("system.announcements.list", mapOfficialPage[AnnouncementSummaryView])
	r.MustRegister("system.announcements.get", mapOfficialData[AnnouncementDetailView])
	r.MustRegister("system.announcements.create", mapAck)
	r.MustRegister("system.announcements.update", mapAck)
	r.MustRegister("system.announcements.delete", mapAck)
	r.MustRegister("system.announcements.read_status", mapOfficialPage[AnnouncementReadStatusView])
	r.MustRegister("system.promo_codes.list", func(raw json.RawMessage) (any, error) {
		type promoWire struct {
			PromoSummaryView
			Code string `json:"code"`
		}
		page, err := DecodeOfficialData[OfficialPageView[promoWire]](raw)
		if err != nil {
			return nil, err
		}
		items := make([]PromoListRowView, 0, len(page.Items))
		for _, item := range page.Items {
			items = append(items, PromoListRowView{
				PromoSummaryView: item.PromoSummaryView,
				Code:             maskPromoCode(item.Code),
			})
		}
		return OfficialPageView[PromoListRowView]{Items: items, Total: page.Total, Pages: page.Pages}, nil
	})
	r.MustRegister("system.promo_codes.create", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[PromoCreatedView](raw)
		if err != nil || v.ID < 1 || v.Code == "" {
			return nil, ErrInvalidPayload
		}
		return v, nil
	})
	r.MustRegister("system.promo_codes.update", mapAck)
	r.MustRegister("system.promo_codes.delete", mapAck)
	r.MustRegister("system.promo_codes.usages", func(raw json.RawMessage) (any, error) {
		type usageWire struct {
			ID          int64     `json:"id"`
			UserID      int64     `json:"user_id"`
			UserEmail   string    `json:"user_email"`
			BonusAmount float64   `json:"bonus_amount"`
			UsedAt      time.Time `json:"used_at"`
			User        *struct {
				Email    string `json:"email"`
				Username string `json:"username"`
			} `json:"user"`
		}
		page, err := DecodeOfficialData[OfficialPageView[usageWire]](raw)
		if err != nil {
			return nil, err
		}
		items := make([]PromoUsageRowView, 0, len(page.Items))
		for _, item := range page.Items {
			email := strings.TrimSpace(item.UserEmail)
			if email == "" && item.User != nil {
				email = strings.TrimSpace(item.User.Email)
				if email == "" {
					email = strings.TrimSpace(item.User.Username)
				}
			}
			items = append(items, PromoUsageRowView{
				ID:          item.ID,
				UserID:      item.UserID,
				UserEmail:   email,
				BonusAmount: item.BonusAmount,
				UsedAt:      item.UsedAt,
			})
		}
		return OfficialPageView[PromoUsageRowView]{Items: items, Total: page.Total, Pages: page.Pages}, nil
	})

	// Risk control.
	r.MustRegister("system.risk.config.get", mapRiskConfig)
	r.MustRegister("system.risk.config.update", mapRiskConfig)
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

	// Prompt audit.
	r.MustRegister("system.prompt_audit.config.get", mapPromptConfig)
	r.MustRegister("system.prompt_audit.config.update", mapPromptConfig)
	r.MustRegister("system.prompt_audit.endpoints.probe", mapOfficialData[PromptProbeResultView])
	r.MustRegister("system.prompt_audit.runtime.get", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[PromptRuntimeView](raw)
		if err != nil {
			return nil, err
		}
		if v.Endpoints == nil {
			v.Endpoints = map[string]PromptProbeResultView{}
		}
		if v.Queue == nil {
			v.Queue = map[string]int64{}
		}
		if v.GuardMetrics == nil {
			v.GuardMetrics = map[string]int64{}
		}
		return v, nil
	})
	r.MustRegister("system.prompt_audit.events.list", func(raw json.RawMessage) (any, error) {
		page, err := DecodeOfficialData[OfficialPageView[PromptEventView]](raw)
		if err != nil {
			return nil, err
		}
		if page.Items == nil {
			page.Items = []PromptEventView{}
		}
		for i := range page.Items {
			normalizePromptEvent(&page.Items[i])
		}
		return page, nil
	})
	r.MustRegister("system.prompt_audit.events.get", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[PromptEventView](raw)
		if err != nil {
			return nil, err
		}
		normalizePromptEvent(&v)
		return v, nil
	})
	r.MustRegister("system.prompt_audit.events.delete", mapOfficialData[PromptDeleteResultView])
	r.MustRegister("system.prompt_audit.events.batch_delete", mapOfficialData[PromptDeleteResultView])
	r.MustRegister("system.prompt_audit.events.delete_preview", mapOfficialData[PromptDeletePreviewView])
	r.MustRegister("system.prompt_audit.events.delete_by_filter", mapOfficialData[PromptDeleteResultView])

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
	return v, nil
}

func mapPromptConfig(raw json.RawMessage) (any, error) {
	v, err := DecodeOfficialData[PromptConfigView](raw)
	if err != nil {
		return nil, err
	}
	if v.Scanners == nil {
		v.Scanners = []string{}
	}
	if v.GroupIDs == nil {
		v.GroupIDs = []int64{}
	}
	if v.Endpoints == nil {
		v.Endpoints = []PromptEndpointView{}
	}
	return v, nil
}

func normalizePromptEvent(e *PromptEventView) {
	if e.Categories == nil {
		e.Categories = []string{}
	}
	if e.MatchedScanners == nil {
		e.MatchedScanners = []string{}
	}
	if e.ScannerScores == nil {
		e.ScannerScores = map[string]float64{}
	}
	if e.IssueSummaries == nil {
		e.IssueSummaries = []PromptIssueView{}
	}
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
