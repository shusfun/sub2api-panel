package gatehub

import "net/http"

// RegisterRoutes mounts the Gate <-> Center transport endpoints directly on mux.
// These endpoints authenticate via one-time pairing tokens, Ed25519 challenge
// signatures, and short-lived Bearer tokens rather than browser cookies/CSRF.
func RegisterRoutes(mux *http.ServeMux, h *Hub) {
	if mux == nil || h == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/gate/pair", h.HandlePair)
	mux.HandleFunc("POST /api/v1/gate/challenge", h.HandleChallenge)
	mux.HandleFunc("POST /api/v1/gate/auth", h.HandleAuth)
	mux.HandleFunc("POST /api/v1/gate/heartbeat", h.AuthMiddleware(h.HandleHeartbeat))
	mux.HandleFunc("POST /api/v1/gate/poll", h.AuthMiddleware(h.HandlePoll))
	mux.HandleFunc("POST /api/v1/gate/commands/{id}/renew", h.AuthMiddleware(h.HandleCommandRenew))
	mux.HandleFunc("POST /api/v1/gate/commands/{id}/progress", h.AuthMiddleware(h.HandleCommandProgress))
	mux.HandleFunc("POST /api/v1/gate/commands/{id}/result", h.AuthMiddleware(h.HandleCommandResult))
	mux.HandleFunc("GET /api/v1/gate/release/{version}", h.AuthMiddleware(h.HandleRelease))
	mux.HandleFunc("GET /api/v1/gate/plugin-stages/{id}", h.AuthMiddleware(h.HandlePluginStageDownload))
}
