package userproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const testOrigin = "https://panel.example.test"

type testEnv struct {
	mux     *http.ServeMux
	mgr     *standalone.SessionManager
	oc      *official.Client
	cookie  string
	csrf    string
	now     time.Time
	handler func(w http.ResponseWriter, r *http.Request)
}

func newTestEnv(t *testing.T, enabled bool, officialHandler http.HandlerFunc) *testEnv {
	t.Helper()
	srv := httptest.NewServer(officialHandler)
	t.Cleanup(srv.Close)

	oc, err := official.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := standalone.NewSessionManager(nil, platform.NewSecretBox("userproxy-test-secret-32-bytes!!"), oc)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	cookie, sess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID:      42,
		Role:        standalone.RoleUser,
		Email:       "u@example.test",
		Username:    "alice",
		DisplayName: "Alice",
	}, standalone.Tokens{
		Access:    "at-valid",
		Refresh:   "rt-valid",
		ExpiresAt: now.Add(time.Hour),
	}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, Deps{
		Enabled:  enabled,
		Origin:   testOrigin,
		Sessions: mgr,
		Official: oc,
		Now:      func() time.Time { return now },
	})
	return &testEnv{
		mux:    mux,
		mgr:    mgr,
		oc:     oc,
		cookie: cookie,
		csrf:   sess.CSRFToken(),
		now:    now,
	}
}

func (e *testEnv) do(method, target string, body string, withCSRF bool) *httptest.ResponseRecorder {
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rdr)
	if e.cookie != "" {
		req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: e.cookie})
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if withCSRF {
		req.Header.Set("Origin", testOrigin)
		req.Header.Set("X-CSRF-Token", e.csrf)
	}
	rr := httptest.NewRecorder()
	e.mux.ServeHTTP(rr, req)
	return rr
}

func writeOfficialOK(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": data})
}

