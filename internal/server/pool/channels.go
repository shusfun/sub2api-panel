package pool

import (
	"errors"
	"net/http"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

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
	rows, err := siteQueryPage(h, r.Context(), siteID, "pool.monitor.rules.list", page, query, func(row sitecall.PoolMonitorSummaryView) (sitecall.PoolMonitorSummaryView, error) {
		return row, platform.RequiredID(row.ID)
	})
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
	row, err := siteQueryAs[sitecall.PoolMonitorRuleView](h, r.Context(), siteID, "pool.monitor.rule.get", idPathParams(id), nil, poolReadTimeout)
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
	isMonitorDisabled := func(err error) bool {
		var p *platform.Problem
		return errors.As(err, &p) && p.Code == "channel_monitor_disabled"
	}
	if mode == "v2" {
		data, err := siteQueryAs[sitecall.PoolMonitorMatrixView](h, r.Context(), siteID, "pool.monitor.matrix", nil, map[string][]string{"group_by": {"group"}}, poolReadTimeout)
		if err != nil {
			if isMonitorDisabled(err) {
				view.Enabled = false
				return platform.Send(w, http.StatusOK, view, nil)
			}
			return err
		}
		view.Health = append(view.Health, data.Items...)
	} else {
		data, err := siteQueryAs[sitecall.PoolPage[sitecall.PoolMonitorSummaryView]](h, r.Context(), siteID, "pool.monitor.rules.list", nil, map[string][]string{"page": {"1"}, "page_size": {"20"}}, poolReadTimeout)
		if err != nil {
			if isMonitorDisabled(err) {
				view.Enabled = false
				return platform.Send(w, http.StatusOK, view, nil)
			}
			return err
		}
		view.Active = append(view.Active, data.Items...)
	}
	return platform.Send(w, http.StatusOK, view, nil)
}
