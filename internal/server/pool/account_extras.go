package pool

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"sub2api-panel/ent/usageday"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type crsAccountInput struct {
	BaseURL string   `json:"base_url"`
	User    string   `json:"username"`
	Pass    string   `json:"password"`
	Proxies *bool    `json:"sync_proxies,omitempty"`
	NewIDs  []string `json:"selected_account_ids,omitempty"`
}

func (h *handler) syncCRSAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[crsAccountInput](r)
	if err != nil {
		return err
	}
	input.BaseURL, input.User = strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.User)
	address, err := url.Parse(input.BaseURL)
	if err != nil || address.Hostname() == "" || address.User != nil || address.Fragment != "" || address.RawQuery != "" ||
		address.ForceQuery || (address.Scheme != "http" && address.Scheme != "https") || input.User == "" || input.Pass == "" || len(input.NewIDs) > 1000 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.NewIDs {
		if strings.TrimSpace(id) != id || id == "" || len(id) > 200 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if strings.HasSuffix(r.URL.Path, "/preview") {
		result, qErr := siteMutateAs[sitecall.PoolCRSPreviewView](h, r.Context(), siteID, "pool.account.sync_crs_preview", nil, nil, input, "", poolSyncTimeout)
		return platform.Send(w, http.StatusOK, result, qErr)
	}
	result, qErr := siteMutateAs[sitecall.PoolCRSSyncResultView](h, r.Context(), siteID, "pool.account.sync_crs", nil, nil, input, "", poolSyncTimeout)
	return platform.Send(w, http.StatusOK, result, qErr)
}

