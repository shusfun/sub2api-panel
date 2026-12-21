package pool

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	monitorSettingsCacheMax = 1024
	monitorSettingsCacheTTL = 60 * time.Second
)

type cachedMonitorSettings struct {
	settings  sitecall.PoolPublicSettingsView
	expiresAt time.Time
}

// monitorSettingsCache is a bounded, lock-safe, idle-zero-write cache for per-site
// channel monitor switches so read endpoints skip monitor calls when disabled.
type monitorSettingsCache struct {
	mu      sync.Mutex
	entries map[int64]cachedMonitorSettings
}

func (c *monitorSettingsCache) get(siteID int64, now time.Time) (sitecall.PoolPublicSettingsView, bool) {
	if c == nil || siteID <= 0 {
		return sitecall.PoolPublicSettingsView{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		return sitecall.PoolPublicSettingsView{}, false
	}
	entry, ok := c.entries[siteID]
	if !ok {
		return sitecall.PoolPublicSettingsView{}, false
	}
	if now.After(entry.expiresAt) {
		delete(c.entries, siteID)
		return sitecall.PoolPublicSettingsView{}, false
	}
	return entry.settings, true
}

func (c *monitorSettingsCache) set(siteID int64, settings sitecall.PoolPublicSettingsView, now time.Time) {
	if c == nil || siteID <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[int64]cachedMonitorSettings)
	}
	if _, exists := c.entries[siteID]; !exists && len(c.entries) >= monitorSettingsCacheMax {
		for k, v := range c.entries {
			if now.After(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= monitorSettingsCacheMax {
			removed := 0
			for k := range c.entries {
				delete(c.entries, k)
				removed++
				if removed >= monitorSettingsCacheMax/8 {
					break
				}
			}
		}
	}
	c.entries[siteID] = cachedMonitorSettings{settings: settings, expiresAt: now.Add(monitorSettingsCacheTTL)}
}

func (c *monitorSettingsCache) setDisabled(siteID int64, mode string, now time.Time) {
	c.set(siteID, sitecall.PoolPublicSettingsView{ChannelMonitor: false, MonitorMode: mode}, now)
}

func isChannelMonitorDisabled(err error) bool {
	var p *platform.Problem
	return errors.As(err, &p) && p.Code == "channel_monitor_disabled"
}

func (h *handler) cachedMonitorSettings(ctx context.Context, siteID int64) (sitecall.PoolPublicSettingsView, bool) {
	if h == nil || h.s == nil || h.s.GateHub == nil || siteID <= 0 {
		return sitecall.PoolPublicSettingsView{}, false
	}
	now := time.Now()
	if settings, ok := h.monitorCache.get(siteID, now); ok {
		return settings, true
	}
	settings, err := siteQueryAs[sitecall.PoolPublicSettingsView](h, ctx, siteID, "pool.settings.public", nil, nil, poolReadTimeout)
	if err != nil {
		return sitecall.PoolPublicSettingsView{}, false
	}
	h.monitorCache.set(siteID, settings, now)
	return settings, true
}

const monitorRulesPath = "/admin/channel-monitors"

type channelRuleInput struct {
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	APIMode  string   `json:"api_mode,omitempty"`
	Endpoint *string  `json:"endpoint,omitempty"`
	Key      string   `json:"api_key,omitempty"`
	Model    *string  `json:"primary_model,omitempty"`
	Models   []string `json:"extra_models"`
	Group    string   `json:"group_name"`
	Enabled  bool     `json:"enabled"`
	Interval int      `json:"interval_seconds"`
	Jitter   int      `json:"jitter_seconds"`
	Check    string   `json:"check_mode"`
	Account  *int64   `json:"account_id,omitempty"`
}

func (h *handler) registerChannelAndPlazaRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/channel-monitor", false, h.channelMonitor)
	h.s.Route(mux, "GET /api"+monitorRulesPath, false, h.channelRules)
	h.s.Route(mux, "POST /api"+monitorRulesPath, false, h.channelRuleSave)
	h.s.Route(mux, "GET /api"+monitorRulesPath+"/{id}", false, h.channelRuleRead)
	h.s.Route(mux, "PUT /api"+monitorRulesPath+"/{id}", false, h.channelRuleSave)
	h.s.Route(mux, "DELETE /api"+monitorRulesPath+"/{id}", false, h.channelRuleDelete)
}

