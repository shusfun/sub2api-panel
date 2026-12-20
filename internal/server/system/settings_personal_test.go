package system

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestPersonalSettingsInputValidation(t *testing.T) {
	h := &handler{s: &core.Server{Origin: "http://127.0.0.1:28741"}}
	auth := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@example.com",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}

	t.Run("nil DB fails closed with 503", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/settings/profile", nil)
		assertHTTPProblem(t, h.profile(rec, req, auth), http.StatusServiceUnavailable, "service_unavailable")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPut, "/api/settings/profile", strings.NewReader(`{"display_name":"Boss"}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.updateProfile(rec, req, auth), http.StatusServiceUnavailable, "service_unavailable")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPut, "/api/settings/password", strings.NewReader(`{"old_password":"oldpassword123","new_password":"newpassword123"}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.changePassword(rec, req, auth), http.StatusServiceUnavailable, "service_unavailable")
	})

	t.Run("totp verification method reports password", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/settings/totp/verification-method", nil)
		if err := h.totpVerificationMethod(rec, req, auth); err != nil {
			t.Fatalf("totpVerificationMethod error: %v", err)
		}
		if !strings.Contains(rec.Body.String(), `"method":"password"`) {
			t.Fatalf("unexpected response: %s", rec.Body.String())
		}
	})
}
