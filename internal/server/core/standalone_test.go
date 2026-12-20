package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

type fakeStandaloneSiteDriver struct {
	rows     [][]any
	cols     []string
	queryErr error
}

func (d *fakeStandaloneSiteDriver) Close() error                       { return nil }
func (d *fakeStandaloneSiteDriver) Dialect() string                    { return dialect.Postgres }
func (d *fakeStandaloneSiteDriver) Tx(context.Context) (dialect.Tx, error) { return nil, errors.New("no tx") }
func (d *fakeStandaloneSiteDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeStandaloneSiteDriver) Query(_ context.Context, query string, args, v any) error {
	if d.queryErr != nil {
		return d.queryErr
	}
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if !strings.Contains(query, `"sites"`) {
		*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: d.cols, data: nil}}
		return nil
	}
	// If querying by site_key equality, filter rows by matching site_key (col 1 when 2 cols present).
	if strings.Contains(query, `"site_key" =`) {
		argSlice, _ := args.([]any)
		var matched [][]any
		if len(argSlice) > 0 {
			if wantKey, ok := argSlice[0].(string); ok {
				for _, row := range d.rows {
					if len(row) >= 2 && row[1] == wantKey {
						matched = append(matched, []any{row[0]})
					}
				}
			}
		}
		*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: []string{site.FieldID}, data: matched}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: d.cols, data: d.rows}}
	return nil
}

func newStandaloneTestServer(t *testing.T, officialSrv *httptest.Server, drv dialect.Driver) (*Server, *standalone.SessionManager) {
	t.Helper()
	var oc *official.Client
	if officialSrv != nil {
		var err error
		oc, err = official.NewClient(officialSrv.URL)
		if err != nil {
			t.Fatal(err)
		}
	}
	mgr := standalone.NewSessionManager(nil, platform.NewSecretBox("core-standalone-secret-32-bytes!"), oc)
	var db *ent.Client
	if drv != nil {
		db = ent.NewClient(ent.Driver(drv))
	}
	srv := &Server{
		Role:               DeployRoleStandalone,
		Origin:             "https://site.example.test",
		OfficialClient:     oc,
		StandaloneSessions: mgr,
		Database:           db,
	}
	return srv, mgr
}

func TestDeployRoleDefaultsToCenter(t *testing.T) {
	var nilSrv *Server
	if nilSrv.DeployRole() != DeployRoleCenter || nilSrv.IsStandalone() {
		t.Fatal("nil server must default to center")
	}
	s := &Server{}
	if s.DeployRole() != DeployRoleCenter || s.IsStandalone() {
		t.Fatal("zero-value server must default to center")
	}
	s.Role = DeployRoleStandalone
	if s.DeployRole() != DeployRoleStandalone || !s.IsStandalone() {
		t.Fatal("expected standalone role")
	}
}

func TestStandaloneHandleAuthorizedRoleSplit(t *testing.T) {
	drv := &fakeStandaloneSiteDriver{
		cols: []string{site.FieldID, site.FieldSiteKey},
		rows: [][]any{{int64(11), "site-local"}},
	}
	s, mgr := newStandaloneTestServer(t, nil, drv)
	s.SetStandaloneSiteKey("site-local")
	now := time.Now().Truncate(time.Second)

	adminCookie, _, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID:      1,
		Role:        standalone.RoleAdmin,
		Email:       "admin@site.test",
		DisplayName: "Site Admin",
	}, standalone.Tokens{Access: "at-admin"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	userCookie, _, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 2,
		Role:   standalone.RoleUser,
		Email:  "user@site.test",
	}, standalone.Tokens{Access: "at-user"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	var gotPrincipal platform.OperatorPrincipal
	var gotSess *standalone.Session
	s.Route(mux, "GET /api/admin/check", true, func(w http.ResponseWriter, r *http.Request, a SessionAuth) error {
		gotPrincipal = a.Operator
		gotSess, _ = StandaloneSessionFromContext(r.Context())
		platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return nil
	})
	s.RouteAction(mux, "GET /api/admin/action", platform.ActionSiteWrite, nil, func(w http.ResponseWriter, _ *http.Request, a SessionAuth) error {
		platform.WriteJSON(w, http.StatusOK, map[string]string{"role": a.Operator.RoleCode})
		return nil
	})

	// Unauthenticated -> 401.
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/admin/check", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth expected 401, got %d", rr.Code)
	}

	// Official user -> exact 403 on both ownerOnly and RouteAction endpoints.
	for _, path := range []string{"/api/admin/check", "/api/admin/action"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: userCookie})
		rr = httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("official user on %s expected 403, got %d (%s)", path, rr.Code, rr.Body.String())
		}
	}

	// Official admin -> synthesized owner principal scoped to local site.
	req := httptest.NewRequest(http.MethodGet, "/api/admin/check", nil)
	req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: adminCookie})
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("official admin expected 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	if gotPrincipal.RoleCode != platform.RoleOwner || gotPrincipal.Status != platform.OperatorStatusActive || gotPrincipal.ID != 1 {
		t.Fatalf("unexpected synthesized principal: %+v", gotPrincipal)
	}
	if len(gotPrincipal.Grants) != 1 || gotPrincipal.Grants[0].SiteID != 11 {
		t.Fatalf("expected grant scoped to local site 11, got %+v", gotPrincipal.Grants)
	}
	if gotSess == nil || gotSess.OfficialUserID() != 1 {
		t.Fatal("expected standalone session attached to request context")
	}
}

