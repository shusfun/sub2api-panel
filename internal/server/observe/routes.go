package observe

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const siteCallTimeout = 15 * time.Second

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	// Admin Usage
	s.Route(mux, "GET /api/admin/usage/users", false, adminUsageUsers(s))
	s.Route(mux, "GET /api/admin/usage", false, adminDashboardUsage(s))
	s.Route(mux, "GET /api/admin/usage/keys", false, adminDashboardKeys(s))
	s.Route(mux, "GET /api/admin/usage/summary", false, adminUsageSummaryHandler(s))
	s.Route(mux, "GET /api/admin/usage/stream", false, adminUsageStream(s))
	s.Route(mux, "GET /api/admin/usage/cleanup-tasks", false, listUsageCleanupTasks(s))
	s.Route(mux, "POST /api/admin/usage/cleanup-tasks", false, createUsageCleanupTask(s))
	s.Route(mux, "POST /api/admin/usage/cleanup-tasks/{id}/cancel", false, cancelUsageCleanupTask(s))
	s.Route(mux, "GET /api/admin/users/{user}/usage", false, adminUsage(s))

	// Admin Overview
	s.Route(mux, "GET /api/admin/overview", false, adminOverview(s))
	s.Route(mux, "GET /api/admin/dashboard/user-breakdown", false, dashboardUserBreakdown(s))
	s.Route(mux, "POST /api/admin/dashboard/aggregation/backfill", false, dashboardAggregationBackfill(s))

	// Ops
	registerOpsRoutes(mux, s)

	// Patrol
	registerPatrolRoutes(mux, s)

	// Probe
	registerProbeRoutes(mux, s)
}

