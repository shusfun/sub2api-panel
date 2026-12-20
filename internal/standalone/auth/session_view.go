package auth

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/standalone"
)

const pathAuthMe = "/api/v1/auth/me"

// officialUser decodes the subset of dto.User fields needed by standalone auth.
type officialUser struct {
	ID       int64   `json:"id"`
	Email    string  `json:"email"`
	Username string  `json:"username"`
	Role     string  `json:"role"`
	Balance  float64 `json:"balance"`
	Status   string  `json:"status"`
}

// officialTokenResp decodes an official token-pair response inside internal/standalone/auth/.
// It must never be serialized to panel HTTP responses or logged.
type officialTokenResp struct {
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
	ExpiresIn    int64        `json:"expires_in"`
	TokenType    string       `json:"token_type"`
	User         officialUser `json:"user"`
}

func (officialTokenResp) String() string   { return "[REDACTED]" }
func (officialTokenResp) GoString() string { return "[REDACTED]" }

// StandaloneUnauthResponse is the unauthenticated GET /api/session payload in standalone mode.
type StandaloneUnauthResponse struct {
	Authenticated bool   `json:"authenticated"`
	Mode          string `json:"mode"`
}

// StandaloneSessionResponse mirrors r2-report 7.1 and standaloneSessionSchema.
// Official tokens are strictly excluded from this struct.
type StandaloneSessionResponse struct {
	Mode              string                      `json:"mode"`
	Authenticated     bool                        `json:"authenticated"`
	OfficialRole      string                      `json:"official_role"`
	SiteKey           string                      `json:"site_key"`
	UserID            string                      `json:"user_id"`
	Email             string                      `json:"email"`
	Username          string                      `json:"username"`
	DisplayName       string                      `json:"display_name"`
	BalanceMicros     int64                       `json:"balance_micros"`
	CSRF              string                      `json:"csrf"`
	TOTPEnabled       bool                        `json:"totp_enabled"`
	StepUpEnabled     bool                        `json:"step_up_enabled"`
	Permissions       platform.PermissionSnapshot `json:"permissions"`
	ExpiresAt         string                      `json:"expires_at"`
	AbsoluteExpiresAt string                      `json:"absolute_expires_at"`
}

// Challenge2FAResponse is returned when login or OAuth requires TOTP verification.
type Challenge2FAResponse struct {
	Requires2FA     bool   `json:"requires_2fa"`
	ChallengeID     string `json:"challenge_id"`
	UserEmailMasked string `json:"user_email_masked"`
}

// ChallengeEmailResponse is returned when OAuth requires email completion.
type ChallengeEmailResponse struct {
	RequiresEmail bool   `json:"requires_email"`
	ChallengeID   string `json:"challenge_id"`
}

// ChallengeBindResponse is returned when OAuth email completion finds an existing account
// and requires binding via password login.
type ChallengeBindResponse struct {
	RequiresBind bool   `json:"requires_bind"`
	ChallengeID  string `json:"challenge_id"`
	Email        string `json:"email,omitempty"`
}

// OKResponse is the generic success envelope for logout/forgot/reset endpoints.
type OKResponse struct {
	OK bool `json:"ok"`
}

// SendCodeResponse mirrors POST /api/session/register/send-code success payload.
type SendCodeResponse struct {
	OK              bool  `json:"ok"`
	CooldownSeconds int64 `json:"cooldown_seconds"`
}

// RegisterPendingResponse is returned when registration succeeds without immediate tokens.
type RegisterPendingResponse struct {
	OK            bool `json:"ok"`
	RequiresLogin bool `json:"requires_login"`
}

// PasskeyBeginResponse mirrors POST /api/session/passkey/begin success payload.
type PasskeyBeginResponse struct {
	ChallengeID string          `json:"challenge_id"`
	Options     json.RawMessage `json:"options"`
}

func balanceToMicros(usd float64) int64 {
	if math.IsNaN(usd) || math.IsInf(usd, 0) {
		return 0
	}
	return int64(math.Round(usd * 1e6))
}

func normalizeOfficialRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case standalone.RoleAdmin:
		return standalone.RoleAdmin
	default:
		return standalone.RoleUser
	}
}

