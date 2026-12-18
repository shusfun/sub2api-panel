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

func TestMaskRedeemCode(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"空字符串", "", "••••••••"},
		{"短码全掩码", "PROMO1", "••••••••"},
		{"8位边界全掩码", "12345678", "••••••••"},
		{"9位保留末4位", "123456789", "••••••••6789"},
		{"标准优惠码保留末4位", "PROMO-SPRING-2026", "••••••••2026"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MaskRedeemCode(c.raw); got != c.want {
				t.Fatalf("MaskRedeemCode(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}

func TestAdminPromoCodesMasksListAndPreservesCreatePlaintext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/promo-codes" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"items": []map[string]any{
						{"id": 10, "code": "PROMO-LONG-5678", "bonus_amount": 5.0, "max_uses": 10, "used_count": 1, "status": "active", "notes": "long"},
						{"id": 11, "code": "SHORT8", "bonus_amount": 2.0, "max_uses": 5, "used_count": 0, "status": "active", "notes": "short"},
					},
					"total": 2,
					"pages": 1,
				},
			})
		case r.URL.Path == "/api/v1/admin/promo-codes" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"id": 12, "code": "PROMO-NEW-9999", "bonus_amount": 8.0, "max_uses": 1, "used_count": 0, "status": "active",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	auth := core.SessionAuth{User: platform.Identity{ID: 1, Role: "admin"}, Tokens: platform.Credentials{Access: "test-token"}}

	t.Run("list masks promo code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/promo-codes", nil)
		if err := h.adminPromoCodes(rec, req, auth); err != nil {
			t.Fatalf("adminPromoCodes error: %v", err)
		}
		var body platform.PageResult[promoListRow]
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(body.Items) != 2 || body.Items[0].Code != "••••••••5678" || body.Items[1].Code != "••••••••" {
			t.Fatalf("unexpected masked promo rows: %+v", body.Items)
		}
		if strings.Contains(rec.Body.String(), "PROMO-LONG") || strings.Contains(rec.Body.String(), "SHORT8") {
			t.Fatalf("plaintext promo code leaked in list response: %s", rec.Body.String())
		}
	})

	t.Run("create preserves plaintext promo code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/promo-codes", strings.NewReader(`{"bonus_amount":8,"max_uses":1}`))
		req.Header.Set("Content-Type", "application/json")
		if err := h.changePromoCode(rec, req, auth); err != nil {
			t.Fatalf("changePromoCode error: %v", err)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected Cache-Control: no-store, got %q", rec.Header().Get("Cache-Control"))
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Code != "PROMO-NEW-9999" {
			t.Fatalf("expected plaintext created promo code, got %q", body.Code)
		}
	})
}
