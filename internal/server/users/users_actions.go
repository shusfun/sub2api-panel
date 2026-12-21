package users

import (
	"net/http"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) batchUpdateUserLimits(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		UserIDs     []int64 `json:"user_ids"`
		Concurrency *int    `json:"concurrency,omitempty"`
		RPMLimit    *int    `json:"rpm_limit,omitempty"`
	}](r)
	if err != nil || len(input.UserIDs) == 0 || len(input.UserIDs) > 200 ||
		input.Concurrency == nil && input.RPMLimit == nil ||
		input.Concurrency != nil && (*input.Concurrency < 0 || *input.Concurrency > 10000) ||
		input.RPMLimit != nil && (*input.RPMLimit < 0 || *input.RPMLimit > 100000) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.UserIDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	res, err := siteMutateAs[sitecall.AffectedView](r.Context(), h.s, siteID, "users.batch_limits", nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user_batch", "batch_limits", err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) batchDisableUsers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	return h.batchUserStatus(w, r, a, siteID, "users.batch_disable")
}

func (h *handler) batchEnableUsers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	return h.batchUserStatus(w, r, a, siteID, "users.batch_enable")
}

func (h *handler) batchUserStatus(w http.ResponseWriter, r *http.Request, a core.SessionAuth, siteID int64, endpointID string) error {
	input, err := platform.DecodeBody[struct {
		UserIDs []int64 `json:"user_ids"`
	}](r)
	if err != nil || len(input.UserIDs) == 0 || len(input.UserIDs) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.UserIDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	res, err := siteMutateAs[sitecall.AffectedView](r.Context(), h.s, siteID, endpointID, nil, nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user_batch", endpointID, err)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) adminUpdateAPIKey(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		GroupID        *int64   `json:"group_id,omitempty"`
		Status         string   `json:"status,omitempty"`
		QuotaMicros    *int64   `json:"quota_micros,omitempty"`
		ResetUsage     bool     `json:"reset_usage,omitempty"`
		RateMultiplier *float64 `json:"rate_multiplier,omitempty"`
		AllowedGroups  []int64  `json:"allowed_groups,omitempty"`
		IPWhitelist    []string `json:"ip_whitelist,omitempty"`
		IPBlacklist    []string `json:"ip_blacklist,omitempty"`
	}](r)
	if err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.GroupID != nil && *input.GroupID < 0 ||
		input.Status != "" && input.Status != "active" && input.Status != "disabled" ||
		input.QuotaMicros != nil && (*input.QuotaMicros < 0 || *input.QuotaMicros > 1_000_000*1_000_000) ||
		input.RateMultiplier != nil && (*input.RateMultiplier <= 0 || *input.RateMultiplier > 100) ||
		len(input.AllowedGroups) > 200 || len(input.IPWhitelist) > 200 || len(input.IPBlacklist) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	body := map[string]any{}
	if input.GroupID != nil {
		body["group_id"] = *input.GroupID
	}
	if input.Status != "" {
		body["status"] = input.Status
	}
	if input.QuotaMicros != nil {
		body["quota_micros"] = *input.QuotaMicros
	}
	if input.ResetUsage {
		body["reset_usage"] = true
	}
	if input.RateMultiplier != nil {
		body["rate_multiplier"] = *input.RateMultiplier
	}
	if input.AllowedGroups != nil {
		body["allowed_groups"] = input.AllowedGroups
	}
	if input.IPWhitelist != nil {
		body["ip_whitelist"] = input.IPWhitelist
	}
	if input.IPBlacklist != nil {
		body["ip_blacklist"] = input.IPBlacklist
	}
	if len(body) == 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	result, err := siteMutateAs[sitecall.APIKeyUpdateResultView](r.Context(), h.s, siteID, "api_keys.update", idParam(id), nil, body, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_api_key", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) adminDeleteAPIKey(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](r.Context(), h.s, siteID, "api_keys.delete", idParam(id), nil, nil, "")
	h.auditWrite(r, a, "api_key.delete", siteID, "site_api_key", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) replaceUserGroup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		OldID int64 `json:"old_group_id"`
		NewID int64 `json:"new_group_id"`
	}](r)
	if err != nil || input.OldID < 1 || input.NewID < 1 || input.OldID == input.NewID {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	result, err := siteMutateAs[sitecall.MigratedKeysView](r.Context(), h.s, siteID, "users.replace_group", idParam(id), nil, input, "")
	h.auditWrite(r, a, platform.ActionUserWrite, siteID, "site_user", errTargetID(id), err)
	return platform.Send(w, http.StatusOK, result, err)
}
