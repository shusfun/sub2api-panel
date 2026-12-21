package pool

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) registerGroupRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/groups", false, h.adminGroups)
	h.s.Route(mux, "GET /api/admin/groups/all", false, h.adminAllGroups)
	h.s.Route(mux, "GET /api/admin/groups/live-capability", false, h.adminGroupLiveCapability)
	h.s.Route(mux, "PUT /api/admin/groups/sort-order", false, h.updateGroupSortOrder)
	h.s.Route(mux, "GET /api/admin/groups/{id}", false, h.adminGroupDetail)
	h.s.Route(mux, "POST /api/admin/groups", false, h.createAdminGroup)
	h.s.Route(mux, "PUT /api/admin/groups/{id}", false, h.updateAdminGroup)
	h.s.Route(mux, "DELETE /api/admin/groups/{id}", false, h.deleteAdminGroup)
	h.s.Route(mux, "POST /api/admin/groups/{id}/duplicate", false, h.duplicateAdminGroup)
	h.s.Route(mux, "GET /api/admin/groups/{id}/stats", false, h.adminGroupStats)
	h.s.Route(mux, "GET /api/admin/groups/{id}/keys", false, h.adminGroupKeys)
	h.s.Route(mux, "GET /api/admin/groups/{id}/model-candidates", false, h.adminGroupModelCandidates)
	h.s.Route(mux, "GET /api/admin/groups/{id}/rate-multipliers", false, h.getGroupRateMultipliers)
	h.s.Route(mux, "PUT /api/admin/groups/{id}/rate-multipliers", false, h.setGroupRateMultipliers)
	h.s.Route(mux, "DELETE /api/admin/groups/{id}/rate-multipliers", false, h.clearGroupRateMultipliers)
	h.s.Route(mux, "PUT /api/admin/groups/{id}/rpm-overrides", false, h.setGroupRPMOverrides)
	h.s.Route(mux, "DELETE /api/admin/groups/{id}/rpm-overrides", false, h.clearGroupRPMOverrides)
	h.s.Route(mux, "GET /api/admin/groups/{id}/composite-routes", false, h.listCompositeRoutes)
	h.s.Route(mux, "POST /api/admin/groups/{id}/composite-routes", false, h.createCompositeRoute)
	h.s.Route(mux, "POST /api/admin/groups/{id}/composite-routes/preview", false, h.previewCompositeRoute)
	h.s.Route(mux, "PUT /api/admin/groups/{id}/composite-routes/{route}", false, h.updateCompositeRoute)
	h.s.Route(mux, "DELETE /api/admin/groups/{id}/composite-routes/{route}", false, h.deleteCompositeRoute)
	h.s.Route(mux, "GET /api/admin/channels", false, h.listChannels)
	h.s.Route(mux, "GET /api/admin/channels/model-pricing", false, h.getChannelModelDefaultPricing)
	h.s.Route(mux, "GET /api/admin/channels/sync-models", false, h.syncChannelPricingModels)
	h.s.Route(mux, "GET /api/admin/channels/{id}", false, h.getChannel)
	h.s.Route(mux, "POST /api/admin/channels", false, h.createChannel)
	h.s.Route(mux, "PUT /api/admin/channels/{id}", false, h.updateChannel)
	h.s.Route(mux, "DELETE /api/admin/channels/{id}", false, h.deleteChannel)
}

