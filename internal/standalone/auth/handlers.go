package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/standalone"
)

const (
	pathAuthLogin        = "/api/v1/auth/login"
	pathAuthLogin2FA     = "/api/v1/auth/login/2fa"
	pathAuthLogout       = "/api/v1/auth/logout"
	pathAuthSendCode     = "/api/v1/auth/send-verify-code"
	pathAuthRegister     = "/api/v1/auth/register"
	pathAuthForgotPass   = "/api/v1/auth/forgot-password"
	pathAuthResetPass    = "/api/v1/auth/reset-password"
)

type captchaFields struct {
	TurnstileToken       string `json:"turnstile_token,omitempty"`
	TencentCaptchaTicket string `json:"tencent_captcha_ticket,omitempty"`
	TencentCaptchaRand   string `json:"tencent_captcha_randstr,omitempty"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember,omitempty"`
	captchaFields
}

type login2FARequest struct {
	ChallengeID string `json:"challenge_id"`
	TOTPCode    string `json:"totp_code"`
}

type sendCodeRequest struct {
	Email string `json:"email"`
	captchaFields
}

type registerRequest struct {
	Email             string `json:"email"`
	Password          string `json:"password"`
	VerifyCode        string `json:"verify_code,omitempty"`
	InvitationCode    string `json:"invitation_code,omitempty"`
	PromoCode         string `json:"promo_code,omitempty"`
	AgreementRevision string `json:"agreement_revision,omitempty"`
	captchaFields
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
	captchaFields
}

type resetPasswordRequest struct {
	Email       string `json:"email"`
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

var (
	rlLoginIP      = standalone.RateRule{Scope: "login:ip", Limit: 30, Window: time.Minute}
	rlLoginEmail   = standalone.RateRule{Scope: "login:email", Limit: 10, Window: time.Minute}
	rl2FAIP        = standalone.RateRule{Scope: "2fa:ip", Limit: 20, Window: time.Minute}
	rlSendCodeIP   = standalone.RateRule{Scope: "sendcode:ip", Limit: 10, Window: time.Minute}
	rlSendCodeMail = standalone.RateRule{Scope: "sendcode:email", Limit: 3, Window: time.Minute}
	rlForgotIP     = standalone.RateRule{Scope: "forgot:ip", Limit: 10, Window: time.Minute}
	rlForgotMail   = standalone.RateRule{Scope: "forgot:email", Limit: 3, Window: time.Minute}
)

type handler struct {
	s          *core.Server
	challenges *challengeStore
	limiter    *standalone.RateLimiter
	nowFn      func() time.Time
}

// Options allows unit tests to inject a deterministic clock or KV store.
type Options struct {
	KV    platform.KV
	NowFn func() time.Time
}

// RegisterRoutes registers all standalone-only /api/config and /api/session/*
// endpoints defined in sb2-contract.md. Must never be called in center mode.
func RegisterRoutes(mux *http.ServeMux, s *core.Server, opts ...Options) {
	if mux == nil || s == nil {
		return
	}
	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}
	kv := opt.KV
	if kv == nil {
		kv = s.KV
	}
	nowFn := opt.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	h := &handler{
		s:          s,
		challenges: newChallengeStore(kv, s.EnsureSecretBox(), nowFn),
		limiter:    standalone.NewRateLimiter(kv, nowFn),
		nowFn:      nowFn,
	}
	h.mount(mux, "GET /api/config", h.getConfig)
	h.mount(mux, "GET /api/session", h.getSession)
	h.mount(mux, "POST /api/session/login", h.postLogin)
	h.mount(mux, "POST /api/session/login/2fa", h.postLogin2FA)
	h.mount(mux, "POST /api/session/logout", h.postLogout)
	h.mount(mux, "POST /api/session/register/send-code", h.postSendVerifyCode)
	h.mount(mux, "POST /api/session/register", h.postRegister)
	h.mount(mux, "POST /api/session/password/forgot", h.postForgotPassword)
	h.mount(mux, "POST /api/session/password/reset", h.postResetPassword)
	h.mount(mux, "POST /api/session/passkey/begin", h.postPasskeyBegin)
	h.mount(mux, "POST /api/session/passkey/finish", h.postPasskeyFinish)
	h.mount(mux, "GET /api/session/oauth/{provider}/start", h.getOAuthStart)
	h.mount(mux, "POST /api/session/oauth/complete", h.postOAuthComplete)
	h.mount(mux, "POST /api/session/oauth/send-verify-code", h.postOAuthSendVerifyCode)
	h.mount(mux, "POST /api/session/oauth/complete-email", h.postOAuthCompleteEmail)
}

func (h *handler) mount(mux *http.ServeMux, pattern string, fn func(http.ResponseWriter, *http.Request) error) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, pattern)
		defer end()
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != h.s.Origin {
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "csrf_invalid"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, platform.MaxBody)
		if err := fn(w, r); err != nil {
			platform.WriteError(w, r, err)
		}
	})
}

func (h *handler) getConfig(w http.ResponseWriter, r *http.Request) error {
	platform.WriteJSON(w, http.StatusOK, h.buildStandaloneConfig(r.Context()))
	return nil
}

