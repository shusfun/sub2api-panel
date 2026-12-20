package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func init() {
	RegisterSystemObserve(DefaultRegistry())
}

// mainSettingsWritableKeys enumerates all writable fields in PUT /api/v1/admin/settings
// matching the panel settings catalog. Secret fields are write-only on mutation and
// never included in read response mappers.
var mainSettingsWritableKeys = []string{
	"account_quota_notify_emails",
	"account_quota_notify_enabled",
	"account_scheduling_thresholds",
	"affiliate_admin_recharge_enabled",
	"affiliate_enabled",
	"affiliate_rebate_duration_days",
	"affiliate_rebate_freeze_hours",
	"affiliate_rebate_per_invitee_cap",
	"affiliate_rebate_rate",
	"aliyun_captcha_access_key_id",
	"aliyun_captcha_access_key_secret",
	"aliyun_captcha_enabled",
	"aliyun_captcha_prefix",
	"aliyun_captcha_region",
	"aliyun_captcha_scene_id",
	"allow_ungrouped_key_scheduling",
	"allow_user_view_error_requests",
	"antigravity_user_agent_version",
	"api_base_url",
	"api_key_acl_trust_forwarded_ip",
	"audit_log_retention_days",
	"auth_source_default_dingtalk_balance",
	"auth_source_default_dingtalk_concurrency",
	"auth_source_default_dingtalk_grant_on_first_bind",
	"auth_source_default_dingtalk_grant_on_signup",
	"auth_source_default_dingtalk_platform_quotas",
	"auth_source_default_dingtalk_subscriptions",
	"auth_source_default_email_balance",
	"auth_source_default_email_concurrency",
	"auth_source_default_email_grant_on_first_bind",
	"auth_source_default_email_grant_on_signup",
	"auth_source_default_email_platform_quotas",
	"auth_source_default_email_subscriptions",
	"auth_source_default_github_balance",
	"auth_source_default_github_concurrency",
	"auth_source_default_github_grant_on_first_bind",
	"auth_source_default_github_grant_on_signup",
	"auth_source_default_github_platform_quotas",
	"auth_source_default_github_subscriptions",
	"auth_source_default_google_balance",
	"auth_source_default_google_concurrency",
	"auth_source_default_google_grant_on_first_bind",
	"auth_source_default_google_grant_on_signup",
	"auth_source_default_google_platform_quotas",
	"auth_source_default_google_subscriptions",
	"auth_source_default_linuxdo_balance",
	"auth_source_default_linuxdo_concurrency",
	"auth_source_default_linuxdo_grant_on_first_bind",
	"auth_source_default_linuxdo_grant_on_signup",
	"auth_source_default_linuxdo_platform_quotas",
	"auth_source_default_linuxdo_subscriptions",
	"auth_source_default_oidc_balance",
	"auth_source_default_oidc_concurrency",
	"auth_source_default_oidc_grant_on_first_bind",
	"auth_source_default_oidc_grant_on_signup",
	"auth_source_default_oidc_platform_quotas",
	"auth_source_default_oidc_subscriptions",
	"auth_source_default_wechat_balance",
	"auth_source_default_wechat_concurrency",
	"auth_source_default_wechat_grant_on_first_bind",
	"auth_source_default_wechat_grant_on_signup",
	"auth_source_default_wechat_platform_quotas",
	"auth_source_default_wechat_subscriptions",
	"available_channels_enabled",
	"backend_mode_enabled",
	"balance_low_notify_enabled",
	"balance_low_notify_recharge_url",
	"balance_low_notify_threshold",
	"channel_monitor_default_interval_seconds",
	"channel_monitor_enabled",
	"channel_monitor_hide_throughput",
	"channel_monitor_hide_user_ranking",
	"channel_monitor_mode",
	"channel_monitor_show_quota",
	"claude_code_client_version",
	"claude_code_version_auto_sync_enabled",
	"claude_oauth_system_prompt",
	"claude_oauth_system_prompt_blocks",
	"codex_cli_only_allow_app_server_clients",
	"codex_cli_only_blacklist",
	"codex_cli_only_engine_fingerprint_signals",
	"codex_cli_only_whitelist",
	"compact_home_enabled",
	"contact_info",
	"custom_endpoints",
	"custom_menu_items",
	"cyber_policy_user_allowlist",
	"cyber_session_block_enabled",
	"cyber_session_block_ttl_seconds",
	"default_balance",
	"default_concurrency",
	"default_platform_quotas",
	"default_subscriptions",
	"default_user_rpm_limit",
	"dingtalk_connect_bypass_registration",
	"dingtalk_connect_client_id",
	"dingtalk_connect_client_secret",
	"dingtalk_connect_corp_restriction_policy",
	"dingtalk_connect_enabled",
	"dingtalk_connect_internal_corp_id",
	"dingtalk_connect_redirect_url",
	"dingtalk_connect_sync_corp_email",
	"dingtalk_connect_sync_corp_email_attr_key",
	"dingtalk_connect_sync_corp_email_attr_name",
	"dingtalk_connect_sync_dept",
	"dingtalk_connect_sync_dept_attr_key",
	"dingtalk_connect_sync_dept_attr_name",
	"dingtalk_connect_sync_display_name",
	"dingtalk_connect_sync_display_name_attr_key",
	"dingtalk_connect_sync_display_name_attr_name",
	"doc_url",
	"email_verify_enabled",
	"enable_anthropic_cache_ttl_1h_injection",
	"enable_cch_signing",
	"enable_claude_oauth_system_prompt_injection",
	"enable_client_dateline_normalization",
	"enable_fingerprint_unification",
	"enable_identity_patch",
	"enable_metadata_passthrough",
	"enable_model_fallback",
	"fallback_model_anthropic",
	"fallback_model_antigravity",
	"fallback_model_gemini",
	"fallback_model_openai",
	"force_email_on_third_party_signup",
	"forwarded_client_ip_headers",
	"frontend_url",
	"github_oauth_client_id",
	"github_oauth_client_secret",
	"github_oauth_enabled",
	"github_oauth_frontend_redirect_url",
	"github_oauth_redirect_url",
	"google_oauth_client_id",
	"google_oauth_client_secret",
	"google_oauth_enabled",
	"google_oauth_frontend_redirect_url",
	"google_oauth_redirect_url",
	"grok_cross_client_model_map_enabled",
	"grok_default_base_url_mode",
	"grok_default_text_model",
	"hide_ccs_import_button",
	"home_content",
	"identity_patch_prompt",
	"invitation_code_enabled",
	"linuxdo_connect_client_id",
	"linuxdo_connect_client_secret",
	"linuxdo_connect_enabled",
	"linuxdo_connect_redirect_url",
	"login_agreement_documents",
	"login_agreement_enabled",
	"login_agreement_mode",
	"login_agreement_updated_at",
	"max_claude_code_version",
	"max_codex_version",
	"min_claude_code_version",
	"min_codex_version",
	"model_plaza_description",
	"model_plaza_enabled",
	"model_plaza_require_auth",
	"oidc_connect_allowed_signing_algs",
	"oidc_connect_authorize_url",
	"oidc_connect_client_id",
	"oidc_connect_client_secret",
	"oidc_connect_clock_skew_seconds",
	"oidc_connect_discovery_url",
	"oidc_connect_enabled",
	"oidc_connect_frontend_redirect_url",
	"oidc_connect_issuer_url",
	"oidc_connect_jwks_url",
	"oidc_connect_provider_name",
	"oidc_connect_redirect_url",
	"oidc_connect_require_email_verified",
	"oidc_connect_scopes",
	"oidc_connect_token_auth_method",
	"oidc_connect_token_url",
	"oidc_connect_use_pkce",
	"oidc_connect_userinfo_email_path",
	"oidc_connect_userinfo_id_path",
	"oidc_connect_userinfo_url",
	"oidc_connect_userinfo_username_path",
	"oidc_connect_validate_id_token",
	"openai_advanced_scheduler_enabled",
	"openai_advanced_scheduler_lb_top_k",
	"openai_advanced_scheduler_sticky_weighted_enabled",
	"openai_advanced_scheduler_subscription_priority_enabled",
	"openai_advanced_scheduler_weight_error_rate",
	"openai_advanced_scheduler_weight_load",
	"openai_advanced_scheduler_weight_previous_response",
	"openai_advanced_scheduler_weight_priority",
	"openai_advanced_scheduler_weight_queue",
	"openai_advanced_scheduler_weight_quota_headroom",
	"openai_advanced_scheduler_weight_reset",
	"openai_advanced_scheduler_weight_session_sticky",
	"openai_advanced_scheduler_weight_ttft",
	"openai_advanced_scheduler_weight_upstream_cost",
	"openai_codex_client_version",
	"openai_codex_user_agent",
	"openai_codex_version_auto_sync_enabled",
	"openai_fast_policy_settings",
	"openai_low_upstream_rate_priority_enabled",
	"openai_oauth_scheduling_rate_multiplier",
	"openai_ttft_mode",
	"ops_metrics_interval_seconds",
	"ops_monitoring_enabled",
	"ops_query_mode_default",
	"ops_realtime_monitoring_enabled",
	"passkey_enabled",
	"passkey_rp_id",
	"passkey_rp_origins",
	"password_reset_enabled",
	"payment_alipay_force_qrcode",
	"payment_alipay_mobile_precreate_deep_link",
	"payment_balance_disabled",
	"payment_balance_recharge_multiplier",
	"payment_cancel_rate_limit_enabled",
	"payment_cancel_rate_limit_max",
	"payment_cancel_rate_limit_unit",
	"payment_cancel_rate_limit_window",
	"payment_cancel_rate_limit_window_mode",
	"payment_daily_limit",
	"payment_enabled",
	"payment_enabled_types",
	"payment_help_image_url",
	"payment_help_text",
	"payment_load_balance_strategy",
	"payment_max_amount",
	"payment_max_pending_orders",
	"payment_min_amount",
	"payment_order_timeout_minutes",
	"payment_product_name_prefix",
	"payment_product_name_suffix",
	"payment_recharge_bonus_mode",
	"payment_recharge_bonus_notice",
	"payment_recharge_bonus_tiers",
	"payment_recharge_fee_rate",
	"payment_subscription_usd_to_cny_rate",
	"payment_visible_method_alipay_enabled",
	"payment_visible_method_alipay_source",
	"payment_visible_method_wxpay_enabled",
	"payment_visible_method_wxpay_source",
	"plugin_management_enabled",
	"promo_code_enabled",
	"purchase_subscription_enabled",
	"purchase_subscription_url",
	"registration_email_domain_quota_enabled",
	"registration_email_suffix_whitelist",
	"registration_enabled",
	"rewrite_message_cache_control",
	"risk_control_enabled",
	"session_binding_enabled",
	"site_logo",
	"site_name",
	"site_subtitle",
	"smtp_from_email",
	"smtp_from_name",
	"smtp_host",
	"smtp_password",
	"smtp_port",
	"smtp_use_tls",
	"smtp_username",
	"step_up_enabled",
	"subscription_enabled",
	"subscription_expiry_notify_enabled",
	"table_default_page_size",
	"table_page_size_options",
	"tencent_captcha_app_id",
	"tencent_captcha_app_secret_key",
	"tencent_captcha_cloud_secret_id",
	"tencent_captcha_cloud_secret_key",
	"tencent_captcha_enabled",
	"tencent_captcha_region",
	"totp_enabled",
	"turnstile_enabled",
	"turnstile_site_key",
	"turnstile_secret_key",
	"web_search_emulation_enabled",
	"wechat_connect_app_id",
	"wechat_connect_app_secret",
	"wechat_connect_enabled",
	"wechat_connect_frontend_redirect_url",
	"wechat_connect_mobile_app_id",
	"wechat_connect_mobile_app_secret",
	"wechat_connect_mobile_enabled",
	"wechat_connect_mode",
	"wechat_connect_mp_app_id",
	"wechat_connect_mp_app_secret",
	"wechat_connect_mp_enabled",
	"wechat_connect_open_app_id",
	"wechat_connect_open_app_secret",
	"wechat_connect_open_enabled",
	"wechat_connect_redirect_url",
	"wechat_connect_scopes",
}

