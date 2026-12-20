package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/ent/site"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
)

// DeployRole identifies the runtime deployment topology of the panel server.
type DeployRole string

const (
	// DeployRoleCenter runs the multi-site operator console (ADR 0012).
	DeployRoleCenter DeployRole = "center"
	// DeployRoleStandalone takes over a single Sub2API site's panel (ADR 0015).
	DeployRoleStandalone DeployRole = "standalone"
)

type standaloneSessionCtxKey struct{}

// WithStandaloneSession attaches the authenticated standalone session to ctx so
// unified step-up checks (VerifyOptionalOperatorStepUp / StepUpEnabled) can reach
// the local official backend without altering the shared TOTPVerifier signature.
func WithStandaloneSession(ctx context.Context, sess *standalone.Session) context.Context {
	if sess == nil {
		return ctx
	}
	return context.WithValue(ctx, standaloneSessionCtxKey{}, sess)
}

// StandaloneSessionFromContext returns the standalone session attached to ctx, if any.
func StandaloneSessionFromContext(ctx context.Context) (*standalone.Session, bool) {
	if ctx == nil {
		return nil, false
	}
	sess, ok := ctx.Value(standaloneSessionCtxKey{}).(*standalone.Session)
	return sess, ok && sess != nil
}

// DeployRole returns the configured deployment role, defaulting to DeployRoleCenter.
func (s *Server) DeployRole() DeployRole {
	if s != nil && s.Role == DeployRoleStandalone {
		return DeployRoleStandalone
	}
	return DeployRoleCenter
}

// IsStandalone reports whether the server is running in single-site takeover mode.
func (s *Server) IsStandalone() bool {
	return s.DeployRole() == DeployRoleStandalone
}

// SetStandaloneSiteKey records the paired local Gate's site_key for standalone mode.
// Empty or syntactically invalid keys are ignored so the server stays fail-closed (503).
func (s *Server) SetStandaloneSiteKey(siteKey string) {
	if s == nil {
		return
	}
	trimmed := strings.TrimSpace(siteKey)
	if !platform.IsFleetSegmentID(trimmed) {
		return
	}
	s.RuntimeMu.Lock()
	s.standaloneSiteKey = trimmed
	s.RuntimeMu.Unlock()
}

