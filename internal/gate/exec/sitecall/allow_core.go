package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func init() {
	RegisterCore(DefaultRegistry())
}

// RegisterCore registers core read-only official Sub2API endpoints shared by
// control-plane diagnostics and settings inspection.
// Domain tasks register additional endpoints via allow_<domain>.go files.
func RegisterCore(r *Registry) {
	if r == nil {
		return
	}
	r.MustRegister(Endpoint{
		ID:                "settings.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/settings",
		RedactResponseLog: true,
		MaxResponseBytes:  512 << 10,
	})
	r.MustRegister(Endpoint{
		ID:               "health.get",
		Kind:             fleetproto.CommandSiteQuery,
		Method:           http.MethodGet,
		PathTemplate:     "/health",
		MaxResponseBytes: 16 << 10,
		NoAuth:           true,
	})
}
