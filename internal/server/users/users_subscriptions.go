package users

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type adminSubscriptionWire = sitecall.AdminSubscriptionView

type adminSubscriptionView struct {
	ID                 int64     `json:"id"`
	UserID             int64     `json:"user_id"`
	UserEmail          string    `json:"user_email"`
	GroupID            int64     `json:"group_id"`
	Group              string    `json:"group"`
	Platform           string    `json:"platform,omitempty"`
	Status             string    `json:"status"`
	Expires            time.Time `json:"expires_at"`
	DailyUsageMicros   int64     `json:"daily_usage_micros"`
	WeeklyUsageMicros  int64     `json:"weekly_usage_micros"`
	MonthlyUsageMicros int64     `json:"monthly_usage_micros"`
	Notes              string    `json:"notes,omitempty"`
}

type resolvedGroupMeta = sitecall.AdminGroupMetaView

func (h *handler) resolveGroupMeta(ctx context.Context, siteID int64, missingIDs []int64) map[int64]resolvedGroupMeta {
	out := make(map[int64]resolvedGroupMeta)
	unique := make([]int64, 0, len(missingIDs))
	seen := make(map[int64]bool, len(missingIDs))
	for _, id := range missingIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return out
	}

	// Prefer center DB SiteGroup snapshots before dispatching Gate queries.
	if h.s != nil && h.s.Database != nil {
		// catalog:history
		if rows, err := h.s.Database.SiteGroup.Query().
			Where(sitegroup.SiteIDEQ(siteID), sitegroup.GroupIDIn(unique...)).
			All(ctx); err == nil {
			for _, g := range rows {
				if g.GroupID > 0 && g.Name != "" {
					name := strings.TrimSpace(g.Name)
					if g.Status == "deleted" && name != "" {
						name += "（已删除）"
					}
					out[g.GroupID] = resolvedGroupMeta{
						ID:          g.GroupID,
						Name:        name,
						Platform:    g.Platform,
						IsExclusive: g.IsPrivate,
						Status:      g.Status,
					}
				}
			}
		}
	}

	allResolved := true
	for _, id := range unique {
		if _, ok := out[id]; !ok {
			allResolved = false
			break
		}
	}
	if allResolved || h.s == nil || h.s.GateHub == nil {
		return out
	}

	if groups, err := siteQueryAs[[]resolvedGroupMeta](ctx, h.s, siteID, "groups.all", nil, url.Values{"include_inactive": {"true"}}); err == nil {
		for _, g := range groups {
			if g.ID > 0 && g.Name != "" {
				out[g.ID] = g
			}
		}
	}
	const maxSingleFallback = 20
	probed := 0
	for _, id := range unique {
		if _, ok := out[id]; ok {
			continue
		}
		if probed >= maxSingleFallback {
			break
		}
		probed++
		if g, err := siteQueryAs[resolvedGroupMeta](ctx, h.s, siteID, "groups.get", idParam(id), nil); err == nil && g.ID == id && g.Name != "" {
			out[id] = g
		}
	}
	return out
}

func normalizeSubscriptionGroupID(s *adminSubscriptionWire) int64 {
	if s.Group != nil && s.Group.ID > 0 && s.GroupID == 0 {
		s.GroupID = s.Group.ID
	}
	return s.GroupID
}

