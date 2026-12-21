package users

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const maxUserBalanceMicros int64 = 1_000_000 * fleetproto.MicroScale

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{s: s}
	h.registerKeyRoutes(mux)
	h.registerUserAdminRoutes(mux)
}

type handler struct {
	s *core.Server
}

type adminUserView = sitecall.AdminUserView
type adminGroupFlag = sitecall.AdminGroupMetaView
type balanceHistoryRow = sitecall.BalanceHistoryItemView

func (h *handler) registerUserAdminRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/users", false, h.adminUsersList)
	h.s.Route(mux, "GET /api/admin/users/group-options", false, h.adminUserGroupOptions)
	h.s.Route(mux, "GET /api/admin/users/{user}", false, h.adminUserDetail)
	h.s.Route(mux, "POST /api/admin/users", false, h.createAdminUser)
	h.s.Route(mux, "PUT /api/admin/users/{user}", false, h.updateAdminUser)
	h.s.Route(mux, "PUT /api/admin/users/{user}/private-groups", false, h.updatePrivateUserGroups)
	h.s.Route(mux, "POST /api/admin/users/{user}/replace-group", false, h.replaceUserGroup)
	h.s.Route(mux, "GET /api/admin/users/{user}/platform-quotas", false, h.userPlatformQuotas)
	h.s.Route(mux, "PUT /api/admin/users/{user}/platform-quotas", false, h.userPlatformQuotas)
	h.s.Route(mux, "POST /api/admin/users/{user}/platform-quotas/reset", false, h.userPlatformQuotas)
	h.s.Route(mux, "GET /api/admin/user-attributes", false, h.userAttributeDefinitions)
	h.s.Route(mux, "GET /api/admin/user-attributes/all", false, h.allUserAttributeDefinitions)
	h.s.Route(mux, "POST /api/admin/user-attributes", false, h.createUserAttributeDefinition)
	h.s.Route(mux, "PUT /api/admin/user-attributes/reorder", false, h.reorderUserAttributeDefinitions)
	h.s.Route(mux, "PUT /api/admin/user-attributes/{id}", false, h.updateUserAttributeDefinition)
	h.s.Route(mux, "DELETE /api/admin/user-attributes/{id}", false, h.deleteUserAttributeDefinition)
	h.s.Route(mux, "GET /api/admin/users/{user}/attributes", false, h.userAttributes)
	h.s.Route(mux, "PUT /api/admin/users/{user}/attributes", false, h.userAttributes)
	h.s.Route(mux, "DELETE /api/admin/users/{user}", false, h.deleteAdminUser)
	h.s.Route(mux, "POST /api/admin/users/{user}/balance", false, h.adjustAdminUserBalance)
	h.s.Route(mux, "GET /api/admin/users/{user}/balance-history", false, h.adminUserBalanceHistory)
	h.s.Route(mux, "POST /api/admin/users/batch-limits", false, h.batchUpdateUserLimits)
	h.s.Route(mux, "POST /api/admin/users/batch-disable", false, h.batchDisableUsers)
	h.s.Route(mux, "POST /api/admin/users/batch-enable", false, h.batchEnableUsers)
	h.s.Route(mux, "PUT /api/admin/api-keys/{id}", false, h.adminUpdateAPIKey)
	h.s.Route(mux, "DELETE /api/admin/api-keys/{id}", false, h.adminDeleteAPIKey)
	h.s.Route(mux, "GET /api/admin/users/{user}/subscriptions", false, h.userSubscriptions)
	h.s.Route(mux, "GET /api/admin/subscriptions", false, h.adminSubscriptionsList)
	h.s.Route(mux, "POST /api/admin/subscriptions/assign", false, h.assignAdminSubscription)
	h.s.Route(mux, "POST /api/admin/subscriptions/bulk-assign", false, h.bulkAssignAdminSubscriptions)
	h.s.Route(mux, "POST /api/admin/subscriptions/bulk-action", false, h.bulkActionAdminSubscriptions)
	h.s.Route(mux, "POST /api/admin/subscriptions/{id}/extend", false, h.extendAdminSubscription)
	h.s.Route(mux, "POST /api/admin/subscriptions/{id}/reset-quota", false, h.subAction("reset-quota"))
	h.s.Route(mux, "POST /api/admin/subscriptions/{id}/revoke", false, h.subAction("revoke"))
	h.s.Route(mux, "POST /api/admin/subscriptions/{id}/restore", false, h.subAction("restore"))
	h.s.Route(mux, "DELETE /api/admin/subscriptions/{id}", false, h.deleteAdminSubscription)
	h.s.Route(mux, "GET /api/admin/subscriptions/{id}/progress", false, h.adminSubscriptionProgress)
	h.s.Route(mux, "GET /api/admin/users/{user}/rpm-status", false, h.adminUserRPMStatus)
	h.s.Route(mux, "POST /api/admin/users/{user}/auth-identities", false, h.bindUserAuthIdentity)
	h.registerAffiliateAdminRoutes(mux)
}

