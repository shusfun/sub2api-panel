package system

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const promptAuditPath = "/admin/prompt-audit"

type promptConfigView = sitecall.PromptConfigView
type promptProbeResult = sitecall.PromptProbeResultView
type promptRuntime = sitecall.PromptRuntimeView
type promptEvent = sitecall.PromptEventView
type promptDeletePreview = sitecall.PromptDeletePreviewView
type promptDeleteResult = sitecall.PromptDeleteResultView

type promptEndpointInput struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	BaseURL    string `json:"base_url"`
	Model      string `json:"model"`
	Token      string `json:"token,omitempty"`
	ClearToken bool   `json:"clear_token"`
	TimeoutMS  int    `json:"timeout_ms"`
	InputLimit int    `json:"input_limit"`
	Enabled    bool   `json:"enabled"`
}

type promptConfigInput struct {
	ExpectedConfigVersion  int64                 `json:"expected_config_version"`
	Enabled                bool                  `json:"enabled"`
	BlockingEnabled        bool                  `json:"blocking_enabled"`
	BlockingLatestTurnOnly bool                  `json:"blocking_latest_turn_only"`
	StorePassEvents        bool                  `json:"store_pass_events"`
	Strategy               string                `json:"strategy"`
	WorkerCount            int                   `json:"worker_count"`
	QueueCapacity          int                   `json:"queue_capacity"`
	Scanners               []string              `json:"scanners"`
	AllGroups              bool                  `json:"all_groups"`
	GroupIDs               []int64               `json:"group_ids"`
	Endpoints              []promptEndpointInput `json:"endpoints"`
}

type promptEventFilter struct {
	Decision   string     `json:"decision,omitempty"`
	RiskLevel  string     `json:"risk_level,omitempty"`
	Endpoint   string     `json:"endpoint,omitempty"`
	GroupID    *int64     `json:"group_id,omitempty"`
	UserID     *int64     `json:"user_id,omitempty"`
	APIKeyID   *int64     `json:"api_key_id,omitempty"`
	RequestID  string     `json:"request_id,omitempty"`
	PromptHash string     `json:"prompt_hash,omitempty"`
	Keyword    string     `json:"keyword,omitempty"`
	StartAt    *time.Time `json:"start_at,omitempty"`
	EndAt      *time.Time `json:"end_at,omitempty"`
}

func (h *handler) promptAuditRoutes(mux *http.ServeMux) {
	base := "/api" + promptAuditPath
	h.s.Route(mux, "GET "+base+"/config", false, h.promptConfig)
	h.s.Route(mux, "PUT "+base+"/config", false, h.promptConfig)
	h.s.Route(mux, "POST "+base+"/endpoints/probe", false, h.promptProbe)
	h.s.Route(mux, "GET "+base+"/runtime", false, h.promptRuntime)
	h.s.Route(mux, "GET "+base+"/events", false, h.promptEvents)
	h.s.Route(mux, "GET "+base+"/events/{id}", false, h.promptEvent)
	h.s.Route(mux, "DELETE "+base+"/events/{id}", false, h.promptEventDelete)
	h.s.Route(mux, "POST "+base+"/events/batch-delete", false, h.promptBatchDelete)
	h.s.Route(mux, "POST "+base+"/events/delete-preview", false, h.promptDeletePreview)
	h.s.Route(mux, "POST "+base+"/events/delete-by-filter", false, h.promptDeleteByFilter)
}

func validPromptEndpoint(e promptEndpointInput) bool {
	return strings.TrimSpace(e.ID) != "" && len(e.ID) <= 64 && strings.TrimSpace(e.Name) != "" && len(e.Name) <= 100 &&
		strings.TrimSpace(e.BaseURL) != "" && len(e.BaseURL) <= 500 && len(e.Model) <= 200 && len(e.Token) <= 2000 &&
		e.TimeoutMS >= 0 && e.InputLimit >= 0
}

