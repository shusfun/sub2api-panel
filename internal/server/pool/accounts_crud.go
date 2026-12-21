package pool

import (
	"net/http"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{s: s}
	h.registerAccountRoutes(mux)
	h.registerGroupRoutes(mux)
	h.registerProxyRoutes(mux)
	h.registerChannelAndPlazaRoutes(mux)
	h.registerRuleRoutes(mux)
}

type handler struct {
	s            *core.Server
	monitorCache monitorSettingsCache
}

func (h *handler) registerAccountRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "POST /api/admin/accounts/sync/crs/preview", false, h.syncCRSAccounts)
	h.s.Route(mux, "POST /api/admin/accounts/sync/crs", false, h.syncCRSAccounts)
	h.s.Route(mux, "POST /api/admin/accounts/data/export", false, h.exportAccountData)
	h.s.Route(mux, "POST /api/admin/accounts/data/import", false, h.importAccountData)
	h.s.Route(mux, "GET /api/admin/accounts", false, h.adminAccountsList)
	h.s.Route(mux, "GET /api/admin/accounts/stream", false, h.accountActivityStream)
	h.s.Route(mux, "GET /api/admin/accounts/batch-targets", false, h.filteredAccountTargets)
	h.s.Route(mux, "GET /api/admin/accounts/{id}", false, h.adminAccountDetail)
	h.s.Route(mux, "POST /api/admin/accounts", false, h.createAdminAccount)
	h.s.Route(mux, "PUT /api/admin/accounts/{id}", false, h.updateAdminAccount)
	h.s.Route(mux, "DELETE /api/admin/accounts/{id}", false, h.deleteAdminAccount)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/duplicate", false, h.duplicateAdminAccount)
	h.s.Route(mux, "POST /api/admin/accounts/check-mixed-channel", false, h.checkMixedChannel)
	h.s.Route(mux, "POST /api/admin/accounts/upstream-billing-probe/group-preview", false, h.previewUpstreamBillingGroup)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/quota", false, h.accountQuota)
	h.s.Route(mux, "POST /api/admin/accounts/quota/batch", false, h.batchAccountQuota)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/balance", false, h.refreshAccountBalance)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/balance-settings", false, h.accountBalanceSettings)
	h.s.Route(mux, "PUT /api/admin/accounts/{id}/balance-settings", false, h.accountBalanceSettings)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/balance-settings", false, h.accountBalanceSettings)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/stats", false, h.adminAccountStats)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/models", false, h.adminAccountModels)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/models/drift", false, h.adminAccountModelsDrift)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/models/sync", false, h.syncAdminAccountModels)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/revert-proxy-fallback", false, h.revertAccountProxy)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/scheduled-tests", false, h.scheduledAccountTests)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/scheduled-tests", false, h.editAccountTestPlan)
	h.s.Route(mux, "GET /api/admin/accounts/{id}/scheduled-tests/{plan}/results", false, h.editAccountTestPlan)
	h.s.Route(mux, "PUT /api/admin/accounts/{id}/scheduled-tests/{plan}", false, h.editAccountTestPlan)
	h.s.Route(mux, "DELETE /api/admin/accounts/{id}/scheduled-tests/{plan}", false, h.editAccountTestPlan)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/test", false, h.testAccount)
	h.s.Route(mux, "PUT /api/admin/accounts/{id}/scheduling", false, h.scheduleAccount)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/recover", false, h.accountAction("pool.account.recover"))
	h.s.Route(mux, "POST /api/admin/accounts/{id}/clear-error", false, h.accountAction("pool.account.clear_error"))
	h.s.Route(mux, "POST /api/admin/accounts/{id}/clear-rate-limit", false, h.accountAction("pool.account.clear_rate_limit"))
	h.s.Route(mux, "POST /api/admin/accounts/{id}/reset-quota", false, h.accountAction("pool.account.reset_quota"))
	h.s.Route(mux, "POST /api/admin/accounts/{id}/refresh", false, h.refreshAdminAccount)
	h.s.Route(mux, "DELETE /api/admin/accounts/{id}/temp-unschedulable", false, h.clearTempUnschedulable)
	h.s.Route(mux, "POST /api/admin/accounts/{id}/cooldown-rules", false, h.addAccountCooldownRule)
	h.s.Route(mux, "POST /api/admin/accounts/batch", false, h.batchCreateAccounts)
	h.s.Route(mux, "POST /api/admin/accounts/bulk-update", false, h.bulkUpdateAccounts)
	h.s.Route(mux, "POST /api/admin/accounts/batch-delete", false, h.batchDeleteAccounts)
	h.s.Route(mux, "POST /api/admin/accounts/batch-clear-error", false, h.batchAccountIDsAction("pool.account.batch_clear_error"))
	h.s.Route(mux, "POST /api/admin/accounts/batch-refresh", false, h.batchAccountIDsAction("pool.account.batch_refresh"))
	h.s.Route(mux, "POST /api/admin/accounts/oauth/start", false, h.oauthStart)
	h.s.Route(mux, "POST /api/admin/accounts/oauth/complete", false, h.oauthComplete)
	h.s.Route(mux, "POST /api/admin/accounts/oauth/cookie-auth", false, h.oauthCookieAuth)
	h.s.Route(mux, "POST /api/admin/accounts/import", false, h.importAccounts)
}

