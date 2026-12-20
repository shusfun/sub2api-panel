package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const (
	standalonePreviewAdminEmail    = "admin@example.test"
	standalonePreviewUserEmail     = "user@example.test"
	standalonePreviewAdminID       = int64(1)
	standalonePreviewUserID        = int64(2)
	standalonePreviewTOTPCode      = "123456"
	standalonePreviewTOTPSetupTok  = "standalone-preview-totp-setup"
	standalonePreviewSampleKey     = "sk-preview-user-alpha-0001"
	standalonePreviewRedeemBalance = "BALANCE-10"
	standalonePreviewVerifyCode    = "123456"
	standalonePreviewResetToken    = "preview-reset-token"
)

type standaloneMockUser struct {
	id                  int64
	email               string
	username            string
	role                string
	password            string
	balance             float64
	frozenBalance       float64
	concurrency         int
	rpmLimit            int
	status              string
	totpEnabled         bool
	totpEnabledAt       string
	balanceNotify       bool
	balanceNotifyThresh *float64
	totalRecharged      float64
	avatarURL           string
	createdAt           string
	updatedAt           string
}

type standaloneMockKey struct {
	id          int64
	userID      int64
	key         string
	name        string
	groupID     int64
	status      string
	ipWhitelist []string
	ipBlacklist []string
	quota       float64
	quotaUsed   float64
	rate5h      float64
	rate1d      float64
	rate7d      float64
	usage5h     float64
	usage1d     float64
	usage7d     float64
	expiresAt   *string
	createdAt   string
	updatedAt   string
}

type standaloneMockRedeem struct {
	id           int64
	userID       int64
	code         string
	kind         string
	value        float64
	status       string
	usedAt       *string
	createdAt    string
	expiresAt    *string
	groupID      int64
	validityDays int
	notes        string
}

type standaloneMockAnnouncement struct {
	id         int64
	title      string
	content    string
	notifyMode string
	createdAt  string
	updatedAt  string
}

type standaloneTokenSession struct {
	userID  int64
	refresh string
}

// standaloneOfficialMock simulates the co-located local official Sub2API backend
// for standalone browser preview (PANEL_PREVIEW_MODE=standalone) and integration tests.
type standaloneOfficialMock struct {
	mu            sync.Mutex
	usersByID     map[int64]*standaloneMockUser
	usersByEmail  map[string]*standaloneMockUser
	accessTokens  map[string]standaloneTokenSession
	refreshTokens map[string]int64
	temp2FATokens map[string]int64
	keys          map[int64]*standaloneMockKey
	redeems       []standaloneMockRedeem
	usedCodes     map[string]bool
	announcements []standaloneMockAnnouncement
	readByUser    map[int64]map[int64]string
	nextUserID    int64
	nextKeyID     int64
	nextRedeemID  int64
	nextTokenSeq  int64
	settings      map[string]any
	fallback      func(http.ResponseWriter, *http.Request)
}

func newStandaloneOfficialMock(fallback func(http.ResponseWriter, *http.Request)) *standaloneOfficialMock {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	expStr := time.Now().UTC().AddDate(0, 3, 0).Format(time.RFC3339)
	thresh := 10.0
	admin := &standaloneMockUser{
		id:                  standalonePreviewAdminID,
		email:               standalonePreviewAdminEmail,
		username:            "站点管理员",
		role:                "admin",
		password:            fixturePassword,
		balance:             128.50,
		concurrency:         20,
		rpmLimit:            120,
		status:              "active",
		totpEnabled:         true,
		totpEnabledAt:       nowStr,
		balanceNotify:       true,
		balanceNotifyThresh: &thresh,
		totalRecharged:      500.00,
		createdAt:           nowStr,
		updatedAt:           nowStr,
	}
	user := &standaloneMockUser{
		id:             standalonePreviewUserID,
		email:          standalonePreviewUserEmail,
		username:       "体验用户",
		role:           "user",
		password:       fixturePassword,
		balance:        24.50,
		concurrency:    10,
		rpmLimit:       60,
		status:         "active",
		totpEnabled:    false,
		totalRecharged: 50.00,
		createdAt:      nowStr,
		updatedAt:      nowStr,
	}
	usedAt := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	return &standaloneOfficialMock{
		usersByID: map[int64]*standaloneMockUser{
			admin.id: admin,
			user.id:  user,
		},
		usersByEmail: map[string]*standaloneMockUser{
			admin.email: admin,
			user.email:  user,
		},
		accessTokens:  map[string]standaloneTokenSession{},
		refreshTokens: map[string]int64{},
		temp2FATokens: map[string]int64{},
		keys: map[int64]*standaloneMockKey{
			101: {
				id:          101,
				userID:      user.id,
				key:         standalonePreviewSampleKey,
				name:        "默认开发密钥",
				groupID:     8,
				status:      "active",
				ipWhitelist: []string{},
				ipBlacklist: []string{},
				quota:       50.0,
				quotaUsed:   12.35,
				rate5h:      10.0,
				rate1d:      25.0,
				rate7d:      50.0,
				usage5h:     1.20,
				usage1d:     4.60,
				usage7d:     12.35,
				expiresAt:   &expStr,
				createdAt:   nowStr,
				updatedAt:   nowStr,
			},
			102: {
				id:          102,
				userID:      admin.id,
				key:         "sk-preview-admin-ops-0002",
				name:        "站长巡检密钥",
				groupID:     8,
				status:      "active",
				ipWhitelist: []string{},
				ipBlacklist: []string{},
				quota:       200.0,
				quotaUsed:   8.40,
				createdAt:   nowStr,
				updatedAt:   nowStr,
			},
		},
		redeems: []standaloneMockRedeem{
			{
				id:        1,
				userID:    user.id,
				code:      "PREVIEW-USED-2026",
				kind:      "balance",
				value:     20.0,
				status:    "used",
				usedAt:    &usedAt,
				createdAt: usedAt,
				notes:     "预览初始兑换记录",
			},
		},
		usedCodes: map[string]bool{},
		announcements: []standaloneMockAnnouncement{
			{
				id:         1,
				title:      "欢迎使用单站接管预览模式",
				content:    "当前运行在独立单站预览环境，所有官方接口均由本机模拟上游提供。",
				notifyMode: "popup",
				createdAt:  nowStr,
				updatedAt:  nowStr,
			},
			{
				id:         2,
				title:      "模型价目表已更新",
				content:    "可在「模型广场」和「可用渠道」查看分组倍率与当前可用模型。",
				notifyMode: "silent",
				createdAt:  nowStr,
				updatedAt:  nowStr,
			},
		},
		readByUser:   map[int64]map[int64]string{},
		nextUserID:   3,
		nextKeyID:    103,
		nextRedeemID: 2,
		settings: map[string]any{
			"site_name":                     "Sub2API Standalone Preview",
			"site_subtitle":                 "单站接管本地预览环境",
			"registration_enabled":          true,
			"email_verify_enabled":          true,
			"invitation_code_enabled":       false,
			"promo_code_enabled":            true,
			"password_reset_enabled":        true,
			"passkey_enabled":               false,
			"github_oauth_enabled":          false,
			"google_oauth_enabled":          false,
			"linuxdo_oauth_enabled":         false,
			"wechat_oauth_enabled":          false,
			"dingtalk_oauth_enabled":        false,
			"oidc_oauth_enabled":            false,
			"model_plaza_enabled":           true,
			"model_plaza_require_auth":      false,
			"available_channels_enabled":    true,
			"payment_enabled":               true,
			"purchase_subscription_enabled": true,
			"affiliate_enabled":             true,
			"channel_monitor_enabled":       true,
			"channel_monitor_mode":          "v2",
			"plugin_management_enabled":     true,
			"mcp_enabled":                   true,
			"risk_control_enabled":          true,
			"balance_low_notify_enabled":    true,
			"table_default_page_size":       20,
			"table_page_size_options":       []int{10, 20, 50, 100},
		},
		fallback: fallback,
	}
}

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