// StandaloneSiteKey resolves the single site's site_key from the local Gate pairing
// result or, if not yet notified, from the unique site row in the database.
// Returns 503 service_unavailable when pairing is incomplete or ambiguous.
func (s *Server) StandaloneSiteKey(ctx context.Context) (string, error) {
	if s == nil {
		return "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	s.RuntimeMu.RLock()
	cached := s.standaloneSiteKey
	s.RuntimeMu.RUnlock()
	if platform.IsFleetSegmentID(cached) {
		return cached, nil
	}
	_, key, err := s.lookupUniqueSiteDB(ctx)
	return key, err
}

// ResolveStandaloneSiteID resolves the local site's internal ID and site_key.
// Returns 503 service_unavailable whenever pairing is incomplete, DB is unavailable,
// the paired site row is missing, or multiple sites exist.
func (s *Server) ResolveStandaloneSiteID(ctx context.Context) (int64, string, error) {
	if s == nil || s.Database == nil {
		return 0, "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	s.RuntimeMu.RLock()
	cached := s.standaloneSiteKey
	s.RuntimeMu.RUnlock()
	if platform.IsFleetSegmentID(cached) {
		id, err := platform.LookupSiteIDByKey(ctx, s.Database, cached)
		if err != nil {
			var prob *platform.Problem
			if errors.As(err, &prob) && prob.Status == http.StatusNotFound {
				return 0, "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			return 0, "", err
		}
		return id, cached, nil
	}
	return s.lookupUniqueSiteDB(ctx)
}

func (s *Server) lookupUniqueSiteDB(ctx context.Context) (int64, string, error) {
	if s == nil || s.Database == nil {
		return 0, "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := s.Database.Site.Query().
		Select(site.FieldID, site.FieldSiteKey).
		Limit(2).
		All(dbCtx)
	if err != nil || len(rows) != 1 || !platform.IsFleetSegmentID(rows[0].SiteKey) {
		return 0, "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	return int64(rows[0].ID), rows[0].SiteKey, nil
}

// SynthesizeStandaloneAdminPrincipal maps an official admin session into an owner
// OperatorPrincipal scoped to the standalone site (ADR 0015).
func SynthesizeStandaloneAdminPrincipal(sess *standalone.Session, localSiteID int64) platform.OperatorPrincipal {
	if sess == nil {
		return platform.OperatorPrincipal{}
	}
	display := strings.TrimSpace(sess.DisplayName())
	if display == "" {
		display = strings.TrimSpace(sess.Username())
	}
	var grants []platform.OperatorGrant
	if localSiteID > 0 {
		grants = []platform.OperatorGrant{{RoleCode: platform.RoleOwner, SiteID: localSiteID}}
	}
	return platform.OperatorPrincipal{
		ID:          sess.OfficialUserID(),
		Email:       sess.Email(),
		DisplayName: display,
		RoleCode:    platform.RoleOwner,
		Status:      platform.OperatorStatusActive,
		Grants:      grants,
	}
}

func (s *Server) handleAuthorizedStandalone(
	w http.ResponseWriter,
	r *http.Request,
	pattern string,
	ownerOnly bool,
	action string,
	siteIDFn func(*http.Request) int64,
	run Task,
) error {
	if s.StandaloneSessions == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	sess, err := s.StandaloneSessions.Authenticate(w, r, s.Origin, time.Now())
	if err != nil {
		if isMutatingMethod(r.Method) {
			s.AuditRequest(r, platform.OperatorPrincipal{}, s.inferAuditTarget(r, pattern, action, siteIDFn), err)
		}
		return err
	}
	var localID int64
	if id, _, rErr := s.ResolveStandaloneSiteID(r.Context()); rErr == nil && id > 0 {
		localID = id
	}
	target := s.inferAuditTarget(r, pattern, action, siteIDFn)
	if target.SiteID == 0 && localID > 0 {
		target.SiteID = localID
	}
	if sess.OfficialRole() != standalone.RoleAdmin {
		deny := platform.Fail(http.StatusForbidden, "not_allowed")
		if isMutatingMethod(r.Method) {
			s.AuditRequest(r, platform.OperatorPrincipal{
				ID:          sess.OfficialUserID(),
				Email:       sess.Email(),
				DisplayName: platform.FirstNonEmpty(sess.DisplayName(), sess.Username()),
				RoleCode:    sess.OfficialRole(),
				Status:      platform.OperatorStatusActive,
			}, target, deny)
		}
		return deny
	}
	op := SynthesizeStandaloneAdminPrincipal(sess, localID)
	if ownerOnly && op.RoleCode != platform.RoleOwner {
		deny := platform.Fail(http.StatusForbidden, "not_allowed")
		if isMutatingMethod(r.Method) {
			s.AuditRequest(r, op, target, deny)
		}
		return deny
	}
	if action != "" {
		if deny := platform.CheckAccess(op, action, target.SiteID); deny != nil {
			if isMutatingMethod(r.Method) {
				s.AuditRequest(r, op, target, deny)
			}
			return deny
		}
	}
	r = r.WithContext(WithPrincipalRef(WithStandaloneSession(r.Context(), sess), StandalonePrincipalRef(sess)))
	err = run(w, r, SessionAuth{Operator: op, Standalone: sess})
	if isMutatingMethod(r.Method) {
		s.AuditRequest(r, op, target, err)
	}
	return err
}

func (s *Server) resolveStandaloneSiteIDForRequest(ctx context.Context, q map[string][]string, op platform.OperatorPrincipal) (int64, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) {
		return 0, platform.Fail(http.StatusForbidden, "forbidden")
	}
	vals, hasSiteKey := q["site_key"]
	var raw string
	if hasSiteKey {
		if len(vals) > 0 {
			raw = strings.TrimSpace(vals[0])
		}
		if !platform.IsFleetSegmentID(raw) {
			return 0, platform.FailField("site_key", "site_key 参数不合法")
		}
	}
	localID, localKey, err := s.ResolveStandaloneSiteID(ctx)
	if err != nil {
		return 0, err
	}
	if hasSiteKey && raw != localKey {
		return 0, platform.Fail(http.StatusNotFound, "not_found")
	}
	if !platform.Can(op, platform.ActionSiteRead, localID) {
		return 0, platform.Fail(http.StatusForbidden, "forbidden")
	}
	return localID, nil
}

func (s *Server) callOfficialWithRefresh(ctx context.Context, sess *standalone.Session, now time.Time, fn func(accessToken string) error) error {
	accessToken, err := s.StandaloneSessions.OpenAccessToken(sess, now)
	if err != nil {
		return err
	}
	err = fn(accessToken)
	var prob *platform.Problem
	if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
		refreshed, rErr := s.StandaloneSessions.RefreshIfNeeded(ctx, sess, accessToken, now)
		if rErr != nil {
			return rErr
		}
		return fn(refreshed)
	}
	return err
}

func (s *Server) standaloneStepUpEnabled(ctx context.Context) bool {
	if s == nil || s.StandaloneSessions == nil || s.OfficialClient == nil {
		return true
	}
	sess, ok := StandaloneSessionFromContext(ctx)
	if !ok {
		return true
	}
	enabled := true
	err := s.callOfficialWithRefresh(ctx, sess, time.Now(), func(accessToken string) error {
		st, gErr := s.OfficialClient.GetTOTPStatus(ctx, accessToken)
		if gErr != nil {
			return gErr
		}
		enabled = st.Enabled
		return nil
	})
	if err != nil {
		return true
	}
	return enabled
}

// verifyStandaloneStepUp checks official TOTP status and validates the step-up code
// against the local official backend on every sensitive write (no cached window).
// Any lookup failure is treated as TOTP enabled and rejected with 403 totp_required.
func (s *Server) verifyStandaloneStepUp(ctx context.Context, sess *standalone.Session, code string, now time.Time) error {
	if s == nil || sess == nil || s.StandaloneSessions == nil || s.OfficialClient == nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	ctx, end := platform.StartFlow(ctx, "单站敏感操作二次验证", "official_user_id", sess.OfficialUserID())
	defer end()

	var enabled bool
	err := s.callOfficialWithRefresh(ctx, sess, now, func(accessToken string) error {
		st, gErr := s.OfficialClient.GetTOTPStatus(ctx, accessToken)
		if gErr != nil {
			return gErr
		}
		enabled = st.Enabled
		return nil
	})
	if err != nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	if !enabled {
		return nil
	}
	return s.verifyStandaloneStepUpCode(ctx, sess, code, now)
}

func (s *Server) verifyStandaloneStepUpCode(ctx context.Context, sess *standalone.Session, code string, now time.Time) error {
	if s == nil || sess == nil || s.StandaloneSessions == nil || s.OfficialClient == nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	trimmed := strings.TrimSpace(code)
	if !platform.OTPPattern.MatchString(trimmed) {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	err := s.callOfficialWithRefresh(ctx, sess, now, func(accessToken string) error {
		_, vErr := s.OfficialClient.VerifyTOTPStepUp(ctx, accessToken, trimmed)
		return vErr
	})
	if err != nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	return nil
}
