package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platformcfg"
	"sub2api-panel/internal/server/core"
)

func RegisterRoutes(mux *http.ServeMux, s *core.Server) {
	h := &handler{
		s:            s,
		pendingSetup: make(map[string]pendingBootstrap),
	}
	if s != nil && s.IsStandalone() {
		s.Route(mux, "GET /api/audit", false, h.listAuditEvents)
		return
	}
	s.Public(mux, "GET /api/config", h.publicConfig)
	s.Public(mux, "GET /api/setup", h.setupStatus)
	s.Public(mux, "POST /api/setup/init", h.setupInit)
	s.Public(mux, "POST /api/setup/confirm", h.setupConfirm)
	s.Public(mux, "POST /api/session/login", h.login)
	s.Public(mux, "POST /api/session/verify", h.verifyLogin)
	s.Public(mux, "GET /api/session", h.sessionInfo)
	s.Public(mux, "POST /api/session/logout", h.logout)
	s.Route(mux, "GET /api/session/devices", false, h.listSessionDevices)
	s.Route(mux, "DELETE /api/session/devices/{id}", false, h.revokeSessionDevice)
	s.Route(mux, "DELETE /api/session/devices", false, h.revokeOtherSessionDevices)
	s.Route(mux, "GET /api/audit", false, h.listAuditEvents)
}

type pendingBootstrap struct {
	email         string
	displayName   string
	passwordHash  string
	totpSecretEnc string
	expiresAt     time.Time
	attempts      int
}

type handler struct {
	s             *core.Server
	setupMu       sync.Mutex
	pendingSetup  map[string]pendingBootstrap
	resolveSiteID func(ctx context.Context, rawSiteKey string) (int64, error)
}

func (h *handler) needsSetup(ctx context.Context) (bool, error) {
	h.s.RuntimeMu.RLock()
	forced := h.s.Setup
	h.s.RuntimeMu.RUnlock()
	if h.s.Database == nil {
		return forced, nil
	}
	count, err := platform.CountOperators(ctx, h.s.Database)
	if err != nil {
		return false, err
	}
	return count == 0, nil
}

// SessionResponse defines the whitelisted authenticated payload for GET /api/session.
type SessionResponse struct {
	Mode              string                      `json:"mode"`
	Authenticated     bool                        `json:"authenticated"`
	SetupRequired     bool                        `json:"setup_required"`
	OperatorID        int64                       `json:"operator_id"`
	Email             string                      `json:"email"`
	DisplayName       string                      `json:"display_name,omitempty"`
	RoleCode          string                      `json:"role_code"`
	Admin             bool                        `json:"admin"`
	CSRF              string                      `json:"csrf"`
	StepUpEnabled     bool                        `json:"step_up_enabled"`
	TOTPEnabled       bool                        `json:"totp_enabled"`
	Permissions       platform.PermissionSnapshot `json:"permissions"`
	SessionID         int64                       `json:"session_id,omitempty"`
	Remember          bool                        `json:"remember"`
	ExpiresAt         string                      `json:"expires_at,omitempty"`
	AbsoluteExpiresAt string                      `json:"absolute_expires_at,omitempty"`
}

// SessionResponseMeta carries session-token metadata embedded into SessionResponse.
type SessionResponseMeta struct {
	CSRF              string
	SessionID         int64
	Remember          bool
	ExpiresAt         string
	AbsoluteExpiresAt string
}

// BuildSessionResponse constructs the authenticated GET /api/session payload using
// the canonical permission snapshot keyed by site_key.
func BuildSessionResponse(op platform.OperatorPrincipal, siteKeys map[int64]string, meta SessionResponseMeta) SessionResponse {
	return SessionResponse{
		Mode:              "center",
		Authenticated:     true,
		SetupRequired:     false,
		OperatorID:        op.ID,
		Email:             op.Email,
		DisplayName:       op.DisplayName,
		RoleCode:          op.RoleCode,
		Admin:             op.RoleCode == platform.RoleOwner,
		CSRF:              meta.CSRF,
		StepUpEnabled:     op.TOTPEnabled,
		TOTPEnabled:       op.TOTPEnabled,
		Permissions:       platform.BuildPermissionSnapshot(op, siteKeys),
		SessionID:         meta.SessionID,
		Remember:          meta.Remember,
		ExpiresAt:         meta.ExpiresAt,
		AbsoluteExpiresAt: meta.AbsoluteExpiresAt,
	}
}

// centerUnauth is the whitelisted unauthenticated GET /api/session payload in center role.
type centerUnauth struct {
	Mode          string `json:"mode"`
	Authenticated bool   `json:"authenticated"`
	SetupRequired bool   `json:"setup_required"`
}

