package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

func TestUserProxyRouterIntegrationAndRoleRegression(t *testing.T) {
	officialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/user/profile":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"id": 7, "email": "enduser@site.test", "username": "enduser", "role": "user",
					"status": "active", "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer officialSrv.Close()

	oc, err := official.NewClient(officialSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := standalone.NewSessionManager(nil, platform.NewSecretBox("router-userproxy-secret-32-bytes"), oc)
	now := time.Now().Truncate(time.Second)
	userCookie, _, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 7, Role: standalone.RoleUser, Email: "enduser@site.test",
	}, standalone.Tokens{Access: "at-user", Refresh: "rt-user", ExpiresAt: now.Add(time.Hour)}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	// Standalone mode: user accesses /api/user/profile (200) and gets 403 on admin endpoints.
	standaloneSrv := &core.Server{
		Role:               core.DeployRoleStandalone,
		Origin:             "https://site.test",
		OfficialClient:     oc,
		StandaloneSessions: mgr,
	}
	standaloneHandler := router.NewHandler(standaloneSrv, http.NotFoundHandler())

	req := httptest.NewRequest(http.MethodGet, "/api/user/profile", nil)
	req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: userCookie})
	rr := httptest.NewRecorder()
	standaloneHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"id":"7"`) {
		t.Fatalf("standalone user /api/user/profile expected 200, got %d (%s)", rr.Code, rr.Body.String())
	}

	for _, adminPath := range []string{"/api/admin/settings", "/api/admin/users", "/api/admin/audit-logs"} {
		req := httptest.NewRequest(http.MethodGet, adminPath, nil)
		req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: userCookie})
		rr := httptest.NewRecorder()
		standaloneHandler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("standalone user %s expected 403, got %d (%s)", adminPath, rr.Code, rr.Body.String())
		}
	}

	// Center mode: /api/user/* returns 404.
	centerSrv := &core.Server{
		Role:   core.DeployRoleCenter,
		Origin: "https://center.test",
	}
	centerHandler := router.NewHandler(centerSrv, http.NotFoundHandler())
	rr = httptest.NewRecorder()
	centerHandler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/user/profile", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("center mode /api/user/profile expected 404, got %d", rr.Code)
	}
}
