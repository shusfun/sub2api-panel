package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func registerOpsExtendedEndpoints(r *Registry) {
	// Realtime ops signals.
	r.MustRegister(Endpoint{
		ID:               "observe.ops.concurrency",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/concurrency",
		AllowedQuery:     []string{"platform", "group_id"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.user_concurrency",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/user-concurrency",
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.account_availability",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/account-availability",
		AllowedQuery:     []string{"platform", "group_id"},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.realtime_traffic",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/realtime-traffic",
		AllowedQuery:     []string{"window", "platform", "group_id"},
		MaxResponseBytes: 64 << 10,
	})

	// Ops dashboard aggregates.
	dashQuery := []string{"time_range", "start_time", "end_time", "platform", "group_id", "mode"}
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.snapshot_v2",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/snapshot-v2",
		AllowedQuery:     dashQuery,
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.overview",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/overview",
		AllowedQuery:     dashQuery,
		MaxResponseBytes: 256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.throughput_trend",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/throughput-trend",
		AllowedQuery:     dashQuery,
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.latency_histogram",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/latency-histogram",
		AllowedQuery:     dashQuery,
		MaxResponseBytes: 128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.error_trend",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/error-trend",
		AllowedQuery:     dashQuery,
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.error_distribution",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/error-distribution",
		AllowedQuery:     dashQuery,
		MaxResponseBytes: 128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.dashboard.openai_token_stats",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/dashboard/openai-token-stats",
		AllowedQuery:     []string{"time_range", "platform", "group_id", "top_n", "page", "page_size"},
		MaxResponseBytes: 256 << 10,
	})

	// Ops alert event detail & runtime settings.
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_events.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/alert-events/:id",
		PathParams:       map[string]ParamRule{"id": ParamDigits},
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_runtime.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/runtime/alert",
		MaxResponseBytes: 64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.alert_runtime.update",
		Kind:             fleetproto.CommandSiteMutate,
		Method:           http.MethodPut,
		PathTemplate:     "/api/v1/admin/ops/runtime/alert",
		AllowedBody:      []string{"evaluation_interval_seconds", "distributed_lock", "silencing", "thresholds"},
		MaxResponseBytes: 64 << 10,
	})

	// System logs (on-demand read & cleanup; raw logs never persisted in center DB).
	r.MustRegister(Endpoint{
		ID:           "observe.ops.system_logs.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/ops/system-logs",
		AllowedQuery: []string{
			"page", "page_size", "time_range", "start_time", "end_time",
			"host", "level", "component", "request_id", "client_request_id",
			"platform", "model", "q", "user_id", "api_key_id", "account_id",
		},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:           "observe.ops.system_logs.cleanup",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPost,
		PathTemplate: "/api/v1/admin/ops/system-logs/cleanup",
		AllowedBody: []string{
			"start_time", "end_time", "host", "level", "component",
			"request_id", "client_request_id", "user_id", "api_key_id",
			"account_id", "platform", "model", "q",
		},
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.system_logs.health",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/system-logs/health",
		MaxResponseBytes: 32 << 10,
	})

	// Ingress rejections & auth cache invalidation health.
	r.MustRegister(Endpoint{
		ID:           "observe.ops.ingress_rejections.list",
		Kind:         fleetproto.CommandSiteQuery,
		Method:       http.MethodGet,
		PathTemplate: "/api/v1/admin/ops/ingress-rejections",
		AllowedQuery: []string{
			"page", "page_size", "time_range", "start_time", "end_time",
			"reason", "route_family", "protocol", "client_ip", "user_id", "api_key_id",
		},
		MaxResponseBytes: 512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.ingress_rejections.health",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/ingress-rejections/health",
		MaxResponseBytes: 32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "observe.ops.auth_cache.health",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/api/v1/admin/ops/auth-cache-invalidation/health",
		MaxResponseBytes: 64 << 10,
	})
}
