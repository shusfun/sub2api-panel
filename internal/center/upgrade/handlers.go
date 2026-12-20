package upgrade

import (
	"net/http"
	"strconv"

	"sub2api-panel/internal/platform"
)

// OperatorResolver extracts the authenticated console operator principal from r.
type OperatorResolver func(r *http.Request) (platform.OperatorPrincipal, error)

// RegisterRoutes mounts the fleet upgrade orchestration endpoints on mux.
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

	mux.HandleFunc("GET /api/fleet/upgrades/releases", withOp(svc.handleReleases))
	mux.HandleFunc("GET /api/fleet/upgrades", withOp(svc.handleListPlans))
	mux.HandleFunc("POST /api/fleet/upgrades/plan", withOp(svc.handleCreatePlan))
	mux.HandleFunc("POST /api/fleet/upgrades/{id}/start", withOp(svc.handleStart))
	mux.HandleFunc("POST /api/fleet/upgrades/{id}/pause", withOp(svc.handlePause))
	mux.HandleFunc("POST /api/fleet/upgrades/{id}/resume", withOp(svc.handleResume))
	mux.HandleFunc("GET /api/fleet/upgrades/{id}", withOp(svc.handleGetPlan))
}

func (s *Service) handleReleases(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	view, err := s.ListReleases(r.Context(), op)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, view)
	return nil
}

func (s *Service) handleListPlans(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	items, err := s.ListPlans(r.Context(), op, limit)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Service) handleCreatePlan(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	req, err := platform.DecodeBody[PlanRequest](r)
	if err != nil {
		return err
	}
	planID, err := s.CreatePlan(r.Context(), op, req)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]string{"plan_id": planID})
	return nil
}

func (s *Service) handleStart(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	id, err := platform.PathFleetID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		TOTP string `json:"totp"`
	}
	if err := platform.DecodeBodyInto(r, &body); err != nil {
		return err
	}
	if err := s.Start(r.Context(), op, id, body.TOTP); err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Service) handlePause(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	id, err := platform.PathFleetID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		TOTP string `json:"totp"`
	}
	if err := platform.DecodeBodyInto(r, &body); err != nil {
		return err
	}
	if err := s.Pause(r.Context(), op, id, body.TOTP); err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Service) handleResume(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	id, err := platform.PathFleetID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		TOTP string `json:"totp"`
	}
	if err := platform.DecodeBodyInto(r, &body); err != nil {
		return err
	}
	if err := s.Resume(r.Context(), op, id, body.TOTP); err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Service) handleGetPlan(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal) error {
	id, err := platform.PathFleetID(r, "id")
	if err != nil {
		return err
	}
	view, err := s.GetPlan(r.Context(), op, id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, view)
	return nil
}
