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
	h.s.Route(mux, "GET /api/admin/plugins/upstream", true, h.officialPluginList)
	h.s.Route(mux, "POST /api/admin/plugins/upstream/upload/authorize", true, h.officialPluginAuthorizeUpload)
	h.s.RouteWithLimit(mux, "POST /api/admin/plugins/upstream/upload", true, OfficialPluginUploadLimit, h.officialPluginUpload)
	h.s.Route(mux, "POST /api/admin/plugins/upstream/{id}/{action}", true, h.officialPluginAction)
	h.s.Route(mux, "GET /api/admin/plugins/upstream/{id}/config", true, h.officialPluginConfig)
	h.s.Route(mux, "PUT /api/admin/plugins/upstream/{id}/config", true, h.officialPluginConfig)
	h.s.Route(mux, "DELETE /api/admin/plugins/upstream/{id}", true, h.officialPluginRemove)

	h.s.Route(mux, "GET /api/admin/plugins", true, h.adminPluginsOverview)
	h.s.Route(mux, "PUT /api/admin/plugins/builtin/{id}", true, h.adminUpdateBuiltinPlugin)
}

func (h *handler) adminPluginsOverview(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
	rt := h.s.EnsurePlugins()
	upstreamEnabled := false
	if s, err := h.s.Settings(r.Context()); err == nil {
		upstreamEnabled = s.PluginManagement
	}
	platform.WriteJSON(w, 200, struct {
		Builtin         []pluginrt.State `json:"builtin"`
		UpstreamEnabled bool             `json:"upstream_enabled"`
	}{
		Builtin:         rt.States(),
		UpstreamEnabled: upstreamEnabled,
	})
	return nil
}

func (h *handler) adminUpdateBuiltinPlugin(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
	id := strings.TrimSpace(r.PathValue("id"))
	input, err := platform.DecodeBody[struct {
		Enabled *bool          `json:"enabled,omitempty"`
		Config  map[string]any `json:"config,omitempty"`
	}](r)
	if err != nil || id == "" {
		return platform.Fail(400, "invalid_input")
	}
	rt := h.s.EnsurePlugins()
	states, uErr := rt.Update(id, input.Enabled, input.Config)
	if uErr != nil {
		return platform.Fail(400, "invalid_input")
	}
	slog.Info("builtin plugin updated", "trace_id", platform.Meta(r.Context()).Trace, "plugin_id", id)
	platform.WriteJSON(w, 200, struct {
		Builtin []pluginrt.State `json:"builtin"`
	}{states})
	return nil
}
