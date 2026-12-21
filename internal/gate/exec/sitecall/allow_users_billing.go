package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func init() {
	RegisterUsersBilling(DefaultRegistry())
}

// RegisterUsersBilling registers allowlisted official Sub2API endpoints for
// user management, API keys, attributes, platform quotas, subscriptions,
// affiliates, payment orders, and admin redeem-code operations.
// Note: /api/v1/admin/redeem-codes/stats is intentionally omitted because the
// official endpoint returns an all-zero placeholder.
func RegisterUsersBilling(r *Registry) {
	if r == nil {
		return
	}

	// Users & groups
	r.MustRegister(Endpoint{
		ID:                "users.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/users",
		AllowedQuery:      []string{"page", "page_size", "search", "status", "role", "group_name", "api_key_group_id", "sort_by", "sort_order"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "users.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/users/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "users.create",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/users",
		AllowedBody:       []string{"email", "password", "username", "notes", "role", "balance_micros", "concurrency", "rpm_limit", "allowed_groups"},
		RedactResponseLog: true,
		TransformBody:     transformUsersCreateBody,
	})
	r.MustRegister(Endpoint{
		ID:                "users.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/users/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedBody:       []string{"username", "password", "notes", "role", "status", "restrict_public_groups", "concurrency", "rpm_limit", "allowed_groups"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:           "users.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:            "users.balance.adjust",
		Kind:          fleetproto.CommandSiteMutate,
		Method:        http.MethodPost,
		PathTemplate:  "/api/v1/admin/users/:id/balance",
		PathParams:    map[string]ParamRule{"id": ParamDigits},
		AllowedBody:   []string{"balance_micros", "operation", "notes"},
		TransformBody: transformUsersBalanceAdjustBody,
	})
	r.MustRegister(Endpoint{
		ID:           "users.balance.history",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id/balance-history",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedQuery: []string{"page", "page_size", "type"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.replace_group",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users/:id/replace-group",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"old_group_id", "new_group_id"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.batch_limits",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users/batch-limits",
		AllowedBody:  []string{"user_ids", "concurrency", "rpm_limit"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.batch_disable",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users/batch-disable",
		AllowedBody:  []string{"user_ids"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.batch_enable",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users/batch-enable",
		AllowedBody:  []string{"user_ids"},
	})
	r.MustRegister(Endpoint{
		ID:                "users.keys.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/users/:id/api-keys",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedQuery:      []string{"page", "page_size"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "api_keys.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/api-keys/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedBody:       []string{"group_id", "status", "quota_micros", "reset_usage", "rate_multiplier", "allowed_groups", "ip_whitelist", "ip_blacklist"},
		RedactResponseLog: true,
		TransformBody:     transformAPIKeyUpdateBody,
	})
	r.MustRegister(Endpoint{
		ID:                "api_keys.delete",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodDelete,
		PathTemplate:      "/api/v1/admin/api-keys/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:           "groups.all",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/groups/all",
		AllowedQuery: []string{"include_inactive"},
	})
	r.MustRegister(Endpoint{
		ID:           "groups.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/groups/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})

	// User attributes & platform quotas
	r.MustRegister(Endpoint{
		ID:           "user_attrs.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/user-attributes",
		AllowedQuery: []string{"enabled"},
	})
	r.MustRegister(Endpoint{
		ID:                "user_attrs.create",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/user-attributes",
		AllowedBody:       []string{"key", "label", "name", "type", "description", "required", "enabled", "options"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "user_attrs.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/user-attributes/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedBody:       []string{"key", "label", "name", "type", "description", "required", "enabled", "options"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:           "user_attrs.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/user-attributes/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "user_attrs.reorder",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/user-attributes/reorder",
		AllowedBody:  []string{"ids"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.attrs.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id/attributes",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "users.attrs.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/users/:id/attributes",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"values"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.quotas.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id/platform-quotas",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:            "users.quotas.update",
		Kind:          fleetproto.CommandSiteMutate,
		Method:        http.MethodPut,
		PathTemplate:  "/api/v1/admin/users/:id/platform-quotas",
		PathParams:    map[string]ParamRule{"id": ParamDigits},
		AllowedBody:   []string{"quotas"},
		TransformBody: transformPlatformQuotasBody,
	})
	r.MustRegister(Endpoint{
		ID:           "users.quotas.reset",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users/:id/platform-quotas/reset",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"platform", "window"},
	})

	// Subscriptions
	r.MustRegister(Endpoint{
		ID:           "subscriptions.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/subscriptions",
		AllowedQuery: []string{"page", "page_size", "search", "status", "user_id", "group_id", "platform", "sort_by", "sort_order"},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.assign",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/assign",
		AllowedBody:  []string{"user_id", "group_id", "validity_days", "notes"},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.bulk_assign",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/bulk-assign",
		AllowedBody:  []string{"user_ids", "group_id", "validity_days", "notes"},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.bulk_action",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/bulk-action",
		AllowedBody:  []string{"subscription_ids", "action", "days", "daily", "weekly", "monthly"},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.extend",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/:id/extend",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"days"},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.reset_quota",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/:id/reset-quota",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.revoke",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/:id/revoke",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.restore",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/subscriptions/:id/restore",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/subscriptions/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "subscriptions.progress",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/subscriptions/:id/progress",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "users.rpm_status",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id/rpm-status",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:                "users.auth_identities.bind",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/users/:id/auth-identities",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedBody:       []string{"provider_type", "provider_key", "provider_subject", "issuer", "metadata", "channel"},
		RedactResponseLog: true,
	})

	// Affiliates
	r.MustRegister(Endpoint{
		ID:           "affiliates.invites",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/affiliates/invites",
		AllowedQuery: []string{"page", "page_size", "search", "sort_by", "sort_order", "start_at", "end_at", "timezone"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.rebates",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/affiliates/rebates",
		AllowedQuery: []string{"page", "page_size", "search", "sort_by", "sort_order", "start_at", "end_at", "timezone"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.transfers",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/affiliates/transfers",
		AllowedQuery: []string{"page", "page_size", "search", "sort_by", "sort_order", "start_at", "end_at", "timezone"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.users",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/affiliates/users",
		AllowedQuery: []string{"page", "page_size", "search", "sort_by", "sort_order", "start_at", "end_at", "timezone"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.lookup",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/affiliates/users/lookup",
		AllowedQuery: []string{"q"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.batch_rate",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/affiliates/users/batch-rate",
		AllowedBody:  []string{"user_ids", "aff_rebate_rate_percent", "clear"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.overview",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/affiliates/users/:id/overview",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:            "affiliates.withdraw",
		Kind:          fleetproto.CommandSiteMutate,
		Method:        http.MethodPost,
		PathTemplate:  "/api/v1/admin/affiliates/users/:id/withdraw",
		PathParams:    map[string]ParamRule{"id": ParamDigits},
		AllowedBody:   []string{"amount_micros"},
		TransformBody: transformAmountRequiredBody,
	})
	r.MustRegister(Endpoint{
		ID:                "affiliates.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/affiliates/users/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedBody:       []string{"aff_code", "aff_rebate_rate_percent", "clear_rebate_rate"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.clear",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/affiliates/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})

	// Payment orders
	r.MustRegister(Endpoint{
		ID:           "payment.orders.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/payment/orders",
		AllowedQuery: []string{"page", "page_size", "status", "order_type", "payment_type", "user_id", "keyword"},
	})
	r.MustRegister(Endpoint{
		ID:           "payment.orders.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/payment/orders/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "payment.orders.cancel",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/payment/orders/:id/cancel",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "payment.orders.retry",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/payment/orders/:id/retry",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:            "payment.orders.refund",
		Kind:          fleetproto.CommandSiteMutate,
		Method:        http.MethodPost,
		PathTemplate:  "/api/v1/admin/payment/orders/:id/refund",
		PathParams:    map[string]ParamRule{"id": ParamDigits},
		AllowedBody:   []string{"amount_micros", "reason", "deduct_balance", "force"},
		TransformBody: transformAmountRequiredBody,
	})
	r.MustRegister(Endpoint{
		ID:           "payment.orders.refund_query",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/payment/orders/:id/refund/query",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "payment.dashboard",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/payment/dashboard",
		AllowedQuery: []string{"days"},
	})
	r.MustRegister(Endpoint{
		ID:           "payment.config.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/payment/config",
	})
	r.MustRegister(Endpoint{
		ID:           "payment.config.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/payment/config",
		AllowedBody: []string{
			"enabled", "min_amount_micros", "max_amount_micros", "daily_limit_micros",
			"order_timeout_minutes", "max_pending_orders", "enabled_payment_types",
			"balance_disabled", "balance_recharge_multiplier",
			"subscription_usd_to_cny_rate", "recharge_fee_rate", "recharge_bonus_tiers", "recharge_bonus_mode", "recharge_bonus_notice",
			"load_balance_strategy", "product_name_prefix", "product_name_suffix",
			"help_image_url", "help_text",
			"cancel_rate_limit_enabled", "cancel_rate_limit_max",
			"cancel_rate_limit_window", "cancel_rate_limit_unit",
			"cancel_rate_limit_window_mode",
			"alipay_force_qrcode", "alipay_mobile_precreate_deep_link",
			"payment_visible_method_alipay_source", "payment_visible_method_wxpay_source",
			"payment_visible_method_alipay_enabled", "payment_visible_method_wxpay_enabled",
		},
		TransformBody: transformPaymentConfigBody,
	})
	r.MustRegister(Endpoint{
		ID:           "payment.plans.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/payment/plans",
	})
	paymentPlanBody := []string{
		"group_id", "name", "description", "price_micros", "original_price_micros",
		"validity_days", "validity_unit", "features",
		"product_name", "for_sale", "sort_order",
	}
	r.MustRegister(Endpoint{
		ID:            "payment.plans.create",
		Kind:          fleetproto.CommandSiteMutate,
		Method:        http.MethodPost,
		PathTemplate:  "/api/v1/admin/payment/plans",
		AllowedBody:   paymentPlanBody,
		TransformBody: transformPaymentPlanCreateBody,
	})
	r.MustRegister(Endpoint{
		ID:            "payment.plans.update",
		Kind:          fleetproto.CommandSiteMutate,
		Method:        http.MethodPut,
		PathTemplate:  "/api/v1/admin/payment/plans/:id",
		PathParams:    map[string]ParamRule{"id": ParamDigits},
		AllowedBody:   paymentPlanBody,
		TransformBody: transformPaymentPlanUpdateBody,
	})
	r.MustRegister(Endpoint{
		ID:           "payment.plans.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/payment/plans/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:                "payment.providers.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/payment/providers",
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "payment.providers.create",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/payment/providers",
		AllowedBody:       []string{"provider_key", "name", "config", "supported_types", "enabled", "payment_mode", "sort_order", "limits", "refund_enabled", "allow_user_refund"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "payment.providers.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/payment/providers/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		AllowedBody:       []string{"name", "config", "supported_types", "enabled", "payment_mode", "sort_order", "limits", "refund_enabled", "allow_user_refund"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "payment.providers.delete",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodDelete,
		PathTemplate:      "/api/v1/admin/payment/providers/:id",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		RedactResponseLog: true,
	})

	// Admin redeem codes (no redeem.stats: official stats endpoint is an all-zero mock)
	r.MustRegister(Endpoint{
		ID:                "redeem.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/redeem-codes",
		AllowedQuery:      []string{"page", "page_size", "type", "status", "search", "sort_by", "sort_order"},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:                "redeem.generate",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/redeem-codes/generate",
		AllowedBody:       []string{"count", "type", "value_micros", "quantity", "group_id", "validity_days", "expires_in_days", "expires_at"},
		RedactResponseLog: true,
		TransformBody:     transformRedeemWriteBody,
	})
	r.MustRegister(Endpoint{
		ID:                "redeem.create_and_redeem",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/redeem-codes/create-and-redeem",
		AllowedBody:       []string{"code", "user_id", "type", "value_micros", "quantity", "notes", "group_id", "validity_days"},
		RedactResponseLog: true,
		TransformBody:     transformRedeemWriteBody,
	})
	r.MustRegister(Endpoint{
		ID:                "redeem.expire",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/redeem-codes/:id/expire",
		PathParams:        map[string]ParamRule{"id": ParamDigits},
		RedactResponseLog: true,
	})
	r.MustRegister(Endpoint{
		ID:           "redeem.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/redeem-codes/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "redeem.batch_delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/redeem-codes/batch-delete",
		AllowedBody:  []string{"ids"},
	})
	r.MustRegister(Endpoint{
		ID:           "redeem.batch_update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/redeem-codes/batch-update",
		AllowedBody:  []string{"ids", "fields"},
	})
}
