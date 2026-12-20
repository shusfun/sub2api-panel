package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
)

// PrincipalRef uniquely describes an authenticated console operator (center)
// or standalone official admin session so HTTP routes, router callbacks, and
// SSE snapshot refreshes all share one canonical principal-resolution and
// sampling scope-key path.
type PrincipalRef struct {
	Standalone    bool
	OperatorID    int64
	CenterSession *platform.Session
	Session       *standalone.Session
	sessionKey    string
}

// CenterSessionPrincipalRef builds a replayable reference bound to one center browser session.
func CenterSessionPrincipalRef(sess *platform.Session) PrincipalRef {
	if sess == nil {
		return PrincipalRef{}
	}
	return PrincipalRef{
		OperatorID:    sess.OperatorID(),
		CenterSession: sess,
		sessionKey:    sess.StreamKey(),
	}
}

// CenterPrincipalRef builds an operator-only reference without a bound browser session.
// Reserved for sessionless paths (tests and internal policy/TOTP lookups); authenticated
// HTTP requests and SSE streams must use CenterSessionPrincipalRef.
func CenterPrincipalRef(operatorID int64) PrincipalRef {
	return PrincipalRef{OperatorID: operatorID}
}

// StandalonePrincipalRef builds a replayable reference bound to one standalone session.
func StandalonePrincipalRef(sess *standalone.Session) PrincipalRef {
	if sess == nil {
		return PrincipalRef{Standalone: true}
	}
	return PrincipalRef{
		Standalone: true,
		OperatorID: sess.OfficialUserID(),
		Session:    sess,
		sessionKey: sess.StreamKey(),
	}
}

// Valid reports whether the reference can be replayed against its identity source.
func (r PrincipalRef) Valid() bool {
	if r.Standalone {
		return r.Session != nil && r.sessionKey != ""
	}
	if r.CenterSession != nil {
		return r.OperatorID > 0 && r.sessionKey != ""
	}
	return r.OperatorID > 0
}

// ScopeKey returns a canonical identity prefix separating center operators from
// standalone sessions and isolating distinct sessions of the same principal.
func (r PrincipalRef) ScopeKey() string {
	if r.Standalone {
		if !r.Valid() {
			return "standalone:invalid"
		}
		return "standalone:" + strconv.FormatInt(r.Session.OfficialUserID(), 10) + ":" + r.sessionKey
	}
	if r.CenterSession != nil {
		if !r.Valid() {
			return "center:invalid"
		}
		return "center:" + strconv.FormatInt(r.OperatorID, 10) + ":" + r.sessionKey
	}
	if r.OperatorID > 0 {
		return "center:" + strconv.FormatInt(r.OperatorID, 10)
	}
	return "invalid"
}

// PrincipalScope hashes the canonical principal scope key and normalized filter query.
// Distinct modes (center vs standalone), operators, and standalone sessions never collide.
func PrincipalScope(ref PrincipalRef, query string) string {
	hash := sha256.Sum256([]byte(ref.ScopeKey() + "\x00" + query))
	return hex.EncodeToString(hash[:])
}

type principalRefCtxKey struct{}

// WithPrincipalRef attaches a replayable PrincipalRef to ctx.
func WithPrincipalRef(ctx context.Context, ref PrincipalRef) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, principalRefCtxKey{}, ref)
}

// PrincipalRefFromContext returns the valid PrincipalRef attached to ctx, if any.
func PrincipalRefFromContext(ctx context.Context) (PrincipalRef, bool) {
	if ctx == nil {
		return PrincipalRef{}, false
	}
	ref, ok := ctx.Value(principalRefCtxKey{}).(PrincipalRef)
	return ref, ok && ref.Valid()
}

