package system

import (
	"encoding/json"
	"net/http"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) adminMenu(r *http.Request, a core.SessionAuth) ([]core.CustomMenuItem, error) {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return nil, err
	}
	data, err := siteQueryAs[sitecall.SettingsMapView](h.s, r.Context(), siteID, "system.settings.get", nil, nil)
	if err != nil {
		return nil, err
	}
	var items []core.CustomMenuItem
	if raw, ok := data["custom_menu_items"]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
	}
	return core.ProjectCustomMenu(items, "admin"), nil
}

func (h *handler) adminCustomMenu(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	items, err := h.adminMenu(r, a)
	return platform.Send(w, http.StatusOK, items, err)
}
