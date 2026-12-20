package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
)

func (m *standaloneOfficialMock) issueTokensLocked(u *standaloneMockUser) map[string]any {
	m.nextTokenSeq++
	at := fmt.Sprintf("preview-at-%d-%d", u.id, m.nextTokenSeq)
	rt := fmt.Sprintf("preview-rt-%d-%d", u.id, m.nextTokenSeq)
	m.accessTokens[at] = standaloneTokenSession{userID: u.id, refresh: rt}
	m.refreshTokens[rt] = u.id
	return map[string]any{
		"access_token":  at,
		"refresh_token": rt,
		"expires_in":    3600,
		"token_type":    "Bearer",
		"user":          standaloneUserJSON(u),
	}
}

func (m *standaloneOfficialMock) createUserLocked(email, password string) *standaloneMockUser {
	id := m.nextUserID
	m.nextUserID++
	name, _, _ := strings.Cut(email, "@")
	nowStr := time.Now().UTC().Format(time.RFC3339)
	u := &standaloneMockUser{
		id:          id,
		email:       email,
		username:    name,
		role:        "user",
		password:    password,
		balance:     0,
		concurrency: 5,
		rpmLimit:    30,
		status:      "active",
		createdAt:   nowStr,
		updatedAt:   nowStr,
	}
	m.usersByID[id] = u
	m.usersByEmail[email] = u
	return u
}

func maskPreviewEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" {
		return "***"
	}
	return local[:1] + "***@" + domain
}

