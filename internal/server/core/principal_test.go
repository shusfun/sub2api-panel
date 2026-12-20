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
	standaloneRefA := StandalonePrincipalRef(sessA)
	standaloneRefB := StandalonePrincipalRef(sessB)

	if !centerRef.Valid() || !standaloneRefA.Valid() || !standaloneRefB.Valid() {
		t.Fatal("expected valid principal refs")
	}
	if s.PrincipalRefFromAuth(SessionAuth{Operator: platform.OperatorPrincipal{ID: 1}, Standalone: sessA}).ScopeKey() != standaloneRefA.ScopeKey() {
		t.Fatal("expected standalone auth to derive standalone principal ref")
	}
	if s.PrincipalRefFromAuth(SessionAuth{Operator: platform.OperatorPrincipal{ID: 1}}).Valid() {
		t.Fatal("standalone server must not fall back to center principal ref when session is nil")
	}

	const q = "time_range=1h&site_key=site-local"
	centerScope := PrincipalScope(centerRef, q)
	scopeA := PrincipalScope(standaloneRefA, q)
	scopeB := PrincipalScope(standaloneRefB, q)
	legacyUsageScope := UsageScope(1, q)

	if centerScope == scopeA || centerScope == scopeB {
		t.Fatalf("standalone and center scopes must differ: center=%s a=%s b=%s", centerScope, scopeA, scopeB)
	}
	if scopeA == scopeB {
		t.Fatalf("distinct standalone sessions must not share scope key: %s", scopeA)
	}
	if scopeA == legacyUsageScope || scopeB == legacyUsageScope {
		t.Fatalf("standalone scope must not collide with legacy UsageScope: %s", legacyUsageScope)
	}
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
