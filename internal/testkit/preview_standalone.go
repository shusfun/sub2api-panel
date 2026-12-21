package testkit

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
)

type standaloneAuthContextKey struct{}

type standaloneAuthIdentity struct {
	role   string
	userID int64
}

func withStandaloneIdentity(ctx context.Context, role string, userID int64) context.Context {
	return context.WithValue(ctx, standaloneAuthContextKey{}, standaloneAuthIdentity{role: role, userID: userID})
}

func standaloneIdentityFromContext(ctx context.Context) (standaloneAuthIdentity, bool) {
	id, ok := ctx.Value(standaloneAuthContextKey{}).(standaloneAuthIdentity)
	return id, ok
}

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
	lastUsedIP  *string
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
	mcpGrants     []mockMCPGrant
	mcpSeq        int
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
	sampleIPv4 := "203.0.113.57"
	sampleIPv6 := "2001:db8:1:2:3:4:5:6"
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
				lastUsedIP:  &sampleIPv4,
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
				lastUsedIP:  &sampleIPv6,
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
			"totp_enabled":                  true,
			"passkey_enabled":               false,
			"login_agreement_enabled":       true,
			"login_agreement_mode":          "checkbox",
			"login_agreement_revision":      "2026-12-01",
			"login_agreement_updated_at":    nowStr,
			"login_agreement_documents": []map[string]any{
				{
					"id":         "terms",
					"title":      "服务条款",
					"content_md": "## 服务条款\n\n本站点为单站接管本地预览环境，仅用于功能验证与演示。",
				},
			},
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
			"subscription_enabled":          true,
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
		"last_used_ip":        k.lastUsedIP,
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
	if strings.HasPrefix(r.URL.Path, "/api/v1/plugin-ui/") && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		_, _ = w.Write([]byte("<!doctype html><meta charset='utf-8'><title>Plugin UI</title><body style='font-family:system-ui;padding:24px'><h3>插件隔离界面（预览模拟）</h3><p>此页面运行于沙箱 iframe 内，不接触管理员凭据。</p></body>"))
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if strings.HasPrefix(path, "/admin/") || path == "/channels/status" || path == "/channel-monitor-v2/matrix" {
		if m.fallback != nil {
			m.mu.Lock()
			u, _, ok := m.authUserLocked(r)
			m.mu.Unlock()
			if ok {
				r = r.WithContext(withStandaloneIdentity(r.Context(), u.role, u.id))
			}
			m.fallback(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if path == "/settings/public" && r.Method == http.MethodGet {
		officialSuccess(w, m.settings)
		return
	}
	if m.servePublicAuthLocked(w, r, path) {
		return
	}
	if path == "/model-plaza" && r.Method == http.MethodGet {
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
	if m.serveUserTOTPLocked(w, r, u, path) {
		return
	}
	if servePreviewMCPLocked(w, r, path, u.role, &m.mcpGrants, &m.mcpSeq) {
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
