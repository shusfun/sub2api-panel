package billing

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
		{"极短码", "A", "••••••••"},
		{"边界8位短码全掩码", "12345678", "••••••••"},
		{"带空白8位短码全掩码", "  12345678  ", "••••••••"},
		{"9位保留末4位", "123456789", "••••••••6789"},
		{"标准兑换码保留末4位", "SUB2-ABCD-EFGH-9988", "••••••••9988"},
		{"多字节字符安全截断", "优惠码测试1234", "••••••••1234"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := maskRedeemCode(c.raw); got != c.want {
				t.Fatalf("maskRedeemCode(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}

func TestProjectAdminRedeemCodeMasksAndProjects(t *testing.T) {
	row := adminRedeemCodeWire{
		ID:        51,
		Code:      "SECRET-CODE-9988",
		Type:      "subscription",
		Value:     30,
		Status:    "used",
		CreatedAt: "2026-11-20T09:00:00Z",
		User: &struct {
			ID    int64  `json:"id"`
			Email string `json:"email"`
		}{ID: 2, Email: "user@example.test"},
		Group: &struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}{ID: 8, Name: "Pro"},
		ValidityDays: 30,
	}
	view, err := projectAdminRedeemCode(row)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Code != "••••••••9988" || strings.Contains(view.Code, "SECRET") {
		t.Fatalf("code not masked: %q", view.Code)
	}
	if view.UsedBy == nil || *view.UsedBy != 2 || view.UsedEmail != "user@example.test" {
		t.Fatalf("unexpected user projection: %+v", view)
	}
	if view.GroupID == nil || *view.GroupID != 8 || view.GroupName != "Pro" {
		t.Fatalf("unexpected group projection: %+v", view)
	}

	shortRow := row
	shortRow.Code = "SHORT8"
	shortView, err := projectAdminRedeemCode(shortRow)
	if err != nil || shortView.Code != "••••••••" {
		t.Fatalf("short code should be fully masked, got %q err=%v", shortView.Code, err)
	}

	if _, err := projectAdminRedeemCode(adminRedeemCodeWire{ID: 0, Type: "balance"}); err == nil {
		t.Fatal("expected error for invalid ID")
	}
	if _, err := projectAdminRedeemCode(adminRedeemCodeWire{ID: 1, Type: ""}); err == nil {
		t.Fatal("expected error for empty Type")
	}
}

func TestAdminRedeemCodeHandlersMaskingAndStats(t *testing.T) {
	var (
		mu          sync.Mutex
		statsCalled bool
		queries     []string
		missingTot  bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/redeem-codes/stats":
			mu.Lock()
			statsCalled = true
			mu.Unlock()
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/v1/admin/redeem-codes":
			q := r.URL.Query()
			mu.Lock()
			queries = append(queries, r.URL.RawQuery)
			needMissing := missingTot
			mu.Unlock()
			if needMissing {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"items": []any{}, "pages": 1},
				})
				return
			}
			if q.Get("page_size") == "1" {
				totals := map[string]int64{"": 12, "unused": 5, "used": 4, "expired": 3}
				total, ok := totals[q.Get("status")]
				if !ok {
					t.Errorf("unexpected status query %q", q.Get("status"))
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"items": []any{}, "total": total, "pages": total},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"items": []map[string]any{
						{"id": 1, "code": "PLAIN-LIST-1234", "type": "balance", "value": 10, "status": "unused", "created_at": "2026-11-20T00:00:00Z"},
						{"id": 2, "code": "SHORT", "type": "balance", "value": 5, "status": "used", "created_at": "2026-11-20T00:00:00Z"},
					},
					"total": 2,
					"pages": 1,
				},
			})
		case "/api/v1/admin/redeem-codes/51/expire":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"id": 51, "code": "EXPIRE-PLAIN-5678", "type": "balance", "value": 20, "status": "expired", "created_at": "2026-11-20T00:00:00Z",
				},
			})
		case "/api/v1/admin/redeem-codes/generate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": []map[string]any{
					{"id": 99, "code": "SUB2-FULL-PLAIN-1111", "type": "balance", "value": 25},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := &handler{s: &core.Server{Upstream: platform.NewClient(srv.URL)}}
	auth := core.SessionAuth{User: platform.Identity{ID: 1, Role: "admin"}, Tokens: platform.Credentials{Access: "test-token"}}

	t.Run("list masks code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes", nil)
		if err := h.listAdminRedeemCodes(wRec(rec), req, auth); err != nil {
			t.Fatalf("list error: %v", err)
		}
		var body platform.PageResult[adminRedeemCodeView]
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(body.Items) != 2 || body.Items[0].Code != "••••••••1234" || body.Items[1].Code != "••••••••" {
			t.Fatalf("unexpected masked list items: %+v", body.Items)
		}
		if strings.Contains(rec.Body.String(), "PLAIN-LIST") || strings.Contains(rec.Body.String(), "SHORT") {
			t.Fatalf("plaintext code leaked in list response: %s", rec.Body.String())
		}
	})

	t.Run("export masks code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes/export", nil)
		if err := h.exportMaskedRedeemCodes(wRec(rec), req, auth); err != nil {
			t.Fatalf("export error: %v", err)
		}
		var items []adminRedeemCodeView
		if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(items) != 2 || items[0].Code != "••••••••1234" || items[1].Code != "••••••••" {
			t.Fatalf("unexpected masked export items: %+v", items)
		}
		if strings.Contains(rec.Body.String(), "PLAIN-LIST") || strings.Contains(rec.Body.String(), "SHORT") {
			t.Fatalf("plaintext code leaked in export response: %s", rec.Body.String())
		}
	})

	t.Run("expire masks code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/redeem-codes/51/expire", nil)
		req.SetPathValue("id", "51")
		if err := h.expireAdminRedeemCode(wRec(rec), req, auth); err != nil {
			t.Fatalf("expire error: %v", err)
		}
		var view adminRedeemCodeView
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if view.Code != "••••••••5678" || strings.Contains(rec.Body.String(), "EXPIRE-PLAIN") {
			t.Fatalf("plaintext code leaked in expire response: %s", rec.Body.String())
		}
	})

	t.Run("generate preserves plaintext code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/redeem-codes/generate", strings.NewReader(`{"count":1,"type":"balance","value":25}`))
		req.Header.Set("Content-Type", "application/json")
		if err := h.generateAdminRedeemCodes(wRec(rec), req, auth); err != nil {
			t.Fatalf("generate error: %v", err)
		}
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201", rec.Code)
		}
		var body struct {
			Codes []createdRedeemCodeView `json:"codes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(body.Codes) != 1 || body.Codes[0].Code != "SUB2-FULL-PLAIN-1111" {
			t.Fatalf("expected plaintext created code, got %+v", body.Codes)
		}
	})

	t.Run("stats uses paginated queries instead of mock stats endpoint", func(t *testing.T) {
		mu.Lock()
		queries = nil
		statsCalled = false
		mu.Unlock()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes/stats", nil)
		if err := h.adminRedeemCodeStats(wRec(rec), req, auth); err != nil {
			t.Fatalf("stats error: %v", err)
		}
		var got redeemCodeStatsView
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.Total != 12 || got.Active != 5 || got.Used != 4 || got.Expired != 3 {
			t.Fatalf("unexpected stats: %+v", got)
		}
		mu.Lock()
		defer mu.Unlock()
		if statsCalled {
			t.Fatal("forbidden call to upstream /admin/redeem-codes/stats")
		}
		if len(queries) != 4 {
			t.Fatalf("expected 4 paginated queries, got %d (%v)", len(queries), queries)
		}
	})

	t.Run("stats fails when upstream omits total", func(t *testing.T) {
		mu.Lock()
		missingTot = true
		mu.Unlock()
		defer func() {
			mu.Lock()
			missingTot = false
			mu.Unlock()
		}()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/redeem-codes/stats", nil)
		if err := h.adminRedeemCodeStats(wRec(rec), req, auth); err == nil {
			t.Fatal("expected error when upstream total is missing")
		}
	})
}

func wRec(rec *httptest.ResponseRecorder) http.ResponseWriter {
	return rec
}
