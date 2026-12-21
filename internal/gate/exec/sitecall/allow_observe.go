package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func registerObserveEndpoints(r *Registry) {
	// Risk control.
	r.MustRegister(Endpoint{
		ID:                "system.risk.config.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/risk-control/config",
		RedactResponseLog: true,
		MaxResponseBytes:  128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:           "system.risk.config.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/risk-control/config",
		AllowedBody: []string{
			"enabled", "sample_rate", "all_groups", "group_ids", "excluded_account_ids", "auto_ban_enabled",
			"ban_threshold", "engine", "mode", "base_url", "model", "api_key",
			"timeout_ms", "record_non_hits", "block_status", "block_message",
			"hit_retention_days", "non_hit_retention_days",
		},
		RedactResponseLog: true,
		MaxResponseBytes:  128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "system.risk.accounts.search",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/risk-control/accounts/search",
		AllowedQuery:     []string{"search", "all_groups", "group_ids", "limit"},
		MaxResponseBytes: 256 << 10,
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
		ID:                "system.risk.api_keys.test",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/risk-control/api-keys/test",
		AllowedBody:       []string{"engine", "api_keys", "base_url", "model", "timeout_ms", "prompt"},
		RedactResponseLog: true,
		MaxResponseBytes:  128 << 10,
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
		ID:                "system.prompt_audit.config.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/prompt-audit/config",
		RedactResponseLog: true,
		MaxResponseBytes:  256 << 10,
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
		RedactResponseLog: true,
		MaxResponseBytes:  256 << 10,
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
		ID:                "system.prompt_audit.events.delete_by_filter",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/prompt-audit/events/delete-by-filter",
		AllowedBody:       []string{"filter", "snapshot_max_id", "filter_hash", "confirmation_token", "confirm"},
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})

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
		ID:           "observe.ops.advanced.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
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

	// Dashboard user breakdown & aggregation backfill (no dashboard/realtime: official mock).
	r.MustRegister(Endpoint{
		ID:           "observe.dashboard.user_breakdown",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/dashboard/user-breakdown",
		AllowedQuery: []string{
			"start_date", "end_date", "timezone", "group_id", "model", "model_source",
			"endpoint", "endpoint_type", "user_id", "api_key_id", "account_id",
			"request_type", "stream", "native_compaction_v2", "billing_type", "sort_by", "limit",
		},
		MaxResponseBytes: 1 << 20,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.dashboard.aggregation.backfill",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPost,
		PathTemplate:     "/api/v1/admin/dashboard/aggregation/backfill",
		AllowedBody:      []string{"start", "end"},
		MaxResponseBytes: 32 << 10,
	})

	registerOpsExtendedEndpoints(r)
}
