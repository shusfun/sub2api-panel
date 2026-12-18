package users

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type adminSubscriptionWire struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"user_id"`
	GroupID         int64     `json:"group_id"`
	Status          string    `json:"status"`
	Expires         time.Time `json:"expires_at"`
	CreatedAt       string    `json:"created_at"`
	DailyUsageUSD   float64   `json:"daily_usage_usd"`
	WeeklyUsageUSD  float64   `json:"weekly_usage_usd"`
	MonthlyUsageUSD float64   `json:"monthly_usage_usd"`
	Notes           string    `json:"notes"`
	User            *struct {
		ID    int64  `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
	Group *struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Platform string `json:"platform"`
	} `json:"group"`
}

type adminSubscriptionView struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"user_id"`
	UserEmail       string    `json:"user_email"`
	GroupID         int64     `json:"group_id"`
	Group           string    `json:"group"`
	Platform        string    `json:"platform,omitempty"`
	Status          string    `json:"status"`
	Expires         time.Time `json:"expires_at"`
	DailyUsageUSD   float64   `json:"daily_usage_usd"`
	WeeklyUsageUSD  float64   `json:"weekly_usage_usd"`
	MonthlyUsageUSD float64   `json:"monthly_usage_usd"`
	Notes           string    `json:"notes,omitempty"`
}

type resolvedGroupMeta struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	IsExclusive bool   `json:"is_exclusive"`
}

func (h *handler) resolveGroupMeta(ctx context.Context, a core.SessionAuth, missingIDs []int64) map[int64]resolvedGroupMeta {
	out := make(map[int64]resolvedGroupMeta)
	unique := make([]int64, 0, len(missingIDs))
	seen := make(map[int64]bool, len(missingIDs))
	for _, id := range missingIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 || a.Tokens.Access == "" {
		return out
	}
	if a.User.Role == "admin" {
		if groups, err := platform.Upstream[[]resolvedGroupMeta](ctx, h.s.Upstream, "GET", "/admin/groups/all?include_inactive=true", a.Tokens.Access, "", "", nil); err == nil {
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
			if g, err := platform.Upstream[resolvedGroupMeta](ctx, h.s.Upstream, "GET", fmt.Sprintf("/admin/groups/%d", id), a.Tokens.Access, "", "", nil); err == nil && g.ID == id && g.Name != "" {
				out[id] = g
			}
		}
		return out
	}
	if groups, err := platform.Upstream[[]resolvedGroupMeta](ctx, h.s.Upstream, "GET", "/groups/available", a.Tokens.Access, "", "", nil); err == nil {
		for _, g := range groups {
			if g.ID > 0 && g.Name != "" {
				out[g.ID] = g
			}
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
		return adminSubscriptionWire{}, platform.Fail(502, "invalid_upstream")
	}
	return s, nil
}

func (h *handler) projectAdminSubscriptions(ctx context.Context, a core.SessionAuth, rows []adminSubscriptionWire) ([]adminSubscriptionView, error) {
	missingIDs := make([]int64, 0)
	for i := range rows {
		gid := normalizeSubscriptionGroupID(&rows[i])
		if gid > 0 && (rows[i].Group == nil || rows[i].Group.Name == "") {
			missingIDs = append(missingIDs, gid)
		}
	}
	resolved := h.resolveGroupMeta(ctx, a, missingIDs)
	out := make([]adminSubscriptionView, 0, len(rows))
	for i := range rows {
		s := rows[i]
		if s.ID < 1 {
			return nil, platform.Fail(502, "invalid_upstream")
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
			if gid > 0 {
				groupName = fmt.Sprintf("已删除分组 #%d", gid)
			} else {
				groupName = "已删除分组"
			}
		}
		email := ""
		if s.User != nil {
			if s.User.ID > 0 && s.UserID == 0 {
				s.UserID = s.User.ID
			}
			email = s.User.Email
		}
		out = append(out, adminSubscriptionView{
			ID: s.ID, UserID: s.UserID, UserEmail: email,
			GroupID: gid, Group: groupName, Platform: plat,
			Status: s.Status, Expires: s.Expires,
			DailyUsageUSD: s.DailyUsageUSD, WeeklyUsageUSD: s.WeeklyUsageUSD, MonthlyUsageUSD: s.MonthlyUsageUSD,
			Notes: s.Notes,
		})
	}
	return out, nil
}

func (h *handler) projectSubscriptions(ctx context.Context, a core.SessionAuth, rows []subscriptionWire) ([]subscriptionView, error) {
	missingIDs := make([]int64, 0)
	for _, s := range rows {
		if err := platform.RequiredID(s.ID); err != nil {
			return nil, err
		}
		gid := s.GroupID
		if s.Group != nil && s.Group.ID > 0 && gid == 0 {
			gid = s.Group.ID
		}
		if gid > 0 && (s.Group == nil || s.Group.Name == "") {
			missingIDs = append(missingIDs, gid)
		}
	}
	resolved := h.resolveGroupMeta(ctx, a, missingIDs)
	out := make([]subscriptionView, 0, len(rows))
	for _, s := range rows {
		gid := s.GroupID
		if s.Group != nil && s.Group.ID > 0 && gid == 0 {
			gid = s.Group.ID
		}
		groupName := ""
		plat := ""
		var priv *bool
		if s.Group != nil {
			groupName = s.Group.Name
			plat = s.Group.Platform
			priv = s.Group.Private
		}
		if rg, ok := resolved[gid]; ok {
			if groupName == "" && rg.Name != "" {
				groupName = rg.Name
			}
			if plat == "" && rg.Platform != "" {
				plat = rg.Platform
			}
			if priv == nil {
				p := rg.IsExclusive
				priv = &p
			}
		}
		if groupName == "" {
			if gid > 0 {
				groupName = fmt.Sprintf("已删除分组 #%d", gid)
			} else {
				groupName = "已删除分组"
			}
		}
		out = append(out, subscriptionView{
			ID: s.ID, Group: groupName, Status: s.Status, Expires: s.Expires,
			Platform: plat, Private: priv,
		})
	}
	return out, nil
}

func (h *handler) adminSubscriptionsList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	page, params, err := platform.ListQuery(r, "search", "status", "user_id", "group_id", "platform", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	for _, field := range []string{"user_id", "group_id"} {
		if raw := params.Get(field); raw != "" {
			if val, pErr := strconv.ParseInt(raw, 10, 64); pErr != nil || val < 1 {
				return platform.Fail(400, "invalid_input")
			}
		}
	}
	wirePage, err := core.QueryPage(r.Context(), h.s.Upstream, a.Tokens.Access, "/admin/subscriptions", page, params, validateAdminSubscriptionWire)
	if err != nil {
		return err
	}
	items, err := h.projectAdminSubscriptions(r.Context(), a, wirePage.Items)
	if err != nil {
		return err
	}
	out := platform.PageResult[adminSubscriptionView]{
		Items: items, More: wirePage.More, Pages: wirePage.Pages, Total: wirePage.Total,
	}
	return platform.Send(w, 200, out, nil)
}

func (h *handler) userSubscriptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	wirePage, err := core.QueryPage(r.Context(), h.s.Upstream, a.Tokens.Access, "/admin/subscriptions", page,
		url.Values{"user_id": {strconv.FormatInt(id, 10)}}, validateAdminSubscriptionWire)
	if err != nil {
		return err
	}
	items, err := h.projectAdminSubscriptions(r.Context(), a, wirePage.Items)
	if err != nil {
		return err
	}
	out := platform.PageResult[adminSubscriptionView]{
		Items: items, More: wirePage.More, Pages: wirePage.Pages, Total: wirePage.Total,
	}
	return platform.Send(w, 200, out, nil)
}

func (h *handler) assignAdminSubscription(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	input, err := platform.DecodeBody[struct {
		UserID       int64  `json:"user_id"`
		GroupID      int64  `json:"group_id"`
		ValidityDays int    `json:"validity_days"`
		Notes        string `json:"notes,omitempty"`
	}](r)
	if err != nil || input.UserID < 1 || input.GroupID < 1 || input.ValidityDays < 1 || input.ValidityDays > 36500 || len(input.Notes) > 255 {
		return platform.Fail(400, "invalid_input")
	}
	raw, err := platform.Upstream[adminSubscriptionWire](r.Context(), h.s.Upstream, "POST", "/admin/subscriptions/assign", a.Tokens.Access, "", "", input)
	if err != nil {
		return err
	}
	views, err := h.projectAdminSubscriptions(r.Context(), a, []adminSubscriptionWire{raw})
	if err != nil {
		return err
	}
	return platform.Send(w, 201, views[0], nil)
}

func (h *handler) bulkAssignAdminSubscriptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	input, err := platform.DecodeBody[struct {
		UserIDs      []int64 `json:"user_ids"`
		GroupID      int64   `json:"group_id"`
		ValidityDays int     `json:"validity_days"`
		Notes        string  `json:"notes,omitempty"`
	}](r)
	if err != nil || len(input.UserIDs) == 0 || len(input.UserIDs) > 100 || input.GroupID < 1 || input.ValidityDays < 1 || input.ValidityDays > 36500 {
		return platform.Fail(400, "invalid_input")
	}
	for _, uid := range input.UserIDs {
		if uid < 1 {
			return platform.Fail(400, "invalid_input")
		}
	}
	res, err := platform.Upstream[struct {
		SuccessCount int `json:"success_count"`
		FailedCount  int `json:"failed_count"`
	}](r.Context(), h.s.Upstream, "POST", "/admin/subscriptions/bulk-assign", a.Tokens.Access, "", "", input)
	return platform.Send(w, 200, res, err)
}

func (h *handler) bulkActionAdminSubscriptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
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
		return platform.Fail(400, "invalid_input")
	}
	for _, sid := range input.SubscriptionIDs {
		if sid < 1 {
			return platform.Fail(400, "invalid_input")
		}
	}
	res, err := platform.Upstream[struct {
		SuccessCount int `json:"success_count"`
		FailedCount  int `json:"failed_count"`
	}](r.Context(), h.s.Upstream, "POST", "/admin/subscriptions/bulk-action", a.Tokens.Access, "", input.Operation, map[string]any{
		"subscription_ids": input.SubscriptionIDs,
		"action":           input.Action,
		"days":             input.Days,
		"daily":            input.Daily,
		"weekly":           input.Weekly,
		"monthly":          input.Monthly,
	})
	return platform.Send(w, 200, res, err)
}

func (h *handler) extendAdminSubscription(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Days int `json:"days"`
	}](r)
	if err != nil || input.Days == 0 || input.Days < -36500 || input.Days > 36500 {
		return platform.Fail(400, "invalid_input")
	}
	raw, err := platform.Upstream[adminSubscriptionWire](r.Context(), h.s.Upstream, "POST", fmt.Sprintf("/admin/subscriptions/%d/extend", id), a.Tokens.Access, "", "", input)
	if err != nil {
		return err
	}
	views, err := h.projectAdminSubscriptions(r.Context(), a, []adminSubscriptionWire{raw})
	if err != nil {
		return err
	}
	return platform.Send(w, 200, views[0], nil)
}

func (h *handler) subAction(action string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		_, err = platform.Upstream[map[string]any](r.Context(), h.s.Upstream, "POST", fmt.Sprintf("/admin/subscriptions/%d/%s", id, action), a.Tokens.Access, "", "", struct{}{})
		return platform.Send(w, 200, struct{}{}, err)
	}
}