func (h *handler) adminAccountsList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	result, err := h.fetchAccountPage(r, siteID)
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) fetchAccountPage(r *http.Request, siteID int64) (platform.PageResult[AccountAdminView], error) {
	if r.URL.Query().Get("sort_by") == "activity" {
		return h.accountActivityPage(r, siteID)
	}
	page, params, err := platform.ListQuery(r, "search", "platform", "type", "status", "group", "sort_by", "sort_order")
	if err != nil {
		return platform.PageResult[AccountAdminView]{}, err
	}
	var proxyFilter int64
	if rawProxy := strings.TrimSpace(r.URL.Query().Get("proxy_id")); rawProxy != "" {
		proxyFilter, err = strconv.ParseInt(rawProxy, 10, 64)
		if err != nil || proxyFilter < 1 {
			return platform.PageResult[AccountAdminView]{}, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if proxyFilter > 0 {
		all := make([]AccountAdminView, 0)
		for cursor := 1; cursor <= 50; cursor++ {
			rows, qErr := siteQueryPage(h, r.Context(), siteID, "pool.accounts.list", cursor, params, projectPoolAccount)
			if qErr != nil {
				return platform.PageResult[AccountAdminView]{}, qErr
			}
			for _, item := range rows.Items {
				if item.ProxyID != nil && *item.ProxyID == proxyFilter {
					all = append(all, item)
				}
			}
			if !rows.More {
				break
			}
		}
		start := min((page-1)*platform.PageSize, len(all))
		end := min(start+platform.PageSize, len(all))
		pages := (len(all) + platform.PageSize - 1) / platform.PageSize
		items := all[start:end]
		h.withDayStats(r.Context(), siteID, items)
		h.applyBalanceSnapshots(items)
		h.applyAccountLinks(r.Context(), siteID, items)
		return platform.PageResult[AccountAdminView]{Items: items, More: end < len(all), Pages: pages}, nil
	}
	result, err := siteQueryPage(h, r.Context(), siteID, "pool.accounts.list", page, params, projectPoolAccount)
	if err == nil {
		h.withDayStats(r.Context(), siteID, result.Items)
		h.applyBalanceSnapshots(result.Items)
		h.applyAccountLinks(r.Context(), siteID, result.Items)
	}
	return result, err
}

func (h *handler) adminAccountDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	raw, err := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	if err != nil {
		return err
	}
	views := []AccountAdminView{view}
	h.applyBalanceSnapshots(views)
	h.applyAccountLinks(r.Context(), siteID, views)
	return platform.Send(w, http.StatusOK, views[0], nil)
}

func (h *handler) createAdminAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[accountWriteInput](r)
	if err != nil {
		return err
	}
	body, err := input.toBody(true, h.s.EnsurePlatforms().ValidAccountPlatform)
	if err != nil {
		return err
	}
	raw, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.create", nil, nil, body, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	if err == nil && input.ConsoleURL != nil {
		saved, saveErr := h.saveAccountLink(r.Context(), siteID, view.ID, *input.ConsoleURL)
		if saveErr != nil {
			return saveErr
		}
		view.ConsoleURL = saved
	}
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) updateAdminAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[accountWriteInput](r)
	if err != nil {
		return err
	}
	body, err := input.toBody(false, h.s.EnsurePlatforms().ValidAccountPlatform)
	if err != nil {
		return err
	}
	params := idPathParams(id)
	if len(body) == 0 && input.ConsoleURL != nil {
		saved, saveErr := h.saveAccountLink(r.Context(), siteID, id, *input.ConsoleURL)
		if saveErr != nil {
			return saveErr
		}
		raw, getErr := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", params, nil, poolReadTimeout)
		if getErr != nil {
			return getErr
		}
		view, projErr := projectPoolAccount(raw)
		if projErr != nil {
			return projErr
		}
		view.ConsoleURL = saved
		return platform.Send(w, http.StatusOK, view, nil)
	}
	if len(input.Credentials) > 0 {
		body["credentials"] = sanitizeCredentialsPatch(input.Credentials)
	}
	if input.Extra != nil {
		extraPatch := map[string]any{}
		input.Extra.applyToPatch(extraPatch)
		if len(extraPatch) > 0 {
			body["extra"] = extraPatch
		}
	}
	raw, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.update", params, nil, body, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	if err == nil {
		if input.ConsoleURL != nil {
			saved, saveErr := h.saveAccountLink(r.Context(), siteID, id, *input.ConsoleURL)
			if saveErr != nil {
				return saveErr
			}
			view.ConsoleURL = saved
		} else {
			views := []AccountAdminView{view}
			h.applyAccountLinks(r.Context(), siteID, views)
			view = views[0]
		}
	}
	return platform.Send(w, http.StatusOK, view, err)
}