func standaloneUserJSON(u *standaloneMockUser) map[string]any {
	return map[string]any{
		"id":                            u.id,
		"email":                         u.email,
		"username":                      u.username,
		"role":                          u.role,
		"avatar_url":                    u.avatarURL,
		"balance":                       u.balance,
		"frozen_balance":                u.frozenBalance,
		"concurrency":                   u.concurrency,
		"rpm_limit":                     u.rpmLimit,
		"status":                        u.status,
		"allowed_groups":                []int64{8, 9},
		"balance_notify_enabled":        u.balanceNotify,
		"balance_notify_threshold_type": "fixed",
		"balance_notify_threshold":      u.balanceNotifyThresh,
		"balance_notify_extra_emails":   []string{},
		"total_recharged":               u.totalRecharged,
		"created_at":                    u.createdAt,
		"updated_at":                    u.updatedAt,
	}
}

func standaloneGroupSummary(groupID int64) map[string]any {
	if groupID == 9 {
		return map[string]any{
			"id":                9,
			"name":              "Anthropic 编码直连池",
			"platform":          "anthropic",
			"subscription_type": "subscription",
			"rate_multiplier":   0.25,
			"is_exclusive":      false,
		}
	}
	return map[string]any{
		"id":                8,
		"name":              "OpenAI 主力池",
		"platform":          "openai",
		"subscription_type": "standard",
		"rate_multiplier":   1.0,
		"is_exclusive":      false,
	}
}

