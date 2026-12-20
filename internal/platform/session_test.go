package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeKV struct {
	mu   sync.Mutex
	data map[string]fakeEntry
}

type fakeEntry struct {
	val string
	exp time.Time
}

func newFakeKV() *fakeKV {
	return &fakeKV{data: make(map[string]fakeEntry)}
}

func (f *fakeKV) Get(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.data[key]
	if !ok || !e.exp.After(time.Now()) {
		delete(f.data, key)
		return "", false, nil
	}
	return e.val, true, nil
}

func (f *fakeKV) Set(_ context.Context, key, value string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[key] = fakeEntry{val: value, exp: time.Now().Add(ttl)}
	return nil
}

func (f *fakeKV) SetNX(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e, ok := f.data[key]; ok && e.exp.After(time.Now()) {
		return false, nil
	}
	f.data[key] = fakeEntry{val: value, exp: time.Now().Add(ttl)}
	return true, nil
}

func (f *fakeKV) GetDel(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.data[key]
	delete(f.data, key)
	if !ok || !e.exp.After(time.Now()) {
		return "", false, nil
	}
	return e.val, true, nil
}

func (f *fakeKV) Del(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.data, k)
	}
	return nil
}

func (f *fakeKV) Ping(_ context.Context) error { return nil }
func (f *fakeKV) Close() error                 { return nil }

func TestSessionsSlidingRenewalAbsoluteCapAndCSRF(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef-test-secret"
	origin := "https://panel.example.test"
	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

	s := NewSessionsWithStores(nil, nil, secret)
	cookieID, sess, err := s.Create(context.Background(), base, Identity{ID: 7, Role: "admin"}, Credentials{
		Access:  "access-1",
		Refresh: "refresh-1",
	}, SessionMeta{
		IP:        "127.0.0.1",
		UserAgent: "Mozilla/5.0 Chrome/131.0 Windows",
		Remember:  true,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !sess.Remember() || !sess.ExpiresAt().Equal(base.Add(RememberSessionTTL)) || !sess.AbsExpiresAt().Equal(base.Add(AbsoluteSessionTTL)) {
		t.Fatalf("unexpected initial expiry: remember=%v exp=%v abs=%v", sess.Remember(), sess.ExpiresAt(), sess.AbsExpiresAt())
	}

	// Within 30 minutes (no idle timeout!) -> still valid, no cookie spam (< 1h).
	reqIdle := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	reqIdle.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	recIdle := httptest.NewRecorder()
	if _, err := s.Authenticate(recIdle, reqIdle, origin, base.Add(45*time.Minute)); err != nil {
		t.Fatalf("expected session to survive >30m idle: %v", err)
	}
	if len(recIdle.Result().Cookies()) != 0 {
		t.Fatalf("expected no Set-Cookie before 1h threshold, got %v", recIdle.Result().Cookies())
	}

	// After 5 days -> slides expiry and re-issues Set-Cookie.
	day5 := base.Add(5 * 24 * time.Hour)
	reqSlide := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	reqSlide.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	recSlide := httptest.NewRecorder()
	active, err := s.Authenticate(recSlide, reqSlide, origin, day5)
	if err != nil {
		t.Fatalf("Authenticate day 5 failed: %v", err)
	}
	cookies := recSlide.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != CookieName || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected renewed secure Lax Set-Cookie, got %+v", cookies)
	}
	if !active.ExpiresAt().Equal(day5.Add(RememberSessionTTL)) {
		t.Fatalf("expected slid expiry %v, got %v", day5.Add(RememberSessionTTL), active.ExpiresAt())
	}

	// POST without CSRF or wrong Origin must be rejected with 403.
	reqBadCSRF := httptest.NewRequest(http.MethodPost, origin+"/api/admin/settings", nil)
	reqBadCSRF.Header.Set("Origin", origin)
	reqBadCSRF.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	if _, err := s.Authenticate(nil, reqBadCSRF, origin, day5.Add(time.Minute)); err == nil {
		t.Fatal("expected missing CSRF token to fail")
	}

	reqGoodCSRF := httptest.NewRequest(http.MethodPost, origin+"/api/admin/settings", nil)
	reqGoodCSRF.Header.Set("Origin", origin)
	reqGoodCSRF.Header.Set("X-CSRF-Token", active.CSRF)
	reqGoodCSRF.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	if _, err := s.Authenticate(nil, reqGoodCSRF, origin, day5.Add(time.Minute)); err != nil {
		t.Fatalf("expected valid CSRF to pass: %v", err)
	}

	// Slide near day 25 -> capped at 30d absolute expiry; day 31 -> rejected.
	day18 := base.Add(18 * 24 * time.Hour)
	reqCap := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	reqCap.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	activeCap, err := s.Authenticate(httptest.NewRecorder(), reqCap, origin, day18)
	if err != nil {
		t.Fatalf("Authenticate day 18 failed: %v", err)
	}
	if !activeCap.ExpiresAt().Equal(base.Add(AbsoluteSessionTTL)) {
		t.Fatalf("expected expiry capped at 30d (%v), got %v", base.Add(AbsoluteSessionTTL), activeCap.ExpiresAt())
	}

	reqExpired := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	reqExpired.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	if _, err := s.Authenticate(nil, reqExpired, origin, base.Add(31*24*time.Hour)); err == nil {
		t.Fatal("expected session past 30d absolute expiry to fail")
	}
}

func TestSessionsPersistInPostgresAcrossRestartAndDevices(t *testing.T) {
	dbURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL session persistence tests")
	}
	ctx := context.Background()
	db, err := OpenDatabase(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	secret := "0123456789abcdef0123456789abcdef-pg-secret"
	origin := "http://127.0.0.1:28741"
	now := time.Now().Truncate(time.Second)

	s1 := NewSessionsWithStores(db, nil, secret)
	cookie1, sess1, err := s1.Create(ctx, now, Identity{ID: 9991, Role: "admin"}, Credentials{
		Access:  "secret-access-token-xyz",
		Refresh: "secret-refresh-token-xyz",
	}, SessionMeta{IP: "127.0.0.1", UserAgent: "Chrome/131 Windows", Remember: false})
	if err != nil {
		t.Fatalf("Create 1 failed: %v", err)
	}
	cookie2, sess2, err := s1.Create(ctx, now.Add(time.Second), Identity{ID: 9991, Role: "admin"}, Credentials{
		Access:  "secret-access-token-2",
		Refresh: "secret-refresh-token-2",
	}, SessionMeta{IP: "127.0.0.2", UserAgent: "Safari/18 macOS", Remember: true})
	if err != nil {
		t.Fatalf("Create 2 failed: %v", err)
	}
	defer func() {
		_, _ = db.PanelSession.Delete().Exec(ctx)
	}()

	// Plaintext tokens must never be stored in PostgreSQL.
	row, err := db.PanelSession.Get(ctx, int(sess1.DBID()))
	if err != nil {
		t.Fatalf("load row: %v", err)
	}
	if strings.Contains(row.CredsEnc, "secret-access-token-xyz") || strings.Contains(row.CredsEnc, "secret-refresh-token-xyz") {
		t.Fatal("plaintext credentials leaked into panel_sessions")
	}

	// Simulate full process restart (no Redis needed!).
	s2 := NewSessionsWithStores(db, nil, secret)
	req := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: cookie1})
	loaded1, err := s2.Authenticate(httptest.NewRecorder(), req, origin, now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Authenticate after restart failed: %v", err)
	}
	if loaded1.UserID() != 9991 || loaded1.DBID() != sess1.DBID() {
		t.Fatalf("unexpected loaded session: %+v", loaded1)
	}

	// List devices returns both active sessions.
	devices, err := s2.ListUserSessions(ctx, 9991, loaded1, now.Add(2*time.Hour))
	if err != nil || len(devices) < 2 {
		t.Fatalf("ListUserSessions got len=%d err=%v", len(devices), err)
	}

	// Revoke other sessions keeps sess1 and revokes sess2 even across restart.
	n, err := s2.RevokeOtherUserSessions(ctx, 9991, loaded1, now.Add(2*time.Hour))
	if err != nil || n < 1 {
		t.Fatalf("RevokeOtherUserSessions n=%d err=%v", n, err)
	}
	s3 := NewSessionsWithStores(db, nil, secret)
	req2 := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	req2.AddCookie(&http.Cookie{Name: CookieName, Value: cookie2})
	if _, err := s3.Authenticate(nil, req2, origin, now.Add(3*time.Hour)); err == nil {
		t.Fatalf("expected revoked session %d to stay revoked after restart", sess2.DBID())
	}
}