func TestResolveSiteIDStandalone(t *testing.T) {
	owner := platform.OperatorPrincipal{
		ID:       1,
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}
	disabled := platform.OperatorPrincipal{
		ID:       1,
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusDisabled,
	}

	t.Run("three states when paired", func(t *testing.T) {
		drv := &fakeStandaloneSiteDriver{
			cols: []string{site.FieldID, site.FieldSiteKey},
			rows: [][]any{{int64(7), "site-local"}},
		}
		s, _ := newStandaloneTestServer(t, nil, drv)
		s.SetStandaloneSiteKey("site-local")

		// 1. Omitted site_key resolves to local site.
		id, err := s.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x", nil), owner)
		if err != nil || id != 7 {
			t.Fatalf("omitted site_key got (%d, %v), want (7, nil)", id, err)
		}
		// 2. Local site_key passes.
		id, err = s.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x?site_key=site-local", nil), owner)
		if err != nil || id != 7 {
			t.Fatalf("matching site_key got (%d, %v), want (7, nil)", id, err)
		}
		// 3. Other valid site_key returns 404.
		_, err = s.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x?site_key=site-other", nil), owner)
		assertProblem(t, err, http.StatusNotFound, "not_found")
		// Invalid syntax / legacy params -> 400.
		for _, target := range []string{"/api/x?site_key=", "/api/x?site_key=bad!key", "/api/x?site=1", "/api/x?site_id=1"} {
			_, err = s.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, target, nil), owner)
			assertProblem(t, err, http.StatusBadRequest, "invalid_input")
		}
		// Disabled principal -> 403.
		_, err = s.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x", nil), disabled)
		assertProblem(t, err, http.StatusForbidden, "forbidden")
	})

	t.Run("fallback to unique DB site when callback not yet called", func(t *testing.T) {
		drv := &fakeStandaloneSiteDriver{
			cols: []string{site.FieldID, site.FieldSiteKey},
			rows: [][]any{{int64(9), "site-db-only"}},
		}
		s, _ := newStandaloneTestServer(t, nil, drv)
		id, err := s.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x", nil), owner)
		if err != nil || id != 9 {
			t.Fatalf("unique DB fallback got (%d, %v), want (9, nil)", id, err)
		}
	})

	t.Run("unpaired or ambiguous returns 503", func(t *testing.T) {
		emptyDrv := &fakeStandaloneSiteDriver{cols: []string{site.FieldID, site.FieldSiteKey}, rows: nil}
		sEmpty, _ := newStandaloneTestServer(t, nil, emptyDrv)
		_, err := sEmpty.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x", nil), owner)
		assertProblem(t, err, http.StatusServiceUnavailable, "service_unavailable")

		multiDrv := &fakeStandaloneSiteDriver{
			cols: []string{site.FieldID, site.FieldSiteKey},
			rows: [][]any{{int64(1), "site-a"}, {int64(2), "site-b"}},
		}
		sMulti, _ := newStandaloneTestServer(t, nil, multiDrv)
		_, err = sMulti.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x", nil), owner)
		assertProblem(t, err, http.StatusServiceUnavailable, "service_unavailable")

		sMissingRow, _ := newStandaloneTestServer(t, nil, emptyDrv)
		sMissingRow.SetStandaloneSiteKey("site-local")
		_, err = sMissingRow.ResolveSiteID(context.Background(), httptest.NewRequest(http.MethodGet, "/api/x", nil), owner)
		assertProblem(t, err, http.StatusServiceUnavailable, "service_unavailable")
	})
}

