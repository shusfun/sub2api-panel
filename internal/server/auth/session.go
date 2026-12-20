package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platformcfg"
	"sub2api-panel/internal/server/core"
)

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{s: s}
	s.Public(mux, "GET /api/config", h.publicConfig)
	s.Public(mux, "GET /api/setup", h.setupStatus)
	s.Public(mux, "POST /api/setup/discover", h.setupDiscover)
	s.Public(mux, "POST /api/setup/confirm", h.setupConfirm)
	s.Public(mux, "POST /api/session/login", h.login)
	s.Public(mux, "POST /api/session/verify", h.verifyLogin)
	s.Public(mux, "GET /api/session", h.sessionInfo)
	s.Route(mux, "GET /api/session/devices", false, h.listSessionDevices)
	s.Route(mux, "DELETE /api/session/devices/{id}", false, h.revokeSessionDevice)
	s.Route(mux, "DELETE /api/session/devices", false, h.revokeOtherSessionDevices)
	// Local logout must work even after the upstream session was revoked.
	s.Public(mux, "POST /api/session/logout", h.logout)
	h.registerPublicAuthRoutes(mux)
}

type handler struct {
	s *core.Server
}

func (h *handler) sessionInfo(w http.ResponseWriter, r *http.Request) error {
	h.s.RuntimeMu.RLock()
	setup := h.s.Setup
	h.s.RuntimeMu.RUnlock()
	if setup {
		platform.WriteJSON(w, 200, struct {
			Authenticated bool `json:"authenticated"`
		}{false})
		return nil
	}
	active, err := h.s.Sessions.Authenticate(w, r, h.s.Origin, time.Now())
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			platform.WriteJSON(w, 200, struct {
				Authenticated bool `json:"authenticated"`
			}{false})
			return nil
		}
		return err
	}
	user, tokens, err := h.s.Sessions.Principal(r.Context(), h.s.Upstream, active)
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			platform.WriteJSON(w, 200, struct {
				Authenticated bool `json:"authenticated"`
			}{false})
			return nil
		}
		return err
	}
	stepUp := user.Role == "admin" && h.s.StepUpEnabled(r.Context(), tokens.Access)
	var totp bool
	if status, err := platform.Upstream[struct {
		Enabled *bool `json:"enabled"`
	}](r.Context(), h.s.Upstream, "GET", "/user/totp/status", tokens.Access, "", "", nil); err == nil && status.Enabled != nil {
		totp = *status.Enabled
	}
	platform.WriteJSON(w, 200, struct {
		Authenticated     bool   `json:"authenticated"`
		Admin             bool   `json:"admin"`
		CSRF              string `json:"csrf"`
		Email             string `json:"email,omitempty"`
		Username          string `json:"username,omitempty"`
		StepUpEnabled     bool   `json:"step_up_enabled"`
		TOTPEnabled       bool   `json:"totp_enabled"`
		SessionID         int64  `json:"session_id,omitempty"`
		Remember          bool   `json:"remember"`
		ExpiresAt         string `json:"expires_at,omitempty"`
		AbsoluteExpiresAt string `json:"absolute_expires_at,omitempty"`
	}{
		Authenticated:     true,
		Admin:             user.Role == "admin",
		CSRF:              active.CSRF,
		Email:             user.Email,
		Username:          user.Username,
		StepUpEnabled:     stepUp,
		TOTPEnabled:       totp,
		SessionID:         active.DBID(),
		Remember:          active.Remember(),
		ExpiresAt:         active.ExpiresAt().UTC().Format(time.RFC3339),
		AbsoluteExpiresAt: active.AbsExpiresAt().UTC().Format(time.RFC3339),
	})
	return nil
}

func (h *handler) listSessionDevices(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	items, err := h.s.Sessions.ListUserSessions(r.Context(), a.User.ID, a.Local, time.Now())
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, struct {
		Items []platform.SessionDevice `json:"items"`
	}{items})
	return nil
}

func (h *handler) revokeSessionDevice(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id < 1 {
		return platform.Fail(400, "invalid_input")
	}
	if err := h.s.Sessions.RevokeUserSessionByID(r.Context(), a.User.ID, id, time.Now()); err != nil {
		return err
	}
	if a.Local.DBID() == id {
		platform.ClearSessionCookie(w, strings.HasPrefix(h.s.Origin, "https://"))
	}
	platform.WriteJSON(w, 200, struct{}{})
	return nil
}