func sanitizeCredentialsPatch(patch map[string]any) map[string]any {
	secretKeys := map[string]bool{
		"api_key": true, "secret_access_key": true, "session_token": true,
		"service_account_json": true, "refresh_token": true, "access_token": true,
	}
	out := make(map[string]any, len(patch))
	for key, value := range patch {
		if secretKeys[key] {
			if s, ok := value.(string); ok && strings.TrimSpace(s) == "" {
				continue
			}
		}
		out[key] = value
	}
	return out
}

func (h *handler) deleteAdminAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	if _, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.account.delete", idPathParams(id), nil, nil, "", poolWriteTimeout); err != nil {
		return err
	}
	h.deleteAccountLink(r.Context(), siteID, id)
	return platform.Send(w, http.StatusOK, struct{}{}, nil)
}

func (h *handler) duplicateAdminAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Operation string `json:"operation_id,omitempty"`
	}](r)
	if err != nil || len(input.Operation) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	raw, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.duplicate", idPathParams(id), nil, nil, input.Operation, poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) previewUpstreamBillingGroup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		AccountID int64  `json:"account_id,omitempty"`
		Platform  string `json:"platform,omitempty"`
		BaseURL   string `json:"base_url,omitempty"`
		APIKey    string `json:"api_key,omitempty"`
		ProxyID   *int64 `json:"proxy_id,omitempty"`
	}](r)
	if err != nil {
		return err
	}
	if input.AccountID < 0 || (input.ProxyID != nil && *input.ProxyID <= 0) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	body := map[string]any{}
	if input.AccountID > 0 {
		if strings.TrimSpace(input.Platform) != "" || strings.TrimSpace(input.BaseURL) != "" || strings.TrimSpace(input.APIKey) != "" || input.ProxyID != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body["account_id"] = input.AccountID
	} else {
		plat := strings.TrimSpace(input.Platform)
		baseURL := strings.TrimSpace(input.BaseURL)
		apiKey := strings.TrimSpace(input.APIKey)
		if plat == "" || baseURL == "" || apiKey == "" || !h.s.EnsurePlatforms().ValidAccountPlatform(plat) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body["platform"] = plat
		body["base_url"] = baseURL
		body["api_key"] = apiKey
		if input.ProxyID != nil {
			body["proxy_id"] = *input.ProxyID
		}
	}
	view, err := siteMutateAs[sitecall.PoolUpstreamGroupPreviewView](h, r.Context(), siteID, "pool.account.upstream_billing_group_preview", nil, nil, body, "", poolReadTimeout)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) checkMixedChannel(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Platform  string  `json:"platform"`
		GroupIDs  []int64 `json:"group_ids"`
		AccountID *int64  `json:"account_id,omitempty"`
	}](r)
	if err != nil || input.Platform == "" || len(input.GroupIDs) == 0 || len(input.GroupIDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	res, err := siteMutateAs[sitecall.PoolMixedChannelView](h, r.Context(), siteID, "pool.account.check_mixed", nil, nil, input, "", poolReadTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) accountAction(endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		raw, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, endpointID, idPathParams(id), nil, nil, "", poolWriteTimeout)
		if err != nil {
			return err
		}
		view, err := projectPoolAccount(raw)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func (h *handler) refreshAdminAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	params := idPathParams(id)
	if _, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.account.refresh", params, nil, nil, "", poolWriteTimeout); err != nil {
		return err
	}
	raw, err := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", params, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) clearTempUnschedulable(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.account.clear_temp_unsched", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}
