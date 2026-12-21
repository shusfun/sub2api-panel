package system

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type RiskConfigView = sitecall.RiskConfigView
type RiskEngineView = sitecall.RiskEngineView
type RiskLogRow = sitecall.RiskLogRowView
type RiskKeyStatusView = sitecall.RiskKeyStatusView
type RiskStatusView = sitecall.RiskStatusView

type RiskExcludedAccountView = sitecall.RiskExcludedAccountView

func (h *handler) riskRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/risk-control/config", false, h.riskConfiguration)
	h.s.Route(mux, "PUT /api/admin/risk-control/config", false, h.riskConfiguration)
	h.s.Route(mux, "GET /api/admin/risk-control/accounts/search", false, h.riskSearchAccounts)
	h.s.Route(mux, "GET /api/admin/risk-control/logs", false, h.riskEntries)
	h.s.Route(mux, "POST /api/admin/risk-control/users/{id}/unban", false, h.riskUnban)
	h.s.Route(mux, "GET /api/admin/risk-control/status", false, h.riskStatus)
	h.s.Route(mux, "POST /api/admin/risk-control/api-keys/test", false, h.riskKeyTest)
	h.s.Route(mux, "DELETE /api/admin/risk-control/hashes", false, h.riskHashDelete)
	h.s.Route(mux, "DELETE /api/admin/risk-control/hashes/all", false, h.riskHashClear)
}