func (h *handler) channelRules(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "search", "provider")
	if err != nil {
		return err
	}
	settings, ok := h.cachedMonitorSettings(r.Context(), siteID)
	if ok && !settings.ChannelMonitor {
		zero := int64(0)
		return platform.Send(w, http.StatusOK, platform.PageResult[sitecall.PoolMonitorSummaryView]{
			Items: []sitecall.PoolMonitorSummaryView{},
			Pages: 0,
			Total: &zero,
		}, nil)
	}
	rows, err := siteQueryPage(h, r.Context(), siteID, "pool.monitor.rules.list", page, query, func(row sitecall.PoolMonitorSummaryView) (sitecall.PoolMonitorSummaryView, error) {
		return row, platform.RequiredID(row.ID)
	})
	if isChannelMonitorDisabled(err) {
		h.monitorCache.setDisabled(siteID, settings.MonitorMode, time.Now())
		zero := int64(0)
		return platform.Send(w, http.StatusOK, platform.PageResult[sitecall.PoolMonitorSummaryView]{
			Items: []sitecall.PoolMonitorSummaryView{},
			Pages: 0,
			Total: &zero,
		}, nil)
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) channelRuleRead(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	settings, ok := h.cachedMonitorSettings(r.Context(), siteID)
	if ok && !settings.ChannelMonitor {
		return platform.Fail(http.StatusForbidden, "channel_monitor_disabled")
	}
	row, err := siteQueryAs[sitecall.PoolMonitorRuleView](h, r.Context(), siteID, "pool.monitor.rule.get", idPathParams(id), nil, poolReadTimeout)
	if isChannelMonitorDisabled(err) {
		h.monitorCache.setDisabled(siteID, settings.MonitorMode, time.Now())
		return err
	}
	if err == nil && row.ID != id {
		err = platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) channelRuleSave(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[channelRuleInput](r)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.Name) == "" || input.Provider == "" || input.Interval < 15 || input.Interval > 3600 ||
		input.Jitter < 0 || input.Jitter >= input.Interval || input.Check != "probe" && input.Check != "quota" && input.Check != "quota_probe" ||
		input.Check != "probe" && (input.Account == nil || *input.Account < 1) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	endpointID, status := "pool.monitor.rule.create", http.StatusCreated
	var pathParams map[string]string
	if r.Method == http.MethodPut {
		id, pErr := platform.PathID(r, "id")
		if pErr != nil {
			return pErr
		}
		endpointID, status = "pool.monitor.rule.update", http.StatusOK
		pathParams = idPathParams(id)
	}
	row, err := siteMutateAs[sitecall.PoolMonitorRuleView](h, r.Context(), siteID, endpointID, pathParams, nil, input, "", poolWriteTimeout)
	if err == nil {
		err = platform.RequiredID(row.ID)
	}
	return platform.Send(w, status, row, err)
}

func (h *handler) channelRuleDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.monitor.rule.delete", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) channelMonitor(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	settings, err := siteQueryAs[sitecall.PoolPublicSettingsView](h, r.Context(), siteID, "pool.settings.public", nil, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	h.monitorCache.set(siteID, settings, time.Now())
	mode := "v1"
	if settings.MonitorMode == "v2" {
		mode = "v2"
	}
	view := struct {
		Enabled bool                              `json:"enabled"`
		Mode    string                            `json:"mode"`
		Active  []sitecall.PoolMonitorSummaryView `json:"active"`
		Health  []sitecall.PoolMonitorHealthItem  `json:"health"`
	}{
		Enabled: settings.ChannelMonitor,
		Mode:    mode,
		Active:  []sitecall.PoolMonitorSummaryView{},
		Health:  []sitecall.PoolMonitorHealthItem{},
	}
	if !settings.ChannelMonitor {
		return platform.Send(w, http.StatusOK, view, nil)
	}
	if mode == "v2" {
		data, err := siteQueryAs[sitecall.PoolMonitorMatrixView](h, r.Context(), siteID, "pool.monitor.matrix", nil, map[string][]string{"group_by": {"group"}}, poolReadTimeout)
		if err != nil {
			if isChannelMonitorDisabled(err) {
				h.monitorCache.setDisabled(siteID, mode, time.Now())
				view.Enabled = false
				return platform.Send(w, http.StatusOK, view, nil)
			}
			return err
		}
		view.Health = append(view.Health, data.Items...)
	} else {
		data, err := siteQueryAs[sitecall.PoolPage[sitecall.PoolMonitorSummaryView]](h, r.Context(), siteID, "pool.monitor.rules.list", nil, map[string][]string{"page": {"1"}, "page_size": {"20"}}, poolReadTimeout)
		if err != nil {
			if isChannelMonitorDisabled(err) {
				h.monitorCache.setDisabled(siteID, mode, time.Now())
				view.Enabled = false
				return platform.Send(w, http.StatusOK, view, nil)
			}
			return err
		}
		view.Active = append(view.Active, data.Items...)
	}
	return platform.Send(w, http.StatusOK, view, nil)
}
