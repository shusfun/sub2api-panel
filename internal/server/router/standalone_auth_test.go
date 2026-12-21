package router

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/batchjob"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

type fakeRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeRows) NextResultSet() bool                     { return false }
func (r *fakeRows) Close() error                            { return nil }
func (r *fakeRows) Err() error                              { return nil }
func (r *fakeRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		val := row[i]
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(val); err != nil {
				return err
			}
			continue
		}
		if val == nil {
			continue
		}
		target := reflect.ValueOf(dest[i]).Elem()
		rv := reflect.ValueOf(val)
		if target.Kind() == reflect.Ptr {
			ptr := reflect.New(target.Type().Elem())
			if rv.Type().AssignableTo(target.Type().Elem()) {
				ptr.Elem().Set(rv)
			} else if rv.Type().ConvertibleTo(target.Type().Elem()) {
				ptr.Elem().Set(rv.Convert(target.Type().Elem()))
			}
			target.Set(ptr)
		} else if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else if rv.Type().ConvertibleTo(target.Type()) {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeResult struct{}

func (fakeResult) LastInsertId() (int64, error) { return 1, nil }
func (fakeResult) RowsAffected() (int64, error) { return 1, nil }

type fakeRouterDriver struct{}

func (fakeRouterDriver) Close() error                           { return nil }
func (fakeRouterDriver) Dialect() string                        { return dialect.Postgres }
func (fakeRouterDriver) Tx(context.Context) (dialect.Tx, error) { return nil, errors.New("no tx") }
func (fakeRouterDriver) Exec(_ context.Context, _ string, _, v any) error {
	if res, ok := v.(*sql.Result); ok {
		*res = fakeResult{}
	}
	return nil
}
func (fakeRouterDriver) Query(_ context.Context, query string, _ any, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	switch {
	case strings.Contains(query, `"sites"`):
		*out = entsql.Rows{ColumnScanner: &fakeRows{
			cols: []string{site.FieldID, site.FieldSiteKey},
			data: [][]any{{int64(1), "site-local"}},
		}}
	case strings.Contains(query, `"batch_jobs"`):
		*out = entsql.Rows{ColumnScanner: &fakeRows{
			cols: []string{
				batchjob.FieldID, batchjob.FieldJobID, batchjob.FieldOperation, batchjob.FieldParams,
				batchjob.FieldConcurrency, batchjob.FieldStatus, batchjob.FieldCreatedBy, batchjob.FieldCreatedByEmail,
				batchjob.FieldExecutedAt, batchjob.FieldFinishedAt, batchjob.FieldCreatedAt, batchjob.FieldUpdatedAt,
			},
			data: [][]any{{
				int(1), "plan-1", "config_apply", "{}",
				1, "planned", int64(1), "admin@site.test",
				int64(0), int64(0), int64(1700000000), int64(1700000000),
			}},
		}}
	default:
		*out = entsql.Rows{ColumnScanner: &fakeRows{cols: []string{}}}
	}
	return nil
}

func TestRouterStandaloneResolveOpAndStepUp(t *testing.T) {
	var stepUpCalls atomic.Int32
	off := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/user/totp/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"enabled": true, "feature_enabled": true}})
		case "/api/v1/user/totp/step-up":
			stepUpCalls.Add(1)
			var body struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Code == "123456" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"verified": true, "expires_in": 900}})
				return
			}
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer off.Close()

	oc, err := official.NewClient(off.URL)
	if err != nil {
		t.Fatal(err)
	}
	box := platform.NewSecretBox("router-standalone-test-secret-32b!")
	mgr := standalone.NewSessionManager(nil, box, oc)
	now := time.Now().Truncate(time.Second)
	adminCookie, adminSess, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 1, Role: standalone.RoleAdmin, Email: "admin@site.test",
	}, standalone.Tokens{Access: "at-admin"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	userCookie, _, err := mgr.Create(context.Background(), now, standalone.Identity{
		UserID: 2, Role: standalone.RoleUser, Email: "user@site.test",
	}, standalone.Tokens{Access: "at-user"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	s := &core.Server{
		Role:               core.DeployRoleStandalone,
		Origin:             "https://site.example.test",
		Official:           off.URL,
		OfficialClient:     oc,
		StandaloneSessions: mgr,
		SecretBox:          box,
		Database:           ent.NewClient(ent.Driver(fakeRouterDriver{})),
	}
	s.SetStandaloneSiteKey("site-local")
	hub := &gatehub.Hub{}
	handler := NewHandlerWithGateHub(s, SPAFileServerForStandalone(fstest.MapFS{"index.html": {Data: []byte("ok")}}), hub)

	// 1. Unauthenticated -> 401
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/fleet/jobs", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth expected 401, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 2. Official user -> 403
	reqUser := httptest.NewRequest(http.MethodGet, "/api/fleet/jobs", nil)
	reqUser.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: userCookie})
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, reqUser)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("official user expected 403, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 3. Official admin -> 200 on list jobs
	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/fleet/jobs", nil)
	reqAdmin.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: adminCookie})
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, reqAdmin)
	if rr.Code != http.StatusOK {
		t.Fatalf("official admin expected 200, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 4. Standalone step-up via jobs execute route: missing TOTP -> 403 totp_required.
	postExecute := func(totp string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"totp": totp})
		req := httptest.NewRequest(http.MethodPost, "/api/fleet/jobs/plan-1/execute", bytes.NewReader(body))
		req.Header.Set("Origin", s.Origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", adminSess.CSRFToken())
		req.AddCookie(&http.Cookie{Name: standalone.CookieName, Value: adminCookie})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	rrMissing := postExecute("")
	if rrMissing.Code != http.StatusForbidden || !strings.Contains(rrMissing.Body.String(), `"totp_required"`) {
		t.Fatalf("missing TOTP expected 403 totp_required, got %d (%s)", rrMissing.Code, rrMissing.Body.String())
	}
	// Valid TOTP passes standalone step-up (reaches official step-up endpoint and fails later at fake driver/empty update or returns 500/200).
	rrValid := postExecute("123456")
	if stepUpCalls.Load() != 1 {
		t.Fatalf("expected official step-up endpoint hit once, got %d (resp %d %s)", stepUpCalls.Load(), rrValid.Code, rrValid.Body.String())
	}
	if strings.Contains(rrValid.Body.String(), `"totp_required"`) {
		t.Fatalf("valid TOTP should have passed step-up, got %d (%s)", rrValid.Code, rrValid.Body.String())
	}
}

func TestRouterCenterRegression(t *testing.T) {
	s := &core.Server{
		Role:     core.DeployRoleCenter,
		Origin:   "https://panel.example.test",
		Sessions: platform.NewSessions(),
	}
	handler := NewHandler(s, SPAFileServer(fstest.MapFS{"index.html": {Data: []byte("center")}}))

	// GET /api/config still emits mode:"center".
	rrCfg := httptest.NewRecorder()
	handler.ServeHTTP(rrCfg, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if rrCfg.Code != http.StatusOK || !strings.Contains(rrCfg.Body.String(), `"mode":"center"`) {
		t.Fatalf("center /api/config expected mode:center, got %d (%s)", rrCfg.Code, rrCfg.Body.String())
	}

	// Standalone-only routes return 404 in center mode.
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/session/login/2fa"},
		{http.MethodPost, "/api/session/register/send-code"},
		{http.MethodPost, "/api/session/register"},
		{http.MethodPost, "/api/session/password/forgot"},
		{http.MethodPost, "/api/session/password/reset"},
		{http.MethodPost, "/api/session/passkey/begin"},
		{http.MethodPost, "/api/session/passkey/finish"},
		{http.MethodGet, "/api/session/oauth/github/start"},
		{http.MethodPost, "/api/session/oauth/complete"},
		{http.MethodPost, "/api/session/oauth/send-verify-code"},
		{http.MethodPost, "/api/session/oauth/complete-email"},
		{http.MethodGet, "/api/public/key-usage"},
		{http.MethodGet, "/api/public/model-plaza"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString("{}"))
		req.Header.Set("Origin", s.Origin)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("center %s %s expected 404, got %d (%s)", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
}

func TestRouterStandaloneCSPByRoleAndHomeOrigin(t *testing.T) {
	homeContent := "https://landing.example.org/welcome?x=1"
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	off := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/settings/public" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"home_content": homeContent},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer off.Close()

	oc, err := official.NewClient(off.URL, official.WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	s := &core.Server{
		Role:           core.DeployRoleStandalone,
		Origin:         "https://site.example.test",
		Official:       off.URL,
		OfficialClient: oc,
	}
	standaloneHandler := NewHandler(s, SPAFileServerForStandalone(fstest.MapFS{"index.html": {Data: []byte("ok")}}))

	// Valid external URL on /home widens frame-src strictly to that origin.
	rrHome := httptest.NewRecorder()
	standaloneHandler.ServeHTTP(rrHome, httptest.NewRequest(http.MethodGet, "/home", nil))
	if csp := rrHome.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src 'self' https://landing.example.org;") {
		t.Fatalf("expected standalone /home CSP widened to origin only, got %q", csp)
	}

	// Standalone /custom/:id matches IsStandaloneDocumentRoute.
	rrCustom := httptest.NewRecorder()
	standaloneHandler.ServeHTTP(rrCustom, httptest.NewRequest(http.MethodGet, "/custom/faq", nil))
	if csp := rrCustom.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src https: http:;") {
		t.Fatalf("expected standalone /custom/faq CSP widened, got %q", csp)
	}
	rrCustomBad := httptest.NewRecorder()
	standaloneHandler.ServeHTTP(rrCustomBad, httptest.NewRequest(http.MethodGet, "/custom/bad/path", nil))
	if csp := rrCustomBad.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src 'self';") {
		t.Fatalf("expected invalid /custom/bad/path CSP kept strict, got %q", csp)
	}

	// Invalid home_content URLs must never widen frame-src.
	for _, bad := range []string{
		"",
		"# markdown home",
		"javascript:alert(1)",
		"https://evil.test; script-src *",
		"https://user:pass@evil.test/page",
		"https://evil.test page",
	} {
		homeContent = bad
		now = now.Add(official.PublicSettingsCacheTTL + time.Second)
		rr := httptest.NewRecorder()
		standaloneHandler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/home", nil))
		if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src 'self';") {
			t.Fatalf("expected invalid home_content %q to keep frame-src 'self', got %q", bad, csp)
		}
	}

	// Center /home stays unchanged.
	centerHandler := NewHandler(&core.Server{Role: core.DeployRoleCenter, Origin: "https://panel.example.test", OfficialClient: oc}, SPAFileServer(fstest.MapFS{"index.html": {Data: []byte("center")}}))
	rrCenter := httptest.NewRecorder()
	centerHandler.ServeHTTP(rrCenter, httptest.NewRequest(http.MethodGet, "/home", nil))
	if csp := rrCenter.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src 'self';") {
		t.Fatalf("expected center /home CSP unchanged, got %q", csp)
	}
}