func (h *handler) listUsersFromSnapshot(ctx context.Context, siteID int64, page int, search, status, role, sortBy, sortOrder string) (platform.PageResult[adminUserView], bool, error) {
	if h.s == nil || h.s.Database == nil {
		return platform.PageResult[adminUserView]{}, false, nil
	}
	hasAny, err := h.s.Database.SiteUser.Query().
		Where(siteuser.SiteIDEQ(siteID), siteuser.DeletedEQ(false)).
		Exist(ctx)
	if err != nil || !hasAny {
		return platform.PageResult[adminUserView]{}, false, err
	}
	q := h.s.Database.SiteUser.Query().
		Where(siteuser.SiteIDEQ(siteID), siteuser.DeletedEQ(false))
	if search != "" {
		q = q.Where(siteuser.Or(
			siteuser.EmailContainsFold(search),
			siteuser.UsernameContainsFold(search),
		))
	}
	if status != "" {
		q = q.Where(siteuser.StatusEQ(status))
	}
	if role != "" {
		q = q.Where(siteuser.RoleEQ(role))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return platform.PageResult[adminUserView]{}, false, err
	}
	asc := strings.EqualFold(sortOrder, "asc")
	orderField := siteuser.FieldUserID
	switch sortBy {
	case "email":
		orderField = siteuser.FieldEmail
	case "balance":
		orderField = siteuser.FieldBalanceMicros
	case "updated_at":
		orderField = siteuser.FieldSiteUpdatedAt
	}
	if asc {
		q = q.Order(ent.Asc(orderField), ent.Asc(siteuser.FieldUserID))
	} else {
		q = q.Order(ent.Desc(orderField), ent.Desc(siteuser.FieldUserID))
	}
	offset := (page - 1) * platform.PageSize
	rows, err := q.Offset(offset).Limit(platform.PageSize).All(ctx)
	if err != nil {
		return platform.PageResult[adminUserView]{}, false, err
	}
	items := make([]adminUserView, 0, len(rows))
	for _, u := range rows {
		balMicros := u.BalanceMicros
		r := u.Role
		if r == "" {
			r = "user"
		}
		items = append(items, adminUserView{
			ID:            u.UserID,
			Email:         u.Email,
			Username:      u.Username,
			Role:          r,
			Status:        u.Status,
			BalanceMicros: &balMicros,
			Concurrency:   u.Concurrency,
			AllowedGroups: []int64{},
			CreatedAt:     formatUnixRFC3339(u.SiteUpdatedAt),
		})
	}
	tot := int64(total)
	pages := (total + platform.PageSize - 1) / platform.PageSize
	return platform.PageResult[adminUserView]{
		Items: items,
		More:  page < pages,
		Pages: pages,
		Total: &tot,
	}, true, nil
}

func (h *handler) adminUsersList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "search", "status", "role", "group_name", "api_key_group_id", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	if params.Get("group_name") == "" && params.Get("api_key_group_id") == "" {
		if snap, ok, snapErr := h.listUsersFromSnapshot(
			r.Context(),
			siteID,
			page,
			params.Get("search"),
			params.Get("status"),
			params.Get("role"),
			params.Get("sort_by"),
			params.Get("sort_order"),
		); snapErr != nil {
			return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		} else if ok {
			return platform.Send(w, http.StatusOK, snap, nil)
		}
	}
	rows, err := siteQueryPage(r.Context(), h.s, siteID, "users.list", page, params,
		func(u adminUserView) (adminUserView, error) { return u, platform.RequiredID(u.ID) })
	return platform.Send(w, http.StatusOK, rows, err)
}