func registerOpsRoutes(mux *http.ServeMux, s *core.Server) {
	s.Route(mux, "GET /api/admin/ops/overview", false, opsOverview(s))
	s.Route(mux, "GET /api/admin/ops/concurrency", false, opsConcurrency(s))
	s.Route(mux, "GET /api/admin/ops/user-concurrency", false, opsUserConcurrencyHandler(s))
	s.Route(mux, "GET /api/admin/ops/account-availability", false, opsAccountAvailability(s))
	s.Route(mux, "GET /api/admin/ops/realtime-traffic", false, opsRealtimeTraffic(s))
	s.Route(mux, "GET /api/admin/ops/dashboard/snapshot-v2", false, opsDashboardProxy[sitecall.OpsDashboardSnapshotV2View](s, "observe.ops.dashboard.snapshot_v2"))
	s.Route(mux, "GET /api/admin/ops/dashboard/overview", false, opsDashboardProxy[sitecall.OpsDashboardOverviewView](s, "observe.ops.dashboard.overview"))
	s.Route(mux, "GET /api/admin/ops/dashboard/throughput-trend", false, opsDashboardProxy[sitecall.OpsThroughputTrendView](s, "observe.ops.dashboard.throughput_trend"))
	s.Route(mux, "GET /api/admin/ops/dashboard/latency-histogram", false, opsDashboardProxy[sitecall.OpsLatencyHistogramView](s, "observe.ops.dashboard.latency_histogram"))
	s.Route(mux, "GET /api/admin/ops/dashboard/error-trend", false, opsDashboardProxy[sitecall.OpsErrorTrendView](s, "observe.ops.dashboard.error_trend"))
	s.Route(mux, "GET /api/admin/ops/dashboard/error-distribution", false, opsDashboardProxy[sitecall.OpsErrorDistributionView](s, "observe.ops.dashboard.error_distribution"))
	s.Route(mux, "GET /api/admin/ops/dashboard/openai-token-stats", false, opsOpenAITokenStats(s))
	s.Route(mux, "GET /api/admin/ops/stream", false, opsStream(s))
	s.Route(mux, "GET /api/admin/ops/requests", false, opsRequests(s))
	s.Route(mux, "GET /api/admin/ops/request-errors", false, opsErrorList(s, "observe.ops.request_errors.list"))
	s.Route(mux, "GET /api/admin/ops/request-errors/{id}", false, opsErrorDetail(s, "observe.ops.request_errors.get"))
	s.Route(mux, "GET /api/admin/ops/request-errors/{id}/upstream-errors", false, opsRequestUpstreamErrors(s))
	s.Route(mux, "PUT /api/admin/ops/request-errors/{id}/resolve", false, opsErrorResolve(s, "observe.ops.request_errors.resolve"))
	s.Route(mux, "GET /api/admin/ops/upstream-errors", false, opsErrorList(s, "observe.ops.upstream_errors.list"))
	s.Route(mux, "GET /api/admin/ops/upstream-errors/{id}", false, opsErrorDetail(s, "observe.ops.upstream_errors.get"))
	s.Route(mux, "PUT /api/admin/ops/upstream-errors/{id}/resolve", false, opsErrorResolve(s, "observe.ops.upstream_errors.resolve"))
	s.Route(mux, "GET /api/admin/ops/alert-rules", false, listOpsAlertRules(s))
	s.Route(mux, "POST /api/admin/ops/alert-rules", false, createOpsAlertRule(s))
	s.Route(mux, "PUT /api/admin/ops/alert-rules/{id}", false, updateOpsAlertRule(s))
	s.Route(mux, "DELETE /api/admin/ops/alert-rules/{id}", false, deleteOpsAlertRule(s))
	s.Route(mux, "GET /api/admin/ops/alert-events", false, listOpsAlertEvents(s))
	s.Route(mux, "GET /api/admin/ops/alert-events/{id}", false, getOpsAlertEvent(s))
	s.Route(mux, "PUT /api/admin/ops/alert-events/{id}/status", false, updateOpsAlertEventStatus(s))
	s.Route(mux, "POST /api/admin/ops/alert-silences", false, createOpsAlertSilence(s))
	s.Route(mux, "GET /api/admin/ops/settings", false, getOpsSettings(s))
	s.Route(mux, "PUT /api/admin/ops/settings", false, updateOpsSettings(s))
	s.Route(mux, "GET /api/admin/ops/runtime/alert", false, getOpsAlertRuntime(s))
	s.Route(mux, "PUT /api/admin/ops/runtime/alert", false, updateOpsAlertRuntime(s))
	s.Route(mux, "POST /api/admin/ops/runtime/logging/reset", false, resetOpsLogging(s))
	s.Route(mux, "GET /api/admin/ops/system-logs", false, listOpsSystemLogs(s))
	s.Route(mux, "POST /api/admin/ops/system-logs/cleanup", false, cleanupOpsSystemLogs(s))
	s.Route(mux, "GET /api/admin/ops/system-logs/health", false, getOpsSystemLogHealth(s))
	s.Route(mux, "GET /api/admin/ops/ingress-rejections", false, listOpsIngressRejections(s))
	s.Route(mux, "GET /api/admin/ops/ingress-rejections/health", false, getOpsIngressRejectHealth(s))
	s.Route(mux, "GET /api/admin/ops/auth-cache-invalidation/health", false, getOpsAuthCacheHealth(s))
}

func registerPatrolRoutes(mux *http.ServeMux, s *core.Server) {
	s.Route(mux, "GET /api/patrol", false, adminPatrolBoard(s))
	s.Route(mux, "GET /api/patrol/runs/{id}", false, adminPatrolRunDetail(s))

	s.Route(mux, "GET /api/admin/patrol/policies", false, adminListPatrolPolicies(s))
	s.Route(mux, "POST /api/admin/patrol/policies", false, adminCreatePatrolPolicy(s))
	s.Route(mux, "PUT /api/admin/patrol/policies/{id}", false, adminUpdatePatrolPolicy(s))
	s.Route(mux, "DELETE /api/admin/patrol/policies/{id}", false, adminDeletePatrolPolicy(s))
	s.Route(mux, "POST /api/admin/patrol/policies/{id}/mint-key", false, adminMintPatrolPolicyKey(s))
	s.Route(mux, "POST /api/admin/patrol/policies/{id}/run", false, adminTriggerPatrolNow(s))

	s.Route(mux, "GET /api/admin/patrol/templates", false, adminListProbeTemplates(s))
	s.Route(mux, "POST /api/admin/patrol/templates", false, adminCreateProbeTemplate(s))
	s.Route(mux, "PUT /api/admin/patrol/templates/{id}", false, adminUpdateProbeTemplate(s))
	s.Route(mux, "DELETE /api/admin/patrol/templates/{id}", false, adminDeleteProbeTemplate(s))
}