func standaloneKeyJSON(k *standaloneMockKey) map[string]any {
	return map[string]any{
		"id":                  k.id,
		"user_id":             k.userID,
		"key":                 k.key,
		"name":                k.name,
		"group_id":            k.groupID,
		"status":              k.status,
		"ip_whitelist":        nonNilStrings(k.ipWhitelist),
		"ip_blacklist":        nonNilStrings(k.ipBlacklist),
		"quota":               k.quota,
		"quota_used":          k.quotaUsed,
		"expires_at":          k.expiresAt,
		"created_at":          k.createdAt,
		"updated_at":          k.updatedAt,
		"current_concurrency": 0,
		"rate_limit_5h":       k.rate5h,
		"rate_limit_1d":       k.rate1d,
		"rate_limit_7d":       k.rate7d,
		"usage_5h":            k.usage5h,
		"usage_1d":            k.usage1d,
		"usage_7d":            k.usage7d,
		"group":               standaloneGroupSummary(k.groupID),
	}
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func officialFail(w http.ResponseWriter, status int, reason, msg string) {
	platform.WriteJSON(w, status, map[string]any{"code": status, "reason": reason, "message": msg})
}

func (m *standaloneOfficialMock) authUserLocked(r *http.Request) (*standaloneMockUser, string, bool) {
	tok, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if !ok || tok == "" {
		return nil, "", false
	}
	sess, exists := m.accessTokens[tok]
	if !exists {
		return nil, "", false
	}
	u := m.usersByID[sess.userID]
	if u == nil {
		return nil, "", false
	}
	return u, tok, true
}

func (m *standaloneOfficialMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/usage" && r.Method == http.MethodGet {
		m.servePublicKeyUsage(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if strings.HasPrefix(path, "/admin/") || path == "/channels/status" || path == "/channel-monitor-v2/matrix" {
		if m.fallback != nil {
			m.fallback(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	switch {
	case path == "/settings/public" && r.Method == http.MethodGet:
		officialSuccess(w, m.settings)
		return
	case path == "/auth/login" && r.Method == http.MethodPost:
		var in mockLogin
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		u := m.usersByEmail[platform.NormalizeEmail(in.Email)]
		if u == nil || u.password != in.Password {
			officialFail(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid credentials")
			return
		}
		if u.status != "active" {
			officialFail(w, http.StatusForbidden, "ACCOUNT_DISABLED", "account disabled")
			return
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
			return
		}
		officialSuccess(w, m.issueTokensLocked(u))
		return
	case path == "/auth/login/2fa" && r.Method == http.MethodPost:
		var in struct {
			TempToken string `json:"temp_token"`
			TOTPCode  string `json:"totp_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		uid, ok := m.temp2FATokens[in.TempToken]
		if !ok {
			officialFail(w, http.StatusUnauthorized, "INVALID_2FA_SESSION", "expired")
			return
		}
		if strings.TrimSpace(in.TOTPCode) != standalonePreviewTOTPCode {
			officialFail(w, http.StatusUnauthorized, "INVALID_TOTP_CODE", "wrong totp")
			return
		}
		delete(m.temp2FATokens, in.TempToken)
		u := m.usersByID[uid]
		if u == nil {
			officialFail(w, http.StatusUnauthorized, "INVALID_2FA_SESSION", "missing user")
			return
		}
		officialSuccess(w, m.issueTokensLocked(u))
		return
	case path == "/auth/logout" && r.Method == http.MethodPost:
		var in struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.RefreshToken != "" {
			delete(m.refreshTokens, in.RefreshToken)
		}
		officialSuccess(w, map[string]any{"message": "ok"})
		return
	case path == "/auth/refresh" && r.Method == http.MethodPost:
		var in struct {
			RefreshToken string `json:"refresh_token"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.RefreshToken == "" {
			officialFail(w, http.StatusUnauthorized, "REFRESH_TOKEN_INVALID", "invalid refresh token")
			return
		}
		uid, ok := m.refreshTokens[in.RefreshToken]
		if !ok || m.usersByID[uid] == nil {
			officialFail(w, http.StatusUnauthorized, "REFRESH_TOKEN_INVALID", "invalid refresh token")
			return
		}
		delete(m.refreshTokens, in.RefreshToken)
		officialSuccess(w, m.issueTokensLocked(m.usersByID[uid]))
		return
	case path == "/auth/send-verify-code" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"message": "Verification code sent successfully", "countdown": 60})
		return
	case path == "/auth/oauth/pending/send-verify-code" && r.Method == http.MethodPost:
		var in struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if m.usersByEmail[platform.NormalizeEmail(in.Email)] != nil {
			officialSuccess(w, map[string]any{"auth_result": "pending_session", "step": "choose_account_action_required"})
			return
		}
		officialSuccess(w, map[string]any{"message": "Verification code sent successfully", "countdown": 60})
		return
	case path == "/auth/oauth/pending/create-account" && r.Method == http.MethodPost:
		var in struct {
			Email      string `json:"email"`
			Password   string `json:"password"`
			VerifyCode string `json:"verify_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		email := platform.NormalizeEmail(in.Email)
		if m.usersByEmail[email] != nil {
			officialSuccess(w, map[string]any{"auth_result": "pending_session", "step": "choose_account_action_required", "email": email})
			return
		}
		if m.settings["email_verify_enabled"] == true && strings.TrimSpace(in.VerifyCode) != standalonePreviewVerifyCode {
			officialFail(w, http.StatusBadRequest, "INVALID_VERIFY_CODE", "invalid verify code")
			return
		}
		u := m.createUserLocked(email, in.Password)
		officialSuccess(w, m.issueTokensLocked(u))
		return
	case path == "/auth/oauth/pending/bind-login" && r.Method == http.MethodPost:
		var in mockLogin
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		u := m.usersByEmail[platform.NormalizeEmail(in.Email)]
		if u == nil || u.password != in.Password {
			officialFail(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid credentials")
			return
		}
		if u.totpEnabled {
			m.nextTokenSeq++
			temp := fmt.Sprintf("preview-2fa-%d-%d", u.id, m.nextTokenSeq)
			m.temp2FATokens[temp] = u.id
			officialSuccess(w, map[string]any{"requires_2fa": true, "temp_token": temp, "user_email_masked": maskPreviewEmail(u.email)})
			return
		}
		officialSuccess(w, m.issueTokensLocked(u))
		return
	case path == "/auth/register" && r.Method == http.MethodPost:
		var in struct {
			Email      string `json:"email"`
			Password   string `json:"password"`
			VerifyCode string `json:"verify_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		email := platform.NormalizeEmail(in.Email)
		if !platform.ValidEmail(email) || len(in.Password) < 6 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid register input")
			return
		}
		if m.usersByEmail[email] != nil {
			officialFail(w, http.StatusConflict, "EMAIL_EXISTS", "email already registered")
			return
		}
		if m.settings["email_verify_enabled"] == true && strings.TrimSpace(in.VerifyCode) != standalonePreviewVerifyCode {
			officialFail(w, http.StatusBadRequest, "INVALID_VERIFY_CODE", "invalid verify code")
			return
		}
		u := m.createUserLocked(email, in.Password)
		officialSuccess(w, m.issueTokensLocked(u))
		return
	case path == "/auth/forgot-password" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"message": "ok"})
		return
	case path == "/auth/reset-password" && r.Method == http.MethodPost:
		var in struct {
			Email       string `json:"email"`
			Token       string `json:"token"`
			NewPassword string `json:"new_password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.NewPassword) < 6 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid reset payload")
			return
		}
		if strings.TrimSpace(in.Token) != standalonePreviewResetToken {
			officialFail(w, http.StatusBadRequest, "INVALID_RESET_TOKEN", "invalid reset token")
			return
		}
		u := m.usersByEmail[platform.NormalizeEmail(in.Email)]
		if u == nil {
			officialFail(w, http.StatusBadRequest, "INVALID_RESET_TOKEN", "invalid reset token")
			return
		}
		u.password = in.NewPassword
		u.updatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, map[string]any{"message": "ok"})
		return
	case path == "/model-plaza" && r.Method == http.MethodGet:
		if m.settings["model_plaza_enabled"] != true {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if m.settings["model_plaza_require_auth"] == true {
			if _, _, ok := m.authUserLocked(r); !ok {
				officialFail(w, http.StatusUnauthorized, "INVALID_TOKEN", "auth required")
				return
			}
		}
		officialSuccess(w, standaloneModelPlazaPayload())
		return
	}

	// Authenticated routes below.
	u, _, ok := m.authUserLocked(r)
	if !ok {
		officialFail(w, http.StatusUnauthorized, "ACCESS_TOKEN_EXPIRED", "unauthorized")
		return
	}

	switch {
	case path == "/auth/me" && r.Method == http.MethodGet:
		officialSuccess(w, standaloneUserJSON(u))
	case path == "/user/profile" && r.Method == http.MethodGet:
		officialSuccess(w, standaloneUserJSON(u))
	case path == "/user" && r.Method == http.MethodPut:
		var in struct {
			Username               *string  `json:"username"`
			AvatarURL              *string  `json:"avatar_url"`
			BalanceNotifyEnabled   *bool    `json:"balance_notify_enabled"`
			BalanceNotifyThreshold *float64 `json:"balance_notify_threshold"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		if in.Username != nil {
			u.username = strings.TrimSpace(*in.Username)
		}
		if in.AvatarURL != nil {
			u.avatarURL = strings.TrimSpace(*in.AvatarURL)
		}
		if in.BalanceNotifyEnabled != nil {
			u.balanceNotify = *in.BalanceNotifyEnabled
		}
		if in.BalanceNotifyThreshold != nil {
			val := *in.BalanceNotifyThreshold
			u.balanceNotifyThresh = &val
		}
		u.updatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, standaloneUserJSON(u))
	case path == "/user/password" && r.Method == http.MethodPut:
		var in struct {
			OldPassword string `json:"old_password"`
			NewPassword string `json:"new_password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.NewPassword) < 6 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid password change")
			return
		}
		if u.password != in.OldPassword {
			officialFail(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "wrong old password")
			return
		}
		u.password = in.NewPassword
		u.updatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, map[string]any{"message": "密码已更新"})
	case path == "/user/totp/status" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{
			"enabled":         u.totpEnabled,
			"enabled_at":      u.totpEnabledAt,
			"feature_enabled": true,
		})
	case path == "/user/totp/verification-method" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]string{"method": "password"})
	case path == "/user/totp/setup" && r.Method == http.MethodPost:
		var in struct {
			Password string `json:"password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Password != u.password {
			officialFail(w, http.StatusForbidden, "INVALID_CREDENTIALS", "wrong password")
			return
		}
		if u.totpEnabled {
			officialFail(w, http.StatusForbidden, "OPERATION_REJECTED", "already enabled")
			return
		}
		officialSuccess(w, map[string]any{
			"qr_code_url": fmt.Sprintf("otpauth://totp/Sub2API:%s?secret=JBSWY3DPEHPK3PXP&issuer=Sub2API", u.email),
			"secret":      "JBSWY3DPEHPK3PXP",
			"setup_token": standalonePreviewTOTPSetupTok,
			"countdown":   300,
		})
	case path == "/user/totp/enable" && r.Method == http.MethodPost:
		var in struct {
			SetupToken string `json:"setup_token"`
			TOTPCode   string `json:"totp_code"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.SetupToken != standalonePreviewTOTPSetupTok || strings.TrimSpace(in.TOTPCode) != standalonePreviewTOTPCode {
			officialFail(w, http.StatusForbidden, "INVALID_TOTP_CODE", "invalid totp")
			return
		}
		u.totpEnabled = true
		u.totpEnabledAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, map[string]bool{"success": true})
	case path == "/user/totp/disable" && r.Method == http.MethodPost:
		var in struct {
			Password string `json:"password"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Password != u.password {
			officialFail(w, http.StatusForbidden, "INVALID_CREDENTIALS", "wrong password")
			return
		}
		u.totpEnabled = false
		u.totpEnabledAt = ""
		officialSuccess(w, map[string]bool{"success": true})
	case path == "/user/totp/step-up" && r.Method == http.MethodPost:
		var in struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		officialSuccess(w, map[string]any{
			"verified":   u.totpEnabled && strings.TrimSpace(in.Code) == standalonePreviewTOTPCode,
			"expires_in": 300,
		})
	case path == "/keys" && r.Method == http.MethodGet:
		m.serveUserKeysListLocked(w, r, u.id)
	case path == "/keys" && r.Method == http.MethodPost:
		m.serveUserKeyCreateLocked(w, r, u.id)
	case strings.HasPrefix(path, "/keys/"):
		m.serveUserKeyByIDLocked(w, r, u.id, strings.TrimPrefix(path, "/keys/"))
	case path == "/usage" && r.Method == http.MethodGet:
		m.serveUserUsageListLocked(w, r, u.id)
	case path == "/usage/stats" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{
			"total_requests":              42,
			"total_input_tokens":          128400,
			"total_output_tokens":         34200,
			"total_cache_tokens":          56000,
			"total_cache_creation_tokens": 12000,
			"total_cache_read_tokens":     44000,
			"total_tokens":                218600,
			"total_cost":                  6.84,
			"total_actual_cost":           5.92,
			"average_duration_ms":         640.5,
		})
	case path == "/usage/dashboard/trend" && r.Method == http.MethodGet:
		m.serveUserUsageTrendLocked(w, r)
	case path == "/redeem" && r.Method == http.MethodPost:
		m.serveUserRedeemLocked(w, r, u)
	case path == "/redeem/history" && r.Method == http.MethodGet:
		m.serveUserRedeemHistoryLocked(w, u.id)
	case path == "/subscriptions" && r.Method == http.MethodGet:
		officialSuccess(w, standaloneSubscriptionsPayload(u.id))
	case path == "/subscriptions/progress" && r.Method == http.MethodGet:
		officialSuccess(w, standaloneSubscriptionProgressPayload(u.id))
	case path == "/groups/available" && r.Method == http.MethodGet:
		officialSuccess(w, standaloneGroupsPayload())
	case path == "/announcements" && r.Method == http.MethodGet:
		m.serveUserAnnouncementsLocked(w, r, u.id)
	case strings.HasPrefix(path, "/announcements/") && strings.HasSuffix(path, "/read") && r.Method == http.MethodPost:
		rawID := strings.TrimSuffix(strings.TrimPrefix(path, "/announcements/"), "/read")
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id <= 0 {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid announcement id")
			return
		}
		if m.readByUser[u.id] == nil {
			m.readByUser[u.id] = map[int64]string{}
		}
		m.readByUser[u.id][id] = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, map[string]any{"message": "已标记为已读"})
	case path == "/channels/available" && r.Method == http.MethodGet:
		if m.settings["available_channels_enabled"] != true {
			officialSuccess(w, []any{})
			return
		}
		officialSuccess(w, standaloneChannelsPayload())
	default:
		w.WriteHeader(http.StatusNotFound)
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

func (m *standaloneOfficialMock) serveUserKeysListLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	items := make([]map[string]any, 0)
	for _, k := range m.keys {
		if k.userID != userID {
			continue
		}
		if statusFilter != "" && k.status != statusFilter {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(k.name), search) {
			continue
		}
		items = append(items, standaloneKeyJSON(k))
	}
	officialSuccess(w, map[string]any{
		"items":     items,
		"total":     len(items),
		"page":      1,
		"page_size": 20,
		"pages":     1,
	})
}

func (m *standaloneOfficialMock) serveUserKeyCreateLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	var in struct {
		Name        string   `json:"name"`
		GroupID     int64    `json:"group_id"`
		CustomKey   string   `json:"custom_key"`
		IPWhitelist []string `json:"ip_whitelist"`
		IPBlacklist []string `json:"ip_blacklist"`
		Quota       float64  `json:"quota"`
		ExpiresDays int      `json:"expires_in_days"`
		Rate5h      float64  `json:"rate_limit_5h"`
		Rate1d      float64  `json:"rate_limit_1d"`
		Rate7d      float64  `json:"rate_limit_7d"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
		return
	}
	id := m.nextKeyID
	m.nextKeyID++
	if in.GroupID <= 0 {
		in.GroupID = 8
	}
	rawKey := strings.TrimSpace(in.CustomKey)
	if rawKey == "" {
		rawKey = fmt.Sprintf("sk-preview-%d-%s", id, platform.RandomHex(6))
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	var exp *string
	if in.ExpiresDays > 0 {
		v := time.Now().UTC().AddDate(0, 0, in.ExpiresDays).Format(time.RFC3339)
		exp = &v
	}
	k := &standaloneMockKey{
		id:          id,
		userID:      userID,
		key:         rawKey,
		name:        strings.TrimSpace(in.Name),
		groupID:     in.GroupID,
		status:      "active",
		ipWhitelist: nonNilStrings(in.IPWhitelist),
		ipBlacklist: nonNilStrings(in.IPBlacklist),
		quota:       in.Quota,
		rate5h:      in.Rate5h,
		rate1d:      in.Rate1d,
		rate7d:      in.Rate7d,
		expiresAt:   exp,
		createdAt:   nowStr,
		updatedAt:   nowStr,
	}
	m.keys[id] = k
	officialSuccess(w, standaloneKeyJSON(k))
}

func (m *standaloneOfficialMock) serveUserKeyByIDLocked(w http.ResponseWriter, r *http.Request, userID int64, rawID string) {
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid key id")
		return
	}
	k := m.keys[id]
	if k == nil || k.userID != userID {
		officialFail(w, http.StatusNotFound, "NOT_FOUND", "key not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		officialSuccess(w, standaloneKeyJSON(k))
	case http.MethodPut:
		var in struct {
			Name        *string  `json:"name"`
			GroupID     *int64   `json:"group_id"`
			Status      *string  `json:"status"`
			IPWhitelist []string `json:"ip_whitelist"`
			IPBlacklist []string `json:"ip_blacklist"`
			Quota       *float64 `json:"quota"`
			ExpiresAt   *string  `json:"expires_at"`
			ResetQuota  bool     `json:"reset_quota"`
			Rate5h      *float64 `json:"rate_limit_5h"`
			Rate1d      *float64 `json:"rate_limit_1d"`
			Rate7d      *float64 `json:"rate_limit_7d"`
			ResetRate   bool     `json:"reset_rate_limit_usage"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
			return
		}
		if in.Name != nil {
			k.name = strings.TrimSpace(*in.Name)
		}
		if in.GroupID != nil && *in.GroupID > 0 {
			k.groupID = *in.GroupID
		}
		if in.Status != nil && (*in.Status == "active" || *in.Status == "inactive") {
			k.status = *in.Status
		}
		if in.IPWhitelist != nil {
			k.ipWhitelist = nonNilStrings(in.IPWhitelist)
		}
		if in.IPBlacklist != nil {
			k.ipBlacklist = nonNilStrings(in.IPBlacklist)
		}
		if in.Quota != nil {
			k.quota = *in.Quota
		}
		if in.ExpiresAt != nil {
			k.expiresAt = in.ExpiresAt
		}
		if in.ResetQuota {
			k.quotaUsed = 0
		}
		if in.Rate5h != nil {
			k.rate5h = *in.Rate5h
		}
		if in.Rate1d != nil {
			k.rate1d = *in.Rate1d
		}
		if in.Rate7d != nil {
			k.rate7d = *in.Rate7d
		}
		if in.ResetRate {
			k.usage5h, k.usage1d, k.usage7d = 0, 0, 0
		}
		k.updatedAt = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, standaloneKeyJSON(k))
	case http.MethodDelete:
		delete(m.keys, id)
		officialSuccess(w, map[string]any{"message": "密钥已删除"})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *standaloneOfficialMock) serveUserUsageListLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	now := time.Now().UTC()
	var dur int64 = 620
	var ttft int64 = 190
	items := []map[string]any{
		{
			"id":                    5001,
			"api_key_id":            101,
			"request_id":            "req-preview-5001",
			"model":                 "gpt-5.4",
			"inbound_endpoint":      "/v1/responses",
			"group_id":              8,
			"input_tokens":          3200,
			"output_tokens":         680,
			"cache_creation_tokens": 0,
			"cache_read_tokens":     1600,
			"input_cost":            0.016,
			"output_cost":           0.010,
			"cache_read_cost":       0.002,
			"total_cost":            0.028,
			"actual_cost":           0.028,
			"rate_multiplier":       1.0,
			"billing_type":          0,
			"request_type":          1,
			"stream":                true,
			"duration_ms":           &dur,
			"first_token_ms":        &ttft,
			"billing_mode":          "token",
			"created_at":            now.Add(-20 * time.Minute).Format(time.RFC3339),
			"api_key":               map[string]any{"id": 101, "name": "默认开发密钥", "key": standalonePreviewSampleKey},
			"group":                 standaloneGroupSummary(8),
		},
		{
			"id":                    5002,
			"api_key_id":            101,
			"request_id":            "req-preview-5002",
			"model":                 "claude-sonnet-4-6",
			"inbound_endpoint":      "/v1/messages",
			"group_id":              9,
			"input_tokens":          4800,
			"output_tokens":         1200,
			"cache_creation_tokens": 1000,
			"cache_read_tokens":     2200,
			"input_cost":            0.014,
			"output_cost":           0.018,
			"cache_creation_cost":   0.003,
			"cache_read_cost":       0.001,
			"total_cost":            0.036,
			"actual_cost":           0.009,
			"rate_multiplier":       0.25,
			"billing_type":          1,
			"request_type":          1,
			"stream":                true,
			"duration_ms":           &dur,
			"first_token_ms":        &ttft,
			"billing_mode":          "token",
			"created_at":            now.Add(-2 * time.Hour).Format(time.RFC3339),
			"api_key":               map[string]any{"id": 101, "name": "默认开发密钥", "key": standalonePreviewSampleKey},
			"group":                 standaloneGroupSummary(9),
		},
	}
	if userID == standalonePreviewAdminID {
		items[0]["api_key_id"] = 102
		items[0]["api_key"] = map[string]any{"id": 102, "name": "站长巡检密钥", "key": "sk-preview-admin-ops-0002"}
	}
	officialSuccess(w, map[string]any{
		"items":     items,
		"total":     len(items),
		"page":      1,
		"page_size": 20,
		"pages":     1,
	})
}