func (h *handler) revokeOtherSessionDevices(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	revoked, err := h.s.Sessions.RevokeOtherUserSessions(r.Context(), a.User.ID, a.Local, time.Now())
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, struct {
		Revoked int `json:"revoked"`
	}{revoked})
	return nil
}

func (h *handler) setupStatus(w http.ResponseWriter, _ *http.Request) error {
	h.s.RuntimeMu.RLock()
	required := h.s.Setup
	h.s.RuntimeMu.RUnlock()
	platform.WriteJSON(w, http.StatusOK, struct {
		Required bool `json:"required"`
	}{required})
	return nil
}

func (h *handler) setupDiscover(w http.ResponseWriter, r *http.Request) error {
	input, err := platform.DecodeBody[struct {
		Address string `json:"address"`
	}](r)
	if err != nil {
		return err
	}
	result := make([]platform.DiscoveredSub2API, 0, 2)
	for _, candidate := range platform.LocalSub2APICandidates(input.Address) {
		found, probeErr := platform.ProbeSub2API(r.Context(), candidate)
		if probeErr == nil {
			result = append(result, found)
		}
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Candidates []platform.DiscoveredSub2API `json:"candidates"`
	}{result})
	return nil
}

func (h *handler) setupConfirm(w http.ResponseWriter, r *http.Request) error {
	input, err := platform.DecodeBody[struct {
		URL string `json:"url"`
	}](r)
	if err != nil {
		return err
	}
	if h.s.Database == nil {
		return platform.Fail(503, "service_unavailable")
	}
	if _, err := platform.ProbeSub2API(r.Context(), input.URL); err != nil {
		return platform.Fail(400, "invalid_upstream")
	}
	if err := platform.SetRuntimeUpstream(r.Context(), h.s.Database, input.URL); err != nil {
		return err
	}
	h.s.RuntimeMu.Lock()
	h.s.Upstream = platform.NewClient(strings.TrimRight(input.URL, "/"))
	h.s.Setup = false
	h.s.RuntimeMu.Unlock()
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}

