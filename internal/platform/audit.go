package platform

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/auditevent"
	"sub2api-panel/ent/site"
)

const (
	AuditResultSuccess = "success"
	AuditResultDenied  = "denied"
	AuditResultError   = "error"
)

// AuditEntry describes a single append-only console audit event.
type AuditEntry struct {
	OperatorID    int64
	OperatorEmail string
	RoleCode      string
	Action        string
	SiteID        int64
	TargetType    string
	TargetKey     string
	Result        string
	StatusCode    int
	RequestID     string
	IP            string
	Method        string
	Path          string
	Reason        string
	CreatedAt     time.Time
}

// AuditEventView is the whitelisted API projection returned by GET /api/audit.
// SiteKey == "" represents global/console-level scope (SiteID == 0).
type AuditEventView struct {
	ID            int64  `json:"id"`
	OperatorID    int64  `json:"operator_id"`
	OperatorEmail string `json:"operator_email"`
	RoleCode      string `json:"role_code"`
	Action        string `json:"action"`
	SiteKey       string `json:"site_key"`
	TargetType    string `json:"target_type"`
	TargetKey     string `json:"target_key"`
	Result        string `json:"result"`
	StatusCode    int    `json:"status_code"`
	RequestID     string `json:"request_id"`
	IP            string `json:"ip"`
	Method        string `json:"method"`
	Path          string `json:"path"`
	Reason        string `json:"reason,omitempty"`
	CreatedAt     string `json:"created_at"`
}

// AuditFilter controls paginated queries against the append-only audit ledger.
type AuditFilter struct {
	Page            int
	PageSize        int
	SiteID          *int64
	OperatorID      *int64
	Action          string
	AllowedAllSites bool
	AllowedSiteIDs  []int64
}