func TestRefreshUpstreamSingleflightAndKeepRefreshToken(t *testing.T) {
	var refreshCalls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/refresh" {
			refreshCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"fresh-access"}}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer up.Close()

	s := NewSessions()
	_, sess, err := s.Create(context.Background(), time.Now(), Identity{ID: 1, Role: "user"}, Credentials{
		Access:  "stale-access",
		Refresh: "keep-refresh",
	}, SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(up.URL)
	creds1, err := s.RefreshUpstream(context.Background(), c, sess, "stale-access")
	if err != nil || creds1.Access != "fresh-access" || creds1.Refresh != "keep-refresh" {
		t.Fatalf("unexpected refreshed creds: %+v err=%v", creds1, err)
	}
	// Second concurrent caller with same stale access reuses fresh token without hitting upstream again.
	creds2, err := s.RefreshUpstream(context.Background(), c, sess, "stale-access")
	if err != nil || creds2.Access != "fresh-access" || refreshCalls.Load() != 1 {
		t.Fatalf("expected singleflight refresh reuse, calls=%d creds=%+v err=%v", refreshCalls.Load(), creds2, err)
	}
}

func TestChallengesSingleUseAcrossRestartAndEncrypted(t *testing.T) {
	kv := newFakeKV()
	secret := "0123456789abcdef0123456789abcdef-test-secret"
	now := time.Now()

	s1 := NewSessionsWithStores(nil, kv, secret)
	cid, err := s1.Challenge(now, "temp-otp-secret-999")
	if err != nil {
		t.Fatalf("Challenge failed: %v", err)
	}
	for k, e := range kv.data {
		if strings.Contains(e.val, "temp-otp-secret-999") {
			t.Fatalf("plaintext OTP leaked into KV key %s", k)
		}
	}

	s2 := NewSessionsWithStores(nil, kv, secret)
	otp, err := s2.TakeChallenge(cid, now.Add(5*time.Second))
	if err != nil || otp != "temp-otp-secret-999" {
		t.Fatalf("TakeChallenge across restart failed: otp=%q err=%v", otp, err)
	}
	if _, err := s2.TakeChallenge(cid, now.Add(6*time.Second)); err == nil {
		t.Fatal("expected second TakeChallenge to fail")
	}
}
