package users

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func writeUpstreamJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
}

func TestAdminSubscriptionsResolvesMissingGroupAndMarksDeleted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/subscriptions":
			writeUpstreamJSON(w, map[string]any{
				"items": []map[string]any{
					{"id": 1, "user_id": 2, "group_id": 22, "status": "active", "expires_at": "2030-01-01T00:00:00Z"},
					{"id": 2, "user_id": 2, "group_id": 20, "status": "active", "expires_at": "2030-01-01T00:00:00Z", "group": map[string]any{"id": 20, "name": "", "platform": ""}},
					{"id": 3, "user_id": 2, "group_id": 18, "status": "expired", "expires_at": "2025-01-01T00:00:00Z"},
				},
				"pages": 1,
				"total": 3,
			})
		case "/api/v1/admin/groups/all":
			if r.URL.Query().Get("include_inactive") != "true" {
				t.Fatalf("expected include_inactive=true, got %q", r.URL.RawQuery)
			}
			writeUpstreamJSON(w, []map[string]any{
				{"id": 22, "name": "Claude Pro 专线", "platform": "anthropic", "is_exclusive": false},
			})
		case "/api/v1/admin/groups/20":
			writeUpstreamJSON(w, map[string]any{"id": 20, "name": "已归档订阅组", "platform": "openai", "is_exclusive": true})
		case "/api/v1/admin/groups/18":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	rec := httptest.NewRecorder()
	err := h.adminSubscriptionsList(rec, httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions", nil), core.SessionAuth{
		User:   platform.Identity{ID: 1, Role: "admin"},
		Tokens: platform.Credentials{Access: "admin-tok"},
	})
	if err != nil {
		t.Fatalf("adminSubscriptionsList error: %v", err)
	}
	var got platform.PageResult[adminSubscriptionView]
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(got.Items))
	}
	if got.Items[0].Group != "Claude Pro 专线" || got.Items[0].Platform != "anthropic" {
		t.Fatalf("expected group 22 resolved from /admin/groups/all, got %+v", got.Items[0])
	}
	if got.Items[1].Group != "已归档订阅组" || got.Items[1].Platform != "openai" {
		t.Fatalf("expected group 20 resolved from /admin/groups/20, got %+v", got.Items[1])
	}
	if got.Items[2].Group != "已删除分组 #18" {
		t.Fatalf("expected physically deleted group 18 label, got %+v", got.Items[2])
	}
}

func TestUserSubscriptionsResolvesMissingGroupAndMarksDeleted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/groups/available":
			writeUpstreamJSON(w, []map[string]any{
				{"id": 22, "name": "Gemini 高速池", "platform": "gemini", "is_exclusive": false},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	now := time.Now().UTC()
	rows := []subscriptionWire{
		{ID: 1, GroupID: 22, Status: "active", Expires: now},
		{ID: 2, GroupID: 99, Status: "expired", Expires: now},
	}
	views, err := h.projectSubscriptions(context.Background(), core.SessionAuth{
		User:   platform.Identity{ID: 2, Role: "user"},
		Tokens: platform.Credentials{Access: "user-tok"},
	}, rows)
	if err != nil {
		t.Fatalf("projectSubscriptions error: %v", err)
	}
	if views[0].Group != "Gemini 高速池" || views[0].Platform != "gemini" {
		t.Fatalf("expected group 22 resolved, got %+v", views[0])
	}
	if views[1].Group != "已删除分组 #99" {
		t.Fatalf("expected deleted label for group 99, got %+v", views[1])
	}
}
