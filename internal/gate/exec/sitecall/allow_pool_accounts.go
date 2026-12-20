package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func init() {
	RegisterPool(DefaultRegistry())
}

// RegisterPool registers all allowlisted official Sub2API endpoints required by
// the multi-site pool (accounts, groups, composite routes, channels, monitors,
// proxies, error passthrough rules, and TLS fingerprint profiles) handlers.
func RegisterPool(r *Registry) {
	if r == nil {
		return
	}
	idParam := map[string]ParamRule{"id": ParamDigits}
	planParam := map[string]ParamRule{"plan": ParamDigits}

	accountWriteBody := []string{
		"name", "notes", "platform", "type", "credentials", "extra",
		"proxy_id", "concurrency", "priority", "rate_multiplier",
		"status", "schedulable", "group_ids", "expires_at",
		"auto_pause_on_expired", "confirm_mixed_channel_risk",
	}
	oauthStartBody := []string{
		"proxy_id", "project_id", "oauth_type", "tier_id", "redirect_uri",
	}
	crsSyncBody := []string{
		"base_url", "username", "password", "sync_proxies", "selected_account_ids",
	}

	endpoints := []Endpoint{
		// --- Accounts ---
		{
			ID:               "pool.accounts.list",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts",
			AllowedQuery:     []string{"page", "page_size", "search", "platform", "type", "status", "group", "sort_by", "sort_order"},
			MaxResponseBytes: 1 << 20,
		},
		{
			ID:               "pool.account.get",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts/:id",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.create",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts",
			AllowedBody:      accountWriteBody,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.update",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPut,
			PathTemplate:     "/api/v1/admin/accounts/:id",
			PathParams:       idParam,
			AllowedBody:      accountWriteBody,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.delete",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodDelete,
			PathTemplate:     "/api/v1/admin/accounts/:id",
			PathParams:       idParam,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.account.duplicate",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/duplicate",
			PathParams:       idParam,
			AllowedBody:      []string{"operation_id"},
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.check_mixed",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/check-mixed-channel",
			AllowedBody:      []string{"platform", "group_ids", "account_id"},
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.account.schedule",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/schedulable",
			PathParams:       idParam,
			AllowedBody:      []string{"schedulable"},
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.account.recover",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/recover-state",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.clear_error",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/clear-error",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.clear_rate_limit",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/clear-rate-limit",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.reset_quota",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/reset-quota",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.refresh",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/refresh",
			PathParams:       idParam,
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.account.clear_temp_unsched",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodDelete,
			PathTemplate:     "/api/v1/admin/accounts/:id/temp-unschedulable",
			PathParams:       idParam,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.account.usage",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts/:id/usage",
			PathParams:       idParam,
			AllowedQuery:     []string{"source"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.usage_batch",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/usage/batch",
			AllowedBody:      []string{"account_ids", "force"},
			MaxResponseBytes: 1 << 20,
		},
		{
			ID:               "pool.account.today_stats_batch",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/today-stats/batch",
			AllowedBody:      []string{"account_ids"},
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.stats",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts/:id/stats",
			PathParams:       idParam,
			AllowedQuery:     []string{"days"},
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.account.models",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts/:id/models",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.models_sync",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/models/sync-upstream",
			PathParams:       idParam,
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.balance",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/cn-providers/accounts/:id/balance",
			PathParams:       idParam,
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.revert_proxy",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/revert-proxy-fallback",
			PathParams:       idParam,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.account.privacy",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/set-privacy",
			PathParams:       idParam,
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.shadow",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/:id/shadow",
			PathParams:       idParam,
			AllowedBody:      []string{"name", "priority", "concurrency", "group_ids"},
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.account.bulk_update",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/bulk-update",
			AllowedBody:      []string{"account_ids", "group_ids", "group_mode", "proxy_id", "concurrency", "priority", "rate_multiplier", "schedulable", "status", "confirm_mixed_channel_risk"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.batch_delete",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/batch-delete",
			AllowedBody:      []string{"account_ids", "ids"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.batch_clear_error",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/batch-clear-error",
			AllowedBody:      []string{"account_ids", "ids"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.batch_refresh",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/batch-refresh",
			AllowedBody:      []string{"account_ids", "ids"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.account.data_export",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts/data",
			AllowedQuery:     []string{"include_proxies", "ids"},
			MaxResponseBytes: 1 << 20,
		},
		{
			ID:               "pool.account.data_import",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/data",
			AllowedBody:      []string{"data", "skip_default_group_bind"},
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.account.sync_crs_preview",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/sync/crs/preview",
			AllowedBody:      crsSyncBody,
			MaxResponseBytes: 1 << 20,
		},
		{
			ID:               "pool.account.sync_crs",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/sync/crs",
			AllowedBody:      crsSyncBody,
			MaxResponseBytes: 1 << 20,
		},
		{
			ID:               "pool.account.import_codex_session",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/import/codex-session",
			AllowedBody:      []string{"contents", "update_existing", "name", "notes", "proxy_id", "group_ids", "concurrency", "priority", "rate_multiplier"},
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.account.create_codex_pat",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/openai/create-from-codex-pat",
			AllowedBody:      []string{"access_token", "name", "proxy_id", "group_ids"},
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.account.import_grok_sso",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/grok/sso-to-oauth",
			AllowedBody:      []string{"sso_tokens", "name", "proxy_id", "group_ids"},
			MaxResponseBytes: 512 << 10,
		},
		{
			ID:               "pool.ops.concurrency",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/ops/concurrency",
			MaxResponseBytes: 512 << 10,
		},

		// --- Scheduled test plans ---
		{
			ID:               "pool.account.test_plans.list",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/accounts/:id/scheduled-test-plans",
			PathParams:       idParam,
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.test_plans.create",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/scheduled-test-plans",
			AllowedBody:      []string{"account_id", "model_id", "cron_expression", "enabled", "max_results", "auto_recover"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.test_plans.results",
			Kind:             fleetproto.CommandSiteQuery,
			Method:           http.MethodGet,
			PathTemplate:     "/api/v1/admin/scheduled-test-plans/:plan/results",
			PathParams:       planParam,
			AllowedQuery:     []string{"limit"},
			MaxResponseBytes: 256 << 10,
		},
		{
			ID:               "pool.test_plans.update",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPut,
			PathTemplate:     "/api/v1/admin/scheduled-test-plans/:plan",
			PathParams:       planParam,
			AllowedBody:      []string{"model_id", "cron_expression", "enabled", "max_results", "auto_recover"},
			MaxResponseBytes: 128 << 10,
		},
		{
			ID:               "pool.test_plans.delete",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodDelete,
			PathTemplate:     "/api/v1/admin/scheduled-test-plans/:plan",
			PathParams:       planParam,
			MaxResponseBytes: 64 << 10,
		},

		// --- OAuth auth URL generation (token exchange must run locally inside Gate) ---
		{
			ID:               "pool.oauth.start.openai",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/openai/generate-auth-url",
			AllowedBody:      oauthStartBody,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.oauth.start.anthropic",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/generate-auth-url",
			AllowedBody:      oauthStartBody,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.oauth.start.anthropic_setup",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/accounts/generate-setup-token-url",
			AllowedBody:      oauthStartBody,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.oauth.start.gemini",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/gemini/oauth/auth-url",
			AllowedBody:      oauthStartBody,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.oauth.start.antigravity",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/antigravity/oauth/auth-url",
			AllowedBody:      oauthStartBody,
			MaxResponseBytes: 64 << 10,
		},
		{
			ID:               "pool.oauth.start.grok",
			Kind:             fleetproto.CommandSiteMutate,
			Method:           http.MethodPost,
			PathTemplate:     "/api/v1/admin/grok/oauth/auth-url",
			AllowedBody:      oauthStartBody,
			MaxResponseBytes: 64 << 10,
		},
	}

	for _, ep := range endpoints {
		r.MustRegister(ep)
	}
	registerPoolInfra(r)
}