func registerProbeRoutes(mux *http.ServeMux, s *core.Server) {
	s.Route(mux, "POST /api/admin/accounts/{id}/probe", false, adminProbeAccount(s))
	s.Route(mux, "POST /api/admin/accounts/{id}/probe-pass", false, adminMintAccountProbePass(s))
	s.Route(mux, "POST /api/admin/groups/{id}/probe", false, adminProbeGroup(s))
	s.Route(mux, "POST /api/admin/groups/{id}/probe-pass", false, adminMintGroupProbePass(s))
}

// resolveObserveSiteScope determines the authorized site IDs for a multi-site read query.
// When allSites is true and no explicit site_key filter is given, returns (true, nil).
// When an explicit site_key (or legacy site/site_id) query param is present, delegates to s.ResolveSiteID.
func resolveObserveSiteScope(ctx context.Context, s *core.Server, op platform.OperatorPrincipal, query url.Values) (allSites bool, siteIDs []int64, err error) {
	if query.Has("site_key") || query.Has("site") || query.Has("site_id") {
		req := (&http.Request{URL: &url.URL{RawQuery: query.Encode()}}).WithContext(ctx)
		sid, rErr := s.ResolveSiteID(ctx, req, op)
		if rErr != nil {
			return false, nil, rErr
		}
		return false, []int64{sid}, nil
	}
	all, allowed := platform.AllowedSiteIDs(op, platform.ActionSiteRead)
	if !all && len(allowed) == 0 {
		return false, nil, platform.Fail(http.StatusForbidden, "forbidden")
	}
	if all {
		return true, nil, nil
	}
	// Intersect with existing sites only if DB is available; otherwise return allowed directly.
	if s == nil || s.Database == nil {
		return false, allowed, nil
	}
	intIDs := make([]int, 0, len(allowed))
	for _, id := range allowed {
		intIDs = append(intIDs, int(id))
	}
	rows, qErr := s.Database.Site.Query().Where(site.IDIn(intIDs...)).Select(site.FieldID).All(ctx)
	if qErr != nil {
		return false, allowed, nil
	}
	if len(rows) == 0 {
		return false, []int64{}, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, int64(row.ID))
	}
	return false, ids, nil
}

func resolveSiteWrite(s *core.Server, r *http.Request, op platform.OperatorPrincipal) (int64, error) {
	siteID, err := s.ResolveSiteID(r.Context(), r, op)
	if err != nil {
		return 0, err
	}
	if err := platform.CheckAccess(op, platform.ActionSiteWrite, siteID); err != nil {
		return 0, err
	}
	return siteID, nil
}

func siteQueryAs[T any](s *core.Server, ctx context.Context, siteID int64, endpointID string, pathParams map[string]string, query map[string][]string) (T, error) {
	var zero T
	raw, err := s.SiteQuery(ctx, siteID, endpointID, pathParams, query, siteCallTimeout)
	if err != nil {
		return zero, err
	}
	out, ok := raw.(T)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return out, nil
}

func siteMutateAs[T any](s *core.Server, ctx context.Context, siteID int64, endpointID string, pathParams map[string]string, query map[string][]string, body any, opID string) (T, error) {
	var zero T
	raw, err := s.SiteMutate(ctx, siteID, endpointID, pathParams, query, body, opID, siteCallTimeout)
	if err != nil {
		return zero, err
	}
	out, ok := raw.(T)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return out, nil
}

func microsToUSD(micros int64) float64 {
	return float64(micros) / 1_000_000.0
}