// RecordAuditEvent appends an immutable AuditEvent row. Failures are logged
// with trace context so audit I/O errors never mask the primary request error.
func RecordAuditEvent(ctx context.Context, db *ent.Client, entry AuditEntry) error {
	if db == nil {
		return nil
	}
	ts := entry.CreatedAt
	if ts.IsZero() {
		ts = time.Now()
	}
	res := auditevent.Result(entry.Result)
	if res != auditevent.ResultSuccess && res != auditevent.ResultDenied && res != auditevent.ResultError {
		res = auditevent.ResultError
	}
	action := entry.Action
	if action == "" {
		action = entry.Method + " " + entry.Path
	}
	reqID := entry.RequestID
	if reqID == "" {
		reqID = Meta(ctx).Trace
	}
	ip := entry.IP
	if len(ip) > 64 {
		ip = ip[:64]
	}
	path := entry.Path
	if len(path) > 256 {
		path = path[:256]
	}
	reason := entry.Reason
	if len(reason) > 256 {
		reason = reason[:256]
	}
	targetKey := entry.TargetKey
	if len(targetKey) > 128 {
		targetKey = targetKey[:128]
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := db.AuditEvent.Create().
		SetOperatorID(max(entry.OperatorID, 0)).
		SetOperatorEmail(entry.OperatorEmail).
		SetRoleCode(entry.RoleCode).
		SetAction(action).
		SetSiteID(max(entry.SiteID, 0)).
		SetTargetType(entry.TargetType).
		SetTargetKey(targetKey).
		SetResult(res).
		SetStatusCode(entry.StatusCode).
		SetRequestID(reqID).
		SetIP(ip).
		SetMethod(entry.Method).
		SetPath(path).
		SetReason(reason).
		SetCreatedAt(ts.Unix()).
		Save(dbCtx)
	if err != nil {
		slog.Error("failed to record audit event", "trace_id", reqID, "action", action, "error", err)
	}
	return err
}

// LookupSiteIDByKey validates site_key syntax (400) and resolves its internal ID (404 if missing).
func LookupSiteIDByKey(ctx context.Context, db *ent.Client, rawSiteKey string) (int64, error) {
	siteKey, err := ParseFleetID(rawSiteKey)
	if err != nil {
		return 0, err
	}
	if db == nil {
		return 0, Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	row, err := db.Site.Query().
		Where(site.SiteKeyEQ(siteKey)).
		Select(site.FieldID).
		Only(dbCtx)
	if ent.IsNotFound(err) {
		return 0, Fail(http.StatusNotFound, "not_found")
	}
	if err != nil {
		return 0, Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	return int64(row.ID), nil
}

// LookupSiteKeysByIDs batch-resolves positive internal site IDs to their site_key strings.
func LookupSiteKeysByIDs(ctx context.Context, db *ent.Client, siteIDs []int64) (map[int64]string, error) {
	seen := make(map[int64]struct{})
	ids := make([]int, 0, len(siteIDs))
	for _, id := range siteIDs {
		if id <= 0 || int64(int(id)) != id {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, int(id))
	}
	if len(ids) == 0 || db == nil {
		return map[int64]string{}, nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := db.Site.Query().
		Where(site.IDIn(ids...)).
		Select(site.FieldID, site.FieldSiteKey).
		All(dbCtx)
	if err != nil {
		return nil, Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	out := make(map[int64]string, len(rows))
	for _, row := range rows {
		if IsFleetSegmentID(row.SiteKey) {
			out[int64(row.ID)] = row.SiteKey
		}
	}
	return out, nil
}

// QueryAuditEvents returns paginated audit events scoped by filter and operator permissions.
func QueryAuditEvents(ctx context.Context, db *ent.Client, filter AuditFilter) (PageResult[AuditEventView], error) {
	if db == nil {
		return PageResult[AuditEventView]{Items: []AuditEventView{}}, nil
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}
	q := db.AuditEvent.Query()
	if !filter.AllowedAllSites {
		if len(filter.AllowedSiteIDs) == 0 {
			return PageResult[AuditEventView]{Items: []AuditEventView{}, More: false}, nil
		}
		q = q.Where(auditevent.SiteIDIn(filter.AllowedSiteIDs...))
	}
	if filter.SiteID != nil && *filter.SiteID >= 0 {
		q = q.Where(auditevent.SiteIDEQ(*filter.SiteID))
	}
	if filter.OperatorID != nil && *filter.OperatorID >= 0 {
		q = q.Where(auditevent.OperatorIDEQ(*filter.OperatorID))
	}
	if filter.Action != "" {
		q = q.Where(auditevent.ActionEQ(filter.Action))
	}
	dbCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	total, err := q.Clone().Count(dbCtx)
	if err != nil {
		return PageResult[AuditEventView]{}, Fail(503, "service_unavailable")
	}
	offset := (page - 1) * pageSize
	rows, err := q.Order(ent.Desc(auditevent.FieldCreatedAt), ent.Desc(auditevent.FieldID)).
		Offset(offset).
		Limit(pageSize + 1).
		All(dbCtx)
	if err != nil {
		return PageResult[AuditEventView]{}, Fail(503, "service_unavailable")
	}
	more := len(rows) > pageSize
	if more {
		rows = rows[:pageSize]
	}
	siteIDs := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.SiteID > 0 {
			siteIDs = append(siteIDs, r.SiteID)
		}
	}
	siteKeys, err := LookupSiteKeysByIDs(dbCtx, db, siteIDs)
	if err != nil {
		return PageResult[AuditEventView]{}, err
	}
	items := make([]AuditEventView, 0, len(rows))
	for _, r := range rows {
		siteKey := ""
		if r.SiteID > 0 {
			siteKey = siteKeys[r.SiteID]
		}
		items = append(items, AuditEventView{
			ID:            int64(r.ID),
			OperatorID:    r.OperatorID,
			OperatorEmail: r.OperatorEmail,
			RoleCode:      r.RoleCode,
			Action:        r.Action,
			SiteKey:       siteKey,
			TargetType:    r.TargetType,
			TargetKey:     r.TargetKey,
			Result:        string(r.Result),
			StatusCode:    r.StatusCode,
			RequestID:     r.RequestID,
			IP:            r.IP,
			Method:        r.Method,
			Path:          r.Path,
			Reason:        r.Reason,
			CreatedAt:     time.Unix(r.CreatedAt, 0).UTC().Format(time.RFC3339),
		})
	}
	totalCount := int64(total)
	pages := (total + pageSize - 1) / pageSize
	return PageResult[AuditEventView]{
		Items: items,
		More:  more,
		Pages: pages,
		Total: &totalCount,
	}, nil
}