func (h *handler) riskConfiguration(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		row, err := siteQueryAs[RiskConfigView](h.s, r.Context(), siteID, "system.risk.config.get", nil, nil)
		return platform.Send(w, http.StatusOK, row, err)
	}
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Enabled            *bool    `json:"enabled"`
		SampleRate         *int     `json:"sample_rate,omitempty"`
		AllGroups          *bool    `json:"all_groups,omitempty"`
		GroupIDs           *[]int64 `json:"group_ids,omitempty"`
		ExcludedAccountIDs *[]int64 `json:"excluded_account_ids,omitempty"`
		AutoBan            *bool    `json:"auto_ban_enabled,omitempty"`
		Threshold          *int     `json:"ban_threshold,omitempty"`
		Engine             string   `json:"engine,omitempty"`
		Mode               string   `json:"mode,omitempty"`
		BaseURL            *string  `json:"base_url,omitempty"`
		Model              *string  `json:"model,omitempty"`
		Key                string   `json:"api_key,omitempty"`
		Timeout            *int     `json:"timeout_ms,omitempty"`
		NonHits            *bool    `json:"record_non_hits,omitempty"`
		Status             *int     `json:"block_status,omitempty"`
		Message            *string  `json:"block_message,omitempty"`
		HitDays            *int     `json:"hit_retention_days,omitempty"`
		OtherDays          *int     `json:"non_hit_retention_days,omitempty"`
	}](r)
	if err != nil {
		return err
	}
	if input.Enabled == nil || input.SampleRate != nil && (*input.SampleRate < 0 || *input.SampleRate > 100) ||
		input.Threshold != nil && *input.Threshold < 1 || input.GroupIDs != nil && len(*input.GroupIDs) > 1000 ||
		input.ExcludedAccountIDs != nil && len(*input.ExcludedAccountIDs) > 1000 ||
		input.Engine != "" && input.Engine != "openai" && input.Engine != "typesafe" ||
		input.Mode != "" && input.Mode != "off" && input.Mode != "observe" && input.Mode != "pre_block" ||
		input.Timeout != nil && *input.Timeout < 1 || input.Status != nil && (*input.Status < 400 || *input.Status > 599) ||
		input.HitDays != nil && *input.HitDays < 0 || input.OtherDays != nil && *input.OtherDays < 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.ExcludedAccountIDs != nil {
		for _, id := range *input.ExcludedAccountIDs {
			if id <= 0 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
	}
	row, err := siteMutateAs[RiskConfigView](h.s, r.Context(), siteID, "system.risk.config.update", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) riskSearchAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	raw := r.URL.Query()
	query := url.Values{}
	if search := strings.TrimSpace(raw.Get("search")); search != "" {
		if len(search) > 200 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		query.Set("search", search)
	}
	if allGroups := strings.TrimSpace(raw.Get("all_groups")); allGroups != "" {
		lower := strings.ToLower(allGroups)
		if lower != "true" && lower != "false" && lower != "1" && lower != "0" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		query.Set("all_groups", lower)
	}
	if groupIDs := strings.TrimSpace(raw.Get("group_ids")); groupIDs != "" {
		for _, part := range strings.Split(groupIDs, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			gid, parseErr := strconv.ParseInt(part, 10, 64)
			if parseErr != nil || gid <= 0 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		query.Set("group_ids", groupIDs)
	}
	if rawLimit := strings.TrimSpace(raw.Get("limit")); rawLimit != "" {
		limit, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil || limit < 1 || limit > 100 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	rows, err := siteQueryAs[[]RiskExcludedAccountView](h.s, r.Context(), siteID, "system.risk.accounts.search", nil, query)
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) riskEntries(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "search", "group_id", "result")
	if err != nil {
		return err
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	raw, err := siteQueryAs[sitecall.OfficialPageView[RiskLogRow]](h.s, r.Context(), siteID, "system.risk.logs.list", nil, query)
	if err != nil {
		return err
	}
	rows, err := toPageResult(raw, page, func(row RiskLogRow) (RiskLogRow, error) {
		return row, platform.RequiredID(row.ID)
	})
	if err == nil && len(rows.Items) > 0 {
		var missing []int64
		for _, item := range rows.Items {
			if strings.TrimSpace(item.Email) == "" && item.UserID != nil && *item.UserID > 0 {
				missing = append(missing, *item.UserID)
			}
		}
		if len(missing) > 0 {
			labels := h.resolveSiteUserLabels(r.Context(), siteID, missing)
			for i := range rows.Items {
				if strings.TrimSpace(rows.Items[i].Email) == "" && rows.Items[i].UserID != nil {
					rows.Items[i].Email = labels[*rows.Items[i].UserID]
				}
			}
		}
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) riskUnban(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.risk.user_unban", map[string]string{"id": strconv.FormatInt(id, 10)}, nil, nil, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) riskStatus(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	row, err := siteQueryAs[RiskStatusView](h.s, r.Context(), siteID, "system.risk.status.get", nil, nil)
	return platform.Send(w, http.StatusOK, row, err)
}

type riskKeyTestInput struct {
	Engine  string   `json:"engine,omitempty"`
	Keys    []string `json:"api_keys,omitempty"`
	BaseURL string   `json:"base_url,omitempty"`
	Model   string   `json:"model,omitempty"`
	Timeout int      `json:"timeout_ms,omitempty"`
	Prompt  string   `json:"prompt,omitempty"`
}

func (h *handler) riskKeyTest(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[riskKeyTestInput](r)
	if err != nil {
		return err
	}
	if input.Engine != "" && input.Engine != "openai" && input.Engine != "typesafe" || len(input.Keys) > 50 ||
		len(input.BaseURL) > 500 || len(input.Model) > 200 || len(input.Prompt) > 4000 || input.Timeout < 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	row, err := siteMutateAs[sitecall.RiskKeyTestView](h.s, r.Context(), siteID, "system.risk.api_keys.test", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) riskHashDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		InputHash string `json:"input_hash"`
		backupAuthorization
	}](r)
	if err != nil {
		return err
	}
	if input.InputHash == "" || len(input.InputHash) > 128 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.backupStepUp(r, a, input.backupAuthorization); err != nil {
		return err
	}
	row, err := siteMutateAs[sitecall.DeletedBoolView](h.s, r.Context(), siteID, "system.risk.hashes.delete", nil, nil, map[string]string{"input_hash": input.InputHash}, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) riskHashClear(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[backupAuthorization](r)
	if err != nil {
		return err
	}
	if err := h.backupStepUp(r, a, input); err != nil {
		return err
	}
	row, err := siteMutateAs[sitecall.DeletedCountView](h.s, r.Context(), siteID, "system.risk.hashes.clear", nil, nil, nil, "")
	return platform.Send(w, http.StatusOK, row, err)
}
