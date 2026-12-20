package system

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

// AuditEntry preserves the console audit row shape backed by center AuditEvent.
type AuditEntry struct {
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	OperatorID    int64     `json:"operator_id"`
	OperatorEmail string    `json:"actor_email"`
	RoleCode      string    `json:"actor_role"`
	Action        string    `json:"action"`
	SiteKey       string    `json:"site_key"`
	TargetType    string    `json:"target_type,omitempty"`
	TargetKey     string    `json:"target_key,omitempty"`
	Result        string    `json:"result"`
	Method        string    `json:"method"`
	Path          string    `json:"path"`
	RequestID     string    `json:"request_id"`
	IP            string    `json:"client_ip"`
	Status        int       `json:"status_code"`
	Reason        string    `json:"reason,omitempty"`
}

func auditEntryFromView(v platform.AuditEventView) AuditEntry {
	ts, _ := time.Parse(time.RFC3339, v.CreatedAt)
	p, _, _ := strings.Cut(v.Path, "?")
	return AuditEntry{
		ID:            v.ID,
		CreatedAt:     ts,
		OperatorID:    v.OperatorID,
		OperatorEmail: v.OperatorEmail,
		RoleCode:      v.RoleCode,
		Action:        v.Action,
		SiteKey:       v.SiteKey,
		TargetType:    v.TargetType,
		TargetKey:     v.TargetKey,
		Result:        v.Result,
		Method:        v.Method,
		Path:          p,
		RequestID:     v.RequestID,
		IP:            v.IP,
		Status:        v.StatusCode,
		Reason:        v.Reason,
	}
}

func (h *handler) auditLogList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if !platform.CanAny(a.Operator, platform.ActionAuditRead) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	pageSize := platform.PageSize
	if raw := strings.TrimSpace(r.URL.Query().Get("page_size")); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > 100 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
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
		sid, pErr := platform.LookupSiteIDByKey(r.Context(), h.s.Database, rawSite)
		if pErr != nil {
			return pErr
		}
		if !platform.Can(a.Operator, platform.ActionAuditRead, sid) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		filter.SiteID = &sid
	}
	if rawOp := strings.TrimSpace(r.URL.Query().Get("operator_id")); rawOp != "" {
		oid, pErr := platform.ParseNonNegativeID(rawOp)
		if pErr != nil {
			return pErr
		}
		filter.OperatorID = &oid
	}
	if action := strings.TrimSpace(r.URL.Query().Get("action")); action != "" {
		if len(action) > 128 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		filter.Action = action
	}
	res, err := platform.QueryAuditEvents(r.Context(), h.s.Database, filter)
	if err != nil {
		return err
	}
	items := make([]AuditEntry, 0, len(res.Items))
	for _, v := range res.Items {
		items = append(items, auditEntryFromView(v))
	}
	w.Header().Set("Cache-Control", "no-store")
	return platform.Send(w, http.StatusOK, platform.PageResult[AuditEntry]{
		Items: items,
		More:  res.More,
		Pages: res.Pages,
		Total: res.Total,
	}, nil)
}

func (h *handler) auditLogDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if !platform.CanAny(a.Operator, platform.ActionAuditRead) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	if h.s.Database == nil {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := h.s.Database.AuditEvent.Get(r.Context(), int(id))
	if ent.IsNotFound(err) {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if !platform.Can(a.Operator, platform.ActionAuditRead, row.SiteID) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	siteKey := ""
	if row.SiteID > 0 {
		siteKeys, lookupErr := platform.LookupSiteKeysByIDs(r.Context(), h.s.Database, []int64{row.SiteID})
		if lookupErr != nil {
			return lookupErr
		}
		siteKey = siteKeys[row.SiteID]
	}
	p, _, _ := strings.Cut(row.Path, "?")
	w.Header().Set("Cache-Control", "no-store")
	platform.WriteJSON(w, http.StatusOK, AuditEntry{
		ID:            int64(row.ID),
		CreatedAt:     time.Unix(row.CreatedAt, 0).UTC(),
		OperatorID:    row.OperatorID,
		OperatorEmail: row.OperatorEmail,
		RoleCode:      row.RoleCode,
		Action:        row.Action,
		SiteKey:       siteKey,
		TargetType:    row.TargetType,
		TargetKey:     row.TargetKey,
		Result:        string(row.Result),
		Method:        row.Method,
		Path:          p,
		RequestID:     row.RequestID,
		IP:            row.IP,
		Status:        row.StatusCode,
		Reason:        row.Reason,
	})
	return nil
}

// auditLogClear rejects deletion because the center audit ledger is strictly append-only.
func (h *handler) auditLogClear(_ http.ResponseWriter, _ *http.Request, _ core.SessionAuth) error {
	return platform.Fail(http.StatusForbidden, "not_allowed")
}