type adminUserDetailView struct {
	SiteKey              string           `json:"site_key"`
	ID                   int64            `json:"id"`
	Email                string           `json:"email"`
	Username             string           `json:"username"`
	Role                 string           `json:"role"`
	Status               string           `json:"status"`
	BalanceMicros        *int64           `json:"balance_micros"`
	FrozenBalanceMicros  *int64           `json:"frozen_balance_micros"`
	TotalRechargedMicros *int64           `json:"total_recharged_micros"`
	Concurrency          int              `json:"concurrency"`
	CurrentConcurrency   int              `json:"current_concurrency"`
	RPMLimit             int              `json:"rpm_limit"`
	AllowedGroups        []int64          `json:"allowed_groups"`
	AllowedGroupItems    []adminGroupFlag `json:"allowed_group_items"`
	RestrictPublic       bool             `json:"restrict_public_groups"`
	Notes                string           `json:"notes"`
	LastUsedAt           *string          `json:"last_used_at"`
	LastActiveAt         *string          `json:"last_active_at"`
	CreatedAt            string           `json:"created_at"`
}

func (h *handler) resolveResponseSiteKey(ctx context.Context, r *http.Request, siteID int64) string {
	if h.s != nil && h.s.Database != nil {
		if keys, err := platform.LookupSiteKeysByIDs(ctx, h.s.Database, []int64{siteID}); err == nil {
			if k := strings.TrimSpace(keys[siteID]); k != "" {
				return k
			}
		}
	}
	if h.s != nil && h.s.IsStandalone() {
		if k, err := h.s.StandaloneSiteKey(ctx); err == nil && strings.TrimSpace(k) != "" {
			return strings.TrimSpace(k)
		}
	}
	if r != nil && r.URL != nil {
		if k := strings.TrimSpace(r.URL.Query().Get("site_key")); platform.IsFleetSegmentID(k) {
			return k
		}
	}
	return ""
}

func (h *handler) adminUserDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	view, err := siteQueryAs[adminUserView](r.Context(), h.s, siteID, "users.get", idParam(id), nil)
	if err != nil {
		return platform.Send(w, http.StatusOK, adminUserDetailView{}, err)
	}
	if view.ID != id {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	allowedGroups := view.AllowedGroups
	if allowedGroups == nil {
		allowedGroups = []int64{}
	}
	groupItems := make([]adminGroupFlag, 0, len(allowedGroups))
	if len(allowedGroups) > 0 {
		resolved := h.resolveGroupMeta(r.Context(), siteID, allowedGroups)
		for _, gid := range allowedGroups {
			if gid < 1 {
				continue
			}
			if meta, ok := resolved[gid]; ok {
				groupItems = append(groupItems, meta)
			}
		}
	}
	balMicros := view.BalanceMicros
	out := adminUserDetailView{
		SiteKey:              h.resolveResponseSiteKey(r.Context(), r, siteID),
		ID:                   view.ID,
		Email:                view.Email,
		Username:             view.Username,
		Role:                 view.Role,
		Status:               view.Status,
		BalanceMicros:        balMicros,
		FrozenBalanceMicros:  view.FrozenBalanceMicros,
		TotalRechargedMicros: view.TotalRechargedMicros,
		Concurrency:          view.Concurrency,
		CurrentConcurrency:   view.CurrentConcurrency,
		RPMLimit:             view.RPMLimit,
		AllowedGroups:        allowedGroups,
		AllowedGroupItems:    groupItems,
		RestrictPublic:       view.RestrictPublic,
		Notes:                view.Notes,
		LastUsedAt:           view.LastUsedAt,
		LastActiveAt:         view.LastActiveAt,
		CreatedAt:            view.CreatedAt,
	}
	return platform.Send(w, http.StatusOK, out, nil)
}

