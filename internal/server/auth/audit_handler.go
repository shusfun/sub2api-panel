package auth

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) listAuditEvents(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if !platform.CanAny(a.Operator, platform.ActionAuditRead) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	pageSize := 25
	if raw := strings.TrimSpace(r.URL.Query().Get("page_size")); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > 100 {
			return platform.Fail(400, "invalid_input")
		}
		pageSize = n
	}
	filter := platform.AuditFilter{
		Page:     page,
		PageSize: pageSize,
	}
	filter.AllowedAllSites, filter.AllowedSiteIDs = platform.AllowedSiteIDs(a.Operator, platform.ActionAuditRead)

	q := r.URL.Query()
	if q.Has("site_key") {
		rawSite := strings.TrimSpace(q.Get("site_key"))
		if _, parseErr := platform.ParseFleetID(rawSite); parseErr != nil {
			return parseErr
		}
		resolveFn := h.resolveSiteID
		if resolveFn == nil {
			resolveFn = func(ctx context.Context, key string) (int64, error) {
				return platform.LookupSiteIDByKey(ctx, h.s.Database, key)
			}
		}
		sid, resolveErr := resolveFn(r.Context(), rawSite)
		if resolveErr != nil {
			return resolveErr
		}
		if !platform.Can(a.Operator, platform.ActionAuditRead, sid) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		filter.SiteID = &sid
	}
	if rawOp := strings.TrimSpace(r.URL.Query().Get("operator_id")); rawOp != "" {
		oid, parseErr := platform.ParseNonNegativeID(rawOp)
		if parseErr != nil {
			return parseErr
		}
		filter.OperatorID = &oid
	}
	if action := strings.TrimSpace(r.URL.Query().Get("action")); action != "" {
		if len(action) > 128 {
			return platform.Fail(400, "invalid_input")
		}
		filter.Action = action
	}
	result, err := platform.QueryAuditEvents(r.Context(), h.s.Database, filter)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, result)
	return nil
}