func (h *handler) promptConfig(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		row, err := siteQueryAs[promptConfigView](h.s, r.Context(), siteID, "system.prompt_audit.config.get", nil, nil)
		return platform.Send(w, http.StatusOK, row, err)
	}
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[promptConfigInput](r)
	if err != nil {
		return err
	}
	if input.ExpectedConfigVersion < 1 || len(input.Scanners) > 50 || len(input.GroupIDs) > 1000 || len(input.Endpoints) > 20 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, e := range input.Endpoints {
		if !validPromptEndpoint(e) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if input.Scanners == nil {
		input.Scanners = []string{}
	}
	if input.GroupIDs == nil {
		input.GroupIDs = []int64{}
	}
	if input.Endpoints == nil {
		input.Endpoints = []promptEndpointInput{}
	}
	row, err := siteMutateAs[promptConfigView](h.s, r.Context(), siteID, "system.prompt_audit.config.update", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) promptProbe(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Endpoint promptEndpointInput `json:"endpoint"`
	}](r)
	if err != nil || !validPromptEndpoint(input.Endpoint) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	row, err := siteMutateAs[promptProbeResult](h.s, r.Context(), siteID, "system.prompt_audit.endpoints.probe", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) promptRuntime(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	row, err := siteQueryAs[promptRuntime](h.s, r.Context(), siteID, "system.prompt_audit.runtime.get", nil, nil)
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) promptEvents(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	page, query, err := platform.ListQuery(r, "decision", "risk_level", "endpoint", "group_id", "user_id", "api_key_id",
		"request_id", "prompt_hash", "keyword", "start_at", "end_at")
	if err != nil {
		return err
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	raw, err := siteQueryAs[sitecall.OfficialPageView[promptEvent]](h.s, r.Context(), siteID, "system.prompt_audit.events.list", nil, query)
	if err != nil {
		return err
	}
	rows, err := toPageResult(raw, page, func(e promptEvent) (promptEvent, error) {
		return e, platform.RequiredID(e.ID)
	})
	if err == nil && len(rows.Items) > 0 {
		var missing []int64
		for _, item := range rows.Items {
			if strings.TrimSpace(item.Snapshot.UserEmail) == "" && item.Snapshot.UserID > 0 {
				missing = append(missing, item.Snapshot.UserID)
			}
		}
		if len(missing) > 0 {
			labels := h.resolveSiteUserLabels(r.Context(), siteID, missing)
			for i := range rows.Items {
				if strings.TrimSpace(rows.Items[i].Snapshot.UserEmail) == "" {
					rows.Items[i].Snapshot.UserEmail = labels[rows.Items[i].Snapshot.UserID]
				}
			}
		}
	}
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) promptEvent(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := siteQueryAs[promptEvent](h.s, r.Context(), siteID, "system.prompt_audit.events.get", map[string]string{"id": strconv.FormatInt(id, 10)}, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(row.Snapshot.UserEmail) == "" && row.Snapshot.UserID > 0 {
		labels := h.resolveSiteUserLabels(r.Context(), siteID, []int64{row.Snapshot.UserID})
		row.Snapshot.UserEmail = labels[row.Snapshot.UserID]
	}
	return platform.Send(w, http.StatusOK, row, platform.RequiredID(row.ID))
}

func (h *handler) promptEventDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	row, err := siteMutateAs[promptDeleteResult](h.s, r.Context(), siteID, "system.prompt_audit.events.delete", map[string]string{"id": strconv.FormatInt(id, 10)}, nil, nil, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) promptBatchDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs []int64 `json:"ids"`
	}](r)
	if err != nil || len(input.IDs) == 0 || len(input.IDs) > 500 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.IDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	row, err := siteMutateAs[promptDeleteResult](h.s, r.Context(), siteID, "system.prompt_audit.events.batch_delete", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func validPromptFilter(f promptEventFilter) bool {
	return len(f.Decision) <= 32 && len(f.RiskLevel) <= 32 && len(f.Endpoint) <= 200 && len(f.RequestID) <= 200 &&
		len(f.PromptHash) <= 128 && len(f.Keyword) <= 200
}

func (h *handler) promptDeletePreview(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	filter, err := platform.DecodeBody[promptEventFilter](r)
	if err != nil || !validPromptFilter(filter) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	row, err := siteMutateAs[promptDeletePreview](h.s, r.Context(), siteID, "system.prompt_audit.events.delete_preview", nil, nil, filter, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) promptDeleteByFilter(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Filter            promptEventFilter `json:"filter"`
		SnapshotMaxID     int64             `json:"snapshot_max_id"`
		FilterHash        string            `json:"filter_hash"`
		ConfirmationToken string            `json:"confirmation_token"`
		Confirm           bool              `json:"confirm"`
	}](r)
	if err != nil || !input.Confirm || !validPromptFilter(input.Filter) || input.SnapshotMaxID < 0 ||
		input.FilterHash == "" || len(input.FilterHash) > 128 || input.ConfirmationToken == "" || len(input.ConfirmationToken) > 2000 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	row, err := siteMutateAs[promptDeleteResult](h.s, r.Context(), siteID, "system.prompt_audit.events.delete_by_filter", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, row, err)
}
