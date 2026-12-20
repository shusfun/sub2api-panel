package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platformcfg"
	"sub2api-panel/internal/server/core"
)

const (
	configCacheTTL     = 30 * time.Second
	configFailCacheTTL = 5 * time.Second
	pathPublicSettings = "/api/v1/settings/public"
)

// officialPublicSettings mirrors the public DTO returned by GET /api/v1/settings/public.
type officialPublicSettings struct {
	core.SettingsWire
	TencentRegion               string `json:"tencent_captcha_region"`
	PaymentBalanceDisabled      bool   `json:"payment_balance_disabled"`
	SubscriptionEnabled         bool   `json:"subscription_enabled"`
	PurchaseURL                 string `json:"purchase_subscription_url"`
	AllowUserViewErrorRequests  bool   `json:"allow_user_view_error_requests"`
}

// StandaloneCaptchaView mirrors standaloneCaptchaSchema in web/src/schemas/common.ts.
type StandaloneCaptchaView struct {
	Provider string `json:"provider"`
	Key      string `json:"key"`
	Prefix   string `json:"prefix,omitempty"`
	Region   string `json:"region,omitempty"`
}

// StandaloneOAuthView mirrors standaloneOAuthSchema.
type StandaloneOAuthView struct {
	LinuxDo  bool   `json:"linuxdo"`
	GitHub   bool   `json:"github"`
	Google   bool   `json:"google"`
	WeChat   bool   `json:"wechat"`
	DingTalk bool   `json:"dingtalk"`
	OIDC     bool   `json:"oidc"`
	OIDCName string `json:"oidc_name"`
}

// StandaloneAgreementView mirrors standaloneAgreementSchema.
type StandaloneAgreementView struct {
	Enabled   bool                    `json:"enabled"`
	Mode      string                  `json:"mode"`
	Revision  string                  `json:"revision"`
	UpdatedAt string                  `json:"updated_at"`
	Docs      []core.AgreementDocView `json:"docs"`
}

// StandaloneFeaturesView mirrors standaloneFeaturesSchema.
type StandaloneFeaturesView struct {
	Payment                    bool   `json:"payment"`
	PaymentBalanceDisabled     bool   `json:"payment_balance_disabled"`
	Subscription               bool   `json:"subscription"`
	Purchase                   bool   `json:"purchase"`
	PurchaseURL                string `json:"purchase_url"`
	Affiliate                  bool   `json:"affiliate"`
	AvailableChannels          bool   `json:"available_channels"`
	ModelPlaza                 bool   `json:"model_plaza"`
	ModelPlazaRequireAuth      bool   `json:"model_plaza_require_auth"`
	ChannelMonitor             bool   `json:"channel_monitor"`
	ChannelMonitorMode         string `json:"channel_monitor_mode"`
	AllowUserViewErrorRequests bool   `json:"allow_user_view_error_requests"`
}

// StandaloneConfigResponse mirrors r2-report 7.1 and standaloneConfigSchema.
type StandaloneConfigResponse struct {
	Mode                  string                  `json:"mode"`
	SiteKey               string                  `json:"site_key"`
	SiteName              string                  `json:"site_name"`
	SiteSubtitle          string                  `json:"site_subtitle"`
	SiteLogo              string                  `json:"site_logo"`
	DocURL                string                  `json:"doc_url"`
	ContactInfo           string                  `json:"contact_info"`
	HomeContent           string                  `json:"home_content"`
	CompactHomeEnabled    bool                    `json:"compact_home_enabled"`
	BackendModeEnabled    bool                    `json:"backend_mode_enabled"`
	RegistrationEnabled   bool                    `json:"registration_enabled"`
	EmailVerifyEnabled    bool                    `json:"email_verify_enabled"`
	InvitationCodeEnabled bool                    `json:"invitation_code_enabled"`
	PromoCodeEnabled      bool                    `json:"promo_code_enabled"`
	PasswordResetEnabled  bool                    `json:"password_reset_enabled"`
	TOTPEnabled           bool                    `json:"totp_enabled"`
	PasskeyEnabled        bool                    `json:"passkey_enabled"`
	Captcha               *StandaloneCaptchaView  `json:"captcha"`
	OAuth                 StandaloneOAuthView     `json:"oauth"`
	Agreement             StandaloneAgreementView `json:"agreement"`
	Features              StandaloneFeaturesView  `json:"features"`
	APIBaseURL            string                  `json:"api_base_url"`
	CustomEndpoints       []core.CustomEndpoint   `json:"custom_endpoints"`
	CustomMenuItems       []core.CustomMenuItem   `json:"custom_menu_items"`
	Platforms             []platformcfg.Spec      `json:"platforms"`
}

// totp_enabled is decoded separately because core.SettingsWire does not declare it.
type officialPublicSettingsRaw struct {
	officialPublicSettings
	TOTPEnabled bool `json:"totp_enabled"`
}

type configCache struct {
	mu      sync.Mutex
	cached  officialPublicSettingsRaw
	hasData bool
	ok      bool
	expires time.Time
}

