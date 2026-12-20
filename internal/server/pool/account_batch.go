package pool

import (
	"net/http"
	"strconv"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) batchAccountQuota(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		AccountIDs []int64 `json:"account_ids"`
		Force      bool    `json:"force,omitempty"`
	}](r)
	if err != nil || len(input.AccountIDs) == 0 || len(input.AccountIDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.AccountIDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	raw, err := siteMutateAs[sitecall.PoolAccountQuotaBatchView](h, r.Context(), siteID, "pool.account.usage_batch", nil, nil, map[string]any{
		"account_ids": input.AccountIDs,
		"force":       input.Force,
	}, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	quotas := make(map[string]accountQuotaView, len(raw.Usage))
	for id, item := range raw.Usage {
		if parsed, pErr := strconv.ParseInt(id, 10, 64); pErr == nil && parsed > 0 {
			quotas[id] = projectPoolQuotaInfo(item)
		}
	}
	unavailable := make([]int64, 0, len(raw.Errors))
	for id := range raw.Errors {
		if parsed, pErr := strconv.ParseInt(id, 10, 64); pErr == nil && parsed > 0 {
			unavailable = append(unavailable, parsed)
		}
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Quotas      map[string]accountQuotaView `json:"quotas"`
		Unavailable []int64                     `json:"unavailable"`
	}{Quotas: quotas, Unavailable: unavailable})
	return nil
}

func (h *handler) batchCreateAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Accounts []accountWriteInput `json:"accounts"`
		TOTP     string              `json:"totp,omitempty"`
	}](r)
	if err != nil || len(input.Accounts) == 0 || len(input.Accounts) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	validPlatform := h.s.EnsurePlatforms().ValidAccountPlatform
	bodies := make([]map[string]any, 0, len(input.Accounts))
	for _, row := range input.Accounts {
		body, vErr := row.toBody(true, validPlatform)
		if vErr != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		bodies = append(bodies, body)
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	res, err := siteMutateAs[sitecall.PoolAccountBatchCreateView](h, r.Context(), siteID, "pool.account.batch_create", nil, nil, map[string]any{
		"accounts": bodies,
	}, "", poolSyncTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) bulkUpdateAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		AccountIDs       []int64  `json:"account_ids"`
		GroupIDs         *[]int64 `json:"group_ids,omitempty"`
		GroupMode        string   `json:"group_mode,omitempty"`
		ProxyID          *int64   `json:"proxy_id,omitempty"`
		ClearProxy       bool     `json:"clear_proxy,omitempty"`
		Concurrency      *int     `json:"concurrency,omitempty"`
		Priority         *int     `json:"priority,omitempty"`
		RateMultiplier   *float64 `json:"rate_multiplier,omitempty"`
		Schedulable      *bool    `json:"schedulable,omitempty"`
		Status           string   `json:"status,omitempty"`
		ConfirmMixedRisk bool     `json:"confirm_mixed_channel_risk,omitempty"`
	}](r)
	if err != nil || len(input.AccountIDs) == 0 || len(input.AccountIDs) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.AccountIDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	body := map[string]any{"account_ids": input.AccountIDs}
	if input.GroupIDs != nil {
		body["group_ids"] = *input.GroupIDs
		if input.GroupMode != "" {
			if input.GroupMode != "replace" && input.GroupMode != "append" && input.GroupMode != "remove" {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			body["group_mode"] = input.GroupMode
		}
	}
	if input.ClearProxy {
		body["proxy_id"] = nil
	} else if input.ProxyID != nil {
		if *input.ProxyID < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body["proxy_id"] = *input.ProxyID
	}
	if input.Concurrency != nil {
		if *input.Concurrency < 0 || *input.Concurrency > 10000 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body["concurrency"] = *input.Concurrency
	}
	if input.Priority != nil {
		body["priority"] = *input.Priority
	}
	if input.RateMultiplier != nil {
		if *input.RateMultiplier < 0 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body["rate_multiplier"] = *input.RateMultiplier
	}
	if input.Schedulable != nil {
		body["schedulable"] = *input.Schedulable
	}
	if input.Status != "" {
		if input.Status != "active" && input.Status != "inactive" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body["status"] = input.Status
	}
	if input.ConfirmMixedRisk {
		body["confirm_mixed_channel_risk"] = true
	}
	if len(body) == 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	res, err := siteMutateAs[sitecall.PoolBatchCountView](h, r.Context(), siteID, "pool.account.bulk_update", nil, nil, body, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) batchDeleteAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs []int64 `json:"ids"`
	}](r)
	if err != nil || len(input.IDs) == 0 || len(input.IDs) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.IDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	res, err := siteMutateAs[sitecall.PoolBatchDeleteAccountsView](h, r.Context(), siteID, "pool.account.batch_delete", nil, nil, map[string]any{"account_ids": input.IDs, "ids": input.IDs}, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) batchAccountIDsAction(endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			IDs []int64 `json:"ids"`
		}](r)
		if err != nil || len(input.IDs) == 0 || len(input.IDs) > 200 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		for _, id := range input.IDs {
			if id < 1 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		res, err := siteMutateAs[sitecall.PoolBatchCountView](h, r.Context(), siteID, endpointID, nil, nil, map[string]any{"account_ids": input.IDs, "ids": input.IDs}, "", poolWriteTimeout)
		return platform.Send(w, http.StatusOK, res, err)
	}
}
