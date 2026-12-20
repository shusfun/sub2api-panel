package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sub2api-panel/ent/site"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
)

func TestPrincipalScopeSeparatesModesAndSessions(t *testing.T) {
	s, mgr := newStandaloneTestServer(t, nil, nil)
	now := time.Now().Truncate(time.Second)

	_, sessA, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 1,
		Role:   standalone.RoleAdmin,
		Email:  "admin@site.test",
	}, standalone.Tokens{Access: "at-a"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	_, sessB, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 1,
		Role:   standalone.RoleAdmin,
		Email:  "admin@site.test",
	}, standalone.Tokens{Access: "at-b"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	centerRef := CenterPrincipalRef(1)
	centerSessions := platform.NewSessions()
	_, centerSessA, err := centerSessions.Create(context.Background(), now, 1, platform.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	_, centerSessB, err := centerSessions.Create(context.Background(), now, 1, platform.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	centerRefA := CenterSessionPrincipalRef(centerSessA)
	centerRefB := CenterSessionPrincipalRef(centerSessB)
	standaloneRefA := StandalonePrincipalRef(sessA)
	standaloneRefB := StandalonePrincipalRef(sessB)

	if !centerRef.Valid() || !centerRefA.Valid() || !centerRefB.Valid() || !standaloneRefA.Valid() || !standaloneRefB.Valid() {
		t.Fatal("expected valid principal refs")
	}
	if s.PrincipalRefFromAuth(SessionAuth{Operator: platform.OperatorPrincipal{ID: 1}, Standalone: sessA}).ScopeKey() != standaloneRefA.ScopeKey() {
		t.Fatal("expected standalone auth to derive standalone principal ref")
	}
	if s.PrincipalRefFromAuth(SessionAuth{Operator: platform.OperatorPrincipal{ID: 1}}).Valid() {
		t.Fatal("standalone server must not fall back to center principal ref when session is nil")
	}
	centerSrv := &Server{Role: DeployRoleCenter, Sessions: centerSessions}
	if centerSrv.PrincipalRefFromAuth(SessionAuth{Operator: platform.OperatorPrincipal{ID: 1}, Local: centerSessA}).ScopeKey() != centerRefA.ScopeKey() {
		t.Fatal("expected center auth with Local session to derive session-bound principal ref")
	}
	if CenterSessionPrincipalRef(nil).Valid() {
		t.Fatal("CenterSessionPrincipalRef(nil) must be invalid")
	}

	const q = "time_range=1h&site_key=site-local"
	centerScope := PrincipalScope(centerRef, q)
	centerScopeA := PrincipalScope(centerRefA, q)
	centerScopeB := PrincipalScope(centerRefB, q)
	scopeA := PrincipalScope(standaloneRefA, q)
	scopeB := PrincipalScope(standaloneRefB, q)

	if centerScope == scopeA || centerScope == scopeB || centerScopeA == scopeA || centerScopeB == scopeB {
		t.Fatalf("standalone and center scopes must differ: center=%s cA=%s cB=%s sA=%s sB=%s", centerScope, centerScopeA, centerScopeB, scopeA, scopeB)
	}
	if centerScopeA == centerScopeB {
		t.Fatalf("distinct center sessions must not share scope key: %s", centerScopeA)
	}
	if centerScopeA == centerScope {
		t.Fatalf("session-bound center ref must not collide with operator-only ref: %s", centerScopeA)
	}
	if scopeA == scopeB {
		t.Fatalf("distinct standalone sessions must not share scope key: %s", scopeA)
	}

	// Revoking a center session makes ResolvePrincipal fail closed with 401 before DB load.
	centerSessions.Revoke(context.Background(), centerSessA)
	_, err = centerSrv.ResolvePrincipal(context.Background(), centerRefA)
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
}

func TestResolvePrincipalStandaloneAndCrossModeFailClosed(t *testing.T) {
	drv := &fakeStandaloneSiteDriver{
		cols: []string{site.FieldID, site.FieldSiteKey},
		rows: [][]any{{int64(7), "site-local"}},
	}
	s, mgr := newStandaloneTestServer(t, nil, drv)
	s.SetStandaloneSiteKey("site-local")
	now := time.Now().Truncate(time.Second)

	adminCookie, adminSess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID:      42,
		Role:        standalone.RoleAdmin,
		Email:       "admin@site.test",
		DisplayName: "Admin",
	}, standalone.Tokens{Access: "at-admin"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	userCookie, userSess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 43,
		Role:   standalone.RoleUser,
		Email:  "user@site.test",
	}, standalone.Tokens{Access: "at-user"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	// Standalone admin resolves to owner scoped to local site 7.
	op, err := s.ResolvePrincipal(context.Background(), StandalonePrincipalRef(adminSess))
	if err != nil {
		t.Fatalf("ResolvePrincipal admin error: %v", err)
	}
	if op.RoleCode != platform.RoleOwner || op.ID != 42 || len(op.Grants) != 1 || op.Grants[0].SiteID != 7 {
		t.Fatalf("unexpected standalone admin principal: %+v", op)
	}

	// Standalone user returns exact 403.
	_, err = s.ResolvePrincipal(context.Background(), StandalonePrincipalRef(userSess))
	assertProblem(t, err, http.StatusForbidden, "not_allowed")

	// Standalone server rejects center principal ref and empty context (401).
	_, err = s.ResolvePrincipal(context.Background(), CenterPrincipalRef(42))
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
	_, err = s.ResolvePrincipalFromContext(context.Background(), 42)
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")

	// Center server rejects standalone principal ref (401).
	centerSrv := &Server{Role: DeployRoleCenter}
	_, err = centerSrv.ResolvePrincipal(context.Background(), StandalonePrincipalRef(adminSess))
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")

	// ResolveRequestOperator: admin 200, user 403, revoked 401.
	adminReq := httptest.NewRequest(http.MethodGet, "/api/fleet/jobs", nil)
	adminReq.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: adminCookie})
	gotOp, err := s.ResolveRequestOperator(adminReq)
	if err != nil || gotOp.ID != 42 || gotOp.RoleCode != platform.RoleOwner {
		t.Fatalf("ResolveRequestOperator admin got (%+v, %v)", gotOp, err)
	}

	userReq := httptest.NewRequest(http.MethodGet, "/api/fleet/jobs", nil)
	userReq.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: userCookie})
	_, err = s.ResolveRequestOperator(userReq)
	assertProblem(t, err, http.StatusForbidden, "not_allowed")

	// Revoking session immediately fails both Verify/ResolvePrincipal and ResolveRequestOperator with 401.
	mgr.Revoke(context.Background(), adminSess)
	_, err = s.ResolvePrincipal(context.Background(), StandalonePrincipalRef(adminSess))
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
	_, err = s.ResolveRequestOperator(adminReq)
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
}
