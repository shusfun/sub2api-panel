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
		ID:           "users.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users",
		AllowedQuery: []string{"page", "page_size", "search", "status", "role", "group_name", "api_key_group_id", "sort_by", "sort_order"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.get",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "users.create",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users",
		AllowedBody:  []string{"email", "password", "username", "notes", "role", "balance", "concurrency", "rpm_limit", "allowed_groups"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"username", "password", "notes", "role", "status", "restrict_public_groups", "concurrency", "rpm_limit", "allowed_groups"},
	})
	r.MustRegister(Endpoint{
		ID:           "users.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})
	r.MustRegister(Endpoint{
		ID:           "users.balance.adjust",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/users/:id/balance",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"balance", "operation", "notes"},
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
		ID:           "users.keys.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/users/:id/api-keys",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedQuery: []string{"page", "page_size"},
	})
	r.MustRegister(Endpoint{
		ID:           "api_keys.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/api-keys/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"group_id", "status", "quota", "reset_usage", "rate_multiplier", "allowed_groups", "ip_whitelist", "ip_blacklist"},
	})
	r.MustRegister(Endpoint{
		ID:           "api_keys.delete",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodDelete,
		PathTemplate: "/api/v1/admin/api-keys/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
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
		ID:           "user_attrs.create",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/user-attributes",
		AllowedBody:  []string{"key", "label", "name", "type", "description", "required", "enabled", "options"},
	})
	r.MustRegister(Endpoint{
		ID:           "user_attrs.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/user-attributes/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"key", "label", "name", "type", "description", "required", "enabled", "options"},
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
		ID:           "users.quotas.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/users/:id/platform-quotas",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"quotas"},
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
		ID:           "affiliates.withdraw",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/affiliates/users/:id/withdraw",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"amount"},
	})
	r.MustRegister(Endpoint{
		ID:           "affiliates.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/affiliates/users/:id",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"aff_code", "aff_rebate_rate_percent", "clear_rebate_rate"},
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
		ID:           "payment.orders.refund",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/payment/orders/:id/refund",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
		AllowedBody:  []string{"amount", "reason", "deduct_balance", "force"},
	})
	r.MustRegister(Endpoint{
		ID:           "payment.orders.refund_query",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/payment/orders/:id/refund/query",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
	})

	// Admin redeem codes (no redeem.stats: official stats endpoint is an all-zero mock)
	r.MustRegister(Endpoint{
		ID:           "redeem.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/redeem-codes",
		AllowedQuery: []string{"page", "page_size", "type", "status", "search", "sort_by", "sort_order"},
	})
	r.MustRegister(Endpoint{
		ID:           "redeem.generate",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/redeem-codes/generate",
		AllowedBody:  []string{"count", "type", "value", "group_id", "validity_days", "expires_in_days"},
	})
	r.MustRegister(Endpoint{
		ID:           "redeem.create_and_redeem",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/redeem-codes/create-and-redeem",
		AllowedBody:  []string{"code", "user_id", "type", "value", "notes", "group_id", "validity_days"},
	})
	r.MustRegister(Endpoint{
		ID:           "redeem.expire",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/redeem-codes/:id/expire",
		PathParams:   map[string]ParamRule{"id": ParamDigits},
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
