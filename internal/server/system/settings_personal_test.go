package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestSendProfileSerializesNilExtraEmailsAsEmptyArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/settings/public" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"balance_low_notify_enabled": false},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	auth := core.SessionAuth{User: platform.Identity{ID: 7, Role: "user"}}
	bal := 10.5
	conc := 2
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/settings/profile", nil)
	err := h.sendProfile(rec, req, auth, profileWire{
		ID:          7,
		Email:       "user@example.test",
		Username:    "demo",
		Role:        "user",
		Balance:     &bal,
		Concurrency: &conc,
		Extra:       nil,
	})
	if err != nil {
		t.Fatalf("sendProfile error: %v", err)
	}
	if !strings.Contains(rec.Body.String(), `"notify_emails":[]`) {
		t.Fatalf("expected notify_emails to be [], got %s", rec.Body.String())
	}
}

func TestBindIdentityUsesPathSettingsRedirect(t *testing.T) {
	var capturedRedirect string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/user/auth-identities/bind/start" {
			var body struct {
				Redirect string `json:"redirect_to"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			capturedRedirect = body.Redirect
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"authorize_url": "https://example.test/oauth"},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{
		Origin:   "http://127.0.0.1:28741",
		Official: "https://official.example.test",
		Upstream: platform.NewClient(srv.URL),
	}}
	auth := core.SessionAuth{User: platform.Identity{ID: 7, Role: "user"}, Tokens: platform.Credentials{Access: "tok"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/settings/identities/github/bind", nil)
	req.SetPathValue("provider", "github")
	if err := h.bindIdentity(rec, req, auth); err != nil {
		t.Fatalf("bindIdentity error: %v", err)
	}
	want := "http://127.0.0.1:28741/settings?section=identities"
	if capturedRedirect != want {
		t.Fatalf("redirect_to = %q, want %q", capturedRedirect, want)
	}
}
