package sitecall

import (
	"encoding/json"
	"time"
)

// SettingsMapView holds allowlisted non-secret setting values (plus *_configured flags).
type SettingsMapView map[string]json.RawMessage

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
	"default_user_rpm_limit":               {},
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
	"oidc_connect_validate_id_token":    {},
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
	"password_reset_enabled":      {},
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
	"wechat_connect_app_id":        {}, "wechat_connect_app_secret_configured": {}, "wechat_connect_enabled": {},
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

func registerSystemSettings(r *Registry) {
	// Settings & custom menu.
	r.MustRegister("system.settings.get", mapFilteredSettings(mainSettingsReadableKeys, false))
	r.MustRegister("system.settings.update", mapAck)
	for key, allowed := range subSourceReadableKeys {
		r.MustRegister("system.settings."+key+".get", mapFilteredSettings(allowed, key == "web_search"))
		r.MustRegister("system.settings."+key+".update", mapAck)
	}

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