func validateAdminSubscriptionWire(s adminSubscriptionWire) (adminSubscriptionWire, error) {
	if s.ID < 1 {
		return adminSubscriptionWire{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return s, nil
}

func (h *handler) projectAdminSubscriptions(ctx context.Context, siteID int64, rows []adminSubscriptionWire) ([]adminSubscriptionView, error) {
	missingIDs := make([]int64, 0)
	missingUserIDs := make([]int64, 0)
	for i := range rows {
		gid := normalizeSubscriptionGroupID(&rows[i])
		if gid > 0 && (rows[i].Group == nil || rows[i].Group.Name == "") {
			missingIDs = append(missingIDs, gid)
		}
		if rows[i].User != nil && rows[i].User.ID > 0 && rows[i].UserID == 0 {
			rows[i].UserID = rows[i].User.ID
		}
		if rows[i].UserID > 0 && (rows[i].User == nil || strings.TrimSpace(rows[i].User.Email) == "") {
			missingUserIDs = append(missingUserIDs, rows[i].UserID)
		}
	}
	resolved := h.resolveGroupMeta(ctx, siteID, missingIDs)
	var userLabels map[int64]string
	if len(missingUserIDs) > 0 && h.s != nil && h.s.Database != nil {
		userLabels = core.ResolveSiteUserLabels(ctx, h.s.Database, siteID, missingUserIDs)
	}
	out := make([]adminSubscriptionView, 0, len(rows))
	for i := range rows {
		s := rows[i]
		if s.ID < 1 {
			return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		gid := normalizeSubscriptionGroupID(&s)
		groupName := ""
		plat := ""
		if s.Group != nil {
			groupName = s.Group.Name
			plat = s.Group.Platform
		}
		if rg, ok := resolved[gid]; ok {
			if groupName == "" && rg.Name != "" {
				groupName = rg.Name
			}
			if plat == "" && rg.Platform != "" {
				plat = rg.Platform
			}
		}
		if groupName == "" {
			groupName = "已删除分组"
		}
		email := ""
		if s.User != nil {
			if s.User.ID > 0 && s.UserID == 0 {
				s.UserID = s.User.ID
			}
			email = s.User.Email
		}
		if strings.TrimSpace(email) == "" && len(userLabels) > 0 {
			email = userLabels[s.UserID]
		}
		out = append(out, adminSubscriptionView{
			ID: s.ID, UserID: s.UserID, UserEmail: email,
			GroupID: gid, Group: groupName, Platform: plat,
			Status: s.Status, Expires: s.Expires,
			DailyUsageMicros: s.DailyUsageMicros, WeeklyUsageMicros: s.WeeklyUsageMicros, MonthlyUsageMicros: s.MonthlyUsageMicros,
			Notes: s.Notes,
		})
	}
	return out, nil
}

func (h *handler) adminSubscriptionsList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "search", "status", "user_id", "group_id", "platform", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	for _, field := range []string{"user_id", "group_id"} {
		if raw := params.Get(field); raw != "" {
			if val, pErr := strconv.ParseInt(raw, 10, 64); pErr != nil || val < 1 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
	}
	wirePage, err := siteQueryPage(r.Context(), h.s, siteID, "subscriptions.list", page, params, validateAdminSubscriptionWire)
	if err != nil {
		return err
	}
	items, err := h.projectAdminSubscriptions(r.Context(), siteID, wirePage.Items)
	if err != nil {
		return err
	}
	out := platform.PageResult[adminSubscriptionView]{
		Items: items, More: wirePage.More, Pages: wirePage.Pages, Total: wirePage.Total,
	}
	return platform.Send(w, http.StatusOK, out, nil)
}

func (h *handler) userSubscriptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	wirePage, err := siteQueryPage(r.Context(), h.s, siteID, "subscriptions.list", page,
		url.Values{"user_id": {strconv.FormatInt(id, 10)}}, validateAdminSubscriptionWire)
	if err != nil {
		return err
	}
	items, err := h.projectAdminSubscriptions(r.Context(), siteID, wirePage.Items)
	if err != nil {
		return err
	}
	out := platform.PageResult[adminSubscriptionView]{
		Items: items, More: wirePage.More, Pages: wirePage.Pages, Total: wirePage.Total,
	}
	return platform.Send(w, http.StatusOK, out, nil)
}

func (h *handler) assignAdminSubscription(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		UserID       int64  `json:"user_id"`
		GroupID      int64  `json:"group_id"`
		ValidityDays int    `json:"validity_days"`
		Notes        string `json:"notes,omitempty"`
	}](r)
	if err != nil || input.UserID < 1 || input.GroupID < 1 || input.ValidityDays < 1 || input.ValidityDays > 36500 || len(input.Notes) > 255 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	raw, err := siteMutateAs[adminSubscriptionWire](r.Context(), h.s, siteID, "subscriptions.assign", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "subscription", errTargetID(input.UserID), err)
	if err != nil {
		return err
	}
	views, err := h.projectAdminSubscriptions(r.Context(), siteID, []adminSubscriptionWire{raw})
	if err != nil {
		return err
	}
	return platform.Send(w, http.StatusCreated, views[0], nil)
}

func (h *handler) bulkAssignAdminSubscriptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		UserIDs      []int64 `json:"user_ids"`
		GroupID      int64   `json:"group_id"`
		ValidityDays int     `json:"validity_days"`
		Notes        string  `json:"notes,omitempty"`
	}](r)
	if err != nil || len(input.UserIDs) == 0 || len(input.UserIDs) > 100 || input.GroupID < 1 || input.ValidityDays < 1 || input.ValidityDays > 36500 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, uid := range input.UserIDs {
		if uid < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	res, err := siteMutateAs[sitecall.BulkCountView](r.Context(), h.s, siteID, "subscriptions.bulk_assign", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "subscription_batch", "bulk_assign", err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) bulkActionAdminSubscriptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		SubscriptionIDs []int64 `json:"subscription_ids"`
		Action          string  `json:"action"`
		Days            int     `json:"days,omitempty"`
		Daily           bool    `json:"daily,omitempty"`
		Weekly          bool    `json:"weekly,omitempty"`
		Monthly         bool    `json:"monthly,omitempty"`
		Operation       string  `json:"operation_id,omitempty"`
	}](r)
	if err != nil || len(input.SubscriptionIDs) == 0 || len(input.SubscriptionIDs) > 200 ||
		(input.Action != "extend" && input.Action != "reset_quota" && input.Action != "revoke" && input.Action != "restore") ||
		input.Action == "extend" && (input.Days == 0 || input.Days < -36500 || input.Days > 36500) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, sid := range input.SubscriptionIDs {
		if sid < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	res, err := siteMutateAs[sitecall.BulkCountView](r.Context(), h.s, siteID, "subscriptions.bulk_action", nil, nil, map[string]any{
		"subscription_ids": input.SubscriptionIDs,
		"action":           input.Action,
		"days":             input.Days,
		"daily":            input.Daily,
		"weekly":           input.Weekly,
		"monthly":          input.Monthly,
	}, input.Operation)
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "subscription_batch", input.Action, err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) extendAdminSubscription(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Days int `json:"days"`
	}](r)
	if err != nil || input.Days == 0 || input.Days < -36500 || input.Days > 36500 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	raw, err := siteMutateAs[adminSubscriptionWire](r.Context(), h.s, siteID, "subscriptions.extend", idParam(id), nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "subscription", errTargetID(id), err)
	if err != nil {
		return err
	}
	views, err := h.projectAdminSubscriptions(r.Context(), siteID, []adminSubscriptionWire{raw})
	if err != nil {
		return err
	}
	return platform.Send(w, http.StatusOK, views[0], nil)
}

func (h *handler) subAction(action string) core.Task {
	endpointID := "subscriptions." + action
	switch action {
	case "reset-quota":
		endpointID = "subscriptions.reset_quota"
	case "revoke":
		endpointID = "subscriptions.revoke"
	case "restore":
		endpointID = "subscriptions.restore"
	}
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, endpointID, idParam(id), nil, struct{}{}, "")
		h.auditWrite(r, a, platform.ActionUserWrite, siteID, "subscription", errTargetID(id), err)
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}