func TestStandaloneStepUpThreeStatesAndNoCache(t *testing.T) {
	var mode atomic.Value
	mode.Store("disabled")
	var statusHits atomic.Int32
	var stepUpHits atomic.Int32
	var refreshHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/v1/user/totp/status":
			statusHits.Add(1)
			if auth == "Bearer at-expired" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			switch mode.Load().(string) {
			case "disabled":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": false, "feature_enabled": true}})
			case "enabled":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": true, "feature_enabled": true}})
			case "error":
				w.WriteHeader(http.StatusInternalServerError)
			}
		case "/api/v1/user/totp/step-up":
			stepUpHits.Add(1)
			var body struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Code == "123456" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"verified": true, "expires_in": 900}})
				return
			}
			w.WriteHeader(http.StatusForbidden)
		case "/api/v1/auth/refresh":
			refreshHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"access_token": "at-fresh", "refresh_token": "rt-fresh", "expires_in": 3600},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	s, mgr := newStandaloneTestServer(t, srv, nil)
	now := time.Now().Truncate(time.Second)
	_, sess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 1,
		Role:   standalone.RoleAdmin,
		Email:  "admin@site.test",
	}, standalone.Tokens{Access: "at-ok", Refresh: "rt-ok"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithStandaloneSession(context.Background(), sess)

	// 1. Disabled -> allow without code.
	if err := s.VerifyOptionalOperatorStepUp(ctx, 1, "", now); err != nil {
		t.Fatalf("disabled TOTP expected allow, got %v", err)
	}
	if s.StepUpEnabled(ctx, 1) {
		t.Fatal("expected StepUpEnabled=false when official disabled")
	}

	// 2. Enabled + wrong/empty code -> 403 totp_required.
	mode.Store("enabled")
	assertProblem(t, s.VerifyOptionalOperatorStepUp(ctx, 1, "", now), http.StatusForbidden, "totp_required")
	assertProblem(t, s.VerifyOptionalOperatorStepUp(ctx, 1, "000000", now), http.StatusForbidden, "totp_required")

	// Enabled + valid code called twice -> hits official BOTH times (no cached window).
	beforeStatus := statusHits.Load()
	beforeStepUp := stepUpHits.Load()
	if err := s.VerifyOptionalOperatorStepUp(ctx, 1, "123456", now); err != nil {
		t.Fatalf("enabled valid code #1 expected allow, got %v", err)
	}
	if err := s.VerifyOptionalOperatorStepUp(ctx, 1, "123456", now); err != nil {
		t.Fatalf("enabled valid code #2 expected allow, got %v", err)
	}
	if statusHits.Load()-beforeStatus != 2 || stepUpHits.Load()-beforeStepUp != 2 {
		t.Fatalf("expected no cached step-up window: statusΔ=%d stepUpΔ=%d", statusHits.Load()-beforeStatus, stepUpHits.Load()-beforeStepUp)
	}

	// 3. Status lookup failure -> fail closed (403 totp_required even with valid code).
	mode.Store("error")
	assertProblem(t, s.VerifyOptionalOperatorStepUp(ctx, 1, "123456", now), http.StatusForbidden, "totp_required")
	if !s.StepUpEnabled(ctx, 1) {
		t.Fatal("expected StepUpEnabled=true on status error")
	}
	// Missing standalone session in context -> fail closed.
	assertProblem(t, s.VerifyOptionalOperatorStepUp(context.Background(), 1, "123456", now), http.StatusForbidden, "totp_required")

	// Expired JWT on totp/status refreshes once and succeeds.
	mode.Store("disabled")
	_, expSess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 2,
		Role:   standalone.RoleAdmin,
	}, standalone.Tokens{Access: "at-expired", Refresh: "rt-expired"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.VerifyOptionalOperatorStepUp(WithStandaloneSession(context.Background(), expSess), 2, "", now); err != nil {
		t.Fatalf("expected refresh-and-retry success, got %v", err)
	}
	if refreshHits.Load() != 1 {
		t.Fatalf("expected 1 refresh hit, got %d", refreshHits.Load())
	}
}