func (h *handler) sessionInfo(w http.ResponseWriter, r *http.Request) error {
	setup, err := h.needsSetup(r.Context())
	if err != nil {
		return err
	}
	if setup {
		platform.WriteJSON(w, http.StatusOK, centerUnauth{Mode: "center", Authenticated: false, SetupRequired: true})
		return nil
	}
	active, err := h.s.Sessions.Authenticate(w, r, h.s.Origin, time.Now())
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			platform.WriteJSON(w, http.StatusOK, centerUnauth{Mode: "center", Authenticated: false, SetupRequired: false})
			return nil
		}
		return err
	}
	op, err := platform.LoadOperatorPrincipal(r.Context(), h.s.Database, active.OperatorID())
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && (prob.Status == http.StatusUnauthorized || prob.Status == http.StatusForbidden) {
			platform.WriteJSON(w, http.StatusOK, centerUnauth{Mode: "center", Authenticated: false, SetupRequired: false})
			return nil
		}
		return err
	}
	var siteKeys map[int64]string
	if op.RoleCode != platform.RoleOwner {
		siteKeys, err = platform.ResolveGrantSiteKeys(r.Context(), h.s.Database, op.Grants)
		if err != nil {
			return err
		}
	}
	platform.WriteJSON(w, http.StatusOK, BuildSessionResponse(op, siteKeys, SessionResponseMeta{
		CSRF:              active.CSRFToken(),
		SessionID:         active.DBID(),
		Remember:          active.Remember(),
		ExpiresAt:         active.ExpiresAt().UTC().Format(time.RFC3339),
		AbsoluteExpiresAt: active.AbsExpiresAt().UTC().Format(time.RFC3339),
	}))
	return nil
}

func (h *handler) publicConfig(w http.ResponseWriter, r *http.Request) error {
	setup, err := h.needsSetup(r.Context())
	if err != nil {
		setup = true
	}
	devAccounts := make([]core.DevLoginAccount, len(h.s.DevAccounts))
	copy(devAccounts, h.s.DevAccounts)
	platforms := h.s.EnsurePlatforms().List()
	if platforms == nil {
		platforms = []platformcfg.Spec{}
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Mode          string                 `json:"mode"`
		SiteName      string                 `json:"site_name"`
		SetupRequired bool                   `json:"setup_required"`
		Platforms     []platformcfg.Spec     `json:"platforms"`
		DevAccounts   []core.DevLoginAccount `json:"dev_accounts,omitempty"`
	}{
		Mode:          "center",
		SiteName:      "Sub2API 中控台",
		SetupRequired: setup,
		Platforms:     platforms,
		DevAccounts:   devAccounts,
	})
	return nil
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) error {
	setup, err := h.needsSetup(r.Context())
	if err != nil {
		return err
	}
	if setup {
		return platform.Fail(503, "setup_required")
	}
	input, err := platform.DecodeBody[struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		TOTP     string `json:"totp,omitempty"`
		Remember bool   `json:"remember"`
	}](r)
	if err != nil {
		return err
	}
	email := platform.NormalizeEmail(input.Email)
	if !platform.ValidEmail(email) || input.Password == "" || len(input.Password) > 256 {
		return platform.Fail(400, "invalid_input")
	}
	auditTarget := core.AuditTarget{Action: "session.login", TargetType: "operator", TargetKey: email}
	op, err := platform.FindOperatorByEmail(r.Context(), h.s.Database, email)
	if err != nil {
		h.s.AuditRequest(r, platform.OperatorPrincipal{Email: email}, auditTarget, err)
		return err
	}
	opPrincipal := platform.OperatorPrincipal{ID: int64(op.ID), Email: op.Email, RoleCode: string(op.RoleCode), Status: string(op.Status)}
	if string(op.Status) != platform.OperatorStatusActive || !platform.VerifyPassword(input.Password, op.PasswordHash) {
		deny := platform.Fail(http.StatusUnauthorized, "login_rejected")
		h.s.AuditRequest(r, opPrincipal, auditTarget, deny)
		return deny
	}
	now := time.Now()
	if !op.TotpEnabled || op.TotpSecretEnc == "" {
		return h.startSession(w, r, opPrincipal, input.Remember, now)
	}
	code := strings.TrimSpace(input.TOTP)
	if code == "" {
		pending, cErr := h.s.Sessions.Challenge(now, platform.ChallengePayload{
			OperatorID: int64(op.ID),
			Remember:   input.Remember,
		})
		if cErr != nil {
			return cErr
		}
		platform.WriteJSON(w, http.StatusOK, struct {
			Pending string `json:"pending"`
		}{Pending: pending})
		return nil
	}
	if err := platform.VerifyOperatorTOTP(r.Context(), h.s.Database, h.s.EnsureSecretBox(), int64(op.ID), code, now); err != nil {
		h.s.AuditRequest(r, opPrincipal, auditTarget, err)
		return err
	}
	return h.startSession(w, r, opPrincipal, input.Remember, now)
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
	otp := strings.TrimSpace(input.OTP)
	if !platform.OTPPattern.MatchString(otp) {
		return platform.Fail(400, "invalid_input")
	}
	now := time.Now()
	payload, err := h.s.Sessions.TakeChallenge(input.Pending, now)
	if err != nil {
		return err
	}
	opPrincipal, loadErr := platform.LoadOperatorPrincipal(r.Context(), h.s.Database, payload.OperatorID)
	auditTarget := core.AuditTarget{Action: "session.login", TargetType: "operator", TargetKey: platform.FormatOperatorID(payload.OperatorID)}
	if loadErr != nil {
		h.s.AuditRequest(r, platform.OperatorPrincipal{ID: payload.OperatorID}, auditTarget, loadErr)
		return loadErr
	}
	auditTarget.TargetKey = opPrincipal.Email
	if err := platform.VerifyOperatorTOTP(r.Context(), h.s.Database, h.s.EnsureSecretBox(), payload.OperatorID, otp, now); err != nil {
		h.s.AuditRequest(r, opPrincipal, auditTarget, err)
		return err
	}
	remember := payload.Remember || input.Remember
	return h.startSession(w, r, opPrincipal, remember, now)
}

