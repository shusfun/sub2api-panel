package system

import (
	"context"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const siteCallTimeout = 15 * time.Second

type handler struct {
	s *core.Server
}

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{s: s}
	s.Route(mux, "GET /api/admin/custom-menu", false, h.adminCustomMenu)
	s.Route(mux, "GET /api/admin/compliance", false, h.adminCompliance)
	s.Route(mux, "POST /api/admin/compliance/accept", false, h.adminCompliance)
	s.Route(mux, "GET /api/admin/audit-logs", false, h.auditLogList)
	s.Route(mux, "GET /api/admin/audit-logs/{id}", false, h.auditLogDetail)
	s.Route(mux, "POST /api/admin/audit-logs/clear", false, h.auditLogClear)
	h.settingsRoutes(mux)
	h.pluginRoutes(mux)
	h.siteContentRoutes(mux)
	h.backupRoutes(mux)
	h.riskRoutes(mux)
	h.promptAuditRoutes(mux)
}

func (h *handler) resolveSiteRead(r *http.Request, a core.SessionAuth) (int64, error) {
	if r != nil && r.URL != nil && r.URL.Query().Has("site_key") {
		sid, err := platform.LookupSiteIDByKey(r.Context(), h.s.Database, strings.TrimSpace(r.URL.Query().Get("site_key")))
		if err != nil {
			return 0, err
		}
		if !platform.Can(a.Operator, platform.ActionSiteRead, sid) {
			return 0, platform.Fail(http.StatusForbidden, "forbidden")
		}
		return sid, nil
	}
	return h.s.ResolveSiteID(r.Context(), r, a.Operator)
}

func (h *handler) resolveSiteWrite(r *http.Request, a core.SessionAuth) (int64, error) {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return 0, err
	}
	if err := platform.CheckAccess(a.Operator, platform.ActionSiteWrite, siteID); err != nil {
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