func projectPoolGroup(g sitecall.PoolGroupView) (adminGroupView, error) {
	if g.ID < 1 || g.Name == "" || g.Platform == "" || g.RateMultiplier < 0 {
		return adminGroupView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	desc := ""
	if g.Description != nil {
		desc = *g.Description
	}
	allowlist := modelAllowlistWire{Models: []string{}}
	if g.ModelAllowlist != nil {
		allowlist.Enabled = g.ModelAllowlist.Enabled
		if g.ModelAllowlist.Models != nil {
			allowlist.Models = g.ModelAllowlist.Models
		}
	}
	pricing := convertPoolModelPricing(g.ModelPricing)
	subType := g.SubscriptionType
	if subType == "" {
		subType = "standard"
	}
	errorCount := g.AccountCount - g.ActiveAccountCount - g.RateLimitedAccountCount
	if errorCount < 0 {
		errorCount = 0
	}
	return adminGroupView{
		ID: g.ID, Name: g.Name, Description: desc, Platform: g.Platform,
		RateMultiplier: g.RateMultiplier, RPMLimit: g.RPMLimit, IsExclusive: g.IsExclusive,
		Status: g.Status, SubscriptionType: subType,
		DailyLimitMicros: g.DailyLimitMicros, WeeklyLimitMicros: g.WeeklyLimitMicros, MonthlyLimitMicros: g.MonthlyLimitMicros,
		LongContextPricing: g.LongContextPricing,
		PeakRateEnabled:    g.PeakRateEnabled, PeakStart: g.PeakStart, PeakEnd: g.PeakEnd, PeakRateMultiplier: g.PeakRateMultiplier,
		FallbackGroupID: g.FallbackGroupID, InvalidFallbackGroupID: g.InvalidFallbackGroupID,
		ClaudeCodeOnly: g.ClaudeCodeOnly, RequireOAuthOnly: g.RequireOAuthOnly,
		AllowMessagesDispatch: g.AllowMessagesDispatch, AllowBatchImageGeneration: g.AllowBatchImageGeneration, DefaultMappedModel: g.DefaultMappedModel,
		MaxReasoningEffort: g.MaxReasoningEffort, ModelAllowlist: allowlist, ModelPricing: pricing,
		AccountCount: g.AccountCount, ActiveAccountCount: g.ActiveAccountCount,
		RateLimitedAccountCount: g.RateLimitedAccountCount, ErrorAccountCount: errorCount,
		Health: "unavailable", SortOrder: g.SortOrder, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}, nil
}

func convertPoolModelPricing(src []sitecall.PoolModelPricing) []channelModelPricing {
	if len(src) == 0 {
		return []channelModelPricing{}
	}
	out := make([]channelModelPricing, len(src))
	for i, p := range src {
		var intervals []channelPricingInterval
		if len(p.Intervals) > 0 {
			intervals = make([]channelPricingInterval, len(p.Intervals))
			for j, iv := range p.Intervals {
				intervals[j] = channelPricingInterval{
					ID: iv.ID, MinTokens: iv.MinTokens, MaxTokens: iv.MaxTokens, TierLabel: iv.TierLabel,
					InputPrice: iv.InputPrice, OutputPrice: iv.OutputPrice,
					CacheWritePrice: iv.CacheWritePrice, CacheReadPrice: iv.CacheReadPrice,
					InputMultiplier: iv.InputMultiplier, OutputMultiplier: iv.OutputMultiplier,
					CacheWriteMultiplier: iv.CacheWriteMultiplier, CacheReadMultiplier: iv.CacheReadMultiplier,
					PerRequestPrice: iv.PerRequestPrice, SortOrder: iv.SortOrder,
				}
			}
		}
		var tp *channelTimePricing
		if p.TimePricing != nil {
			periods := make([]channelTimePeriod, len(p.TimePricing.Periods))
			for j, per := range p.TimePricing.Periods {
				periods[j] = channelTimePeriod{StartTime: per.StartTime, EndTime: per.EndTime, Multiplier: per.Multiplier}
			}
			tp = &channelTimePricing{
				Timezone: p.TimePricing.Timezone, WeekdaysOnly: p.TimePricing.WeekdaysOnly, Periods: periods,
			}
		}
		out[i] = channelModelPricing{
			ID: p.ID, Platform: p.Platform, Models: p.Models, BillingMode: p.BillingMode,
			InputPrice: p.InputPrice, OutputPrice: p.OutputPrice,
			CacheWritePrice: p.CacheWritePrice, CacheReadPrice: p.CacheReadPrice,
			ImageInputPrice: p.ImageInputPrice, ImageOutPrice: p.ImageOutPrice,
			PerRequestPrice: p.PerRequestPrice, Intervals: intervals, TimePricing: tp,
		}
	}
	return out
}

func (h *handler) enrichAdminGroups(r *http.Request, siteID int64, items []adminGroupView) []adminGroupView {
	if len(items) == 0 {
		return items
	}
	capMap := make(map[int64]sitecall.PoolGroupCapacityView)
	if h.s.GateHub != nil && siteID > 0 {
		if capacities, err := siteQueryAs[[]sitecall.PoolGroupCapacityView](h, r.Context(), siteID, "pool.groups.capacity", nil, nil, poolReadTimeout); err == nil {
			for _, c := range capacities {
				capMap[c.GroupID] = c
			}
		}
	}
	usageMap := make(map[int64]sitecall.PoolGroupUsageView)
	if h.s.GateHub != nil && siteID > 0 {
		if usageRows, err := siteQueryAs[[]sitecall.PoolGroupUsageView](h, r.Context(), siteID, "pool.groups.usage_summary", nil, nil, poolReadTimeout); err == nil {
			for _, u := range usageRows {
				usageMap[u.GroupID] = u
			}
		}
	}
	type healthEntry struct {
		Health string
		Score  *float64
	}
	healthMap := make(map[int64]healthEntry)
	if h.s.GateHub != nil && siteID > 0 {
		if settings, ok := h.cachedMonitorSettings(r.Context(), siteID); ok && settings.ChannelMonitor && settings.MonitorMode == "v2" {
			monitor, err := siteQueryAs[sitecall.PoolMonitorMatrixView](h, r.Context(), siteID, "pool.monitor.matrix", nil, url.Values{"range": {"24h"}, "group_by": {"platform_group"}}, poolReadTimeout)
			if err == nil {
				for _, item := range monitor.Items {
					if item.GroupID != nil && *item.GroupID > 0 {
						healthMap[*item.GroupID] = healthEntry{Health: item.Health.Overall, Score: item.Health.Score}
					}
				}
			} else if isChannelMonitorDisabled(err) {
				h.monitorCache.setDisabled(siteID, settings.MonitorMode, time.Now())
			}
		}
	}
	for i := range items {
		id := items[i].ID
		if c, ok := capMap[id]; ok {
			items[i].ConcurrencyUsed, items[i].ConcurrencyMax = c.ConcurrencyUsed, c.ConcurrencyMax
			items[i].RPMUsed, items[i].RPMMax = c.RPMUsed, c.RPMMax
		}
		if u, ok := usageMap[id]; ok {
			items[i].TodayCostMicros, items[i].TotalCostMicros = u.TodayCostMicros, u.TotalCostMicros
		}
		if hv, ok := healthMap[id]; ok && hv.Health != "" {
			items[i].Health, items[i].HealthScore = hv.Health, hv.Score
		}
	}
	h.applyFallbackGroupHealth(r.Context(), siteID, items)
	return items
}

func (h *handler) adminGroups(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "search", "platform", "status", "is_exclusive", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	rows, err := siteQueryPage(h, r.Context(), siteID, "pool.groups.list", page, params, projectPoolGroup)
	if err == nil {
		rows.Items = h.enrichAdminGroups(r, siteID, rows.Items)
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

type groupOptionView struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	Platform         string   `json:"platform"`
	RateMultiplier   float64  `json:"rate_multiplier"`
	Status           string   `json:"status"`
	SubscriptionType string   `json:"subscription_type"`
	IsExclusive      bool     `json:"is_exclusive"`
	AccountCount     int64    `json:"account_count"`
	ActiveAccounts   int64    `json:"active_account_count"`
	RateLimitedCount int64    `json:"rate_limited_account_count"`
	Health           string   `json:"health"`
	HealthScore      *float64 `json:"health_score"`
}

func (h *handler) adminAllGroups(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	query := url.Values{"include_inactive": {"true"}}
	if plat := strings.TrimSpace(r.URL.Query().Get("platform")); plat != "" {
		if len(plat) > 50 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		query.Set("platform", plat)
	}
	rows, err := siteQueryAs[[]sitecall.PoolGroupView](h, r.Context(), siteID, "pool.groups.all", nil, query, poolReadTimeout)
	if err != nil {
		return err
	}
	projected, err := platform.ProjectList(rows, projectPoolGroup)
	if err != nil {
		return err
	}
	projected = h.enrichAdminGroups(r, siteID, projected)
	out := make([]groupOptionView, 0, len(projected))
	for _, g := range projected {
		out = append(out, groupOptionView{
			ID: g.ID, Name: g.Name, Platform: g.Platform, RateMultiplier: g.RateMultiplier,
			Status: g.Status, SubscriptionType: g.SubscriptionType, IsExclusive: g.IsExclusive,
			AccountCount: g.AccountCount, ActiveAccounts: g.ActiveAccountCount,
			RateLimitedCount: g.RateLimitedAccountCount, Health: g.Health, HealthScore: g.HealthScore,
		})
	}
	platform.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (h *handler) adminGroupDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	raw, err := siteQueryAs[sitecall.PoolGroupView](h, r.Context(), siteID, "pool.group.get", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolGroup(raw)
	if err != nil {
		return err
	}
	enriched := h.enrichAdminGroups(r, siteID, []adminGroupView{view})
	platform.WriteJSON(w, http.StatusOK, enriched[0])
	return nil
}

func (h *handler) createAdminGroup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[groupInput](r)
	if err != nil {
		return err
	}
	body, err := input.toBody(true)
	if err != nil {
		return err
	}
	created, err := siteMutateAs[sitecall.PoolGroupView](h, r.Context(), siteID, "pool.group.create", nil, nil, body, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolGroup(created)
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) updateAdminGroup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[groupInput](r)
	if err != nil {
		return err
	}
	body, err := input.toBody(false)
	if err != nil {
		return err
	}
	updated, err := siteMutateAs[sitecall.PoolGroupView](h, r.Context(), siteID, "pool.group.update", idPathParams(id), nil, body, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolGroup(updated)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) deleteAdminGroup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.group.delete", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) duplicateAdminGroup(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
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
	created, err := siteMutateAs[sitecall.PoolGroupView](h, r.Context(), siteID, "pool.group.duplicate", idPathParams(id), nil, nil, input.Operation, poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolGroup(created)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) updateGroupSortOrder(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Updates []struct {
			ID        int64 `json:"id"`
			SortOrder int   `json:"sort_order"`
		} `json:"updates"`
	}](r)
	if err != nil || len(input.Updates) == 0 || len(input.Updates) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, item := range input.Updates {
		if item.ID < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.groups.sort_order", nil, nil, input, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

type adminGroupKeyView struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Masked          string `json:"masked"`
	Status          string `json:"status"`
	UserID          int64  `json:"user_id"`
	UserEmail       string `json:"user_email,omitempty"`
	QuotaMicros     int64  `json:"quota_micros"`
	QuotaUsedMicros int64  `json:"quota_used_micros"`
	TodayCostMicros *int64 `json:"today_actual_cost_micros,omitempty"`
	TotalCostMicros *int64 `json:"total_actual_cost_micros,omitempty"`
}

func (h *handler) adminGroupKeys(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	q := url.Values{
		"page":      {strconv.Itoa(page)},
		"page_size": {strconv.Itoa(platform.PageSize)},
	}
	input, err := siteQueryAs[sitecall.PoolPage[sitecall.PoolGroupKeyView]](h, r.Context(), siteID, "pool.group.keys", idPathParams(id), q, poolReadTimeout)
	if err != nil {
		return err
	}
	if input.Total != nil && *input.Total < 0 {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	pages := -1
	if input.Pages != nil {
		pages = *input.Pages
	} else if input.Total != nil {
		pages = int((*input.Total + int64(platform.PageSize) - 1) / int64(platform.PageSize))
	}
	if pages < 0 || len(input.Items) > platform.PageSize {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	items := make([]adminGroupKeyView, 0, len(input.Items))
	for _, k := range input.Items {
		if k.ID < 1 || k.UserID < 1 || k.Name == "" {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		items = append(items, adminGroupKeyView{
			ID:              k.ID,
			Name:            k.Name,
			Masked:          k.Masked,
			Status:          k.Status,
			UserID:          k.UserID,
			UserEmail:       k.UserEmail,
			QuotaMicros:     k.QuotaMicros,
			QuotaUsedMicros: k.QuotaUsedMicros,
		})
	}
	if len(items) > 0 && h.s != nil && h.s.Database != nil {
		var missing []int64
		for _, it := range items {
			if strings.TrimSpace(it.UserEmail) == "" && it.UserID > 0 {
				missing = append(missing, it.UserID)
			}
		}
		if len(missing) > 0 {
			labels := core.ResolveSiteUserLabels(r.Context(), h.s.Database, siteID, missing)
			for i := range items {
				if strings.TrimSpace(items[i].UserEmail) == "" {
					items[i].UserEmail = labels[items[i].UserID]
				}
			}
		}
	}
	return platform.Send(w, http.StatusOK, platform.PageResult[adminGroupKeyView]{
		Items: items,
		More:  page < pages,
		Pages: pages,
		Total: input.Total,
	}, nil)
}

func (h *handler) adminGroupModelCandidates(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.ParseNonNegativeID(r.PathValue("id"))
	if err != nil {
		return err
	}
	query := url.Values{}
	if plat := strings.TrimSpace(r.URL.Query().Get("platform")); plat != "" {
		if len(plat) > 50 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		query.Set("platform", plat)
	}
	res, err := siteQueryAs[sitecall.PoolModelsListView](h, r.Context(), siteID, "pool.group.model_candidates", idPathParams(id), query, poolReadTimeout)
	if err == nil && res.Models == nil {
		res.Models = []string{}
	}
	return platform.Send(w, http.StatusOK, res, err)
}

func (h *handler) getGroupRateMultipliers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := siteQueryAs[[]sitecall.PoolGroupRateMultiplierRow](h, r.Context(), siteID, "pool.group.rate_multipliers.get", idPathParams(id), nil, poolReadTimeout)
	if err == nil && rows == nil {
		rows = []sitecall.PoolGroupRateMultiplierRow{}
	}
	if err == nil && len(rows) > 0 && h.s != nil && h.s.Database != nil {
		var missing []int64
		for _, row := range rows {
			if strings.TrimSpace(row.UserEmail) == "" && row.UserID > 0 {
				missing = append(missing, row.UserID)
			}
		}
		if len(missing) > 0 {
			labels := core.ResolveSiteUserLabels(r.Context(), h.s.Database, siteID, missing)
			for i := range rows {
				if strings.TrimSpace(rows[i].UserEmail) == "" {
					rows[i].UserEmail = labels[rows[i].UserID]
				}
			}
		}
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) setGroupRateMultipliers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Entries []struct {
			UserID         int64   `json:"user_id"`
			RateMultiplier float64 `json:"rate_multiplier"`
			RPMOverride    *int    `json:"rpm_override,omitempty"`
		} `json:"entries"`
	}](r)
	if err != nil || len(input.Entries) == 0 || len(input.Entries) > 200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, item := range input.Entries {
		if item.UserID < 1 || item.RateMultiplier < 0 || item.RPMOverride != nil && *item.RPMOverride < 0 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.group.rate_multipliers.set", idPathParams(id), nil, input, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) clearGroupRateMultipliers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.group.rate_multipliers.clear", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}