func (h *handler) publicConfig(w http.ResponseWriter, r *http.Request) error {
	h.s.RuntimeMu.RLock()
	setup := h.s.Setup
	h.s.RuntimeMu.RUnlock()
	if setup {
		platform.WriteJSON(w, 200, struct {
			Official  string `json:"official"`
			Agreement bool   `json:"agreement"`
			Affiliate bool   `json:"affiliate"`
			Invite    bool   `json:"invitation"`
		}{h.s.Official, false, false, false})
		return nil
	}
	settings, err := h.s.Settings(r.Context())
	if err != nil {
		return err
	}
	_, patrolHome, patrolUser, guestProbe, _ := h.s.PatrolVisibility()
	siteName := strings.TrimSpace(settings.SiteName)
	if siteName == "" {
		siteName = "Sub2API"
	}
	whitelist := settings.EmailWhitelist
	if whitelist == nil {
		whitelist = []string{}
	}
	docs := settings.AgreementDocs
	if docs == nil {
		docs = []core.AgreementDocView{}
	}
	var oauthProviders []string
	if !settings.BackendMode {
		if settings.GitHubOAuth {
			oauthProviders = append(oauthProviders, "github")
		}
		if settings.GoogleOAuth {
			oauthProviders = append(oauthProviders, "google")
		}
		if settings.LinuxDoOAuth {
			oauthProviders = append(oauthProviders, "linuxdo")
		}
		if settings.WeChatOAuth {
			oauthProviders = append(oauthProviders, "wechat")
		}
		if settings.DingTalkOAuth {
			oauthProviders = append(oauthProviders, "dingtalk")
		}
		if settings.OIDCOAuth {
			oauthProviders = append(oauthProviders, "oidc")
		}
	}
	platform.WriteJSON(w, 200, struct {
		HideCCSImport     bool                    `json:"hide_ccs_import_button"`
		CustomEndpoints   []core.CustomEndpoint   `json:"custom_endpoints,omitempty"`
		MenuItems         []core.CustomMenuItem   `json:"custom_menu_items,omitempty"`
		Official          string                  `json:"official"`
		SiteName          string                  `json:"site_name"`
		SiteSubtitle      string                  `json:"site_subtitle,omitempty"`
		SiteLogo          string                  `json:"site_logo,omitempty"`
		DocURL            string                  `json:"doc_url,omitempty"`
		ContactInfo       string                  `json:"contact_info,omitempty"`
		HomeContent       string                  `json:"home_content,omitempty"`
		CompactHome       bool                    `json:"compact_home"`
		BackendMode       bool                    `json:"backend_mode"`
		Registration      bool                    `json:"registration"`
		EmailVerify       bool                    `json:"email_verify"`
		PromoCode         bool                    `json:"promo_code"`
		PasswordReset     bool                    `json:"password_reset"`
		Passkey           bool                    `json:"passkey"`
		EmailWhitelist    []string                `json:"email_whitelist,omitempty"`
		APIBaseURL        string                  `json:"api_base_url,omitempty"`
		Captcha           *core.CaptchaConfig     `json:"captcha,omitempty"`
		Agreement         bool                    `json:"agreement"`
		AgreementMode     string                  `json:"agreement_mode,omitempty"`
		AgreementRevision string                  `json:"agreement_revision,omitempty"`
		AgreementDocs     []core.AgreementDocView `json:"agreement_docs,omitempty"`
		OAuthProviders    []string                `json:"oauth_providers,omitempty"`
		OIDCProviderName  string                  `json:"oidc_provider_name,omitempty"`
		Affiliate         bool                    `json:"affiliate"`
		Invite            bool                    `json:"invitation"`
		PurchaseEnabled   bool                    `json:"purchase_enabled"`
		Channels          bool                    `json:"available_channels_enabled"`
		ModelPlaza        bool                    `json:"model_plaza_enabled"`
		PlazaRequireAuth  bool                    `json:"model_plaza_require_auth"`
		MCPEnabled        bool                    `json:"mcp_enabled"`
		ChannelMonitor    bool                    `json:"channel_monitor_enabled"`
		PatrolHomeVisible bool                    `json:"patrol_home_visible"`
		PatrolUserVisible bool                    `json:"patrol_user_visible"`
		GuestProbeEnabled bool                    `json:"guest_probe_enabled"`
		Platforms         []platformcfg.Spec      `json:"platforms,omitempty"`
		DevAccounts       []core.DevLoginAccount  `json:"dev_accounts,omitempty"`
	}{
		Official:          h.s.Official,
		HideCCSImport:     settings.HideCCSImport,
		CustomEndpoints:   core.ProjectCustomEndpoints(settings.CustomEndpoints),
		MenuItems:         core.ProjectCustomMenu(settings.MenuItems, "user"),
		SiteName:          siteName,
		SiteSubtitle:      strings.TrimSpace(settings.SiteSubtitle),
		SiteLogo:          strings.TrimSpace(settings.SiteLogo),
		DocURL:            strings.TrimSpace(settings.DocURL),
		ContactInfo:       strings.TrimSpace(settings.ContactInfo),
		HomeContent:       settings.HomeContent,
		CompactHome:       settings.CompactHome,
		BackendMode:       settings.BackendMode,
		Registration:      settings.Registration,
		EmailVerify:       settings.EmailVerify,
		PromoCode:         settings.PromoCode,
		PasswordReset:     settings.PasswordReset,
		Passkey:           settings.Passkey,
		EmailWhitelist:    whitelist,
		APIBaseURL:        strings.TrimRight(settings.APIBaseURL, "/"),
		Captcha:           core.CaptchaSettings(settings),
		Agreement:         settings.Agreement,
		AgreementMode:     settings.AgreementMode,
		AgreementRevision: platform.FirstNonEmpty(settings.AgreementRev, settings.AgreementUpdated),
		AgreementDocs:     docs,
		OAuthProviders:    oauthProviders,
		OIDCProviderName:  strings.TrimSpace(settings.OIDCProviderName),
		Affiliate:         settings.Affiliate,
		Invite:            settings.Invite,
		PurchaseEnabled:   settings.Purchase || settings.Payment,
		Channels:          settings.Channels,
		ModelPlaza:        settings.ModelPlaza,
		PlazaRequireAuth:  settings.PlazaRequireAuth,
		MCPEnabled:        settings.MCPEnabled,
		ChannelMonitor:    settings.ChannelMonitor,
		PatrolHomeVisible: patrolHome,
		PatrolUserVisible: patrolUser,
		GuestProbeEnabled: guestProbe,
		Platforms:         h.s.EnsurePlatforms().List(),
		DevAccounts:       h.s.DevAccounts,
	})
	return nil
}