// servePublicAuthLocked handles unauthenticated official /auth/* routes.
// It returns true if the request matched and was handled.
func (m *standaloneOfficialMock) servePublicAuthLocked(w http.ResponseWriter, r *http.Request, path string) bool {
	switch {
	case path == "/auth/login" && r.Method == http.MethodPost:
		var in mockLogin
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return true
		}
		u := m.usersByEmail[platform.NormalizeEmail(in.Email)]
		if u == nil || u.password != in.Password {
			officialFail(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid credentials")
			return true
		}
		if u.status != "active" {
			officialFail(w, http.StatusForbidden, "ACCOUNT_DISABLED", "account disabled")
			return true
		}
		if u.totpEnabled {
			m.nextTokenSeq++
			temp := fmt.Sprintf("preview-2fa-%d-%d", u.id, m.nextTokenSeq)
			m.temp2FATokens[temp] = u.id
			officialSuccess(w, map[string]any{
				"requires_2fa":      true,
				"temp_token":        temp,
				"user_email_masked": maskPreviewEmail(u.email),
			})
			return true
		}
		officialSuccess(w, m.issueTokensLocked(u))
		return true
	case path == "/auth/login/2fa" && r.Method == http.MethodPost:
		var in struct {
			TempToken string `json:"temp_token"`
			TOTPCode  string `json:"totp_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return true
		}
		uid, ok := m.temp2FATokens[in.TempToken]
		if !ok {
			officialFail(w, http.StatusUnauthorized, "INVALID_2FA_SESSION", "expired")
			return true
		}
		if strings.TrimSpace(in.TOTPCode) != standalonePreviewTOTPCode {
			officialFail(w, http.StatusUnauthorized, "INVALID_TOTP_CODE", "wrong totp")
			return true
		}
		delete(m.temp2FATokens, in.TempToken)
		u := m.usersByID[uid]
		if u == nil {
			officialFail(w, http.StatusUnauthorized, "INVALID_2FA_SESSION", "missing user")
			return true
		}
		officialSuccess(w, m.issueTokensLocked(u))
		return true
	case path == "/auth/logout" && r.Method == http.MethodPost:
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if rt, _ := in["refresh_token"].(string); rt != "" {
			delete(m.refreshTokens, rt)
		}
		officialSuccess(w, map[string]any{"message": "ok"})
		return true
	case path == "/auth/refresh" && r.Method == http.MethodPost:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusUnauthorized, "REFRESH_TOKEN_INVALID", "invalid refresh token")
			return true
		}
		rt, _ := in["refresh_token"].(string)
		if rt == "" {
			officialFail(w, http.StatusUnauthorized, "REFRESH_TOKEN_INVALID", "invalid refresh token")
			return true
		}
		uid, ok := m.refreshTokens[rt]
		if !ok || m.usersByID[uid] == nil {
			officialFail(w, http.StatusUnauthorized, "REFRESH_TOKEN_INVALID", "invalid refresh token")
			return true
		}
		delete(m.refreshTokens, rt)
		officialSuccess(w, m.issueTokensLocked(m.usersByID[uid]))
		return true
	case path == "/auth/send-verify-code" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"message": "Verification code sent successfully", "countdown": 60})
		return true
	case path == "/auth/oauth/pending/send-verify-code" && r.Method == http.MethodPost:
		var in struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if m.usersByEmail[platform.NormalizeEmail(in.Email)] != nil {
			officialSuccess(w, map[string]any{"auth_result": "pending_session", "step": "choose_account_action_required"})
			return true
		}
		officialSuccess(w, map[string]any{"message": "Verification code sent successfully", "countdown": 60})
		return true
	case path == "/auth/oauth/pending/create-account" && r.Method == http.MethodPost:
		var in struct {
			Email      string `json:"email"`
			Password   string `json:"password"`
			VerifyCode string `json:"verify_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return true
		}
		email := platform.NormalizeEmail(in.Email)
		if m.usersByEmail[email] != nil {
			officialSuccess(w, map[string]any{"auth_result": "pending_session", "step": "choose_account_action_required", "email": email})
			return true
		}
		if m.settings["email_verify_enabled"] == true && strings.TrimSpace(in.VerifyCode) != standalonePreviewVerifyCode {
			officialFail(w, http.StatusBadRequest, "INVALID_VERIFY_CODE", "invalid verify code")
			return true
		}
		u := m.createUserLocked(email, in.Password)
		officialSuccess(w, m.issueTokensLocked(u))
		return true
	case path == "/auth/oauth/pending/bind-login" && r.Method == http.MethodPost:
		var in mockLogin
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return true
		}
		u := m.usersByEmail[platform.NormalizeEmail(in.Email)]
		if u == nil || u.password != in.Password {
			officialFail(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid credentials")
			return true
		}
		if u.totpEnabled {
			m.nextTokenSeq++
			temp := fmt.Sprintf("preview-2fa-%d-%d", u.id, m.nextTokenSeq)
			m.temp2FATokens[temp] = u.id
			officialSuccess(w, map[string]any{"requires_2fa": true, "temp_token": temp, "user_email_masked": maskPreviewEmail(u.email)})
			return true
		}
		officialSuccess(w, m.issueTokensLocked(u))
		return true
	case path == "/auth/register" && r.Method == http.MethodPost:
		var in struct {
			Email      string `json:"email"`
			Password   string `json:"password"`
			VerifyCode string `json:"verify_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return true
		}
		email := platform.NormalizeEmail(in.Email)
		if !platform.ValidEmail(email) || len(in.Password) < 6 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid register input")
			return true
		}
		if m.usersByEmail[email] != nil {
			officialFail(w, http.StatusConflict, "EMAIL_EXISTS", "email already registered")
			return true
		}
		if m.settings["email_verify_enabled"] == true && strings.TrimSpace(in.VerifyCode) != standalonePreviewVerifyCode {
			officialFail(w, http.StatusBadRequest, "INVALID_VERIFY_CODE", "invalid verify code")
			return true
		}
		u := m.createUserLocked(email, in.Password)
		officialSuccess(w, m.issueTokensLocked(u))
		return true
	case path == "/auth/forgot-password" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"message": "ok"})
		return true
	case path == "/auth/reset-password" && r.Method == http.MethodPost:
		var in struct {
			Email       string `json:"email"`
			Token       string `json:"token"`
			NewPassword string `json:"new_password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.NewPassword) < 6 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid reset payload")
			return true
		}
		if strings.TrimSpace(in.Token) != standalonePreviewResetToken {
			officialFail(w, http.StatusBadRequest, "INVALID_RESET_TOKEN", "invalid reset token")
			return true
		}
		u := m.usersByEmail[platform.NormalizeEmail(in.Email)]
		if u == nil {
			officialFail(w, http.StatusBadRequest, "INVALID_RESET_TOKEN", "invalid reset token")
			return true
		}
		u.password = in.NewPassword
		u.updatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, map[string]any{"message": "ok"})
		return true
	default:
		return false
	}
}
