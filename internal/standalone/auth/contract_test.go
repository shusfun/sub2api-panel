package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestStandaloneAuthContractFixtures generates real backend JSON responses for
// standalone auth endpoints and checks them for secret leakage. When
// CONTRACT_OUT_DIR is set (by web/scripts/check-contracts.mjs), fixtures are
// written there for strict Zod validation.
func TestStandaloneAuthContractFixtures(t *testing.T) {
	const (
		secretAT   = "contract-secret-access-token"
		secretRT   = "contract-secret-refresh-token"
		secretTemp = "contract-secret-temp-token"
	)
	var failConfig bool
	env := newTestEnv(t, "https://site.example.test", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/settings/public":
			if failConfig {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"code":502,"message":"raw upstream down"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"site_name": "Alpha"}})
		case "/api/v1/auth/login":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch req["email"] {
			case "admin@example.com":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"access_token":  secretAT,
						"refresh_token": secretRT,
						"expires_in":    3600,
						"user":          map[string]any{"id": 1, "email": "admin@example.com", "username": "admin", "role": "admin", "balance": 12.5},
					},
				})
			case "2fa@example.com":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{"requires_2fa": true, "temp_token": secretTemp, "user_email_masked": "2***@example.com"},
				})
			default:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":401,"reason":"INVALID_CREDENTIALS","message":"secret sql detail"}`))
			}
		case "/api/v1/auth/login/2fa":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token":  secretAT,
					"refresh_token": secretRT,
					"expires_in":    3600,
					"user":          map[string]any{"id": 2, "email": "2fa@example.com", "username": "alice", "role": "user", "balance": 3.5},
				},
			})
		case "/api/v1/user/totp/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": true, "feature_enabled": true}})
		case "/api/v1/auth/oauth/pending/exchange":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"requires_email_completion": true}})
		case "/api/v1/auth/oauth/pending/create-account":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"auth_result": "pending_session", "step": "choose_account_action_required", "email": "alice@example.com"},
			})
		}
	})

	rrLogin := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "admin@example.com", "password": "pw"}, nil, "")
	rr2FA := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "2fa@example.com", "password": "pw"}, nil, "")
	var chal Challenge2FAResponse
	_ = json.Unmarshal(rr2FA.Body.Bytes(), &chal)
	rr2FAOK := env.doJSON(http.MethodPost, "/api/session/login/2fa", map[string]any{"challenge_id": chal.ChallengeID, "totp_code": "123456"}, nil, "")
	rrErrCred := env.doJSON(http.MethodPost, "/api/session/login", map[string]any{"email": "wrong@example.com", "password": "bad"}, nil, "")
	rrErrExpired := env.doJSON(http.MethodPost, "/api/session/login/2fa", map[string]any{"challenge_id": chal.ChallengeID, "totp_code": "123456"}, nil, "")
	failConfig = false
	env.now = env.now.Add(time.Minute)
	// Trigger settings cache refresh with dingtalk enabled for oauth/complete fixture.
	rrCfgDown := func() *httptest.ResponseRecorder {
		failConfig = true
		env.now = env.now.Add(time.Minute)
		return env.doJSON(http.MethodGet, "/api/config", nil, nil, "")
	}()
	oauthKeysJSON, err := json.Marshal(AllowedOAuthPayloadKeys())
	if err != nil {
		t.Fatal(err)
	}
	bindFixture, err := json.Marshal(ChallengeBindResponse{
		RequiresBind: true,
		ChallengeID:  "cid-bind-example",
		Email:        "alice@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}

	fixtures := map[string][]byte{
		"standalone_login_ok.json":                   rrLogin.Body.Bytes(),
		"standalone_login_2fa.json":                  rr2FA.Body.Bytes(),
		"standalone_login_2fa_ok.json":               rr2FAOK.Body.Bytes(),
		"standalone_err_invalid_creds.json":          rrErrCred.Body.Bytes(),
		"standalone_err_challenge_exp.json":          rrErrExpired.Body.Bytes(),
		"standalone_config_degraded.json":            rrCfgDown.Body.Bytes(),
		"standalone_oauth_payload_keys.json":         oauthKeysJSON,
		"standalone_oauth_complete_email_bind.json":  bindFixture,
	}
	for _, body := range fixtures {
		text := strings.TrimSpace(string(body))
		assertNoSecretLeak(t, text, "", secretAT, secretRT, secretTemp, "secret sql detail", "raw upstream down")
	}

	outDir := strings.TrimSpace(os.Getenv("CONTRACT_OUT_DIR"))
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range fixtures {
			if err := os.WriteFile(filepath.Join(outDir, name), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