type officialLogin struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Captcha  string `json:"turnstile_token,omitempty"`
	Ticket   string `json:"tencent_captcha_ticket,omitempty"`
	Rand     string `json:"tencent_captcha_randstr,omitempty"`
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) error {
	input, err := platform.DecodeBody[struct {
		officialLogin
		Agreement bool `json:"agreement"`
		Remember  bool `json:"remember"`
	}](r)
	if err != nil {
		return err
	}
	input.Email = strings.TrimSpace(input.Email)
	if input.Email == "" || input.Password == "" {
		return platform.Fail(400, "invalid_input")
	}
	settings, err := h.s.Settings(r.Context())
	if err != nil {
		return err
	}
	if settings.Agreement && !input.Agreement {
		return platform.Fail(400, "agreement_required")
	}
	result, err := platform.Upstream[struct {
		platform.Credentials
		NeedsOTP bool   `json:"requires_2fa"`
		Temp     string `json:"temp_token"`
	}](r.Context(), h.s.Upstream, "POST", "/auth/login", "", "", "", input.officialLogin)
	if err != nil {
		return loginError(err)
	}
	if result.NeedsOTP {
		if result.Temp == "" {
			return platform.Fail(502, "invalid_upstream")
		}
		pending, err := h.s.Sessions.Challenge(time.Now(), result.Temp)
		if err != nil {
			return err
		}
		platform.WriteJSON(w, 200, struct {
			Pending string `json:"pending"`
		}{pending})
		return nil
	}
	return h.startSession(w, r, result.Credentials, input.Remember)
}

func (h *handler) verifyLogin(w http.ResponseWriter, r *http.Request) error {
	input, err := platform.DecodeBody[struct {
		Pending  string `json:"pending"`
		OTP      string `json:"otp"`
		Remember bool   `json:"remember"`
	}](r)
	if err != nil {
		return err
	}
	if !platform.OTPPattern.MatchString(input.OTP) {
		return platform.Fail(400, "invalid_input")
	}
	upstreamOTP, err := h.s.Sessions.TakeChallenge(input.Pending, time.Now())
	if err != nil {
		return err
	}
	result, err := platform.Upstream[platform.Credentials](r.Context(), h.s.Upstream, "POST", "/auth/login/2fa", "", "", "", struct {
		Temp string `json:"temp_token"`
		OTP  string `json:"totp_code"`
	}{upstreamOTP, input.OTP})
	if err != nil {
		return loginError(err)
	}
	return h.startSession(w, r, result, input.Remember)
}

func loginError(err error) error {
	var status platform.UpstreamStatus
	if errors.As(err, &status) && status.Status == http.StatusUnauthorized {
		return platform.Fail(http.StatusUnauthorized, "login_rejected")
	}
	return err
}

func (h *handler) startSession(w http.ResponseWriter, r *http.Request, tokens platform.Credentials, remember bool) error {
	if tokens.Access == "" {
		return platform.Fail(502, "invalid_upstream")
	}
	user, err := platform.CurrentUser(r.Context(), h.s.Upstream, tokens.Access)
	if err != nil {
		return err
	}
	now := time.Now()
	id, sess, err := h.s.Sessions.Create(r.Context(), now, user, tokens, platform.SessionMeta{
		IP:          platform.ClientIP(r),
		UserAgent:   r.UserAgent(),
		DeviceLabel: platform.SummarizeDevice(r.UserAgent()),
		Remember:    remember,
	})
	if err != nil {
		return err
	}
	maxAge := int(sess.ExpiresAt().Sub(now).Seconds())
	platform.SetSessionCookie(w, id, sess.ExpiresAt(), maxAge, strings.HasPrefix(h.s.Origin, "https://"))
	platform.WriteJSON(w, 200, struct{}{})
	return nil
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) error {
	secure := strings.HasPrefix(h.s.Origin, "https://")
	active, err := h.s.Sessions.Authenticate(nil, r, h.s.Origin, time.Now())
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			platform.ClearSessionCookie(w, secure)
			platform.WriteJSON(w, 200, struct{}{})
			return nil
		}
		return err
	}
	tokens := h.s.Sessions.Revoke(r.Context(), active)
	platform.ClearSessionCookie(w, secure)
	if tokens.Refresh != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		_, _ = platform.Upstream[struct{}](ctx, h.s.Upstream, "POST", "/auth/logout", "", "", "", struct {
			Token string `json:"refresh_token"`
		}{tokens.Refresh})
	}
	platform.WriteJSON(w, 200, struct{}{})
	return nil
}
