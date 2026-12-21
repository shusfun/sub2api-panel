package system

import (
	"log/slog"
	"net/http"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/pluginrt"
	"sub2api-panel/internal/server/core"
)

func (h *handler) pluginRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/builtin-modules", false, h.adminPluginsOverview)
	h.s.Route(mux, "PUT /api/admin/builtin-modules/{id}", false, h.adminUpdateBuiltinPlugin)
}

func (h *handler) adminPluginsOverview(w http.ResponseWriter, _ *http.Request, a core.SessionAuth) error {
	if h.s.IsStandalone() {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	if err := platform.CheckAccess(a.Operator, platform.ActionSystemSettings, 0); err != nil {
		return err
	}
	rt := h.s.EnsurePlugins()
	platform.WriteJSON(w, http.StatusOK, struct {
		Builtin []pluginrt.State `json:"builtin"`
	}{
		Builtin: rt.States(),
	})
	return nil
}

func (h *handler) adminUpdateBuiltinPlugin(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if h.s.IsStandalone() {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	if err := platform.CheckAccess(a.Operator, platform.ActionSystemSettings, 0); err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	input, err := platform.DecodeBody[struct {
		Enabled *bool          `json:"enabled,omitempty"`
		Config  map[string]any `json:"config,omitempty"`
	}](r)
	if err != nil || id == "" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	rt := h.s.EnsurePlugins()
	states, uErr := rt.Update(id, input.Enabled, input.Config)
	if uErr != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	slog.Info("builtin plugin updated", "trace_id", platform.Meta(r.Context()).Trace, "plugin_id", id, "operator_id", a.Operator.ID)
	platform.WriteJSON(w, http.StatusOK, struct {
		Builtin []pluginrt.State `json:"builtin"`
	}{states})
	return nil
}
