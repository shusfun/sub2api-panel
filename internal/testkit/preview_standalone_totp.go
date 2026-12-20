package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// serveUserTOTPLocked handles authenticated official /user/totp/* routes.
// It returns true if the request matched and was handled.
func (m *standaloneOfficialMock) serveUserTOTPLocked(w http.ResponseWriter, r *http.Request, u *standaloneMockUser, path string) bool {
	switch {
	case path == "/user/totp/status" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{
			"enabled":         u.totpEnabled,
			"enabled_at":      u.totpEnabledAt,
			"feature_enabled": true,
		})
		return true
	case path == "/user/totp/verification-method" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]string{"method": "password"})
		return true
	case path == "/user/totp/setup" && r.Method == http.MethodPost:
		var in struct {
			Password string `json:"password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Password != u.password {
			officialFail(w, http.StatusForbidden, "INVALID_CREDENTIALS", "wrong password")
			return true
		}
		if u.totpEnabled {
			officialFail(w, http.StatusForbidden, "OPERATION_REJECTED", "already enabled")
			return true
		}
		officialSuccess(w, map[string]any{
			"qr_code_url": fmt.Sprintf("otpauth://totp/Sub2API:%s?secret=JBSWY3DPEHPK3PXP&issuer=Sub2API", u.email),
			"secret":      "JBSWY3DPEHPK3PXP",
			"setup_token": standalonePreviewTOTPSetupTok,
			"countdown":   300,
		})
		return true
	case path == "/user/totp/enable" && r.Method == http.MethodPost:
		var in struct {
			SetupToken string `json:"setup_token"`
			TOTPCode   string `json:"totp_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.SetupToken != standalonePreviewTOTPSetupTok || strings.TrimSpace(in.TOTPCode) != standalonePreviewTOTPCode {
			officialFail(w, http.StatusForbidden, "INVALID_TOTP_CODE", "invalid totp")
			return true
		}
		u.totpEnabled = true
		u.totpEnabledAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, map[string]bool{"success": true})
		return true
	case path == "/user/totp/disable" && r.Method == http.MethodPost:
		var in struct {
			Password string `json:"password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Password != u.password {
			officialFail(w, http.StatusForbidden, "INVALID_CREDENTIALS", "wrong password")
			return true
		}
		u.totpEnabled = false
		u.totpEnabledAt = ""
		officialSuccess(w, map[string]bool{"success": true})
		return true
	case path == "/user/totp/step-up" && r.Method == http.MethodPost:
		var in struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		officialSuccess(w, map[string]any{
			"verified":   u.totpEnabled && strings.TrimSpace(in.Code) == standalonePreviewTOTPCode,
			"expires_in": 300,
		})
		return true
	default:
		return false
	}
}