func (h *handler) fetchPublicSettings(ctx context.Context) (officialPublicSettingsRaw, bool) {
	now := h.nowFn()
	h.cfgCache.mu.Lock()
	if h.cfgCache.hasData && now.Before(h.cfgCache.expires) {
		val := h.cfgCache.cached
		ok := h.cfgCache.ok
		h.cfgCache.mu.Unlock()
		return val, ok
	}
	h.cfgCache.mu.Unlock()

	if h.s == nil || h.s.OfficialClient == nil {
		return officialPublicSettingsRaw{}, false
	}
	res, upErr := h.s.OfficialClient.DoAuth(ctx, http.MethodGet, pathPublicSettings, "", nil, nil)
	var parsed officialPublicSettingsRaw
	ok := false
	if upErr == nil && len(res.Data) > 0 && json.Unmarshal(res.Data, &parsed) == nil {
		ok = true
	}

	ttl := configFailCacheTTL
	if ok {
		ttl = configCacheTTL
	}
	h.cfgCache.mu.Lock()
	h.cfgCache.cached = parsed
	h.cfgCache.hasData = true
	h.cfgCache.ok = ok
	h.cfgCache.expires = now.Add(ttl)
	h.cfgCache.mu.Unlock()
	return parsed, ok
}

func (h *handler) buildStandaloneConfig(ctx context.Context) StandaloneConfigResponse {
	siteKey := "local"
	if h.s != nil {
		if k, err := h.s.StandaloneSiteKey(ctx); err == nil && strings.TrimSpace(k) != "" {
			siteKey = strings.TrimSpace(k)
		}
	}
	var platforms []platformcfg.Spec
	if h.s != nil {
		platforms = h.s.EnsurePlatforms().List()
	}
	if platforms == nil {
		platforms = []platformcfg.Spec{}
	}

	raw, ok := h.fetchPublicSettings(ctx)
	if !ok {
		return failClosedConfig(siteKey, platforms)
	}
	var captcha *StandaloneCaptchaView
	switch {
	case raw.Turnstile:
		captcha = &StandaloneCaptchaView{
			Provider: "turnstile",
			Key:      raw.SiteKey,
		}
	case raw.Tencent:
		captcha = &StandaloneCaptchaView{
			Provider: "tencent",
			Key:      raw.TencentID,
			Region:   raw.TencentRegion,
		}
	case raw.Aliyun:
		captcha = &StandaloneCaptchaView{
			Provider: "aliyun",
			Key:      raw.Scene,
			Prefix:   raw.Prefix,
			Region:   raw.Region,
		}
	}
	docs := raw.AgreementDocs
	if docs == nil {
		docs = []core.AgreementDocView{}
	}
	endpoints := core.ProjectCustomEndpoints(raw.CustomEndpoints)
	if endpoints == nil {
		endpoints = []core.CustomEndpoint{}
	}
	menuItems := core.ProjectCustomMenu(raw.MenuItems, "user")
	if menuItems == nil {
		menuItems = []core.CustomMenuItem{}
	}
	return StandaloneConfigResponse{
		Mode:                  "standalone",
		SiteKey:               siteKey,
		SiteName:              raw.SiteName,
		SiteSubtitle:          raw.SiteSubtitle,
		SiteLogo:              raw.SiteLogo,
		DocURL:                raw.DocURL,
		ContactInfo:           raw.ContactInfo,
		HomeContent:           raw.HomeContent,
		CompactHomeEnabled:    raw.CompactHome,
		BackendModeEnabled:    raw.BackendMode,
		RegistrationEnabled:   raw.Registration,
		EmailVerifyEnabled:    raw.EmailVerify,
		InvitationCodeEnabled: raw.Invite,
		PromoCodeEnabled:      raw.PromoCode,
		PasswordResetEnabled:  raw.PasswordReset,
		TOTPEnabled:           raw.TOTPEnabled,
		PasskeyEnabled:        raw.Passkey,
		Captcha:               captcha,
		OAuth: StandaloneOAuthView{
			LinuxDo:  raw.LinuxDoOAuth,
			GitHub:   raw.GitHubOAuth,
			Google:   raw.GoogleOAuth,
			WeChat:   raw.WeChatOAuth,
			DingTalk: raw.DingTalkOAuth,
			OIDC:     raw.OIDCOAuth,
			OIDCName: raw.OIDCProviderName,
		},
		Agreement: StandaloneAgreementView{
			Enabled:   raw.Agreement,
			Mode:      raw.AgreementMode,
			Revision:  raw.AgreementRev,
			UpdatedAt: raw.AgreementUpdated,
			Docs:      docs,
		},
		Features: StandaloneFeaturesView{
			Payment:                    raw.Payment,
			PaymentBalanceDisabled:     raw.PaymentBalanceDisabled,
			Subscription:               raw.SubscriptionEnabled,
			Purchase:                   raw.Purchase,
			PurchaseURL:                raw.PurchaseURL,
			Affiliate:                  raw.Affiliate,
			AvailableChannels:          raw.Channels,
			ModelPlaza:                 raw.ModelPlaza,
			ModelPlazaRequireAuth:      raw.PlazaRequireAuth,
			ChannelMonitor:             raw.ChannelMonitor,
			ChannelMonitorMode:         raw.MonitorMode,
			AllowUserViewErrorRequests: raw.AllowUserViewErrorRequests,
		},
		APIBaseURL:      raw.APIBaseURL,
		CustomEndpoints: endpoints,
		CustomMenuItems: menuItems,
		Platforms:       platforms,
	}
}

func failClosedConfig(siteKey string, platforms []platformcfg.Spec) StandaloneConfigResponse {
	return StandaloneConfigResponse{
		Mode:            "standalone",
		SiteKey:         siteKey,
		Captcha:         nil,
		Agreement:       StandaloneAgreementView{Docs: []core.AgreementDocView{}},
		CustomEndpoints: []core.CustomEndpoint{},
		CustomMenuItems: []core.CustomMenuItem{},
		Platforms:       platforms,
	}
}