func (h *handler) getSession(w http.ResponseWriter, r *http.Request) error {
	if h.s == nil || h.s.StandaloneSessions == nil {
		platform.WriteJSON(w, http.StatusOK, StandaloneUnauthResponse{Authenticated: false, Mode: "standalone"})
		return nil
	}
	now := h.nowFn()
	sess, err := h.s.StandaloneSessions.Authenticate(w, r, h.s.Origin, now)
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			platform.WriteJSON(w, http.StatusOK, StandaloneUnauthResponse{Authenticated: false, Mode: "standalone"})
			return nil
		}
		return err
	}
	accessToken, tokErr := h.s.StandaloneSessions.OpenAccessToken(sess, now)
	var balanceMicros int64
	if tokErr == nil {
		me, meErr := h.fetchOfficialMeWithRefresh(r.Context(), sess, &accessToken, now)
		if meErr == nil {
			balanceMicros = balanceToMicros(me.Balance)
		} else {
			var prob *platform.Problem
			if errors.As(meErr, &prob) && prob.Status == http.StatusUnauthorized {
				platform.WriteJSON(w, http.StatusOK, StandaloneUnauthResponse{Authenticated: false, Mode: "standalone"})
				return nil
			}
		}
	}
	platform.WriteJSON(w, http.StatusOK, h.buildSessionResponse(r.Context(), sess, balanceMicros, accessToken))
	return nil
}

func (h *handler) fetchOfficialMeWithRefresh(ctx context.Context, sess *standalone.Session, accessToken *string, now time.Time) (officialUser, error) {
	if h.s == nil || h.s.OfficialClient == nil {
		return officialUser{}, platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	res, upErr := h.s.OfficialClient.DoAuth(ctx, http.MethodGet, pathAuthMe, *accessToken, nil, nil)
	if upErr != nil && upErr.Status == http.StatusUnauthorized && h.s.StandaloneSessions != nil {
		refreshed, rErr := h.s.StandaloneSessions.RefreshIfNeeded(ctx, sess, *accessToken, now)
		if rErr != nil {
			return officialUser{}, rErr
		}
		*accessToken = refreshed
		res, upErr = h.s.OfficialClient.DoAuth(ctx, http.MethodGet, pathAuthMe, refreshed, nil, nil)
	}
	if upErr != nil {
		return officialUser{}, mapOfficialError(upErr, "sign_in_required")
	}
	var u officialUser
	if err := json.Unmarshal(res.Data, &u); err != nil || u.ID <= 0 {
		return officialUser{}, platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	return u, nil
}

func (h *handler) postLogin(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[loginRequest](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(req.Email)
	if !platform.ValidEmail(email) || req.Password == "" || len(req.Password) > 256 {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := h.limiter.CheckIPEmail(r.Context(), rlLoginIP, rlLoginEmail, h.s.ClientIP(r), email); err != nil {
		return err
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		captchaFields
	}{
		Email:         email,
		Password:      req.Password,
		captchaFields: req.captchaFields,
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathAuthLogin, "", payload, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "invalid_credentials")
	}
	var probe struct {
		Requires2FA     bool   `json:"requires_2fa"`
		TempToken       string `json:"temp_token"`
		UserEmailMasked string `json:"user_email_masked"`
	}
	if err := json.Unmarshal(res.Data, &probe); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	if probe.Requires2FA {
		if strings.TrimSpace(probe.TempToken) == "" {
			return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
		}
		cid, cErr := h.challenges.Save(r.Context(), challengePayload{
			Kind:      challengeKind2FA,
			TempToken: probe.TempToken,
			Remember:  req.Remember,
		})
		if cErr != nil {
			return cErr
		}
		platform.WriteJSON(w, http.StatusOK, Challenge2FAResponse{
			Requires2FA:     true,
			ChallengeID:     cid,
			UserEmailMasked: probe.UserEmailMasked,
		})
		return nil
	}
	var tok officialTokenResp
	if err := json.Unmarshal(res.Data, &tok); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	return h.createAndRespondSession(w, r, tok, req.Remember)
}

func (h *handler) postLogin2FA(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[login2FARequest](r)
	if err != nil {
		return err
	}
	code := strings.TrimSpace(req.TOTPCode)
	if !platform.OTPPattern.MatchString(code) {
		return platform.Fail(http.StatusBadRequest, "totp_invalid")
	}
	if err := h.limiter.Allow(r.Context(), rl2FAIP, h.s.ClientIP(r)); err != nil {
		return err
	}
	pending, err := h.challenges.Take(r.Context(), req.ChallengeID, challengeKind2FA)
	if err != nil {
		return err
	}
	if strings.TrimSpace(pending.TempToken) == "" {
		return platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		TempToken string `json:"temp_token"`
		TOTPCode  string `json:"totp_code"`
	}{
		TempToken: pending.TempToken,
		TOTPCode:  code,
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathAuthLogin2FA, "", payload, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "totp_invalid")
	}
	var tok officialTokenResp
	if err := json.Unmarshal(res.Data, &tok); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	return h.createAndRespondSession(w, r, tok, pending.Remember)
}

func (h *handler) postLogout(w http.ResponseWriter, r *http.Request) error {
	secure := h.isHTTPSOrigin()
	if h.s == nil || h.s.StandaloneSessions == nil {
		standalone.ClearSessionCookie(w, secure)
		platform.WriteJSON(w, http.StatusOK, OKResponse{OK: true})
		return nil
	}
	sess, err := h.s.StandaloneSessions.Authenticate(nil, r, h.s.Origin, h.nowFn())
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) {
			if prob.Status == http.StatusUnauthorized {
				standalone.ClearSessionCookie(w, secure)
				platform.WriteJSON(w, http.StatusOK, OKResponse{OK: true})
				return nil
			}
			if prob.Code == "csrf_rejected" {
				return platform.Fail(http.StatusForbidden, "csrf_invalid")
			}
		}
		return err
	}
	refreshToken := h.s.StandaloneSessions.Revoke(r.Context(), sess)
	if h.s.OfficialClient != nil && strings.TrimSpace(refreshToken) != "" {
		// Best-effort revocation against local official backend; failure must not block local logout.
		logoutCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		_, _ = h.s.OfficialClient.DoAuth(logoutCtx, http.MethodPost, pathAuthLogout, "", struct {
			RefreshToken string `json:"refresh_token"`
		}{RefreshToken: refreshToken}, nil)
	}
	standalone.ClearSessionCookie(w, secure)
	platform.WriteJSON(w, http.StatusOK, OKResponse{OK: true})
	return nil
}

