package userproxy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/standalone/official"
)

func TestPublicKeyUsageAndModelPlaza(t *testing.T) {
	const secretKey = "sk-public-secret-never-echo-999"
	var settingsHits atomic.Int32
	modelPlazaEnabled := true
	modelPlazaRequireAuth := false
	settingsFail := false
	usageMode := "quota"

	off := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings/public":
			settingsHits.Add(1)
			if settingsFail {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"model_plaza_enabled":      modelPlazaEnabled,
					"model_plaza_require_auth": modelPlazaRequireAuth,
				},
			})
		case "/api/v1/model-plaza":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"description": "Public plaza",
					"groups": []any{
						map[string]any{
							"id": 2, "name": "Pro", "platform": "openai", "subscription_type": "standard",
							"rate_multiplier": 1.0, "models": []any{map[string]any{"name": "gpt-4o", "platform": "openai"}},
						},
					},
				},
			})
		case "/v1/usage":
			if got := r.Header.Get("Authorization"); got != "Bearer "+secretKey {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"type":"INVALID_API_KEY","message":"bad key ` + secretKey + `"}}`))
				return
			}
			if usageMode == "disabled" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"type":"API_KEY_DISABLED","message":"disabled"}}`))
				return
			}
			if usageMode == "unrestricted" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"mode":      "unrestricted",
					"isValid":   true,
					"planName":  "Plus",
					"remaining": -1,
					"balance":   12.345678,
					"usage": map[string]any{
						"today": map[string]any{"requests": 3, "input_tokens": 100, "output_tokens": 200, "total_tokens": 300, "cost": 0.5},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mode":       "quota_limited",
				"isValid":    true,
				"status":     "active",
				"expires_at": "2027-01-01T00:00:00Z",
				"quota":      map[string]any{"limit": 10.0, "used": 2.5, "remaining": 7.5, "unit": "USD"},
				"rate_limits": []any{
					map[string]any{"window": "1d", "limit": 5.0, "used": 1.25, "remaining": 3.75, "reset_at": "2026-12-22T00:00:00Z"},
				},
				"usage": map[string]any{
					"today": map[string]any{"requests": 4, "input_tokens": 500, "output_tokens": 600, "total_tokens": 1100, "cost": 2.0, "actual_cost": 1.25},
					"total": map[string]any{"requests": 10, "input_tokens": 1000, "output_tokens": 2000, "total_tokens": 3000, "cost": 5.0, "actual_cost": 2.5},
				},
				"daily_usage": []any{
					map[string]any{"date": "2026-12-21", "requests": 4, "total_tokens": 1100, "cost": 2.0, "actual_cost": 1.25},
				},
				"model_stats": []any{
					map[string]any{"model": "gpt-4o", "requests": 4, "total_tokens": 1100, "cost": 2.0, "actual_cost": 1.25, "account_cost": 0.77},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer off.Close()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	oc, err := official.NewClient(off.URL, official.WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, Deps{
		Enabled:  true,
		Origin:   "https://site.example.test",
		Official: oc,
		Now:      func() time.Time { return now },
	})

	// 1. Model plaza anonymous access succeeds when enabled and require_auth=false; settings cached across calls.
	for i := 0; i < 2; i++ {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/public/model-plaza", nil))
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"Public plaza"`) {
			t.Fatalf("model-plaza expected 200, got %d (%s)", rr.Code, rr.Body.String())
		}
	}
	if settingsHits.Load() != 1 {
		t.Fatalf("expected shared public settings cache hit (1 upstream call), got %d", settingsHits.Load())
	}

	// Advance clock past TTL -> require_auth=true returns 404.
	modelPlazaRequireAuth = true
	now = now.Add(official.PublicSettingsCacheTTL + time.Second)
	rrAuth := httptest.NewRecorder()
	mux.ServeHTTP(rrAuth, httptest.NewRequest(http.MethodGet, "/api/public/model-plaza", nil))
	if rrAuth.Code != http.StatusNotFound {
		t.Fatalf("model-plaza with require_auth=true expected 404, got %d", rrAuth.Code)
	}

	// Disabled returns 404.
	modelPlazaRequireAuth = false
	modelPlazaEnabled = false
	now = now.Add(official.PublicSettingsCacheTTL + time.Second)
	rrDisabled := httptest.NewRecorder()
	mux.ServeHTTP(rrDisabled, httptest.NewRequest(http.MethodGet, "/api/public/model-plaza", nil))
	if rrDisabled.Code != http.StatusNotFound {
		t.Fatalf("model-plaza disabled expected 404, got %d", rrDisabled.Code)
	}

	// Settings failure fails closed -> 404.
	settingsFail = true
	now = now.Add(official.PublicSettingsCacheTTL + time.Second)
	rrFail := httptest.NewRecorder()
	mux.ServeHTTP(rrFail, httptest.NewRequest(http.MethodGet, "/api/public/model-plaza", nil))
	if rrFail.Code != http.StatusNotFound {
		t.Fatalf("model-plaza settings failure expected 404, got %d", rrFail.Code)
	}

	// 2. Public key usage: query param rejected, missing key 401, quota success with micros & no secret/account_cost leak.
	doUsage := func(target, authHeader, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		req.RemoteAddr = remote
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	if rr := doUsage("/api/public/key-usage?key="+secretKey, "", "198.51.100.1:1234"); rr.Code != http.StatusBadRequest || strings.Contains(rr.Body.String(), secretKey) {
		t.Fatalf("query key expected 400 without echo, got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doUsage("/api/public/key-usage", "", "198.51.100.1:1234"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("missing key expected 401, got %d", rr.Code)
	}
	if rr := doUsage("/api/public/key-usage?days=999", "Bearer "+secretKey, "198.51.100.1:1234"); rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid days expected 400, got %d", rr.Code)
	}
	if rr := doUsage("/api/public/key-usage?start_date=2026-12-01", "Bearer "+secretKey, "198.51.100.1:1234"); rr.Code != http.StatusBadRequest {
		t.Fatalf("partial date range expected 400, got %d", rr.Code)
	}

	rrQuota := doUsage("/api/public/key-usage?start_date=2026-12-01&end_date=2026-12-21&days=7", "Bearer "+secretKey, "198.51.100.1:1234")
	if rrQuota.Code != http.StatusOK {
		t.Fatalf("quota key usage expected 200, got %d (%s)", rrQuota.Code, rrQuota.Body.String())
	}
	bodyQuota := rrQuota.Body.String()
	if strings.Contains(bodyQuota, secretKey) || strings.Contains(bodyQuota, "account_cost") {
		t.Fatalf("key usage leaked secret or account_cost: %s", bodyQuota)
	}
	var parsed PublicKeyUsageView
	if err := json.Unmarshal(rrQuota.Body.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.LimitMicros == nil || *parsed.LimitMicros != 10_000_000 || parsed.RemainingMicros == nil || *parsed.RemainingMicros != 7_500_000 {
		t.Fatalf("unexpected quota micros: %+v", parsed)
	}

	// Unrestricted subscription with remaining=-1 must omit remaining_micros.
	usageMode = "unrestricted"
	rrUn := doUsage("/api/public/key-usage", "Bearer "+secretKey, "198.51.100.2:1234")
	if rrUn.Code != http.StatusOK {
		t.Fatalf("unrestricted expected 200, got %d (%s)", rrUn.Code, rrUn.Body.String())
	}
	var parsedUn PublicKeyUsageView
	if err := json.Unmarshal(rrUn.Body.Bytes(), &parsedUn); err != nil {
		t.Fatal(err)
	}
	if parsedUn.RemainingMicros != nil {
		t.Fatalf("expected remaining_micros omitted for -1 unlimited sentinel, got %d", *parsedUn.RemainingMicros)
	}
	if parsedUn.BalanceMicros == nil || *parsedUn.BalanceMicros != 12_345_678 {
		t.Fatalf("expected balance_micros=12345678, got %+v", parsedUn.BalanceMicros)
	}

	// Disabled key -> 403 account_disabled; wrong key -> 401 invalid_credentials without echo.
	usageMode = "disabled"
	if rr := doUsage("/api/public/key-usage", "Bearer "+secretKey, "198.51.100.3:1234"); rr.Code != http.StatusForbidden {
		t.Fatalf("disabled key expected 403, got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr := doUsage("/api/public/key-usage", "Bearer wrong-key", "198.51.100.3:1234"); rr.Code != http.StatusUnauthorized || strings.Contains(rr.Body.String(), secretKey) {
		t.Fatalf("wrong key expected 401 without echo, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 3. Per-IP rate limiting triggers 429 rate_limited.
	usageMode = "quota"
	var got429 bool
	for i := 0; i < 35; i++ {
		if rr := doUsage("/api/public/key-usage", "Bearer "+secretKey, "198.51.100.99:1234"); rr.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("expected 429 rate_limited after exceeding per-IP limit")
	}

	// 4. Center mode returns 404 for both public routes.
	centerMux := http.NewServeMux()
	Register(centerMux, Deps{Enabled: false})
	for _, path := range []string{"/api/public/key-usage", "/api/public/model-plaza"} {
		rr := httptest.NewRecorder()
		centerMux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusNotFound {
			t.Fatalf("center %s expected 404, got %d", path, rr.Code)
		}
	}
}