func (h *handler) createAdminUser(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Email         string  `json:"email"`
		Password      string  `json:"password"`
		Username      string  `json:"username,omitempty"`
		Notes         string  `json:"notes,omitempty"`
		Role          string  `json:"role,omitempty"`
		BalanceMicros *int64  `json:"balance_micros,omitempty"`
		Concurrency   *int    `json:"concurrency,omitempty"`
		RPMLimit      *int    `json:"rpm_limit,omitempty"`
		AllowedGroups []int64 `json:"allowed_groups,omitempty"`
	}](r)
	if err != nil || strings.TrimSpace(input.Email) == "" || len(input.Email) > 120 ||
		len(input.Password) < 6 || len(input.Password) > 128 ||
		input.Role != "" && input.Role != "user" && input.Role != "admin" ||
		input.BalanceMicros != nil && (*input.BalanceMicros < 0 || *input.BalanceMicros > maxUserBalanceMicros) ||
		input.Concurrency != nil && (*input.Concurrency < 0 || *input.Concurrency > 10000) ||
		input.RPMLimit != nil && (*input.RPMLimit < 0 || *input.RPMLimit > 100000) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if len(input.AllowedGroups) > 0 {
		var groups map[int64]adminGroupFlag
		groups, input.AllowedGroups, err = h.privateGroupSelection(r.Context(), siteID, input.AllowedGroups)
		if err != nil {
			return err
		}
		for _, groupID := range input.AllowedGroups {
			if groups[groupID].Status != "active" {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
	}
	view, err := siteMutateAs[adminUserView](r.Context(), h.s, siteID, "users.create", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user", strings.TrimSpace(input.Email), err)
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) adminUserGroupOptions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	groups, err := siteQueryAs[[]adminGroupFlag](r.Context(), h.s, siteID, "groups.all", nil, url.Values{"include_inactive": {"true"}})
	if err != nil {
		return platform.Send(w, http.StatusOK, []adminGroupFlag{}, err)
	}
	out := make([]adminGroupFlag, 0, len(groups))
	seen := make(map[int64]bool, len(groups))
	for _, g := range groups {
		if g.ID < 1 || seen[g.ID] {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		seen[g.ID] = true
		out = append(out, adminGroupFlag{
			ID:          g.ID,
			Name:        g.Name,
			Platform:    g.Platform,
			Status:      g.Status,
			IsExclusive: g.IsExclusive,
		})
	}
	return platform.Send(w, http.StatusOK, out, nil)
}

func (h *handler) privateGroupSelection(ctx context.Context, siteID int64, selected []int64) (map[int64]adminGroupFlag, []int64, error) {
	groups, err := siteQueryAs[[]adminGroupFlag](ctx, h.s, siteID, "groups.all", nil, map[string][]string{"include_inactive": {"true"}})
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]adminGroupFlag, len(groups))
	for _, group := range groups {
		if group.ID < 1 || byID[group.ID].ID != 0 {
			return nil, nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		byID[group.ID] = group
	}
	ids := make([]int64, 0, len(selected))
	for _, id := range selected {
		if !byID[id].IsExclusive {
			return nil, nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return byID, slices.Compact(ids), nil
}

func (h *handler) updatePrivateUserGroups(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs []int64 `json:"group_ids"`
	}](r)
	if err != nil || input.IDs == nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	groups, selected, err := h.privateGroupSelection(r.Context(), siteID, input.IDs)
	if err != nil {
		return err
	}
	current, err := siteQueryAs[adminUserView](r.Context(), h.s, siteID, "users.get", idParam(id), nil)
	if err != nil {
		return err
	}
	if current.ID != id {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	for _, groupID := range selected {
		if groups[groupID].Status != "active" && !slices.Contains(current.AllowedGroups, groupID) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	for _, groupID := range current.AllowedGroups {
		if !groups[groupID].IsExclusive {
			selected = append(selected, groupID)
		}
	}
	view, err := siteMutateAs[adminUserView](r.Context(), h.s, siteID, "users.update", idParam(id), nil, map[string][]int64{"allowed_groups": selected}, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) updateAdminUser(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Username       *string `json:"username,omitempty"`
		Password       *string `json:"password,omitempty"`
		Notes          *string `json:"notes,omitempty"`
		Role           string  `json:"role,omitempty"`
		Status         string  `json:"status,omitempty"`
		RestrictPublic *bool   `json:"restrict_public_groups,omitempty"`
		Concurrency    *int    `json:"concurrency,omitempty"`
		RPMLimit       *int    `json:"rpm_limit,omitempty"`
		TOTP           string  `json:"totp,omitempty"`
	}](r)
	if err != nil ||
		input.Role != "" && input.Role != "user" && input.Role != "admin" ||
		input.Status != "" && input.Status != "active" && input.Status != "disabled" ||
		input.Password != nil && (*input.Password != "" && (len(*input.Password) < 6 || len(*input.Password) > 128)) ||
		input.Concurrency != nil && (*input.Concurrency < 0 || *input.Concurrency > 10000) ||
		input.RPMLimit != nil && (*input.RPMLimit < 0 || *input.RPMLimit > 100000) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Role != "" {
		if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
			h.auditWrite(r, a, "user.role_update", siteID, "site_user", errTargetID(id), err)
			return err
		}
	}
	body := map[string]any{}
	if input.Username != nil {
		body["username"] = *input.Username
	}
	if input.Password != nil && *input.Password != "" {
		body["password"] = *input.Password
	}
	if input.Notes != nil {
		body["notes"] = *input.Notes
	}
	if input.Role != "" {
		body["role"] = input.Role
	}
	if input.Status != "" {
		body["status"] = input.Status
	}
	if input.RestrictPublic != nil {
		body["restrict_public_groups"] = *input.RestrictPublic
	}
	if input.Concurrency != nil {
		body["concurrency"] = *input.Concurrency
	}
	if input.RPMLimit != nil {
		body["rpm_limit"] = *input.RPMLimit
	}
	if len(body) == 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	view, err := siteMutateAs[adminUserView](r.Context(), h.s, siteID, "users.update", idParam(id), nil, body, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) deleteAdminUser(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, "")); err != nil {
		h.auditWrite(r, a, "user.delete", siteID, "site_user", errTargetID(id), err)
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "users.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "user.delete", siteID, "site_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) adjustAdminUserBalance(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		BalanceMicros *int64 `json:"balance_micros"`
		Operation     string `json:"operation"`
		Notes         string `json:"notes,omitempty"`
		TOTP          string `json:"totp,omitempty"`
	}](r)
	if err != nil || input.BalanceMicros == nil ||
		*input.BalanceMicros < 0 || *input.BalanceMicros > maxUserBalanceMicros || len(input.Notes) > 255 ||
		(input.Operation != "add" && input.Operation != "subtract" && input.Operation != "set") ||
		(input.Operation != "set" && *input.BalanceMicros == 0) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, stepUpCode(r, input.TOTP)); err != nil {
		h.auditWrite(r, a, "user.balance_adjust", siteID, "site_user", errTargetID(id), err)
		return err
	}
	payload := struct {
		BalanceMicros int64  `json:"balance_micros"`
		Operation     string `json:"operation"`
		Notes         string `json:"notes,omitempty"`
	}{
		BalanceMicros: *input.BalanceMicros,
		Operation:     input.Operation,
		Notes:         input.Notes,
	}
	view, err := siteMutateAs[adminUserView](r.Context(), h.s, siteID, "users.balance.adjust", idParam(id), nil, payload, "")
	h.auditWrite(r, a, "user.balance_adjust", siteID, "site_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) adminUserBalanceHistory(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "type")
	if err != nil {
		return err
	}
	rows, err := siteQueryPageWithPath(r.Context(), h.s, siteID, "users.balance.history", idParam(id), page, params,
		func(item balanceHistoryRow) (balanceHistoryRow, error) {
			if item.ID < 1 {
				return balanceHistoryRow{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
			}
			return item, nil
		})
	return platform.Send(w, http.StatusOK, rows, err)
}
