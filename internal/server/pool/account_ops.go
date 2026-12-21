package pool

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type quotaView struct {
	Usage *float64   `json:"percent_used"`
	Reset *string    `json:"resets_at"`
}

type accountQuotaView struct {
	Five             *quotaView `json:"five_hours"`
	Week             *quotaView `json:"week"`
	SonnetWeek       *quotaView `json:"sonnet_week,omitempty"`
	GeminiDaily      *quotaView `json:"gemini_daily,omitempty"`
	GeminiProDaily   *quotaView `json:"gemini_pro_daily,omitempty"`
	GeminiFlashDaily *quotaView `json:"gemini_flash_daily,omitempty"`
	ThirtyDay        *quotaView `json:"thirty_day,omitempty"`
	SubscriptionTier string     `json:"subscription_tier,omitempty"`
	NeedsReauth      bool       `json:"needs_reauth,omitempty"`
	IsBanned         bool       `json:"is_banned,omitempty"`
	NeedsVerify      bool       `json:"needs_verify,omitempty"`
}

func projectPoolQuotaInfo(raw sitecall.PoolAccountQuotaView) accountQuotaView {
	project := func(window *sitecall.PoolQuotaWindow) *quotaView {
		if window == nil {
			return nil
		}
		usage := window.Utilization
		if window.UtilizationUnknown {
			usage = nil
		}
		var reset *string
		if window.ResetsAt != nil {
			s := window.ResetsAt.UTC().Format("2006-01-02T15:04:05Z07:00")
			reset = &s
		}
		return &quotaView{Usage: usage, Reset: reset}
	}
	return accountQuotaView{
		Five:             project(raw.FiveHour),
		Week:             project(raw.SevenDay),
		SonnetWeek:       project(raw.SevenDaySonnet),
		GeminiDaily:      project(raw.GeminiDaily),
		GeminiProDaily:   project(raw.GeminiProDaily),
		GeminiFlashDaily: project(raw.GeminiFlashDaily),
		ThirtyDay:        project(raw.ThirtyDay),
		SubscriptionTier: raw.SubscriptionTier,
		NeedsReauth:      raw.NeedsReauth,
		IsBanned:         raw.IsBanned,
		NeedsVerify:      raw.NeedsVerify,
	}
}

func (h *handler) accountQuota(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	source := "passive"
	if r.URL.Query().Get("source") == "active" {
		source = "active"
	}
	raw, err := siteQueryAs[sitecall.PoolAccountQuotaView](h, r.Context(), siteID, "pool.account.usage", idPathParams(id), url.Values{"source": {source}}, poolReadTimeout)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, projectPoolQuotaInfo(raw))
	return nil
}

func (h *handler) scheduleAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		On *bool `json:"schedulable"`
	}](r)
	if err != nil {
		return err
	}
	if input.On == nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	params := idPathParams(id)
	if _, err := siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.account.schedule", params, nil, input, "", poolWriteTimeout); err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", params, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if data.ID != id || data.Schedulable == nil {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if *data.Schedulable != *input.On {
		return platform.Fail(http.StatusConflict, "schedule_changed")
	}
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}

func (h *handler) testAccount(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if _, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite); err != nil {
		return err
	}
	if _, err := platform.PathID(r, "id"); err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Model string `json:"model_id,omitempty"`
	}](r)
	if err != nil || len(input.Model) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	// Live SSE streaming over Gate site.mutate is not supported in this protocol version.
	return platform.Fail(http.StatusNotImplemented, "not_implemented")
}

func (h *handler) refreshAccountBalance(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	raw, err := siteQueryAs[sitecall.PoolAccountBalanceView](h, r.Context(), siteID, "pool.account.balance", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if !raw.Success {
		return platform.Fail(http.StatusBadGateway, "balance_unavailable")
	}
	currency := strings.ToUpper(strings.TrimSpace(raw.Currency))
	if currency == "" {
		currency = "CNY"
	}
	cleanBalances := make([]core.AccountBalanceItem, 0, len(raw.Balances))
	for _, entry := range raw.Balances {
		c := strings.ToUpper(strings.TrimSpace(entry.Currency))
		if c == "" {
			c = currency
		}
		cleanBalances = append(cleanBalances, core.AccountBalanceItem{Currency: c, BalanceMicros: entry.BalanceMicros})
	}
	available := raw.Available
	var fetched *int64
	if raw.FetchedAt > 0 {
		fetched = &raw.FetchedAt
	}
	platform.WriteJSON(w, http.StatusOK, core.AccountBalanceView{
		Currency:      currency,
		BalanceMicros: raw.BalanceMicros,
		Available:     &available,
		Balances:      cleanBalances,
		FetchedAt:     fetched,
	})
	return nil
}

func (h *handler) adminAccountStats(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	days := 7
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		days, err = strconv.Atoi(raw)
		if err != nil || days < 1 || days > 90 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	stats, err := siteQueryAs[sitecall.PoolAccountStatsView](h, r.Context(), siteID, "pool.account.stats", idPathParams(id), url.Values{"days": {strconv.Itoa(days)}}, poolReadTimeout)
	return platform.Send(w, http.StatusOK, stats, err)
}

func (h *handler) adminAccountModels(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	models, err := siteQueryAs[[]sitecall.PoolModelOption](h, r.Context(), siteID, "pool.account.models", idPathParams(id), nil, poolReadTimeout)
	if err == nil && models == nil {
		models = []sitecall.PoolModelOption{}
	}
	return platform.Send(w, http.StatusOK, models, err)
}

func (h *handler) syncAdminAccountModels(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	res, err := siteMutateAs[sitecall.PoolModelsListView](h, r.Context(), siteID, "pool.account.models_sync", idPathParams(id), nil, nil, "", poolSyncTimeout)
	if err == nil && res.Models == nil {
		res.Models = []string{}
	}
	return platform.Send(w, http.StatusOK, res, err)
}
