package sitecall

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/fleetproto"
)

// nonCredentialFieldAllowlist lists explicitly reviewed field names that contain
// substrings/tokens matching credential rules (e.g. "key", "code", "token") but
// only carry identifiers, HTTP status codes, booleans, or numeric counters.
var nonCredentialFieldAllowlist = map[string]bool{
	"api_key_id":                                   true,
	"error_codes":                                  true,
	"status_codes":                                 true,
	"response_code":                                true,
	"passthrough_code":                             true,
	"key_share_groups":                             true,
	"key_share":                                    true,
	"ignore_invalid_api_key_errors":                true,
	"ignore_count_tokens_errors":                   true,
	"display_openai_token_stats":                   true,
	"promo_code_enabled":                           true,
	"invitation_code_enabled":                      true,
	"claude_code_only":                             true,
	"claude_code_client_version":                   true,
	"claude_code_version_auto_sync_enabled":        true,
	"max_claude_code_version":                      true,
	"min_claude_code_version":                      true,
	"allow_ungrouped_key_scheduling":               true,
	"api_key_acl_trust_forwarded_ip":               true,
	"dingtalk_connect_sync_corp_email_attr_key":    true,
	"dingtalk_connect_sync_dept_attr_key":          true,
	"dingtalk_connect_sync_display_name_attr_key":  true,
	"codex_cli_only_engine_fingerprint_signals":    true,
	"oidc_connect_token_auth_method":               true,
	"oidc_connect_token_url":                       true,
	"oidc_connect_validate_id_token":               true,
	"enable_anthropic_cache_ttl_1h_injection":      true,
	"enable_claude_oauth_system_prompt_injection":  true,
	"openai_oauth_scheduling_rate_multiplier":      true,
	"oauth_type":                                   true,
	"passkey_enabled":                              true,
	"passkey_rp_id":                                true,
	"passkey_rp_origins":                           true,
	"totp_enabled":                                 true,
	"alipay_force_qrcode":                          true,
	"payment_alipay_force_qrcode":                  true,
	"payment_order_timeout_minutes":                true,
	"openai_codex_client_version":                  true,
	"openai_codex_user_agent":                      true,
	"openai_codex_version_auto_sync_enabled":       true,
	"max_codex_version":                            true,
	"min_codex_version":                            true,
	"apikey_signature_enabled":                     true,
	"apikey_signature_patterns":                    true,
	"require_oauth_only":                           true,
}

var credentialTokens = map[string]bool{
	"key":         true,
	"keys":        true,
	"apikey":      true,
	"apikeys":     true,
	"secret":      true,
	"secrets":     true,
	"password":    true,
	"passwords":   true,
	"token":       true,
	"tokens":      true,
	"cookie":      true,
	"cookies":     true,
	"private":     true,
	"credential":  true,
	"credentials": true,
	"code":        true,
	"codes":       true,
	"oauth":       true,
	"passkey":     true,
	"totp":        true,
	"sso":         true,
}

func isCredentialFieldName(field string) bool {
	lower := strings.ToLower(strings.TrimSpace(field))
	if lower == "" || nonCredentialFieldAllowlist[lower] {
		return false
	}
	if strings.Contains(lower, "session_key") || strings.Contains(lower, "session_id") || strings.Contains(lower, "private") {
		return true
	}
	if strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "cookie") || strings.Contains(lower, "credential") {
		return true
	}
	for _, part := range strings.FieldsFunc(lower, func(r rune) bool {
		return r == '_' || r == '-' || r == '.'
	}) {
		if credentialTokens[part] {
			return true
		}
	}
	return false
}

