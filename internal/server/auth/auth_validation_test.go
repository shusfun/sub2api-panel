package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestLoginRejectsWhitespaceEmail(t *testing.T) {
	h := &handler{s: &core.Server{}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/session/login", strings.NewReader(`{"email":"   ","password":"secret"}`))
	req.Header.Set("Content-Type", "application/json")
	err := h.login(rec, req)
	var prob *platform.Problem
	if err == nil || !errorAs(err, &prob) || prob.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid_input for whitespace email, got %v", err)
	}
}

func TestOAuthPendingValidation(t *testing.T) {
	h := &handler{s: &core.Server{}}
	cases := []struct {
		name string
		fn   func(http.ResponseWriter, *http.Request) error
		body string
	}{
		{"create empty token", h.publicOAuthPendingCreate, `{"pending_auth_token":"   "}`},
		{"create too long password", h.publicOAuthPendingCreate, `{"pending_auth_token":"tok","password":"` + strings.Repeat("a", 257) + `"}`},
		{"bind empty token", h.publicOAuthPendingBind, `{"pending_auth_token":"","email":"user@example.test","password":"secret"}`},
		{"bind invalid email", h.publicOAuthPendingBind, `{"pending_auth_token":"tok","email":"not-an-email","password":"secret"}`},
		{"bind empty password", h.publicOAuthPendingBind, `{"pending_auth_token":"tok","email":"user@example.test","password":""}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/session/oauth/pending", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			err := tc.fn(rec, req)
			var prob *platform.Problem
			if err == nil || !errorAs(err, &prob) || prob.Status != http.StatusBadRequest {
				t.Fatalf("%s: expected 400 invalid_input, got %v", tc.name, err)
			}
		})
	}
}

func errorAs(err error, target **platform.Problem) bool {
	if p, ok := err.(*platform.Problem); ok {
		*target = p
		return true
	}
	return false
}
