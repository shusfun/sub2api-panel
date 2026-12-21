package core

import (
	"context"
	"net/http"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
)

// UploadStandalonePlugin proxies a .s2plugin archive directly to the local
// official Sub2API backend using the authenticated admin session JWT.
func (s *Server) UploadStandalonePlugin(ctx context.Context, sess *standalone.Session, filename string, data []byte) (sitecall.GatewayPluginView, error) {
	var zero sitecall.GatewayPluginView
	if s == nil || !s.IsStandalone() || s.OfficialClient == nil || s.StandaloneSessions == nil || sess == nil {
		return zero, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	if sess.OfficialRole() != standalone.RoleAdmin {
		return zero, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	var raw []byte
	err := s.callOfficialWithRefresh(ctx, sess, time.Now(), func(accessToken string) error {
		out, uErr := s.OfficialClient.UploadPluginMultipart(ctx, accessToken, filename, data)
		if uErr != nil {
			return uErr
		}
		raw = out
		return nil
	})
	if err != nil {
		return zero, err
	}
	mapped, err := s.siteCallRegistry().Map("plugins.upload", raw)
	if err != nil {
		return zero, mapSiteCallError(err)
	}
	view, ok := mapped.(sitecall.GatewayPluginView)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return view, nil
}

// CreateStandalonePluginUISession creates a short-lived capability UI session on
// the co-located official Sub2API backend for a standalone admin.
func (s *Server) CreateStandalonePluginUISession(ctx context.Context, sess *standalone.Session, pluginID string) (sitecall.GatewayPluginUISessionView, error) {
	var zero sitecall.GatewayPluginUISessionView
	if s == nil || !s.IsStandalone() || s.OfficialClient == nil || s.StandaloneSessions == nil || sess == nil {
		return zero, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	if sess.OfficialRole() != standalone.RoleAdmin {
		return zero, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	var raw []byte
	err := s.callOfficialWithRefresh(ctx, sess, time.Now(), func(accessToken string) error {
		out, uErr := s.OfficialClient.CreatePluginUISession(ctx, accessToken, pluginID)
		if uErr != nil {
			return uErr
		}
		raw = out
		return nil
	})
	if err != nil {
		return zero, err
	}
	mapped, err := s.siteCallRegistry().Map("plugins.ui_session", raw)
	if err != nil {
		return zero, mapSiteCallError(err)
	}
	view, ok := mapped.(sitecall.GatewayPluginUISessionView)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return view, nil
}
