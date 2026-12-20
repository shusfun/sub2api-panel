package standalone

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/ent/standalonesession"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone/official"
)

func assertProblem(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus || prob.Code != wantCode {
		t.Fatalf("got (%d, %q), want (%d, %q)", prob.Status, prob.Code, wantStatus, wantCode)
	}
}

func TestTokensRefusesSerializationAndSealOpen(t *testing.T) {
	toks := Tokens{Access: "access-secret", Refresh: "refresh-secret"}
	if strings.Contains(toks.String(), "secret") || strings.Contains(fmt.Sprintf("%#v", toks), "secret") {
		t.Fatal("Tokens leaked secret in String/GoString")
	}
	if _, err := json.Marshal(toks); err == nil {
		t.Fatal("expected Tokens.MarshalJSON to fail")
	}

	box := platform.NewSecretBox("unit-test-standalone-secret-32-bytes")
	mgr := NewSessionManager(nil, box, nil)
	sealed := mgr.sealCreds("hash-a", sealedOfficialTokens{AccessToken: "at-1", RefreshToken: "rt-1"})
	if strings.Contains(sealed, "at-1") || strings.Contains(sealed, "rt-1") {
		t.Fatal("sealed ciphertext contains plaintext tokens")
	}
	opened, err := mgr.openCreds("hash-a", sealed)
	if err != nil || opened.AccessToken != "at-1" || opened.RefreshToken != "rt-1" {
		t.Fatalf("openCreds failed: %+v err=%v", opened, err)
	}
	if _, err := mgr.openCreds("hash-b", sealed); err == nil {
		t.Fatal("expected wrong AAD to fail decryption")
	}
	if _, err := mgr.openCreds("hash-a", sealed+"X"); err == nil {
		t.Fatal("expected tampered ciphertext to fail decryption")
	}
}

func TestSingleflightRefreshCallsOfficialOnce(t *testing.T) {
	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/refresh" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		n := refreshCalls.Add(1)
		time.Sleep(40 * time.Millisecond)
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.RefreshToken != "rt-initial" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"access_token":  fmt.Sprintf("at-rotated-%d", n),
				"refresh_token": fmt.Sprintf("rt-rotated-%d", n),
				"expires_in":    3600,
			},
		})
	}))
	defer srv.Close()

	client, err := official.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewSessionManager(nil, platform.NewSecretBox("singleflight-secret-32-bytes!!!!"), client)
	now := time.Now().Truncate(time.Second)
	_, sess, err := mgr.Create(context.Background(), now, Identity{
		UserID: 7,
		Role:   RoleAdmin,
		Email:  "admin@site.test",
	}, Tokens{
		Access:    "at-initial",
		Refresh:   "rt-initial",
		ExpiresAt: now.Add(time.Minute),
	}, SessionMeta{IP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}

	const waiters = 12
	results := make([]string, waiters)
	errs := make([]error, waiters)
	var wg sync.WaitGroup
	wg.Add(waiters)
	start := make(chan struct{})
	for i := 0; i < waiters; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = mgr.RefreshIfNeeded(context.Background(), sess, "at-initial", now)
		}(i)
	}
	close(start)
	wg.Wait()

	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 official refresh call, got %d", got)
	}
	for i := 0; i < waiters; i++ {
		if errs[i] != nil || results[i] != "at-rotated-1" {
			t.Fatalf("waiter %d got (%q, %v), want (at-rotated-1, nil)", i, results[i], errs[i])
		}
	}

	// Proactive refresh outside leeway must not hit official.
	tok, err := mgr.RefreshIfNeeded(context.Background(), sess, "", now.Add(5*time.Minute))
	if err != nil || tok != "at-rotated-1" {
		t.Fatalf("unexpected proactive check: tok=%q err=%v", tok, err)
	}
	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("expected no extra refresh call while fresh, got %d", got)
	}
}

func TestRefreshFailureInvalidatesSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"revoked"}`))
	}))
	defer srv.Close()

	client, err := official.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewSessionManager(nil, platform.NewSecretBox("refresh-fail-secret-32-bytes!!!!"), client)
	now := time.Now().Truncate(time.Second)
	rawCookie, sess, err := mgr.Create(context.Background(), now, Identity{
		UserID: 9,
		Role:   RoleUser,
		Email:  "user@site.test",
	}, Tokens{
		Access:  "at-stale",
		Refresh: "rt-revoked",
	}, SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}

	_, err = mgr.RefreshIfNeeded(context.Background(), sess, "at-stale", now)
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")

	_, err = mgr.OpenAccessToken(sess, now)
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")

	req := httptest.NewRequest(http.MethodGet, "https://site.test/api/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: rawCookie})
	_, err = mgr.Authenticate(httptest.NewRecorder(), req, "https://site.test", now)
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")

	if mgr.CacheLen() != 0 {
		t.Fatalf("expected revoked session evicted from cache, got %d", mgr.CacheLen())
	}
}

func TestBoundedSessionCacheAndCSRF(t *testing.T) {
	mgr := NewSessionManager(nil, platform.NewSecretBox("cache-bound-secret-32-bytes!!!!!"), nil, WithMaxActive(3))
	now := time.Now().Truncate(time.Second)
	cookies := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		c, _, err := mgr.Create(context.Background(), now.Add(time.Duration(i)*time.Second), Identity{
			UserID: int64(i + 1),
			Role:   RoleUser,
		}, Tokens{Access: fmt.Sprintf("at-%d", i)}, SessionMeta{})
		if err != nil {
			t.Fatal(err)
		}
		cookies = append(cookies, c)
	}
	if got := mgr.CacheLen(); got != 3 {
		t.Fatalf("expected cache bounded at 3, got %d", got)
	}

	// Oldest entry evicted; newest entry validates and enforces CSRF on POST.
	reqOld := httptest.NewRequest(http.MethodGet, "https://site.test/api/x", nil)
	reqOld.AddCookie(&http.Cookie{Name: CookieName, Value: cookies[0]})
	_, err := mgr.Authenticate(httptest.NewRecorder(), reqOld, "https://site.test", now.Add(10*time.Second))
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")

	reqNew := httptest.NewRequest(http.MethodPost, "https://site.test/api/x", nil)
	reqNew.AddCookie(&http.Cookie{Name: CookieName, Value: cookies[4]})
	_, err = mgr.Authenticate(httptest.NewRecorder(), reqNew, "https://site.test", now.Add(10*time.Second))
	assertProblem(t, err, http.StatusForbidden, "csrf_rejected")
}

func TestStandaloneSessionsPersistInPostgresTempSchema(t *testing.T) {
	baseURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL standalone session tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := adminDB.PingContext(ctx); err != nil {
		t.Fatalf("ping admin db: %v", err)
	}

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatal(err)
	}
	schemaName := "standalone_sess_" + hex.EncodeToString(randBytes[:])
	quotedSchema := pgx.Identifier{schemaName}.Sanitize()
	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if _, err := adminDB.ExecContext(cleanCtx, "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schemaName, err)
		}
	})

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	scopedURL := u.String()

	if err := platform.MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("MigrateDatabase failed: %v", err)
	}

	db, err := platform.OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var refreshHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/refresh" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if refreshHits.Add(1) == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"access_token":  "pg-at-2",
					"refresh_token": "pg-rt-2",
					"expires_in":    7200,
				},
			})
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	client, err := official.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	box := platform.NewSecretBox("pg-standalone-secret-32-bytes!!!")
	now := time.Now().Truncate(time.Second)
	origin := "https://site.example.test"

	m1 := NewSessionManager(db, box, client)
	cookie1, sess1, err := m1.Create(ctx, now, Identity{
		UserID:      101,
		Role:        RoleAdmin,
		Email:       "admin@example.test",
		Username:    "admin",
		DisplayName: "Admin",
	}, Tokens{
		Access:    "pg-at-1",
		Refresh:   "pg-rt-1",
		ExpiresAt: now.Add(time.Minute),
	}, SessionMeta{IP: "127.0.0.1", UserAgent: "Chrome/131 Windows"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Ensure raw tokens are never stored in plaintext in DB.
	row, err := db.StandaloneSession.Get(ctx, int(sess1.DBID()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.CredsEnc, "pg-at-1") || strings.Contains(row.CredsEnc, "pg-rt-1") {
		t.Fatal("plaintext official tokens persisted in DB")
	}
	if row.OfficialRole != standalonesession.OfficialRoleAdmin {
		t.Fatalf("unexpected official_role: %q", row.OfficialRole)
	}

	// Ensure center panel_sessions remains untouched and separate.
	if n, err := db.PanelSession.Query().Count(ctx); err != nil || n != 0 {
		t.Fatalf("expected 0 panel_sessions rows, got %d (err=%v)", n, err)
	}

	// Simulate restart with fresh SessionManager.
	m2 := NewSessionManager(db, box, client)
	req := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: cookie1})
	loaded, err := m2.Authenticate(httptest.NewRecorder(), req, origin, now.Add(10*time.Second))
	if err != nil {
		t.Fatalf("Authenticate after restart failed: %v", err)
	}
	if loaded.OfficialUserID() != 101 || !loaded.IsAdmin() {
		t.Fatalf("unexpected loaded identity: id=%d role=%s", loaded.OfficialUserID(), loaded.OfficialRole())
	}

	// Idle-zero-write: repeated request within 10s must not bump last_seen_at.
	beforeRow, err := db.StandaloneSession.Get(ctx, int(sess1.DBID()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m2.Authenticate(httptest.NewRecorder(), req, origin, now.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	afterRow, err := db.StandaloneSession.Get(ctx, int(sess1.DBID()))
	if err != nil {
		t.Fatal(err)
	}
	if afterRow.LastSeenAt != beforeRow.LastSeenAt {
		t.Fatalf("expected zero DB write within touch window: before=%d after=%d", beforeRow.LastSeenAt, afterRow.LastSeenAt)
	}

	// Refresh rotates and persists encrypted tokens.
	rotated, err := m2.RefreshIfNeeded(ctx, loaded, "pg-at-1", now.Add(25*time.Second))
	if err != nil || rotated != "pg-at-2" {
		t.Fatalf("expected rotated pg-at-2, got (%q, %v)", rotated, err)
	}

	// Next refresh fails -> session revoked in DB.
	_, err = m2.RefreshIfNeeded(ctx, loaded, "pg-at-2", now.Add(30*time.Second))
	assertProblem(t, err, http.StatusUnauthorized, "sign_in_required")
	revokedRow, err := db.StandaloneSession.Get(ctx, int(sess1.DBID()))
	if err != nil {
		t.Fatal(err)
	}
	if revokedRow.RevokedAt == 0 {
		t.Fatal("expected revoked_at > 0 in DB after refresh failure")
	}
}