// PrincipalRefFromAuth derives the canonical PrincipalRef for an authorized request.
// In standalone mode it never falls back to a center operator reference.
// In center mode it binds the browser session whenever a.Local is present; the
// operator-only fallback is reserved for sessionless unit tests.
func (s *Server) PrincipalRefFromAuth(a SessionAuth) PrincipalRef {
	if (s != nil && s.IsStandalone()) || a.Standalone != nil {
		return StandalonePrincipalRef(a.Standalone)
	}
	if a.Local != nil {
		return CenterSessionPrincipalRef(a.Local)
	}
	return CenterPrincipalRef(a.Operator.ID)
}

// ResolvePrincipal is the single canonical principal loader for both center and
// standalone modes. In standalone mode it re-verifies the bound official session
// (failing closed with 401 on revocation/expiry and 403 on non-admin roles) and
// synthesizes the local-site owner principal; in center mode it loads the operator
// and grants from PostgreSQL.
func (s *Server) ResolvePrincipal(ctx context.Context, ref PrincipalRef) (platform.OperatorPrincipal, error) {
	if s == nil {
		return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if s.IsStandalone() || ref.Standalone {
		if !s.IsStandalone() || !ref.Standalone || ref.Session == nil {
			return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		if s.StandaloneSessions == nil {
			return platform.OperatorPrincipal{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		if err := s.StandaloneSessions.Verify(ctx, ref.Session, time.Now()); err != nil {
			return platform.OperatorPrincipal{}, err
		}
		if ref.Session.OfficialRole() != standalone.RoleAdmin {
			return platform.OperatorPrincipal{}, platform.Fail(http.StatusForbidden, "not_allowed")
		}
		var localID int64
		if id, _, rErr := s.ResolveStandaloneSiteID(ctx); rErr == nil && id > 0 {
			localID = id
		}
		return SynthesizeStandaloneAdminPrincipal(ref.Session, localID), nil
	}
	if ref.CenterSession != nil {
		if s.Sessions == nil {
			return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		if err := s.Sessions.Verify(ctx, ref.CenterSession, time.Now()); err != nil {
			return platform.OperatorPrincipal{}, err
		}
	}
	return platform.LoadOperatorPrincipal(ctx, s.Database, ref.OperatorID)
}

// ResolvePrincipalFromContext resolves the principal carried in ctx when present.
// In standalone mode it fails closed (401) rather than falling back to a center operator ID.
func (s *Server) ResolvePrincipalFromContext(ctx context.Context, fallbackOperatorID int64) (platform.OperatorPrincipal, error) {
	if ref, ok := PrincipalRefFromContext(ctx); ok {
		return s.ResolvePrincipal(ctx, ref)
	}
	if s != nil && s.IsStandalone() {
		if sess, ok := StandaloneSessionFromContext(ctx); ok {
			return s.ResolvePrincipal(ctx, StandalonePrincipalRef(sess))
		}
		return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	return s.ResolvePrincipal(ctx, CenterPrincipalRef(fallbackOperatorID))
}

// ResolveRequestOperator authenticates r (reusing an attached standalone session
// when present) and resolves the caller's OperatorPrincipal through ResolvePrincipal.
func (s *Server) ResolveRequestOperator(r *http.Request) (platform.OperatorPrincipal, error) {
	if s == nil || r == nil {
		return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	if s.IsStandalone() {
		sess, ok := StandaloneSessionFromContext(r.Context())
		if !ok {
			if s.StandaloneSessions == nil {
				return platform.OperatorPrincipal{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			var err error
			sess, err = s.StandaloneSessions.Authenticate(nil, r, s.Origin, time.Now())
			if err != nil {
				return platform.OperatorPrincipal{}, err
			}
		}
		return s.ResolvePrincipal(r.Context(), StandalonePrincipalRef(sess))
	}
	if s.Sessions == nil || s.Database == nil {
		return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	active, err := s.Sessions.Authenticate(nil, r, s.Origin, time.Now())
	if err != nil {
		return platform.OperatorPrincipal{}, err
	}
	return s.ResolvePrincipal(r.Context(), CenterSessionPrincipalRef(active))
}