func (h *handler) postSendVerifyCode(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[sendCodeRequest](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(req.Email)
	if !platform.ValidEmail(email) {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := h.limiter.CheckIPEmail(r.Context(), rlSendCodeIP, rlSendCodeMail, h.s.ClientIP(r), email); err != nil {
		return err
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		Email string `json:"email"`
		captchaFields
	}{
		Email:         email,
		captchaFields: req.captchaFields,
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathAuthSendCode, "", payload, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "invalid_request")
	}
	var out struct {
		Countdown int64 `json:"countdown"`
	}
	_ = json.Unmarshal(res.Data, &out)
	if out.Countdown < 0 {
		out.Countdown = 0
	}
	platform.WriteJSON(w, http.StatusOK, SendCodeResponse{OK: true, CooldownSeconds: out.Countdown})
	return nil
}

func (h *handler) postRegister(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[registerRequest](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(req.Email)
	if !platform.ValidEmail(email) || len(req.Password) < 6 || len(req.Password) > 256 {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		Email          string `json:"email"`
		Password       string `json:"password"`
		VerifyCode     string `json:"verify_code,omitempty"`
		InvitationCode string `json:"invitation_code,omitempty"`
		PromoCode      string `json:"promo_code,omitempty"`
		captchaFields
	}{
		Email:          email,
		Password:       req.Password,
		VerifyCode:     strings.TrimSpace(req.VerifyCode),
		InvitationCode: strings.TrimSpace(req.InvitationCode),
		PromoCode:      strings.TrimSpace(req.PromoCode),
		captchaFields:  req.captchaFields,
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathAuthRegister, "", payload, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "invalid_request")
	}
	var tok officialTokenResp
	if len(res.Data) > 0 && json.Unmarshal(res.Data, &tok) == nil && strings.TrimSpace(tok.AccessToken) != "" {
		return h.createAndRespondSession(w, r, tok, false)
	}
	platform.WriteJSON(w, http.StatusOK, RegisterPendingResponse{OK: true, RequiresLogin: true})
	return nil
}

func (h *handler) postForgotPassword(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[forgotPasswordRequest](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(req.Email)
	if !platform.ValidEmail(email) {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := h.limiter.CheckIPEmail(r.Context(), rlForgotIP, rlForgotMail, h.s.ClientIP(r), email); err != nil {
		return err
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		Email string `json:"email"`
		captchaFields
	}{
		Email:         email,
		captchaFields: req.captchaFields,
	}
	_, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathAuthForgotPass, "", payload, nil)
	if upErr != nil {
		// Always return {ok:true} when email lookup misses so account existence is never leaked.
		if upErr.Status == http.StatusNotFound || strings.EqualFold(upErr.Reason, "USER_NOT_FOUND") {
			platform.WriteJSON(w, http.StatusOK, OKResponse{OK: true})
			return nil
		}
		return mapOfficialError(upErr, "invalid_request")
	}
	platform.WriteJSON(w, http.StatusOK, OKResponse{OK: true})
	return nil
}

func (h *handler) postResetPassword(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[resetPasswordRequest](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(req.Email)
	tok := strings.TrimSpace(req.Token)
	if !platform.ValidEmail(email) || tok == "" || len(tok) > 512 || len(req.NewPassword) < 6 || len(req.NewPassword) > 256 {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		Email       string `json:"email"`
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}{
		Email:       email,
		Token:       tok,
		NewPassword: req.NewPassword,
	}
	_, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathAuthResetPass, "", payload, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "reset_token_invalid")
	}
	platform.WriteJSON(w, http.StatusOK, OKResponse{OK: true})
	return nil
}
