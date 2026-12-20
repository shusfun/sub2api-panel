package jobs

import (
	"encoding/json"
	"net/http"
	"strconv"

	"sub2api-panel/internal/platform"
)

// OperatorResolver extracts the authenticated console operator principal from r.
type OperatorResolver func(r *http.Request) (platform.OperatorPrincipal, error)

// RegisterRoutes registers batch job and configuration template HTTP handlers on mux.
func RegisterRoutes(mux *http.ServeMux, svc *Service, resolve OperatorResolver) {
	if mux == nil || svc == nil || resolve == nil {
		return
	}
	withOp := func(fn func(http.ResponseWriter, *http.Request, platform.OperatorPrincipal) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			op, err := resolve(r)
			if err != nil {
				platform.WriteError(w, r, err)
				return
			}
			if err := fn(w, r, op); err != nil {
				platform.WriteError(w, r, err)
			}
		}
	}

	mux.HandleFunc("GET /api/fleet/jobs", withOp(svc.handleListJobs))
	mux.HandleFunc("POST /api/fleet/jobs/plan", withOp(svc.handlePlanJob))
	mux.HandleFunc("POST /api/fleet/jobs/{plan_id}/execute", withOp(svc.handleExecuteJob))
	mux.HandleFunc("GET /api/fleet/jobs/{id}", withOp(svc.handleGetJob))
	mux.HandleFunc("POST /api/fleet/jobs/{id}/items/{site_id}/retry", withOp(svc.handleRetryItem))

	mux.HandleFunc("GET /api/fleet/templates", withOp(svc.handleListTemplates))
	mux.HandleFunc("POST /api/fleet/templates", withOp(svc.handleCreateTemplate))
	mux.HandleFunc("PUT /api/fleet/templates/{id}", withOp(svc.handleUpdateTemplate))
	mux.HandleFunc("GET /api/fleet/templates/drift", withOp(svc.handleListDrifts))
}

func (s *Service) handleListJobs(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	items, err := s.ListJobs(r.Context(), op, limit)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Service) handlePlanJob(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	req, err := platform.DecodeBody[PlanRequest](r)
	if err != nil {
		return err
	}
	res, err := s.PlanJob(r.Context(), op, req)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, res)
	return nil
}

func (s *Service) handleExecuteJob(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	var body struct {
		TOTP string `json:"totp"`
	}
	if err := platform.DecodeBodyInto(r, &body); err != nil {
		return err
	}
	jobID, err := s.ExecuteJob(r.Context(), op, r.PathValue("plan_id"), body.TOTP)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]string{"job_id": jobID})
	return nil
}

func (s *Service) handleGetJob(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	view, err := s.GetJob(r.Context(), op, r.PathValue("id"))
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, view)
	return nil
}

func (s *Service) handleRetryItem(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	siteID, err := strconv.ParseInt(r.PathValue("site_id"), 10, 64)
	if err != nil || siteID <= 0 {
		return platform.Fail(400, "invalid_input")
	}
	if err := s.RetryItem(r.Context(), op, r.PathValue("id"), siteID); err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Service) handleListTemplates(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	items, err := s.ListTemplates(r.Context(), op)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Service) handleCreateTemplate(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	req, err := platform.DecodeBody[CreateTemplateInput](r)
	if err != nil {
		return err
	}
	view, err := s.CreateTemplate(r.Context(), op, req)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusCreated, view)
	return nil
}

func (s *Service) handleUpdateTemplate(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return platform.Fail(400, "invalid_input")
	}
	req, err := platform.DecodeBody[UpdateTemplateInput](r)
	if err != nil {
		return err
	}
	view, err := s.UpdateTemplate(r.Context(), op, id, req)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, view)
	return nil
}

func (s *Service) handleListDrifts(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	if !platform.CanAny(op, platform.ActionSiteRead) {
		return platform.Fail(403, "not_allowed")
	}
	allSites, allowedIDs := platform.AllowedSiteIDs(op, platform.ActionSiteRead)
	var siteIDs []int64
	if rawSite := r.URL.Query().Get("site"); rawSite != "" {
		sid, err := strconv.ParseInt(rawSite, 10, 64)
		if err != nil || sid <= 0 {
			return platform.Fail(400, "invalid_input")
		}
		if err := platform.CheckAccess(op, platform.ActionSiteRead, sid); err != nil {
			return err
		}
		siteIDs = []int64{sid}
	} else if !allSites {
		if len(allowedIDs) == 0 {
			platform.WriteJSON(w, http.StatusOK, map[string]any{"items": []DriftView{}})
			return nil
		}
		siteIDs = allowedIDs
	}
	rows, err := s.store.ListDrifts(r.Context(), siteIDs, true)
	if err != nil {
		return err
	}
	items := make([]DriftView, 0, len(rows))
	for _, d := range rows {
		var tplVal, actVal any
		_ = json.Unmarshal(d.TemplateValue, &tplVal)
		_ = json.Unmarshal(d.ActualValue, &actVal)
		items = append(items, DriftView{
			SiteID:        d.SiteID,
			SiteKey:       d.SiteKey,
			TemplateID:    d.TemplateID,
			Field:         d.Field,
			TemplateValue: tplVal,
			ActualValue:   actVal,
			Status:        d.Status,
			DetectedAt:    d.DetectedAt,
		})
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}