// RegisterSystemObserve registers allowlisted official Sub2API endpoints used by
// internal/server/system and internal/server/observe over the Gate sitecall channel.
func RegisterSystemObserve(r *Registry) {
	if r == nil {
		return
	}
	registerSystemEndpoints(r)
	registerObserveEndpoints(r)
}

func registerSystemEndpoints(r *Registry) {
	// Main settings & custom menu.
	r.MustRegister(Endpoint{
		ID:               "system.settings.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/settings",
		MaxResponseBytes: 1 << 20,
	})
	r.MustRegister(Endpoint{
		ID:               "system.settings.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/settings",
		AllowedBody:      mainSettingsWritableKeys,
		MaxResponseBytes: 256 << 10,
	})

	// Sub-setting sources.
	subSources := []struct {
		key  string
		path string
		body []string
	}{
		{"blacklist", "/api/v1/admin/settings/registration-email-blacklist", []string{"emails"}},
		{"console_limit", "/api/v1/admin/settings/panel-rate-limit", []string{"enabled", "user_rpm", "heavy_rpm", "public_ip_rpm", "exempt_admin"}},
		{"overload", "/api/v1/admin/settings/overload-cooldown", []string{"enabled", "cooldown_minutes"}},
		{"cooldown_429", "/api/v1/admin/settings/rate-limit-429-cooldown", []string{"enabled", "cooldown_seconds"}},
		{"images_cooldown", "/api/v1/admin/settings/openai-images-oauth-unavailable-cooldown", []string{"cooldown_minutes"}},
		{"stream_timeout", "/api/v1/admin/settings/stream-timeout", []string{"enabled", "action", "temp_unsched_minutes", "threshold_count", "threshold_window_minutes"}},
		{"rectifier", "/api/v1/admin/settings/rectifier", []string{"enabled", "thinking_signature_enabled", "thinking_budget_enabled", "apikey_signature_enabled", "apikey_signature_patterns"}},
		{"beta", "/api/v1/admin/settings/beta-policy", []string{"rules"}},
		{"web_search", "/api/v1/admin/settings/web-search-emulation", []string{"enabled", "providers"}},
	}
	for _, src := range subSources {
		r.MustRegister(Endpoint{
			ID:               "system.settings." + src.key + ".get",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     src.path,
			MaxResponseBytes: 512 << 10,
		})
		r.MustRegister(Endpoint{
			ID:               "system.settings." + src.key + ".update",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPut,
			PathTemplate:     src.path,
			AllowedBody:      src.body,
			MaxResponseBytes: 256 << 10,
		})
	}

	// Mail probe & templates.
	mailBody := []string{"email", "smtp_host", "smtp_port", "smtp_username", "smtp_password", "smtp_from_email", "smtp_from_name", "smtp_use_tls"}
	r.MustRegister(Endpoint{
		ID:               "system.mail.test_smtp",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/test-smtp",
		AllowedBody:      mailBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.mail.send_test",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/send-test-email",
		AllowedBody:      mailBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.mail.templates.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/settings/email-templates",
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.mail.templates.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/settings/email-templates/:event/:locale",
		PathParams:       map[string]ParamRule{"event": ParamSlug, "locale": ParamLocale},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.mail.templates.save",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/settings/email-templates/:event/:locale",
		PathParams:       map[string]ParamRule{"event": ParamSlug, "locale": ParamLocale},
		AllowedBody:      []string{"subject", "html"},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.mail.templates.preview",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/email-template-preview",
		AllowedBody:      []string{"event", "locale", "subject", "html"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.mail.templates.restore",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/email-templates/:event/:locale/restore-official",
		PathParams:       map[string]ParamRule{"event": ParamSlug, "locale": ParamLocale},
		MaxResponseBytes: 64 << 10,
	})

	// Legacy admin key & official system lifecycle.
	r.MustRegister(Endpoint{
		ID:               "system.admin_key.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/settings/admin-api-key",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.admin_key.rotate",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/admin-api-key/regenerate",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.admin_key.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/settings/admin-api-key",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.check_updates",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/system/check-updates",
		MaxResponseBytes: 32 << 10,
	})
	for _, action := range []string{"update", "rollback", "restart"} {
		r.MustRegister(Endpoint{
			ID:               "system.action." + action,
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/system/" + action,
			MaxResponseBytes: 32 << 10,
		})
	}

	// Scoped admin access keys.
	accessKeyBody := []string{"name", "description", "enabled", "expires_at", "allowed_ips", "policy", "confirm_full_access"}
	r.MustRegister(Endpoint{
		ID:               "system.access_keys.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/settings/admin-api-keys",
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.access_keys.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/admin-api-keys",
		AllowedBody:      accessKeyBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.access_keys.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/settings/admin-api-keys/:id",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		AllowedBody:      accessKeyBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.access_keys.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/settings/admin-api-keys/:id",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.access_keys.rotate",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/settings/admin-api-keys/:id/rotate",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.access_keys.delete_record",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/settings/admin-api-keys/:id/record",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		MaxResponseBytes: 32 << 10,
	})

	// Compliance.
	r.MustRegister(Endpoint{
		ID:               "system.compliance.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/compliance",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.compliance.accept",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/compliance/accept",
		AllowedBody:      []string{"phrase", "language"},
		MaxResponseBytes: 32 << 10,
	})

	// Backups & image storage.
	r.MustRegister(Endpoint{
		ID:               "system.backups.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/backups",
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/backups",
		AllowedBody:      []string{"expire_days"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/backups/:id",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		AllowedQuery:     []string{"delete_archived"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.download_url",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/backups/:id/download-url",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.restore",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/backups/:id/restore",
		PathParams:       map[string]ParamRule{"id": ParamSlug},
		AllowedBody:      []string{"password"},
		MaxResponseBytes: 32 << 10,
	})
	s3Body := []string{"endpoint", "region", "bucket", "access_key_id", "secret_access_key", "prefix", "force_path_style"}
	r.MustRegister(Endpoint{
		ID:               "system.backups.s3.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/backups/s3-config",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.s3.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/backups/s3-config",
		AllowedBody:      s3Body,
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.s3.test",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/backups/s3-config/test",
		AllowedBody:      s3Body,
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.schedule.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/backups/schedule",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.schedule.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/backups/schedule",
		AllowedBody:      []string{"enabled", "cron_expr", "retain_days", "retain_count", "monthly_archive"},
		MaxResponseBytes: 32 << 10,
	})
	imgStorageBody := []string{
		"enabled", "reuse_backup_s3", "bucket", "prefix", "public_base_url",
		"presign_expiry_hours", "max_download_bytes", "endpoint", "region",
		"access_key_id", "secret_access_key", "force_path_style",
	}
	r.MustRegister(Endpoint{
		ID:               "system.backups.image_storage.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/backups/image-storage",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.image_storage.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/backups/image-storage",
		AllowedBody:      imgStorageBody,
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.backups.image_storage.test",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/backups/image-storage/test",
		AllowedBody:      imgStorageBody,
		MaxResponseBytes: 32 << 10,
	})

	// Announcements & promo codes.
	announcementBody := []string{"title", "content", "status", "notify_mode", "targeting", "starts_at", "ends_at"}
	r.MustRegister(Endpoint{
		ID:               "system.announcements.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/announcements",
		AllowedQuery:     []string{"page", "page_size", "status", "search"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.announcements.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/announcements/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.announcements.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/announcements",
		AllowedBody:      announcementBody,
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.announcements.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/announcements/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedBody:      announcementBody,
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.announcements.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/announcements/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.announcements.read_status",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/announcements/:id/read-status",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedQuery:     []string{"page", "page_size", "search"},
		MaxResponseBytes: 256 << 10,
	})
	promoBody := []string{"code", "bonus_amount", "max_uses", "status", "expires_at", "notes"}
	r.MustRegister(Endpoint{
		ID:               "system.promo_codes.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/promo-codes",
		AllowedQuery:     []string{"page", "page_size", "status", "search"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.promo_codes.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/promo-codes",
		AllowedBody:      promoBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.promo_codes.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/promo-codes/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedBody:      promoBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.promo_codes.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/promo-codes/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.promo_codes.usages",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/promo-codes/:id/usages",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedQuery:     []string{"page", "page_size"},
		MaxResponseBytes: 256 << 10,
	})

	// Risk control.
	r.MustRegister(Endpoint{
		ID:               "system.risk.config.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/risk-control/config",
		MaxResponseBytes: 128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:     "system.risk.config.update",
		Kind:   fleetproto.CommandSiteMutate,
		Method: http.MethodPut,
		PathTemplate: "/api/v1/admin/risk-control/config",
		AllowedBody: []string{
			"enabled", "sample_rate", "all_groups", "group_ids", "auto_ban_enabled",
			"ban_threshold", "engine", "mode", "base_url", "model", "api_key",
			"timeout_ms", "record_non_hits", "block_status", "block_message",
			"hit_retention_days", "non_hit_retention_days",
		},
		MaxResponseBytes: 128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.logs.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/risk-control/logs",
		AllowedQuery:     []string{"page", "page_size", "search", "group_id", "result"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.user_unban",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/risk-control/users/:id/unban",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.status.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/risk-control/status",
		MaxResponseBytes: 128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.api_keys.test",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/risk-control/api-keys/test",
		AllowedBody:      []string{"engine", "api_keys", "base_url", "model", "timeout_ms", "prompt"},
		MaxResponseBytes: 128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.hashes.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/risk-control/hashes",
		AllowedBody:      []string{"input_hash"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.hashes.clear",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/risk-control/hashes/all",
		MaxResponseBytes: 32 << 10,
	})

	// Prompt audit.
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.config.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/prompt-audit/config",
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:           "system.prompt_audit.config.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/prompt-audit/config",
		AllowedBody: []string{
			"expected_config_version", "enabled", "blocking_enabled", "blocking_latest_turn_only",
			"store_pass_events", "strategy", "worker_count", "queue_capacity",
			"scanners", "all_groups", "group_ids", "endpoints",
		},
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.endpoints.probe",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/prompt-audit/endpoints/probe",
		AllowedBody:      []string{"endpoint"},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.runtime.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/prompt-audit/runtime",
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.events.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/prompt-audit/events",
		AllowedQuery:     []string{"page", "page_size", "decision", "risk_level", "endpoint", "group_id", "user_id", "api_key_id", "request_id", "prompt_hash", "keyword", "start_at", "end_at"},
		MaxResponseBytes: 1 << 20,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.events.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/prompt-audit/events/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.events.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/prompt-audit/events/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.events.batch_delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/prompt-audit/events/batch-delete",
		AllowedBody:      []string{"ids"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.events.delete_preview",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/prompt-audit/events/delete-preview",
		AllowedBody:      []string{"decision", "risk_level", "endpoint", "group_id", "user_id", "api_key_id", "request_id", "prompt_hash", "keyword", "start_at", "end_at"},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.prompt_audit.events.delete_by_filter",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/prompt-audit/events/delete-by-filter",
		AllowedBody:      []string{"filter", "snapshot_max_id", "filter_hash", "confirmation_token", "confirm"},
		MaxResponseBytes: 32 << 10,
	})
}

func registerObserveEndpoints(r *Registry) {
	// Usage cleanup tasks.
	r.MustRegister(Endpoint{
		ID:               "observe.usage.cleanup.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/usage/cleanup-tasks",
		AllowedQuery:     []string{"page", "page_size"},
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.usage.cleanup.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/usage/cleanup-tasks",
		AllowedBody:      []string{"start_date", "end_date", "user_id", "api_key_id", "account_id", "group_id", "model", "stream", "billing_type", "timezone"},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.usage.cleanup.cancel",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/usage/cleanup-tasks/:id/cancel",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 32 << 10,
	})

	// Ops requests & error logs.
	r.MustRegister(Endpoint{
		ID:               "observe.ops.requests.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/requests",
		AllowedQuery:     []string{"page", "page_size", "time_range", "kind", "platform", "group_id", "user_id", "api_key_id", "account_id", "model", "request_id", "q", "sort"},
		MaxResponseBytes: 1 << 20,
	})
	errQuery := []string{"page", "page_size", "time_range", "platform", "group_id", "account_id", "user_id", "api_key_id", "model", "phase", "category", "error_owner", "resolved", "view", "q", "status_codes", "sort_by", "sort_order"}
	r.MustRegister(Endpoint{
		ID:               "observe.ops.request_errors.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/request-errors",
		AllowedQuery:     errQuery,
		MaxResponseBytes: 1 << 20,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.request_errors.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/request-errors/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.request_errors.upstream",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/request-errors/:id/upstream-errors",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedQuery:     []string{"page", "page_size"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.request_errors.resolve",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/request-errors/:id/resolve",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedBody:      []string{"resolved"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.upstream_errors.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/upstream-errors",
		AllowedQuery:     errQuery,
		MaxResponseBytes: 1 << 20,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.upstream_errors.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/upstream-errors/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.upstream_errors.resolve",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/upstream-errors/:id/resolve",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedBody:      []string{"resolved"},
		MaxResponseBytes: 32 << 10,
	})

	// Ops alert rules, events, silences & settings.
	alertRuleBody := []string{"name", "description", "enabled", "metric_type", "operator", "threshold", "window_minutes", "sustained_minutes", "severity", "cooldown_minutes", "notify_email", "filters"}
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_rules.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/alert-rules",
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_rules.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/ops/alert-rules",
		AllowedBody:      alertRuleBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_rules.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/alert-rules/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedBody:      alertRuleBody,
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_rules.delete",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodDelete,
		PathTemplate:     "/api/v1/admin/ops/alert-rules/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_events.list",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/alert-events",
		AllowedQuery:     []string{"status", "severity", "time_range", "platform", "group_id", "limit"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_events.status",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/alert-events/:id/status",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		AllowedBody:      []string{"status"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_silences.create",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/ops/alert-silences",
		AllowedBody:      []string{"rule_id", "platform", "group_id", "until", "reason"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.thresholds.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/settings/metric-thresholds",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.thresholds.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/settings/metric-thresholds",
		AllowedBody:      []string{"sla_percent_min", "ttft_p99_ms_max", "request_error_rate_percent_max", "upstream_error_rate_percent_max"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.email.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/email-notification/config",
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.email.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/email-notification/config",
		AllowedBody:      []string{"alert", "report"},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.logging.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/runtime/logging",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.logging.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/runtime/logging",
		AllowedBody:      []string{"level", "persist_access_logs", "enable_sampling", "sampling_initial", "sampling_thereafter", "caller", "stacktrace_level", "retention_days", "request_retention_days"},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.logging.reset",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/ops/runtime/logging/reset",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.advanced.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/advanced-settings",
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:     "observe.ops.advanced.update",
		Kind:   fleetproto.CommandSiteMutate,
		Method: http.MethodPut,
		PathTemplate: "/api/v1/admin/ops/advanced-settings",
		AllowedBody: []string{
			"data_retention", "aggregation", "openai_account_quota_auto_pause",
			"ignore_count_tokens_errors", "ignore_context_canceled", "ignore_no_available_accounts",
			"ignore_invalid_api_key_errors", "ignore_insufficient_balance_errors",
			"display_openai_token_stats", "display_alert_events",
			"auto_refresh_enabled", "auto_refresh_interval_seconds",
		},
		MaxResponseBytes: 64 << 10,
	})
}