func mockOfficialAll(t *testing.T, channelsEnabled, plazaEnabled bool, publicHits *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/settings/public":
			if publicHits != nil {
				publicHits.Add(1)
			}
			writeOfficialOK(w, map[string]any{
				"available_channels_enabled": channelsEnabled,
				"model_plaza_enabled":        plazaEnabled,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/profile":
			writeOfficialOK(w, map[string]any{
				"id":                            42,
				"email":                         "u@example.test",
				"username":                      "alice",
				"role":                          "user",
				"avatar_url":                    "https://cdn.example.test/a.png",
				"balance":                       12.5,
				"frozen_balance":                1.25,
				"concurrency":                   5,
				"rpm_limit":                     60,
				"status":                        "active",
				"allowed_groups":                []int64{1, 2},
				"balance_notify_enabled":        true,
				"balance_notify_threshold_type": "fixed",
				"balance_notify_threshold":      5.0,
				"balance_notify_extra_emails":   []string{"ops@example.test"},
				"total_recharged":               100.0,
				"last_active_at":                "2026-12-21T09:00:00Z",
				"created_at":                    "2026-01-01T00:00:00Z",
				"updated_at":                    "2026-12-21T09:00:00Z",
				"secret_extra":                  "should-be-dropped",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/user":
			writeOfficialOK(w, map[string]any{
				"id":                          42,
				"email":                       "u@example.test",
				"username":                    "alice-updated",
				"role":                        "user",
				"balance":                     12.5,
				"frozen_balance":              0,
				"concurrency":                 5,
				"rpm_limit":                   60,
				"status":                      "active",
				"allowed_groups":              []int64{1},
				"balance_notify_enabled":      false,
				"balance_notify_threshold":    nil,
				"balance_notify_extra_emails": nil,
				"total_recharged":             100.0,
				"created_at":                  "2026-01-01T00:00:00Z",
				"updated_at":                  "2026-12-21T10:00:00Z",
				"password_hash":               "leak-drop",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/user/password":
			writeOfficialOK(w, map[string]any{"message": "Password changed successfully", "extra": "drop"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/keys":
			v6 := sampleOfficialKey(103, "sk-live-secret-ipv6-7890")
			v6["last_used_ip"] = "2001:db8:1:2:3:4:5:6"
			writeOfficialOK(w, map[string]any{
				"items": []map[string]any{
					sampleOfficialKey(101, "sk-live-secret-abcdef123456"),
					v6,
				},
				"total":     2,
				"page":      1,
				"page_size": 20,
				"pages":     1,
				"extra":     "drop",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/keys/101":
			writeOfficialOK(w, sampleOfficialKey(101, "sk-live-secret-abcdef123456"))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/keys":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if gid, ok := body["group_id"]; ok && gid != nil {
				if _, isNum := gid.(float64); !isNum {
					t.Errorf("expected numeric group_id forwarded to official, got %T (%v)", gid, gid)
				}
			}
			writeOfficialOK(w, sampleOfficialKey(102, "sk-created-plaintext-9999"))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/keys/101":
			writeOfficialOK(w, sampleOfficialKey(101, "sk-live-secret-abcdef123456"))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/keys/101":
			writeOfficialOK(w, map[string]any{"message": "API key deleted successfully", "extra": "drop"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/usage":
			writeOfficialOK(w, map[string]any{
				"items": []map[string]any{
					{
						"id":                           9001,
						"user_id":                      42,
						"api_key_id":                   101,
						"account_id":                   777,
						"request_id":                   "req-1",
						"model":                        "claude-sonnet-4",
						"service_tier":                 "default",
						"reasoning_effort":             "medium",
						"inbound_endpoint":             "/v1/messages",
						"upstream_endpoint":            "https://internal.upstream",
						"group_id":                     2,
						"subscription_id":              33,
						"input_tokens":                 100,
						"output_tokens":                50,
						"cache_creation_tokens":        0,
						"cache_read_tokens":            20,
						"cache_creation_5m_tokens":     0,
						"cache_creation_1h_tokens":     0,
						"input_cost":                   0.001,
						"output_cost":                  0.002,
						"cache_creation_cost":          0,
						"cache_read_cost":              0.0001,
						"total_cost":                   0.0031,
						"actual_cost":                  0.0031,
						"rate_multiplier":              1.0,
						"long_context_billing_applied": false,
						"billing_type":                 0,
						"request_type":                 0,
						"stream":                       true,
						"duration_ms":                  420,
						"first_token_ms":               120,
						"image_count":                  0,
						"image_size":                   "",
						"billing_mode":                 "token",
						"ip_address":                   "1.2.3.4",
						"session_id":                   "sess-internal",
						"created_at":                   "2026-12-21T09:30:00Z",
						"api_key": map[string]any{
							"id":   101,
							"name": "primary",
							"key":  "sk-live-secret-abcdef123456",
						},
						"group": map[string]any{
							"id":       2,
							"name":     "pro",
							"platform": "anthropic",
							"extra":    "drop",
						},
					},
				},
				"total":     1,
				"page":      1,
				"page_size": 20,
				"pages":     1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/usage/stats":
			writeOfficialOK(w, map[string]any{
				"total_requests":              10,
				"total_input_tokens":          1000,
				"total_output_tokens":         500,
				"total_cache_tokens":          200,
				"total_cache_creation_tokens": 50,
				"total_cache_read_tokens":     150,
				"total_tokens":                1700,
				"total_cost":                  1.25,
				"total_actual_cost":           1.10,
				"total_account_cost":          0.55,
				"average_duration_ms":         310.5,
				"upstream_endpoints":          []string{"https://secret"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/usage/dashboard/trend":
			writeOfficialOK(w, map[string]any{
				"trend": []map[string]any{
					{
						"date":                  "2026-12-20",
						"requests":              10,
						"input_tokens":          1000,
						"output_tokens":         500,
						"cache_creation_tokens": 50,
						"cache_read_tokens":     150,
						"total_tokens":          1700,
						"cost":                  1.25,
						"actual_cost":           1.10,
						"account_cost":          0.55,
					},
				},
				"start_date":  "2026-12-14",
				"end_date":    "2026-12-20",
				"granularity": "day",
				"extra":       "drop",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/redeem":
			writeOfficialOK(w, sampleOfficialRedeem(55, "RDM-SECRET-CODE-ABCD"))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/redeem/history":
			zeroGroup := sampleOfficialRedeem(56, "RDM-ZERO-GROUP-5678")
			zeroGroup["group_id"] = 0
			writeOfficialOK(w, []map[string]any{sampleOfficialRedeem(55, "RDM-SECRET-CODE-ABCD"), zeroGroup})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/subscriptions":
			writeOfficialOK(w, []map[string]any{sampleOfficialSubscription(77)})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/subscriptions/progress":
			writeOfficialOK(w, []map[string]any{
				{
					"subscription": sampleOfficialSubscription(77),
					"progress": map[string]any{
						"id":              77,
						"group_name":      "pro",
						"expires_at":      "2027-01-20T00:00:00Z",
						"expires_in_days": 30,
						"daily": map[string]any{
							"limit_usd":         20,
							"used_usd":          5,
							"remaining_usd":     15,
							"percentage":        25,
							"window_start":      "2026-12-21T00:00:00Z",
							"resets_at":         "2026-12-22T00:00:00Z",
							"resets_in_seconds": 50000,
						},
						"extra": "drop",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/groups/available":
			writeOfficialOK(w, []map[string]any{
				{
					"id":                           2,
					"name":                         "pro",
					"description":                  "Pro tier",
					"platform":                     "anthropic",
					"rate_multiplier":              1.0,
					"is_exclusive":                 false,
					"status":                       "active",
					"subscription_type":            "standard",
					"daily_limit_usd":              20.0,
					"weekly_limit_usd":             100.0,
					"monthly_limit_usd":            300.0,
					"long_context_pricing_enabled": true,
					"allow_image_generation":       false,
					"allow_batch_image_generation": false,
					"image_rate_independent":       false,
					"image_rate_multiplier":        1.0,
					"peak_rate_enabled":            false,
					"peak_start":                   "",
					"peak_end":                     "",
					"peak_rate_multiplier":         1.0,
					"claude_code_only":             false,
					"rpm_limit":                    60,
					"max_reasoning_effort":         "high",
					"allow_messages_dispatch":      true,
					"allow_live":                   false,
					"created_at":                   "2026-01-01T00:00:00Z",
					"updated_at":                   "2026-12-01T00:00:00Z",
					"internal_secret":              "drop",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/announcements":
			writeOfficialOK(w, []map[string]any{
				{
					"id":          12,
					"title":       "Maintenance",
					"content":     "Scheduled window",
					"notify_mode": "banner",
					"starts_at":   "2026-12-20T00:00:00Z",
					"ends_at":     "2026-12-22T00:00:00Z",
					"read_at":     nil,
					"created_at":  "2026-12-20T00:00:00Z",
					"updated_at":  "2026-12-20T00:00:00Z",
					"extra":       "drop",
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/announcements/12/read":
			writeOfficialOK(w, map[string]any{"message": "ok", "extra": "drop"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/totp/status":
			writeOfficialOK(w, map[string]any{"enabled": true, "enabled_at": 1700000000, "feature_enabled": true, "extra": "drop"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/totp/verification-method":
			writeOfficialOK(w, map[string]any{"method": "email", "extra": "drop"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/totp/send-code":
			writeOfficialOK(w, map[string]any{"success": true, "extra": "drop"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/totp/setup":
			writeOfficialOK(w, map[string]any{"secret": "JBSWY3DPEHPK3PXP", "qr_code_url": "otpauth://totp/test", "setup_token": "tok-setup", "countdown": 300, "extra": "drop"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/totp/enable":
			writeOfficialOK(w, map[string]any{"success": true, "extra": "drop"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/totp/disable":
			writeOfficialOK(w, map[string]any{"success": true, "extra": "drop"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/channels/available":
			writeOfficialOK(w, []map[string]any{
				{
					"name":        "Claude Main",
					"description": "Primary channel",
					"id":          99,
					"platforms": []map[string]any{
						{
							"platform": "anthropic",
							"groups": []map[string]any{
								{
									"id":                   2,
									"name":                 "pro",
									"platform":             "anthropic",
									"subscription_type":    "standard",
									"rate_multiplier":      1.0,
									"peak_rate_enabled":    false,
									"peak_start":           "",
									"peak_end":             "",
									"peak_rate_multiplier": 1.0,
									"is_exclusive":         false,
								},
							},
							"supported_models": []map[string]any{
								{
									"name":     "claude-sonnet-4",
									"platform": "anthropic",
									"pricing": map[string]any{
										"billing_mode":         "token",
										"input_price":          3.0,
										"output_price":         15.0,
										"cache_write_price":    3.75,
										"cache_write_1h_price": nil,
										"cache_read_price":     0.3,
										"image_input_price":    nil,
										"image_output_price":   nil,
										"per_request_price":    nil,
										"intervals":            []any{},
									},
								},
							},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/model-plaza":
			writeOfficialOK(w, map[string]any{
				"description": "Available models",
				"groups": []map[string]any{
					{
						"id":                           2,
						"name":                         "pro",
						"description":                  "Pro group",
						"platform":                     "anthropic",
						"subscription_type":            "standard",
						"rate_multiplier":              1.0,
						"peak_rate_enabled":            false,
						"peak_start":                   "",
						"peak_end":                     "",
						"peak_rate_multiplier":         1.0,
						"is_exclusive":                 false,
						"image_rate_independent":       false,
						"image_rate_multiplier":        1.0,
						"long_context_pricing_enabled": false,
						"models": []map[string]any{
							{
								"name":     "claude-sonnet-4",
								"platform": "anthropic",
								"pricing": map[string]any{
									"billing_mode":         "token",
									"input_price":          3.0,
									"output_price":         15.0,
									"cache_write_price":    3.75,
									"cache_write_1h_price": nil,
									"cache_read_price":     0.3,
									"image_input_price":    nil,
									"image_output_price":   nil,
									"per_request_price":    nil,
									"intervals":            []any{},
								},
								"official_pricing": map[string]any{
									"input_price":       3.0,
									"output_price":      15.0,
									"cache_write_price": 3.75,
									"cache_read_price":  0.3,
								},
							},
						},
					},
				},
				"extra": "drop",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func sampleOfficialKey(id int64, rawKey string) map[string]any {
	return map[string]any{
		"id":                  id,
		"user_id":             42,
		"key":                 rawKey,
		"name":                "primary",
		"group_id":            2,
		"status":              "active",
		"ip_whitelist":        []string{"1.2.3.4"},
		"ip_blacklist":        []string{},
		"last_used_at":        "2026-12-21T09:00:00Z",
		"last_used_ip":        "1.2.3.4",
		"quota":               50.0,
		"quota_used":          12.5,
		"expires_at":          nil,
		"created_at":          "2026-01-01T00:00:00Z",
		"updated_at":          "2026-12-21T09:00:00Z",
		"current_concurrency": 1,
		"rate_limit_5h":       10.0,
		"rate_limit_1d":       50.0,
		"rate_limit_7d":       200.0,
		"usage_5h":            1.0,
		"usage_1d":            5.0,
		"usage_7d":            12.5,
		"window_5h_start":     nil,
		"window_1d_start":     nil,
		"window_7d_start":     nil,
		"extra_secret":        "drop",
		"group": map[string]any{
			"id":                2,
			"name":              "pro",
			"platform":          "anthropic",
			"subscription_type": "standard",
			"rate_multiplier":   1.0,
			"is_exclusive":      false,
			"internal":          "drop",
		},
	}
}

func sampleOfficialRedeem(id int64, code string) map[string]any {
	return map[string]any{
		"id":            id,
		"code":          code,
		"type":          "balance",
		"value":         20.0,
		"status":        "used",
		"used_by":       42,
		"used_at":       "2026-12-20T12:00:00Z",
		"created_at":    "2026-12-01T00:00:00Z",
		"expires_at":    nil,
		"group_id":      nil,
		"validity_days": 0,
		"notes":         "promo",
		"extra":         "drop",
	}
}

func sampleOfficialSubscription(id int64) map[string]any {
	return map[string]any{
		"id":                   id,
		"user_id":              42,
		"group_id":             2,
		"starts_at":            "2026-12-20T00:00:00Z",
		"expires_at":           "2027-01-20T00:00:00Z",
		"status":               "active",
		"daily_window_start":   "2026-12-21T00:00:00Z",
		"weekly_window_start":  "2026-12-15T00:00:00Z",
		"monthly_window_start": "2026-12-01T00:00:00Z",
		"daily_usage_usd":      5.0,
		"weekly_usage_usd":     20.0,
		"monthly_usage_usd":    50.0,
		"created_at":           "2026-12-20T00:00:00Z",
		"updated_at":           "2026-12-21T00:00:00Z",
		"extra":                "drop",
	}
}

func TestAllRoutesSucceedAndProjectStrictly(t *testing.T) {
	var publicHits atomic.Int32
	env := newTestEnv(t, true, mockOfficialAll(t, true, true, &publicHits))

	cases := []struct {
		method string
		path   string
		body   string
		csrf   bool
		check  func(t *testing.T, body string)
	}{
		{http.MethodGet, "/api/user/profile", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"id":"42"`) || strings.Contains(s, "secret_extra") {
				t.Fatalf("unexpected profile projection: %s", s)
			}
			for _, dropped := range []string{"balance_notify_threshold_type", "balance_notify_extra_emails"} {
				if strings.Contains(s, dropped) {
					t.Fatalf("profile projection must omit unsupported %q: %s", dropped, s)
				}
			}
		}},
		{http.MethodPut, "/api/user/profile", `{"username":"alice-updated","balance_notify_enabled":true,"balance_notify_threshold_micros":10000000}`, true, func(t *testing.T, s string) {
			if !strings.Contains(s, `"username":"alice-updated"`) || strings.Contains(s, "password_hash") {
				t.Fatalf("unexpected profile update projection: %s", s)
			}
			for _, dropped := range []string{"balance_notify_threshold_type", "balance_notify_extra_emails"} {
				if strings.Contains(s, dropped) {
					t.Fatalf("profile update projection must omit unsupported %q: %s", dropped, s)
				}
			}
		}},
		{http.MethodPut, "/api/user/profile/password", `{"old_password":"old","new_password":"newpassword1"}`, true, func(t *testing.T, s string) {
			if strings.Contains(s, "extra") {
				t.Fatalf("extra field leaked: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/keys?page=1&page_size=20&ignored=1", "", false, func(t *testing.T, s string) {
			if strings.Contains(s, "sk-live-secret-abcdef123456") || strings.Contains(s, "sk-live-secret-ipv6-7890") || strings.Contains(s, `"key":`) || !strings.Contains(s, `"key_masked":"••••••••3456"`) {
				t.Fatalf("list keys leaked plaintext or missed mask: %s", s)
			}
			if !strings.Contains(s, `"last_used_ip":"1.2.3.0/24"`) || strings.Contains(s, `"last_used_ip":"1.2.3.4"`) {
				t.Fatalf("list keys failed to mask IPv4 last_used_ip: %s", s)
			}
			if !strings.Contains(s, `"last_used_ip":"2001:db8:1:2::/64"`) || strings.Contains(s, "2001:db8:1:2:3:4:5:6") {
				t.Fatalf("list keys failed to mask IPv6 last_used_ip: %s", s)
			}
			if !strings.Contains(s, `"id":"101"`) || strings.Contains(s, "extra_secret") {
				t.Fatalf("list keys projection invalid: %s", s)
			}
			if !strings.Contains(s, `"more":false`) || !strings.Contains(s, `"total":2`) || !strings.Contains(s, `"pages":1`) || strings.Contains(s, `"page_size"`) {
				t.Fatalf("list keys must use platform.PageResult shape: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/keys/101", "", false, func(t *testing.T, s string) {
			if strings.Contains(s, "sk-live-secret-abcdef123456") || strings.Contains(s, `"key":`) {
				t.Fatalf("key detail leaked plaintext: %s", s)
			}
			if !strings.Contains(s, `"last_used_ip":"1.2.3.0/24"`) || strings.Contains(s, `"last_used_ip":"1.2.3.4"`) {
				t.Fatalf("key detail failed to mask IPv4 last_used_ip: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/keys", `{"name":"primary","group_id":"2"}`, true, func(t *testing.T, s string) {
			if !strings.Contains(s, `"key":"sk-created-plaintext-9999"`) || !strings.Contains(s, `"key_masked":"••••••••9999"`) {
				t.Fatalf("create key must include one-time plaintext key and mask: %s", s)
			}
		}},
		{http.MethodPut, "/api/user/keys/101", `{"name":"renamed","status":"inactive","group_id":null}`, true, func(t *testing.T, s string) {
			if strings.Contains(s, "sk-live-secret-abcdef123456") || strings.Contains(s, `"key":`) {
				t.Fatalf("key update leaked plaintext: %s", s)
			}
		}},
		{http.MethodDelete, "/api/user/keys/101", "", true, func(t *testing.T, s string) {
			if strings.Contains(s, "extra") {
				t.Fatalf("delete key leaked extra: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/usage?page=1&api_key_id=101&model=claude-sonnet-4", "", false, func(t *testing.T, s string) {
			for _, forbid := range []string{"account_id", "upstream_endpoint", "ip_address", "session_id", "sk-live-secret-abcdef123456"} {
				if strings.Contains(s, forbid) {
					t.Fatalf("usage leaked forbidden %q: %s", forbid, s)
				}
			}
			if !strings.Contains(s, `"id":"9001"`) || !strings.Contains(s, `"key_masked":"••••••••3456"`) {
				t.Fatalf("usage projection missing expected fields: %s", s)
			}
			if !strings.Contains(s, `"more":false`) || !strings.Contains(s, `"total":1`) || !strings.Contains(s, `"pages":1`) || strings.Contains(s, `"page_size"`) {
				t.Fatalf("usage must use platform.PageResult shape: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/usage/stats?period=week", "", false, func(t *testing.T, s string) {
			if strings.Contains(s, "total_account_cost") || strings.Contains(s, "upstream_endpoints") {
				t.Fatalf("usage stats leaked operator cost/endpoints: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/usage/trend?period=week&granularity=day", "", false, func(t *testing.T, s string) {
			if strings.Contains(s, "account_cost") || strings.Contains(s, "extra") {
				t.Fatalf("usage trend leaked extra field: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/redeem", `{"code":"RDM-SECRET-CODE-ABCD"}`, true, func(t *testing.T, s string) {
			if strings.Contains(s, "RDM-SECRET-CODE-ABCD") || !strings.Contains(s, `"code_masked":"••••••••ABCD"`) {
				t.Fatalf("redeem leaked plaintext code: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/redeem/history", "", false, func(t *testing.T, s string) {
			if strings.Contains(s, "RDM-SECRET-CODE-ABCD") || !strings.Contains(s, `"code_masked":"••••••••ABCD"`) {
				t.Fatalf("redeem history leaked plaintext code: %s", s)
			}
			if strings.Contains(s, `"group_id":"0"`) {
				t.Fatalf("redeem history must normalize group_id 0 to omitted/null: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/subscriptions", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"id":"77"`) || strings.Contains(s, "extra") {
				t.Fatalf("subscriptions projection invalid: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/subscriptions/progress", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"limit_micros":20000000`) || strings.Contains(s, `"limit_usd"`) || strings.Contains(s, "extra") {
				t.Fatalf("subscription progress projection invalid: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/groups", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"id":"2"`) || strings.Contains(s, "internal_secret") {
				t.Fatalf("groups projection invalid: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/announcements?unread_only=true", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"id":"12"`) || strings.Contains(s, "extra") {
				t.Fatalf("announcements projection invalid: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/announcements/12/read", "", true, func(t *testing.T, s string) {
			if strings.Contains(s, "extra") {
				t.Fatalf("mark read leaked extra: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/totp/status", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"enabled_at":"1700000000"`) || strings.Contains(s, "extra") {
				t.Fatalf("totp status projection invalid: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/totp/verification-method", "", false, func(t *testing.T, s string) {
			if strings.TrimSpace(s) != `{"method":"email"}` {
				t.Fatalf("totp verification-method projection invalid: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/totp/send-code", "", true, func(t *testing.T, s string) {
			if !strings.Contains(s, `"success":true`) || strings.Contains(s, "extra") {
				t.Fatalf("totp send-code projection invalid: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/totp/setup", "", true, func(t *testing.T, s string) {
			if !strings.Contains(s, `"setup_token":"tok-setup"`) || strings.Contains(s, "extra") {
				t.Fatalf("totp setup projection invalid: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/totp/enable", `{"totp_code":"123456","setup_token":"tok-setup"}`, true, func(t *testing.T, s string) {
			if !strings.Contains(s, `"success":true`) || strings.Contains(s, "extra") {
				t.Fatalf("totp enable projection invalid: %s", s)
			}
		}},
		{http.MethodPost, "/api/user/totp/disable", `{"password":"pw"}`, true, func(t *testing.T, s string) {
			if !strings.Contains(s, `"success":true`) || strings.Contains(s, "extra") {
				t.Fatalf("totp disable projection invalid: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/channels", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"name":"Claude Main"`) || strings.Contains(s, `"id":99`) {
				t.Fatalf("channels projection invalid: %s", s)
			}
		}},
		{http.MethodGet, "/api/user/models", "", false, func(t *testing.T, s string) {
			if !strings.Contains(s, `"id":"2"`) || strings.Contains(s, "extra") {
				t.Fatalf("model plaza projection invalid: %s", s)
			}
		}},
	}
	for _, tc := range cases {
		rr := env.do(tc.method, tc.path, tc.body, tc.csrf)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s %s expected 200, got %d (%s)", tc.method, tc.path, rr.Code, rr.Body.String())
		}
		tc.check(t, rr.Body.String())
	}
	if publicHits.Load() != 1 {
		t.Fatalf("expected /api/v1/settings/public cached to 1 hit, got %d", publicHits.Load())
	}
}

func TestRequestBodyValidationAndOffTable404(t *testing.T) {
	env := newTestEnv(t, true, mockOfficialAll(t, true, true, nil))

	// Extra fields rejected with 400 invalid_request.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPut, "/api/user/profile", `{"username":"ok","role":"admin"}`},
		{http.MethodPut, "/api/user/profile", `{"balance_notify_threshold_type":"percentage"}`},
		{http.MethodPut, "/api/user/profile", `{"balance_notify_extra_emails":["a@example.test"]}`},
		{http.MethodPost, "/api/user/totp/send-code", `{"email":"a@example.test"}`},
		{http.MethodPost, "/api/user/keys", `{"name":"k1","user_id":1}`},
		{http.MethodPut, "/api/user/keys/101", `{"name":"k1","unknown_field":true}`},
		{http.MethodPost, "/api/user/redeem", `{"code":"ABC","value":999}`},
		{http.MethodPost, "/api/user/totp/enable", `{"totp_code":"123456","setup_token":"t","extra":1}`},
		{http.MethodPost, "/api/user/totp/enable", `{"totp_code":"abcdef","setup_token":"t"}`},
		{http.MethodPut, "/api/user/profile/password", `{"old_password":"a","new_password":"123"}`},
		{http.MethodPost, "/api/user/keys", `{"name":"k1","group_id":"bad"}`},
		{http.MethodDelete, "/api/user/keys/101", `{"unexpected":true}`},
		{http.MethodGet, "/api/user/keys/0", ""},
		{http.MethodGet, "/api/user/keys/abc", ""},
		{http.MethodGet, "/api/user/usage?api_key_id=0", ""},
	} {
		rr := env.do(tc.method, tc.path, tc.body, true)
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"code":"invalid_request"`) {
			t.Fatalf("%s %s (%s) expected 400 invalid_request, got %d (%s)", tc.method, tc.path, tc.body, rr.Code, rr.Body.String())
		}
	}

	// Trailing garbage rejected.
	rr := env.do(http.MethodPost, "/api/user/redeem", `{"code":"ABC"}{}`, true)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"code":"invalid_request"`) {
		t.Fatalf("trailing JSON expected 400 invalid_request, got %d (%s)", rr.Code, rr.Body.String())
	}

	// Wrong content type -> 415 json_required.
	req := httptest.NewRequest(http.MethodPost, "/api/user/redeem", bytes.NewBufferString(`{"code":"ABC"}`))
	req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: env.cookie})
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("X-CSRF-Token", env.csrf)
	req.Header.Set("Content-Type", "text/plain")
	rr = httptest.NewRecorder()
	env.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong content-type expected 415, got %d", rr.Code)
	}

	// Off-table paths -> 404.
	for _, p := range []string{"/api/user/unknown", "/api/user/admin/users", "/api/user/payment/orders", "/api/user/affiliate"} {
		rr := env.do(http.MethodGet, p, "", false)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("off-table %s expected 404, got %d", p, rr.Code)
		}
	}
}

func TestFlexIDZeroNormalization(t *testing.T) {
	if got := flexIDPtr(""); got != nil {
		t.Fatalf("expected nil for empty FlexID, got %q", *got)
	}
	if got := flexIDPtr("0"); got != nil {
		t.Fatalf("expected nil for zero FlexID, got %q", *got)
	}
	if got := flexIDPtr("42"); got == nil || *got != "42" {
		t.Fatalf("expected 42, got %v", got)
	}
	slice := flexIDSliceToStrings([]FlexID{"", "0", "8", "0", "9"})
	if len(slice) != 2 || slice[0] != "8" || slice[1] != "9" {
		t.Fatalf("expected [8 9], got %v", slice)
	}

	// Redeem history: numeric 0, string "0", null, and positive group_id.
	rawRedeem := json.RawMessage(`[
		{"id":1,"code":"CODE-ONE-1234","type":"balance","value":10,"status":"used","used_at":null,"created_at":"2026-12-01T00:00:00Z","group_id":0},
		{"id":2,"code":"CODE-TWO-1234","type":"balance","value":10,"status":"used","used_at":null,"created_at":"2026-12-01T00:00:00Z","group_id":"0"},
		{"id":3,"code":"CODE-THREE-1234","type":"balance","value":10,"status":"used","used_at":null,"created_at":"2026-12-01T00:00:00Z","group_id":null},
		{"id":4,"code":"CODE-FOUR-1234","type":"subscription","value":30,"status":"used","used_at":null,"created_at":"2026-12-01T00:00:00Z","group_id":9}
	]`)
	out, err := projectRedeemHistory(rawRedeem)
	if err != nil {
		t.Fatalf("projectRedeemHistory: %v", err)
	}
	hist := out.(RedeemHistoryView)
	if len(hist.Items) != 4 {
		t.Fatalf("expected 4 items, got %d", len(hist.Items))
	}
	for i := 0; i < 3; i++ {
		if hist.Items[i].GroupID != nil {
			t.Fatalf("item %d expected nil group_id, got %q", i, *hist.Items[i].GroupID)
		}
	}
	if hist.Items[3].GroupID == nil || *hist.Items[3].GroupID != "9" {
		t.Fatalf("item 3 expected group_id 9, got %v", hist.Items[3].GroupID)
	}
	encoded, err := json.Marshal(hist)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), `"group_id":"0"`) {
		t.Fatalf("marshaled redeem history still contains zero group_id: %s", encoded)
	}

	// Optional IDs on API keys and usage logs normalize 0 / "0" to null.
	rawKey := json.RawMessage(`{"id":101,"user_id":42,"key":"sk-test-1234567890","name":"k","group_id":0,"status":"active","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`)
	kOut, err := projectAPIKeyMasked(rawKey)
	if err != nil {
		t.Fatalf("projectAPIKeyMasked: %v", err)
	}
	if kOut.(APIKeyView).GroupID != nil {
		t.Fatalf("expected nil APIKeyView.GroupID for 0, got %v", kOut.(APIKeyView).GroupID)
	}

	rawUsage := json.RawMessage(`{"items":[{"id":9,"api_key_id":0,"request_id":"r","model":"m","group_id":"0","subscription_id":0,"created_at":"2026-12-01T00:00:00Z"}],"total":1,"page":1,"page_size":20,"pages":1}`)
	uOut, err := projectUsagePage(rawUsage)
	if err != nil {
		t.Fatalf("projectUsagePage: %v", err)
	}
	uPage := uOut.(platform.PageResult[UsageLogView])
	if uPage.Items[0].APIKeyID != nil || uPage.Items[0].GroupID != nil || uPage.Items[0].SubscriptionID != nil {
		t.Fatalf("expected all optional usage IDs nil for zero values, got %+v", uPage.Items[0])
	}

	rawRespModel := json.RawMessage(`{"items":[
		{"id":1,"model":"gpt-5","response_model":"gpt-5-2026-01","input_tokens":10,"output_tokens":5,"created_at":"2026-12-01T00:00:00Z"},
		{"id":2,"model":"gpt-5","response_model":"gpt-5","input_tokens":10,"output_tokens":5,"created_at":"2026-12-01T00:00:00Z"}
	],"total":2,"page":1,"page_size":20,"pages":1}`)
	rmOut, err := projectUsagePage(rawRespModel)
	if err != nil {
		t.Fatalf("projectUsagePage response_model: %v", err)
	}
	rmItems := rmOut.(platform.PageResult[UsageLogView]).Items
	if rmItems[0].ResponseModel != "gpt-5-2026-01" {
		t.Fatalf("expected distinct response_model preserved, got %q", rmItems[0].ResponseModel)
	}
	if rmItems[1].ResponseModel != "" {
		t.Fatalf("expected identical response_model omitted, got %q", rmItems[1].ResponseModel)
	}

	// Profile allowed_groups strips zero/empty sentinel entries.
	rawProfile := json.RawMessage(`{"id":42,"email":"u@example.test","username":"u","role":"user","status":"active","allowed_groups":[0,"0","",8,9],"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`)
	pOut, err := projectProfile(rawProfile)
	if err != nil {
		t.Fatalf("projectProfile: %v", err)
	}
	ag := pOut.(UserProfileView).AllowedGroups
	if len(ag) != 2 || ag[0] != "8" || ag[1] != "9" {
		t.Fatalf("expected allowed_groups [8 9], got %v", ag)
	}

	// Malformed FlexID inputs are rejected.
	for _, bad := range []string{`"00"`, `"-1"`, `"abc"`, `1.5`} {
		var id FlexID
		if err := json.Unmarshal([]byte(bad), &id); err == nil {
			t.Fatalf("expected FlexID unmarshal error for %s", bad)
		}
	}
}

func TestRouteTableRejectsAdminAndUnsafeEntries(t *testing.T) {
	badSpecs := []struct {
		name string
		spec RouteSpec
	}{
		{"direct admin prefix", RouteSpec{Method: http.MethodGet, PanelPath: "/api/user/bad", OfficialPath: "/api/v1/admin/users", Project: projectMessage}},
		{"nested admin segment", RouteSpec{Method: http.MethodGet, PanelPath: "/api/user/bad", OfficialPath: "/api/v1/users/admin/list", Project: projectMessage}},
		{"mutating without csrf", RouteSpec{Method: http.MethodPost, PanelPath: "/api/user/bad", OfficialPath: "/api/v1/redeem", RequireCSRF: false, Project: projectMessage}},
		{"path traversal", RouteSpec{Method: http.MethodGet, PanelPath: "/api/user/bad", OfficialPath: "/api/v1/../admin/users", Project: projectMessage}},
	}
	for _, tc := range badSpecs {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("expected panic for %s", tc.name)
				}
			}()
			NewRouteTable([]RouteSpec{tc.spec})
		})
	}
}

func TestTokenRefreshSingleflightAndFailureClearsCookie(t *testing.T) {
	var refreshCalls atomic.Int32
	var shouldFail atomic.Bool
	env := newTestEnv(t, true, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			n := refreshCalls.Add(1)
			time.Sleep(30 * time.Millisecond)
			if shouldFail.Load() {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeOfficialOK(w, map[string]any{
				"access_token":  "at-fresh",
				"refresh_token": "rt-fresh-" + string(rune('0'+n)),
				"expires_in":    3600,
			})
		case "/api/v1/user/profile":
			if r.Header.Get("Authorization") != "Bearer at-fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeOfficialOK(w, map[string]any{
				"id": 42, "email": "u@example.test", "username": "alice", "role": "user",
				"status": "active", "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// 6 concurrent requests seeing expired token trigger exactly 1 refresh.
	var wg sync.WaitGroup
	errs := make(chan int, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rr := env.do(http.MethodGet, "/api/user/profile", "", false)
			errs <- rr.Code
		}()
	}
	wg.Wait()
	close(errs)
	for code := range errs {
		if code != http.StatusOK {
			t.Fatalf("concurrent refresh request got %d, want 200", code)
		}
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 singleflight refresh call, got %d", refreshCalls.Load())
	}

	// Now create a fresh session whose refresh fails -> 401 sign_in_required and cookie cleared.
	shouldFail.Store(true)
	failCookie, _, err := env.mgr.Create(context.Background(), env.now, standalone.Identity{
		UserID: 99, Role: standalone.RoleUser, Email: "f@example.test",
	}, standalone.Tokens{Access: "at-stale", Refresh: "rt-bad"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/user/profile", nil)
	req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: failCookie})
	rr := httptest.NewRecorder()
	env.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized || !strings.Contains(rr.Body.String(), `"code":"sign_in_required"`) {
		t.Fatalf("refresh failure expected 401 sign_in_required, got %d (%s)", rr.Code, rr.Body.String())
	}
	var cleared bool
	for _, ck := range rr.Result().Cookies() {
		if ck.Name == standalone.CookieName && ck.MaxAge < 0 && ck.Value == "" {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("expected %s cookie to be cleared on refresh failure, cookies=%v", standalone.CookieName, rr.Result().Cookies())
	}
}

func TestCSRFAndCenterModeAndFeatureTogglesAndErrorMapping(t *testing.T) {
	// 1. CSRF rejected on mutating request without Origin or X-CSRF-Token.
	env := newTestEnv(t, true, mockOfficialAll(t, false, false, nil))
	rr := env.do(http.MethodPost, "/api/user/redeem", `{"code":"ABC"}`, false)
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"csrf_rejected"`) {
		t.Fatalf("missing CSRF expected 403 csrf_rejected, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 2. Feature toggles disabled -> 403 not_allowed.
	for _, p := range []string{"/api/user/channels", "/api/user/models"} {
		rr := env.do(http.MethodGet, p, "", false)
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"not_allowed"`) {
			t.Fatalf("disabled toggle %s expected 403 not_allowed, got %d (%s)", p, rr.Code, rr.Body.String())
		}
	}

	// 3. Feature toggle fetch failure -> fail closed 403 not_allowed.
	envFail := newTestEnv(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("RAW_DB_PASSWORD_LEAK"))
	})
	rr = envFail.do(http.MethodGet, "/api/user/models", "", false)
	if rr.Code != http.StatusForbidden || strings.Contains(rr.Body.String(), "RAW_DB_PASSWORD_LEAK") {
		t.Fatalf("toggle failure expected fail-closed 403 without leak, got %d (%s)", rr.Code, rr.Body.String())
	}
	// Official 500 error mapped without raw upstream text.
	rr = envFail.do(http.MethodGet, "/api/user/profile", "", false)
	if rr.Code != http.StatusBadGateway || strings.Contains(rr.Body.String(), "RAW_DB_PASSWORD_LEAK") {
		t.Fatalf("official 500 expected 502 without leak, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 4. Center mode (Enabled=false) -> all /api/user/* return 404.
	envCenter := newTestEnv(t, false, mockOfficialAll(t, true, true, nil))
	for _, tc := range []struct{ m, p string }{
		{http.MethodGet, "/api/user/profile"},
		{http.MethodGet, "/api/user/keys"},
		{http.MethodPost, "/api/user/redeem"},
		{http.MethodGet, "/api/user/models"},
	} {
		rr := envCenter.do(tc.m, tc.p, "", false)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("center mode %s %s expected 404, got %d", tc.m, tc.p, rr.Code)
		}
	}
}

func TestUserPageMoreCalculation(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantMore  bool
		wantPages int
		wantTotal *int64
		wantErr   bool
	}{
		{"first page has more", `{"items":[],"page":1,"page_size":20,"pages":3,"total":55}`, true, 3, int64Ptr(55), false},
		{"middle page has more", `{"items":[],"page":2,"page_size":20,"pages":3,"total":55}`, true, 3, int64Ptr(55), false},
		{"last page has no more", `{"items":[],"page":3,"page_size":20,"pages":3,"total":55}`, false, 3, int64Ptr(55), false},
		{"empty list", `{"items":[],"page":1,"page_size":20,"pages":0,"total":0}`, false, 0, int64Ptr(0), false},
		{"derive pages from total and page_size", `{"items":[],"page":1,"page_size":10,"total":21}`, true, 3, int64Ptr(21), false},
		{"derive last page from total", `{"items":[],"page":3,"page_size":10,"total":21}`, false, 3, int64Ptr(21), false},
		{"zero page clamps to 1", `{"items":[],"page":0,"page_size":20,"pages":2,"total":30}`, true, 2, int64Ptr(30), false},
		{"zero page empty has no more", `{"items":[],"page":0,"page_size":20,"pages":0,"total":0}`, false, 0, int64Ptr(0), false},
		{"negative total rejected", `{"items":[],"page":1,"page_size":20,"pages":1,"total":-1}`, false, 0, nil, true},
		{"negative pages rejected", `{"items":[],"page":1,"page_size":20,"pages":-2,"total":0}`, false, 0, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, proj := range []struct {
				label string
				fn    func(json.RawMessage) (any, error)
			}{
				{"keys", projectAPIKeyPage},
				{"usage", projectUsagePage},
			} {
				got, err := proj.fn(json.RawMessage(tc.raw))
				if tc.wantErr {
					if err == nil {
						t.Fatalf("%s expected error, got %#v", proj.label, got)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s unexpected error: %v", proj.label, err)
				}
				blob, mErr := json.Marshal(got)
				if mErr != nil {
					t.Fatal(mErr)
				}
				var decoded map[string]any
				if uErr := json.Unmarshal(blob, &decoded); uErr != nil {
					t.Fatal(uErr)
				}
				if decoded["more"] != tc.wantMore {
					t.Fatalf("%s more=%v want %v (%s)", proj.label, decoded["more"], tc.wantMore, string(blob))
				}
				if _, hasPage := decoded["page"]; hasPage {
					t.Fatalf("%s must not include legacy page field: %s", proj.label, string(blob))
				}
				if _, hasSize := decoded["page_size"]; hasSize {
					t.Fatalf("%s must not include legacy page_size field: %s", proj.label, string(blob))
				}
				if tc.wantPages == 0 {
					if _, hasPages := decoded["pages"]; hasPages {
						t.Fatalf("%s expected pages omitted when 0: %s", proj.label, string(blob))
					}
				} else if int(decoded["pages"].(float64)) != tc.wantPages {
					t.Fatalf("%s pages=%v want %d", proj.label, decoded["pages"], tc.wantPages)
				}
				if tc.wantTotal != nil && int64(decoded["total"].(float64)) != *tc.wantTotal {
					t.Fatalf("%s total=%v want %d", proj.label, decoded["total"], *tc.wantTotal)
				}
			}
		})
	}
}

func TestTOTPSendCodeCSRFAndRateLimitAndVerificationMethod(t *testing.T) {
	var method atomic.Value
	method.Store("email")
	env := newTestEnv(t, true, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/user/totp/verification-method":
			writeOfficialOK(w, map[string]any{"method": method.Load().(string)})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/user/totp/send-code":
			writeOfficialOK(w, map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// Missing CSRF -> 403 csrf_rejected (exact status check).
	rr := env.do(http.MethodPost, "/api/user/totp/send-code", "", false)
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"code":"csrf_rejected"`) {
		t.Fatalf("send-code without CSRF expected 403 csrf_rejected, got %d (%s)", rr.Code, rr.Body.String())
	}

	// Verification method allows only "email" or "password".
	for _, m := range []string{"email", "password"} {
		method.Store(m)
		rr = env.do(http.MethodGet, "/api/user/totp/verification-method", "", false)
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"method":"`+m+`"`) {
			t.Fatalf("method %s expected 200, got %d (%s)", m, rr.Code, rr.Body.String())
		}
	}
	method.Store("sms")
	rr = env.do(http.MethodGet, "/api/user/totp/verification-method", "", false)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), `"code":"invalid_upstream"`) {
		t.Fatalf("invalid method expected 502 invalid_upstream, got %d (%s)", rr.Code, rr.Body.String())
	}

	// First 3 send-code requests succeed; 4th is rate-limited with 429.
	for i := 0; i < 3; i++ {
		rr = env.do(http.MethodPost, "/api/user/totp/send-code", "", true)
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"success":true`) {
			t.Fatalf("send-code #%d expected 200, got %d (%s)", i+1, rr.Code, rr.Body.String())
		}
	}
	rr = env.do(http.MethodPost, "/api/user/totp/send-code", "", true)
	if rr.Code != http.StatusTooManyRequests || !strings.Contains(rr.Body.String(), `"code":"rate_limited"`) {
		t.Fatalf("send-code #4 expected 429 rate_limited, got %d (%s)", rr.Code, rr.Body.String())
	}
}

func TestProjectRedeemHistoryAllTypes(t *testing.T) {
	raw := json.RawMessage(`[
		{"id":1,"code":"SECRET-ADMIN-BAL-1234","type":"admin_balance","value":20,"status":"used","used_at":null,"created_at":"2026-12-20T00:00:00Z"},
		{"id":2,"code":"SECRET-AFF-BAL-5678","type":"affiliate_balance","value":12.5,"status":"used","used_at":null,"created_at":"2026-12-20T00:00:00Z"},
		{"id":3,"code":"SECRET-ADMIN-CON-9012","type":"admin_concurrency","value":5,"status":"used","used_at":null,"created_at":"2026-12-20T00:00:00Z"},
		{"id":4,"code":"SECRET-PAY-BAL-3456","type":"payment_balance","value":50.25,"status":"used","used_at":null,"created_at":"2026-12-20T00:00:00Z"},
		{"id":5,"code":"SECRET-PAY-SUB-7890","type":"payment_subscription","value":30,"validity_days":30,"status":"used","used_at":null,"created_at":"2026-12-20T00:00:00Z"},
		{"id":6,"code":"SECRET-INV-0001","type":"invitation","value":0,"status":"used","used_at":null,"created_at":"2026-12-20T00:00:00Z"}
	]`)
	out, err := projectRedeemHistory(raw)
	if err != nil {
		t.Fatalf("projectRedeemHistory: %v", err)
	}
	hist := out.(RedeemHistoryView)
	if len(hist.Items) != 6 {
		t.Fatalf("expected 6 items, got %d", len(hist.Items))
	}
	for _, item := range hist.Items {
		if strings.Contains(item.CodeMasked, "SECRET-") {
			t.Fatalf("plaintext code leaked in %+v", item)
		}
	}
	if hist.Items[0].ValueMicros == nil || *hist.Items[0].ValueMicros != 20_000_000 || hist.Items[0].Quantity != nil {
		t.Fatalf("admin_balance wrong: %+v", hist.Items[0])
	}
	if hist.Items[1].ValueMicros == nil || *hist.Items[1].ValueMicros != 12_500_000 || hist.Items[1].Quantity != nil {
		t.Fatalf("affiliate_balance wrong: %+v", hist.Items[1])
	}
	if hist.Items[2].Quantity == nil || *hist.Items[2].Quantity != 5 || hist.Items[2].ValueMicros != nil {
		t.Fatalf("admin_concurrency wrong: %+v", hist.Items[2])
	}
	if hist.Items[3].ValueMicros == nil || *hist.Items[3].ValueMicros != 50_250_000 || hist.Items[3].Quantity != nil {
		t.Fatalf("payment_balance wrong: %+v", hist.Items[3])
	}
	if hist.Items[4].Quantity == nil || *hist.Items[4].Quantity != 30 || hist.Items[4].ValueMicros != nil {
		t.Fatalf("payment_subscription wrong: %+v", hist.Items[4])
	}
	if hist.Items[5].Quantity == nil || *hist.Items[5].Quantity != 0 || hist.Items[5].ValueMicros != nil {
		t.Fatalf("invitation wrong: %+v", hist.Items[5])
	}
}

func int64Ptr(v int64) *int64 { return &v }