func (h *handler) scheduledAccountTests(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	account, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	plans, err := siteQueryAs[[]sitecall.PoolTestPlanView](h, r.Context(), siteID, "pool.account.test_plans.list", idPathParams(account), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if plans == nil {
		plans = []sitecall.PoolTestPlanView{}
	}
	for _, plan := range plans {
		if plan.ID < 1 || plan.AccountID != account {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
	}
	platform.WriteJSON(w, http.StatusOK, plans)
	return nil
}

func (h *handler) editAccountTestPlan(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	action := platform.ActionPoolWrite
	if r.Method == http.MethodGet {
		action = platform.ActionPoolRead
	}
	siteID, err := h.resolvePoolSite(r, a.Operator, action)
	if err != nil {
		return err
	}
	account, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	type inputView struct {
		Model       string `json:"model_id,omitempty"`
		Cron        string `json:"cron_expression,omitempty"`
		Enabled     *bool  `json:"enabled,omitempty"`
		MaxResults  int    `json:"max_results,omitempty"`
		AutoRecover *bool  `json:"auto_recover,omitempty"`
	}
	if r.Method == http.MethodPost {
		input, err := platform.DecodeBody[inputView](r)
		if err != nil || strings.TrimSpace(input.Cron) == "" || len(input.Cron) > 100 || len(input.Model) > 200 || input.MaxResults < 0 || input.MaxResults > 1000 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		payload := map[string]any{"account_id": account}
		if input.Model != "" {
			payload["model_id"] = input.Model
		}
		payload["cron_expression"] = input.Cron
		if input.Enabled != nil {
			payload["enabled"] = *input.Enabled
		}
		if input.MaxResults > 0 {
			payload["max_results"] = input.MaxResults
		}
		if input.AutoRecover != nil {
			payload["auto_recover"] = *input.AutoRecover
		}
		result, err := siteMutateAs[sitecall.PoolTestPlanView](h, r.Context(), siteID, "pool.test_plans.create", nil, nil, payload, "", poolWriteTimeout)
		if err == nil && (result.ID < 1 || result.AccountID != account) {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		return platform.Send(w, http.StatusCreated, result, err)
	}
	plan, err := platform.PathID(r, "plan")
	if err != nil {
		return err
	}
	list, err := siteQueryAs[[]sitecall.PoolTestPlanView](h, r.Context(), siteID, "pool.account.test_plans.list", idPathParams(account), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	found := false
	for _, item := range list {
		if item.ID == plan && item.AccountID == account {
			found = true
			break
		}
	}
	if !found {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	planParams := map[string]string{"plan": strconv.FormatInt(plan, 10)}
	switch r.Method {
	case http.MethodGet:
		items, err := siteQueryAs[[]sitecall.PoolTestResultView](h, r.Context(), siteID, "pool.test_plans.results", planParams, url.Values{"limit": {"25"}}, poolReadTimeout)
		if err == nil && items == nil {
			items = []sitecall.PoolTestResultView{}
		}
		return platform.Send(w, http.StatusOK, items, err)
	case http.MethodPut:
		input, err := platform.DecodeBody[inputView](r)
		if err != nil || len(input.Cron) > 100 || len(input.Model) > 200 || input.MaxResults < 0 || input.MaxResults > 1000 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		result, err := siteMutateAs[sitecall.PoolTestPlanView](h, r.Context(), siteID, "pool.test_plans.update", planParams, nil, input, "", poolWriteTimeout)
		if err == nil && (result.ID != plan || result.AccountID != account) {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		return platform.Send(w, http.StatusOK, result, err)
	default:
		_, err := siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.test_plans.delete", planParams, nil, nil, "", poolWriteTimeout)
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}

func (h *handler) revertAccountProxy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.account.revert_proxy", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

type accountDayStat struct {
	Requests   int64
	Tokens     int64
	CostMicros int64
}

func (h *handler) accountDayStats(ctx context.Context, siteID int64, ids []int64) (map[int64]accountDayStat, error) {
	stats := map[int64]accountDayStat{}
	if h.s.Database == nil || siteID <= 0 || len(ids) == 0 {
		return stats, nil
	}
	day := h.todayLocalDay()
	rows, err := h.s.Database.UsageDay.Query().
		Where(
			usageday.SiteIDEQ(siteID),
			usageday.DayEQ(day),
			usageday.DimensionEQ(usageday.DimensionAccount),
			usageday.RefIDIn(ids...),
		).
		Limit(2000).
		All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		st := stats[row.RefID]
		st.Requests += row.Requests
		st.Tokens += row.InputTokens + row.OutputTokens + row.CacheReadTokens + row.CacheWriteTokens
		st.CostMicros += row.ActualMicros
		stats[row.RefID] = st
	}
	return stats, nil
}

func (h *handler) withDayStats(ctx context.Context, siteID int64, items []AccountAdminView) {
	if len(items) == 0 {
		return
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	h.withLedgerExtras(ctx, items, ids)
	fromDB := false
	if h.s.Database != nil && siteID > 0 {
		if stats, err := h.accountDayStats(ctx, siteID, ids); err == nil && len(stats) > 0 {
			fromDB = true
			for i := range items {
				if stat, ok := stats[items[i].ID]; ok {
					req := stat.Requests
					tok := stat.Tokens
					cost := stat.CostMicros
					items[i].TodayRequests = &req
					items[i].TodayTokens = &tok
					items[i].TodayCostMicros = &cost
				}
			}
		}
	}
	if fromDB || h.s.GateHub == nil || siteID <= 0 {
		return
	}
	batch, err := siteMutateAs[sitecall.PoolAccountTodayStatsBatchView](h, ctx, siteID, "pool.account.today_stats_batch", nil, nil, map[string]any{"account_ids": ids}, "", poolReadTimeout)
	if err != nil || batch.Stats == nil {
		return
	}
	for i := range items {
		stat, ok := batch.Stats[strconv.FormatInt(items[i].ID, 10)]
		if !ok {
			continue
		}
		tokens := stat.Tokens
		requests := stat.Requests
		cost := stat.UserCostMicros
		if cost == 0 && stat.CostMicros > 0 {
			cost = stat.CostMicros
		}
		items[i].TodayRequests = &requests
		items[i].TodayTokens = &tokens
		items[i].TodayCostMicros = &cost
	}
}