func (h *handler) startSession(w http.ResponseWriter, r *http.Request, op platform.OperatorPrincipal, remember bool, now time.Time) error {
	ip := h.s.ClientIP(r)
	id, sess, err := h.s.Sessions.Create(r.Context(), now, op.ID, platform.SessionMeta{
		IP:          ip,
		UserAgent:   r.UserAgent(),
		DeviceLabel: platform.SummarizeDevice(r.UserAgent()),
		Remember:    remember,
	})
	if err != nil {
		return err
	}
	if h.s.Database != nil {
		dbCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		_, _ = h.s.Database.Operator.UpdateOneID(int(op.ID)).SetLastLoginAt(now.Unix()).SetUpdatedAt(now.Unix()).Save(dbCtx)
		cancel()
	}
	h.s.AuditRequest(r, op, core.AuditTarget{
		Action:     "session.login",
		TargetType: "operator",
		TargetKey:  op.Email,
	}, nil)
	maxAge := int(sess.ExpiresAt().Sub(now).Seconds())
	if maxAge < 60 {
		maxAge = 60
	}
	platform.SetSessionCookie(w, id, sess.ExpiresAt(), maxAge, strings.HasPrefix(h.s.Origin, "https://"))
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}

func (h *handler) listSessionDevices(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	items, err := h.s.Sessions.ListOperatorSessions(r.Context(), a.Operator.ID, a.Local, time.Now())
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Items []platform.SessionDevice `json:"items"`
	}{Items: items})
	return nil
}

func (h *handler) revokeSessionDevice(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id < 1 {
		return platform.Fail(400, "invalid_input")
	}
	if err := h.s.Sessions.RevokeOperatorSessionByID(r.Context(), a.Operator.ID, id, time.Now()); err != nil {
		return err
	}
	if a.Local.DBID() == id {
		platform.ClearSessionCookie(w, strings.HasPrefix(h.s.Origin, "https://"))
	}
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}

func (h *handler) revokeOtherSessionDevices(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	revoked, err := h.s.Sessions.RevokeOtherOperatorSessions(r.Context(), a.Operator.ID, a.Local, time.Now())
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Revoked int `json:"revoked"`
	}{Revoked: revoked})
	return nil
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) error {
	secure := strings.HasPrefix(h.s.Origin, "https://")
	active, err := h.s.Sessions.Authenticate(nil, r, h.s.Origin, time.Now())
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			platform.ClearSessionCookie(w, secure)
			platform.WriteJSON(w, http.StatusOK, struct{}{})
			return nil
		}
		return err
	}
	op, _ := platform.LoadOperatorPrincipal(r.Context(), h.s.Database, active.OperatorID())
	h.s.Sessions.Revoke(r.Context(), active)
	platform.ClearSessionCookie(w, secure)
	h.s.AuditRequest(r, op, core.AuditTarget{
		Action:     "session.logout",
		TargetType: "operator",
		TargetKey:  platform.FormatOperatorID(active.OperatorID()),
	}, nil)
	platform.WriteJSON(w, http.StatusOK, struct{}{})
	return nil
}