// credentialResponseEndpointPatterns identifies endpoints whose upstream response
// or nested payload carries credentials even when the request has no sensitive body field.
func isCredentialResponseEndpoint(ep Endpoint) bool {
	path := strings.ToLower(ep.PathTemplate)
	id := strings.ToLower(ep.ID)
	switch {
	case id == "settings.get",
		id == "system.settings.get",
		id == "system.settings.web_search.get",
		id == "system.settings.web_search.update",
		id == "system.risk.config.get",
		id == "system.prompt_audit.config.get",
		id == "system.prompt_audit.config.update",
		id == "system.backups.download_url",
		id == "system.backups.s3.get",
		id == "system.backups.image_storage.get",
		id == "pool.account.data_export",
		id == "pool.account.data_import",
		id == "pool.account.import_codex_session",
		id == "pool.proxies.data_export",
		id == "pool.proxies.data_import",
		id == "pool.proxies.batch_create",
		id == "pool.proxies.list",
		id == "pool.proxy.get",
		id == "pool.group.keys",
		id == "pool.monitor.rules.list",
		id == "pool.monitor.rule.get",
		id == "pool.accounts.list",
		id == "pool.account.get",
		id == "pool.account.duplicate",
		id == "pool.account.recover",
		id == "pool.account.clear_error",
		id == "pool.account.clear_rate_limit",
		id == "pool.account.reset_quota",
		id == "pool.account.shadow",
		id == "users.list",
		id == "users.get",
		id == "users.keys.list",
		id == "api_keys.update",
		id == "api_keys.delete",
		id == "payment.providers.list",
		id == "payment.providers.create",
		id == "payment.providers.update",
		id == "payment.providers.delete",
		id == "redeem.list",
		id == "redeem.generate",
		id == "redeem.expire",
		id == "system.promo_codes.list",
		id == "system.admin_key.get",
		id == "system.admin_key.rotate",
		id == "system.admin_key.delete",
		id == "system.access_keys.list",
		id == "system.access_keys.delete",
		id == "system.access_keys.rotate",
		id == "system.access_keys.delete_record":
		return true
	case strings.Contains(path, "/exchange-"),
		strings.Contains(path, "cookie-auth"),
		strings.Contains(path, "generate-auth-url"),
		strings.Contains(path, "generate-setup-token-url"),
		strings.Contains(path, "/oauth/auth-url"),
		strings.Contains(path, "/admin-api-key"),
		strings.Contains(path, "/api-keys"),
		strings.Contains(path, "/redeem-codes/generate"),
		strings.Contains(path, "/accounts/data"),
		strings.Contains(path, "/proxies/data"):
		return true
	default:
		return false
	}
}

func TestCredentialEndpointsRedactResponseLog(t *testing.T) {
	eps := DefaultRegistry().List()
	if len(eps) == 0 {
		t.Fatal("default sitecall registry is empty")
	}
	for _, ep := range eps {
		reason := ""
		if isCredentialResponseEndpoint(ep) {
			reason = "credential-bearing response/route"
		}
		if reason == "" {
			for _, f := range ep.AllowedBody {
				if isCredentialFieldName(f) {
					reason = "AllowedBody field " + f
					break
				}
			}
		}
		if reason == "" {
			for _, f := range ep.AllowedQuery {
				if isCredentialFieldName(f) {
					reason = "AllowedQuery field " + f
					break
				}
			}
		}
		if reason != "" && !ep.RedactResponseLog {
			t.Errorf("endpoint %q (%s %s) carries %s and MUST set RedactResponseLog: true", ep.ID, ep.Method, ep.PathTemplate, reason)
		}
	}
}

func TestAccountDataExportRedactsErrorLogs(t *testing.T) {
	const (
		fakeAPIKey     = "sk-EXPORT-LEAK-CANARY-99999"
		fakeSessionKey = "sess-EXPORT-COOKIE-CANARY-88888"
	)
	mode := "http500"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "http500" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"api_key":"` + fakeAPIKey + `","session_key":"` + fakeSessionKey + `"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":5001,"message":"` + fakeAPIKey + ` ` + fakeSessionKey + `","data":null}`))
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	client, err := NewClient(Config{
		BaseURL:     srv.URL,
		AdminAPIKey: "local-admin-key",
		Registry:    DefaultRegistry(),
		Logger:      slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}

	raw := json.RawMessage(`{"endpoint_id":"pool.account.data_export"}`)
	if _, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, raw); err == nil {
		t.Fatal("expected http 500 error")
	}
	mode = "envelope"
	if _, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, raw); err == nil {
		t.Fatal("expected envelope error")
	}
	logs := logBuf.String()
	if strings.Contains(logs, fakeAPIKey) || strings.Contains(logs, fakeSessionKey) {
		t.Fatalf("pool.account.data_export leaked secret into local Gate logs: %s", logs)
	}
	if !strings.Contains(logs, "pool.account.data_export") {
		t.Fatalf("expected endpoint_id logged without secrets, got: %s", logs)
	}
}