func (h *handler) fetchOfficialMe(ctx context.Context, accessToken string) (officialUser, error) {
	if h.s == nil || h.s.OfficialClient == nil {
		return officialUser{}, platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	res, upErr := h.s.OfficialClient.DoAuth(ctx, http.MethodGet, pathAuthMe, accessToken, nil, nil)
	if upErr != nil {
		return officialUser{}, mapOfficialError(upErr, "invalid_credentials")
	}
	var u officialUser
	if err := json.Unmarshal(res.Data, &u); err != nil || u.ID <= 0 {
		return officialUser{}, platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	return u, nil
}

func (h *handler) fetchTOTPEnabled(ctx context.Context, accessToken, role string) bool {
	if h.s == nil || h.s.OfficialClient == nil || strings.TrimSpace(accessToken) == "" {
		return role == standalone.RoleAdmin
	}
	st, err := h.s.OfficialClient.GetTOTPStatus(ctx, accessToken)
	if err != nil {
		// Fail closed for admins so sensitive writes still require step-up when status is unknown.
		return role == standalone.RoleAdmin
	}
	return st.Enabled
}

func (h *handler) buildSessionPermissions(role string, userID int64, email, displayName, siteKey string, localSiteID int64) platform.PermissionSnapshot {
	if role == standalone.RoleAdmin {
		op := platform.OperatorPrincipal{
			ID:          userID,
			Email:       email,
			DisplayName: displayName,
			RoleCode:    platform.RoleOwner,
			Status:      platform.OperatorStatusActive,
		}
		var siteKeys map[int64]string
		if localSiteID > 0 {
			op.Grants = []platform.OperatorGrant{{RoleCode: platform.RoleOwner, SiteID: localSiteID}}
			siteKeys = map[int64]string{localSiteID: siteKey}
		}
		return platform.BuildPermissionSnapshot(op, siteKeys)
	}
	return platform.PermissionSnapshot{
		AllActions: append([]string(nil), platform.AllActions...),
		RoleRules:  map[string][]string{},
		Effective:  []platform.PermissionRule{},
	}
}

func (h *handler) buildSessionResponse(ctx context.Context, sess *standalone.Session, balanceMicros int64, accessToken string) StandaloneSessionResponse {
	siteKey := "local"
	var localSiteID int64
	if h.s != nil {
		if id, key, err := h.s.ResolveStandaloneSiteID(ctx); err == nil && id > 0 && strings.TrimSpace(key) != "" {
			localSiteID = id
			siteKey = strings.TrimSpace(key)
		} else if k, kErr := h.s.StandaloneSiteKey(ctx); kErr == nil && strings.TrimSpace(k) != "" {
			siteKey = strings.TrimSpace(k)
		}
	}
	role := sess.OfficialRole()
	totpEnabled := h.fetchTOTPEnabled(ctx, accessToken, role)
	display := strings.TrimSpace(sess.DisplayName())
	if display == "" {
		display = strings.TrimSpace(sess.Username())
	}
	return StandaloneSessionResponse{
		Mode:              "standalone",
		Authenticated:     true,
		OfficialRole:      role,
		SiteKey:           siteKey,
		UserID:            strconv.FormatInt(sess.OfficialUserID(), 10),
		Email:             sess.Email(),
		Username:          sess.Username(),
		DisplayName:       display,
		BalanceMicros:     balanceMicros,
		CSRF:              sess.CSRFToken(),
		TOTPEnabled:       totpEnabled,
		StepUpEnabled:     totpEnabled,
		Permissions:       h.buildSessionPermissions(role, sess.OfficialUserID(), sess.Email(), display, siteKey, localSiteID),
		ExpiresAt:         sess.ExpiresAt().UTC().Format(time.RFC3339),
		AbsoluteExpiresAt: sess.AbsExpiresAt().UTC().Format(time.RFC3339),
	}
}

func (h *handler) createAndRespondSession(w http.ResponseWriter, r *http.Request, tok officialTokenResp, remember bool) error {
	if strings.TrimSpace(tok.AccessToken) == "" {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	user := tok.User
	if user.ID <= 0 {
		fetched, err := h.fetchOfficialMe(r.Context(), tok.AccessToken)
		if err != nil {
			return err
		}
		user = fetched
	}
	if h.s == nil || h.s.StandaloneSessions == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	now := h.nowFn()
	var accessExp time.Time
	if tok.ExpiresIn > 0 {
		accessExp = now.Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	role := normalizeOfficialRole(user.Role)
	display := strings.TrimSpace(user.Username)
	if display == "" {
		display = strings.TrimSpace(user.Email)
	}
	cookieVal, sess, err := h.s.StandaloneSessions.Create(r.Context(), now, standalone.Identity{
		UserID:      user.ID,
		Role:        role,
		Email:       user.Email,
		Username:    user.Username,
		DisplayName: display,
	}, standalone.Tokens{
		Access:    tok.AccessToken,
		Refresh:   tok.RefreshToken,
		ExpiresAt: accessExp,
	}, standalone.SessionMeta{
		IP:        h.s.ClientIP(r),
		UserAgent: r.UserAgent(),
		Remember:  remember,
	})
	if err != nil {
		return err
	}
	maxAge := int(sess.ExpiresAt().Sub(now).Seconds())
	if maxAge < 60 {
		maxAge = 60
	}
	standalone.SetSessionCookie(w, cookieVal, sess.ExpiresAt(), maxAge, h.isHTTPSOrigin())
	platform.WriteJSON(w, http.StatusOK, h.buildSessionResponse(r.Context(), sess, balanceToMicros(user.Balance), tok.AccessToken))
	return nil
}

func (h *handler) isHTTPSOrigin() bool {
	return h.s != nil && strings.HasPrefix(h.s.Origin, "https://")
}

// buildSessionPermissions unused import guard: verify core package reference for doc alignment.
var _ = core.DeployRoleStandalone