func (m *standaloneOfficialMock) serveUserUsageTrendLocked(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	gran := strings.TrimSpace(r.URL.Query().Get("granularity"))
	if gran == "" {
		gran = "day"
	}
	points := make([]map[string]any, 0, 7)
	for i := 6; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		reqs := int64(4 + i)
		inTok := reqs * 2400
		outTok := reqs * 720
		ccTok := reqs * 300
		crTok := reqs * 900
		cost := float64(reqs) * 0.14
		points = append(points, map[string]any{
			"date":                  day,
			"requests":              reqs,
			"input_tokens":          inTok,
			"output_tokens":         outTok,
			"cache_creation_tokens": ccTok,
			"cache_read_tokens":     crTok,
			"total_tokens":          inTok + outTok + ccTok + crTok,
			"cost":                  cost,
			"actual_cost":           cost * 0.85,
		})
	}
	officialSuccess(w, map[string]any{
		"trend":       points,
		"start_date":  now.AddDate(0, 0, -6).Format("2006-01-02"),
		"end_date":    now.Format("2006-01-02"),
		"granularity": gran,
	})
}

func (m *standaloneOfficialMock) serveUserRedeemLocked(w http.ResponseWriter, r *http.Request, u *standaloneMockUser) {
	var in struct {
		Code string `json:"code"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "bad json")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if code != standalonePreviewRedeemBalance {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid redeem code")
		return
	}
	if m.usedCodes[code] {
		officialFail(w, http.StatusConflict, "CONFLICT", "redeem code already used")
		return
	}
	m.usedCodes[code] = true
	u.balance += 10.0
	u.totalRecharged += 10.0
	nowStr := time.Now().UTC().Format(time.RFC3339)
	rec := standaloneMockRedeem{
		id:        m.nextRedeemID,
		userID:    u.id,
		code:      code,
		kind:      "balance",
		value:     10.0,
		status:    "used",
		usedAt:    &nowStr,
		createdAt: nowStr,
		notes:     "预览余额码兑换",
	}
	m.nextRedeemID++
	m.redeems = append([]standaloneMockRedeem{rec}, m.redeems...)
	officialSuccess(w, map[string]any{
		"id":         rec.id,
		"code":       rec.code,
		"type":       rec.kind,
		"value":      rec.value,
		"status":     rec.status,
		"used_at":    rec.usedAt,
		"created_at": rec.createdAt,
		"notes":      rec.notes,
	})
}

func (m *standaloneOfficialMock) serveUserRedeemHistoryLocked(w http.ResponseWriter, userID int64) {
	rows := make([]map[string]any, 0)
	for _, rec := range m.redeems {
		if rec.userID != userID {
			continue
		}
		rows = append(rows, map[string]any{
			"id":            rec.id,
			"code":          rec.code,
			"type":          rec.kind,
			"value":         rec.value,
			"status":        rec.status,
			"used_at":       rec.usedAt,
			"created_at":    rec.createdAt,
			"expires_at":    rec.expiresAt,
			"group_id":      rec.groupID,
			"validity_days": rec.validityDays,
			"notes":         rec.notes,
		})
	}
	officialSuccess(w, rows)
}

func (m *standaloneOfficialMock) serveUserAnnouncementsLocked(w http.ResponseWriter, r *http.Request, userID int64) {
	unreadOnly := r.URL.Query().Get("unread_only") == "true"
	readMap := m.readByUser[userID]
	rows := make([]map[string]any, 0, len(m.announcements))
	for _, a := range m.announcements {
		var readAt *string
		if ts, ok := readMap[a.id]; ok {
			v := ts
			readAt = &v
		}
		if unreadOnly && readAt != nil {
			continue
		}
		rows = append(rows, map[string]any{
			"id":          a.id,
			"title":       a.title,
			"content":     a.content,
			"notify_mode": a.notifyMode,
			"read_at":     readAt,
			"created_at":  a.createdAt,
			"updated_at":  a.updatedAt,
		})
	}
	officialSuccess(w, rows)
}

func (m *standaloneOfficialMock) servePublicKeyUsage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if !ok || key == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if key == "preview-key-usage" {
		platform.WriteJSON(w, http.StatusOK, map[string]any{
			"mode":      "unrestricted",
			"isValid":   true,
			"status":    "active",
			"planName":  "钱包余额",
			"balance":   24.5,
			"remaining": -1,
			"usage": map[string]any{
				"today": map[string]any{"requests": 4, "input_tokens": 3200, "output_tokens": 640, "total_tokens": 3840, "actual_cost": 0.12},
				"total": map[string]any{"requests": 28, "input_tokens": 24000, "output_tokens": 5200, "total_tokens": 29200, "actual_cost": 1.48},
			},
			"daily_usage": []map[string]any{
				{"date": time.Now().UTC().Format("2006-01-02"), "requests": 4, "total_tokens": 3840, "actual_cost": 0.12},
			},
			"model_stats": []map[string]any{
				{"model": "gpt-5.4", "requests": 18, "total_tokens": 19200, "actual_cost": 0.96},
				{"model": "claude-sonnet-4-6", "requests": 10, "total_tokens": 10000, "actual_cost": 0.52},
			},
		})
		return
	}

	m.mu.Lock()
	var matched *standaloneMockKey
	for _, k := range m.keys {
		if k.key == key {
			matched = k
			break
		}
	}
	m.mu.Unlock()
	if matched == nil {
		platform.WriteJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": "invalid_api_key"}})
		return
	}
	rem := max(0.0, matched.quota-matched.quotaUsed)
	platform.WriteJSON(w, http.StatusOK, map[string]any{
		"mode":     "quota_limited",
		"isValid":  matched.status == "active",
		"status":   matched.status,
		"planName": "预览配额计划",
		"quota":    map[string]any{"limit": matched.quota, "used": matched.quotaUsed, "remaining": rem},
		"rate_limits": []map[string]any{
			{"window": "5h", "limit": matched.rate5h, "used": matched.usage5h, "remaining": max(0.0, matched.rate5h-matched.usage5h)},
			{"window": "1d", "limit": matched.rate1d, "used": matched.usage1d, "remaining": max(0.0, matched.rate1d-matched.usage1d)},
		},
		"usage": map[string]any{
			"today": map[string]any{"requests": 6, "input_tokens": 6400, "output_tokens": 1200, "total_tokens": 7600, "actual_cost": 0.34},
			"total": map[string]any{"requests": 42, "input_tokens": 48000, "output_tokens": 9600, "total_tokens": 57600, "actual_cost": matched.quotaUsed},
		},
		"daily_usage": []map[string]any{
			{"date": time.Now().UTC().Format("2006-01-02"), "requests": 6, "total_tokens": 7600, "actual_cost": 0.34},
		},
		"model_stats": []map[string]any{
			{"model": "gpt-5.4", "requests": 24, "total_tokens": 34000, "actual_cost": matched.quotaUsed * 0.6},
			{"model": "claude-sonnet-4-6", "requests": 18, "total_tokens": 23600, "actual_cost": matched.quotaUsed * 0.4},
		},
	})
}

func standaloneSubscriptionsPayload(userID int64) []map[string]any {
	now := time.Now().UTC()
	return []map[string]any{
		{
			"id":                 11,
			"user_id":            userID,
			"group_id":           9,
			"starts_at":          now.AddDate(0, 0, -10).Format(time.RFC3339),
			"expires_at":         now.AddDate(0, 0, 20).Format(time.RFC3339),
			"status":             "active",
			"daily_usage_usd":    1.85,
			"weekly_usage_usd":   8.40,
			"monthly_usage_usd":  14.20,
			"created_at":         now.AddDate(0, 0, -10).Format(time.RFC3339),
			"updated_at":         now.Format(time.RFC3339),
			"group":              standaloneGroupSummary(9),
		},
	}
}

func standaloneSubscriptionProgressPayload(userID int64) []map[string]any {
	subs := standaloneSubscriptionsPayload(userID)
	now := time.Now().UTC()
	return []map[string]any{
		{
			"subscription": subs[0],
			"progress": map[string]any{
				"id":              11,
				"group_name":      "Anthropic 编码直连池",
				"expires_at":      now.AddDate(0, 0, 20).Format(time.RFC3339),
				"expires_in_days": 20,
				"daily":           map[string]any{"limit_usd": 10.0, "used_usd": 1.85, "remaining_usd": 8.15, "percentage": 18.5},
				"weekly":          map[string]any{"limit_usd": 50.0, "used_usd": 8.40, "remaining_usd": 41.60, "percentage": 16.8},
				"monthly":         map[string]any{"limit_usd": 150.0, "used_usd": 14.20, "remaining_usd": 135.80, "percentage": 9.5},
			},
		},
	}
}

func standaloneGroupsPayload() []map[string]any {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	dailyLim := 10.0
	return []map[string]any{
		{
			"id":                8,
			"name":              "OpenAI 主力池",
			"description":       "按量计费标准分组",
			"platform":          "openai",
			"rate_multiplier":   1.0,
			"is_exclusive":      false,
			"status":            "active",
			"subscription_type": "standard",
			"rpm_limit":         60,
			"created_at":        nowStr,
			"updated_at":        nowStr,
		},
		{
			"id":                9,
			"name":              "Anthropic 编码直连池",
			"description":       "订阅制高稳定编码通道",
			"platform":          "anthropic",
			"rate_multiplier":   0.25,
			"is_exclusive":      false,
			"status":            "active",
			"subscription_type": "subscription",
			"daily_limit_usd":   &dailyLim,
			"rpm_limit":         40,
			"created_at":        nowStr,
			"updated_at":        nowStr,
		},
	}
}

func standaloneChannelsPayload() []map[string]any {
	return []map[string]any{
		{
			"name":        "预览直连通道",
			"description": "单站预览环境内置渠道",
			"platforms": []map[string]any{
				{
					"platform": "openai",
					"groups": []map[string]any{
						{"id": 8, "name": "OpenAI 主力池", "platform": "openai", "subscription_type": "standard", "rate_multiplier": 1.0},
					},
					"supported_models": []map[string]any{
						{"name": "gpt-5.4", "platform": "openai", "pricing": map[string]any{"input_price": 0.000005, "output_price": 0.000015, "intervals": []any{}}},
					},
				},
				{
					"platform": "anthropic",
					"groups": []map[string]any{
						{"id": 9, "name": "Anthropic 编码直连池", "platform": "anthropic", "subscription_type": "subscription", "rate_multiplier": 0.25},
					},
					"supported_models": []map[string]any{
						{"name": "claude-sonnet-4-6", "platform": "anthropic", "pricing": map[string]any{"input_price": 0.000003, "output_price": 0.000015, "intervals": []any{}}},
					},
				},
			},
		},
	}
}

func standaloneModelPlazaPayload() map[string]any {
	return map[string]any{
		"description": "单站预览模型价目表",
		"groups": []map[string]any{
			{
				"id":                8,
				"name":              "OpenAI 主力池",
				"description":       "按量计费标准分组",
				"platform":          "openai",
				"subscription_type": "standard",
				"rate_multiplier":   1.0,
				"models": []map[string]any{
					{
						"name":     "gpt-5.4",
						"platform": "openai",
						"pricing":  map[string]any{"input_price": 0.000005, "output_price": 0.000015, "intervals": []any{}},
						"official_pricing": map[string]any{
							"input_price":  0.000005,
							"output_price": 0.000015,
						},
					},
				},
			},
			{
				"id":                9,
				"name":              "Anthropic 编码直连池",
				"description":       "订阅制高稳定编码通道",
				"platform":          "anthropic",
				"subscription_type": "subscription",
				"rate_multiplier":   0.25,
				"models": []map[string]any{
					{
						"name":     "claude-sonnet-4-6",
						"platform": "anthropic",
						"pricing":  map[string]any{"input_price": 0.000003, "output_price": 0.000015, "intervals": []any{}},
						"official_pricing": map[string]any{
							"input_price":  0.000003,
							"output_price": 0.000015,
						},
					},
				},
			},
		},
	}
}

func maskPreviewEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" {
		return "***"
	}
	return local[:1] + "***@" + domain
}

// seedStandalonePreviewSite ensures the single local site (site-caowo) and its
// Gate device exist in the database without adding extra fleet sites.
func seedStandalonePreviewSite(ctx context.Context, db *ent.Client) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	nowUnix := now.Unix()
	spec := previewSiteSpecs()[0]
	row, err := db.Site.Query().Where(site.SiteKeyEQ(spec.siteKey)).Only(ctx)
	if ent.IsNotFound(err) {
		row, err = db.Site.Create().
			SetSiteKey(spec.siteKey).SetName(spec.name).SetDomain(spec.domain).SetRegion(spec.region).
			SetTags(spec.tags).SetDeployMode("standalone").SetSub2apiVersion(spec.sub2apiVersion).
			SetHealthStatus(spec.healthStatus).SetHealthError(spec.healthError).SetLastHealthAt(nowUnix).
			SetGatewayErrorRatePpm(spec.errorRatePPM).SetGatewayLatencyMs(spec.latencyMS).
			SetConfigDriftCount(0).SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("seed standalone site %s: %w", spec.siteKey, err)
		}
		store := fleetstore.NewEntStore(db)
		_, _ = store.UpsertSiteGroups(ctx, int64(row.ID), []fleetstore.SiteGroupRecord{
			{GroupID: 8, Name: "OpenAI 主力池", Platform: "openai", RateMicros: 1_000_000, Status: "active"},
			{GroupID: 9, Name: "Anthropic 编码直连池", Platform: "anthropic", RateMicros: 250_000, Status: "active"},
		}, nowUnix)
	} else if err != nil {
		return fmt.Errorf("query standalone site %s: %w", spec.siteKey, err)
	}

	dev, err := db.GateDevice.Query().Where(gatedevice.DeviceIDEQ(spec.deviceID)).Only(ctx)
	wantPub := previewDevicePublicKey(spec.deviceID)
	if ent.IsNotFound(err) {
		_, err = db.GateDevice.Create().
			SetDeviceID(spec.deviceID).SetSiteKey(spec.siteKey).SetName(spec.name).
			SetPublicKey(wantPub).SetStatus(gatedevice.StatusActive).
			SetVersion(previewGateVersion).SetArch(previewGateArch).SetHostname(spec.hostname).
			SetCenterURL("http://" + browserFixtureAddr).SetDeployMode("standalone").
			SetSub2apiVersion(spec.sub2apiVersion).SetLastSeenAt(nowUnix).
			SetCreatedAt(nowUnix).SetUpdatedAt(nowUnix).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("seed standalone gate device %s: %w", spec.deviceID, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("query standalone gate device %s: %w", spec.deviceID, err)
	}
	if dev.PublicKey == wantPub && dev.Status == gatedevice.StatusActive {
		return nil
	}
	return db.GateDevice.UpdateOneID(dev.ID).
		SetPublicKey(wantPub).
		SetStatus(gatedevice.StatusActive).
		SetUpdatedAt(nowUnix).
		Exec(ctx)
}

func configureStandalonePreview(t testing.TB, f *fixture, frontend http.Handler, previewKV platform.KV, origin, secret string) (*standaloneOfficialMock, error) {
	t.Helper()
	mock := newStandaloneOfficialMock(func(w http.ResponseWriter, r *http.Request) {
		f.serveUpstream(t, w, r)
	})
	officialSrv := httptest.NewServer(mock)
	t.Cleanup(officialSrv.Close)

	officialClient, err := official.NewClient(officialSrv.URL)
	if err != nil {
		return nil, fmt.Errorf("init standalone official client: %w", err)
	}
	f.upstreamURL = officialSrv.URL
	f.panel.Role = core.DeployRoleStandalone
	f.panel.Origin = origin
	f.panel.Official = officialSrv.URL
	f.panel.OfficialClient = officialClient
	f.panel.KV = previewKV
	f.panel.DevAccounts = nil
	f.panel.Setup = false
	f.panel.StandaloneSessions = standalone.NewSessionManager(f.panel.Database, platform.NewSecretBox(secret), officialClient)
	f.panel.SetStandaloneSiteKey(previewSingleSiteKey)
	if f.panel.Database != nil {
		if err := seedStandalonePreviewSite(context.Background(), f.panel.Database); err != nil {
			return nil, err
		}
	}
	f.app = router.NewHandlerWithGateHub(f.panel, frontend, f.panel.GateHub)
	return mock, nil
}
