package userproxy

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUserProxyContractFixtures writes real projected /api/user/* JSON responses
// when CONTRACT_OUT_DIR is set so web/scripts/check-contracts.mjs validates them
// against web/src/schemas/user.ts.
func TestUserProxyContractFixtures(t *testing.T) {
	outDir := strings.TrimSpace(os.Getenv("CONTRACT_OUT_DIR"))
	if outDir == "" {
		t.Skip("CONTRACT_OUT_DIR not set")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := newTestEnv(t, true, mockOfficialAll(t, true, true, nil))
	cases := []struct {
		file   string
		method string
		path   string
		body   string
		csrf   bool
	}{
		{"up_profile.json", http.MethodGet, "/api/user/profile", "", false},
		{"up_message.json", http.MethodPut, "/api/user/profile/password", `{"old_password":"old","new_password":"newpassword1"}`, true},
		{"up_keys.json", http.MethodGet, "/api/user/keys", "", false},
		{"up_key_detail.json", http.MethodGet, "/api/user/keys/101", "", false},
		{"up_key_created.json", http.MethodPost, "/api/user/keys", `{"name":"primary","group_id":"2"}`, true},
		{"up_usage.json", http.MethodGet, "/api/user/usage", "", false},
		{"up_usage_stats.json", http.MethodGet, "/api/user/usage/stats", "", false},
		{"up_usage_trend.json", http.MethodGet, "/api/user/usage/trend", "", false},
		{"up_redeem.json", http.MethodPost, "/api/user/redeem", `{"code":"RDM-SECRET-CODE-ABCD"}`, true},
		{"up_redeem_history.json", http.MethodGet, "/api/user/redeem/history", "", false},
		{"up_subscriptions.json", http.MethodGet, "/api/user/subscriptions", "", false},
		{"up_subscription_progress.json", http.MethodGet, "/api/user/subscriptions/progress", "", false},
		{"up_groups.json", http.MethodGet, "/api/user/groups", "", false},
		{"up_announcements.json", http.MethodGet, "/api/user/announcements", "", false},
		{"up_totp_status.json", http.MethodGet, "/api/user/totp/status", "", false},
		{"up_totp_verification_method.json", http.MethodGet, "/api/user/totp/verification-method", "", false},
		{"up_totp_setup.json", http.MethodPost, "/api/user/totp/setup", "", true},
		{"up_totp_success.json", http.MethodPost, "/api/user/totp/enable", `{"totp_code":"123456","setup_token":"tok-setup"}`, true},
		{"up_channels.json", http.MethodGet, "/api/user/channels", "", false},
		{"up_models.json", http.MethodGet, "/api/user/models", "", false},
	}
	for _, tc := range cases {
		rr := env.do(tc.method, tc.path, tc.body, tc.csrf)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s (%s %s) expected 200, got %d (%s)", tc.file, tc.method, tc.path, rr.Code, rr.Body.String())
		}
		if err := os.WriteFile(filepath.Join(outDir, tc.file), rr.Body.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	quotaFixture, err := projectPublicKeyUsage(json.RawMessage(`{"mode":"quota_limited","isValid":true,"status":"active","expires_at":"2027-01-01T00:00:00Z","quota":{"limit":10,"used":2.5,"remaining":7.5},"rate_limits":[{"window":"1d","limit":5,"used":1.25,"remaining":3.75,"reset_at":"2026-12-22T00:00:00Z"}],"usage":{"today":{"requests":4,"input_tokens":500,"output_tokens":600,"total_tokens":1100,"cost":2,"actual_cost":1.25},"total":{"requests":10,"input_tokens":1000,"output_tokens":2000,"total_tokens":3000,"cost":5,"actual_cost":2.5}},"daily_usage":[{"date":"2026-12-21","requests":4,"total_tokens":1100,"cost":2,"actual_cost":1.25}],"model_stats":[{"model":"gpt-4o","requests":4,"total_tokens":1100,"cost":2,"actual_cost":1.25,"account_cost":0.5}]}`))
	if err != nil {
		t.Fatal(err)
	}
	unresFixture, err := projectPublicKeyUsage(json.RawMessage(`{"mode":"unrestricted","isValid":true,"planName":"Plus","remaining":-1,"balance":12.345678,"usage":{"today":{"requests":3,"input_tokens":100,"output_tokens":200,"total_tokens":300,"cost":0.5}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, val := range map[string]any{
		"up_public_key_usage_quota.json":        quotaFixture,
		"up_public_key_usage_unrestricted.json": unresFixture,
	} {
		data, mErr := json.Marshal(val)
		if mErr != nil {
			t.Fatal(mErr)
		}
		if err := os.WriteFile(filepath.Join(outDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
