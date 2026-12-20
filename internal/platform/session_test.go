package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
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
	cookieID, sess, err := s.Create(context.Background(), base, 7, SessionMeta{
		IP:        "127.0.0.1",
		UserAgent: "Mozilla/5.0 Chrome/131.0 Windows",
		Remember:  true,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if sess.OperatorID() != 7 || !sess.Remember() || !sess.ExpiresAt().Equal(base.Add(RememberSessionTTL)) || !sess.AbsExpiresAt().Equal(base.Add(AbsoluteSessionTTL)) {
		t.Fatalf("unexpected initial expiry: op=%d remember=%v exp=%v abs=%v", sess.OperatorID(), sess.Remember(), sess.ExpiresAt(), sess.AbsExpiresAt())
	}

	// Default (remember=false) uses 7d sliding TTL.
	_, shortSess, err := s.Create(context.Background(), base, 8, SessionMeta{Remember: false})
	if err != nil {
		t.Fatalf("Create short session failed: %v", err)
	}
	if !shortSess.ExpiresAt().Equal(base.Add(DefaultSessionTTL)) || !shortSess.AbsExpiresAt().Equal(base.Add(AbsoluteSessionTTL)) {
		t.Fatalf("expected 7d/30d for non-remember session, got exp=%v abs=%v", shortSess.ExpiresAt(), shortSess.AbsExpiresAt())
	}

	// Within 45 minutes -> still valid, no cookie spam (< 1h).
	reqIdle := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	reqIdle.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	recIdle := httptest.NewRecorder()
	if _, err := s.Authenticate(recIdle, reqIdle, origin, base.Add(45*time.Minute)); err != nil {
		t.Fatalf("expected session to survive 45m idle: %v", err)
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
	reqBadCSRF := httptest.NewRequest(http.MethodPost, origin+"/api/sites", nil)
	reqBadCSRF.Header.Set("Origin", origin)
	reqBadCSRF.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	if _, err := s.Authenticate(nil, reqBadCSRF, origin, day5.Add(time.Minute)); err == nil {
		t.Fatal("expected missing CSRF token to fail")
	}
	reqBadOrigin := httptest.NewRequest(http.MethodPost, origin+"/api/sites", nil)
	reqBadOrigin.Header.Set("Origin", "https://evil.example.test")
	reqBadOrigin.Header.Set("X-CSRF-Token", active.CSRFToken())
	reqBadOrigin.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	if _, err := s.Authenticate(nil, reqBadOrigin, origin, day5.Add(time.Minute)); err == nil {
		t.Fatal("expected wrong Origin to fail")
	}
	reqGoodCSRF := httptest.NewRequest(http.MethodPost, origin+"/api/sites", nil)
	reqGoodCSRF.Header.Set("Origin", origin)
	reqGoodCSRF.Header.Set("X-CSRF-Token", active.CSRFToken())
	reqGoodCSRF.AddCookie(&http.Cookie{Name: CookieName, Value: cookieID})
	if _, err := s.Authenticate(nil, reqGoodCSRF, origin, day5.Add(time.Minute)); err != nil {
		t.Fatalf("expected valid CSRF to pass: %v", err)
	}

	// Slide near day 18 -> capped at 30d absolute expiry; day 31 -> rejected.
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

func TestSessionCacheBoundedEviction(t *testing.T) {
	s := NewSessions()
	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

	s.mu.Lock()
	for i := 0; i < maxActiveSessions+25; i++ {
		var hash [32]byte
		copy(hash[:], fmt.Sprintf("%032d", i))
		s.cacheInsertLocked(&Session{
			hash:         hash,
			operatorID:   int64(i + 1),
			last:         base.Add(time.Duration(i) * time.Second),
			expiresAt:    base.Add(24 * time.Hour),
			absExpiresAt: base.Add(30 * 24 * time.Hour),
		}, base)
	}
	got := len(s.active)
	s.mu.Unlock()

	if got != maxActiveSessions {
		t.Fatalf("expected cache bounded to %d, got %d", maxActiveSessions, got)
	}
}

func TestClientIPTrustedProxies(t *testing.T) {
	trusted, err := ParseTrustedProxies("10.0.0.0/8, 127.0.0.1, ::1")
	if err != nil {
		t.Fatalf("ParseTrustedProxies failed: %v", err)
	}
	if _, err := ParseTrustedProxies("not-a-cidr/999"); err == nil {
		t.Fatal("expected invalid CIDR to fail")
	}

	cases := []struct {
		name    string
		remote  string
		xff     string
		xri     string
		trusted bool
		want    string
	}{
		{
			name:    "untrusted peer ignores spoofed XFF and XRI",
			remote:  "203.0.113.50:44321",
			xff:     "1.2.3.4, 5.6.7.8",
			xri:     "9.9.9.9",
			trusted: true,
			want:    "203.0.113.50",
		},
		{
			name:    "empty trusted list always returns peer",
			remote:  "127.0.0.1:8080",
			xff:     "1.2.3.4",
			xri:     "5.6.7.8",
			trusted: false,
			want:    "127.0.0.1",
		},
		{
			name:    "trusted single proxy returns rightmost untrusted XFF",
			remote:  "10.1.2.3:9000",
			xff:     "1.1.1.1, 198.51.100.20",
			trusted: true,
			want:    "198.51.100.20",
		},
		{
			name:    "trusted multi-hop skips trusted internal hops",
			remote:  "10.0.0.1:8080",
			xff:     "1.1.1.1, 198.51.100.7, 10.2.3.4, 127.0.0.1",
			trusted: true,
			want:    "198.51.100.7",
		},
		{
			name:    "trusted proxy falls back to valid X-Real-IP",
			remote:  "127.0.0.1:1234",
			xri:     "192.0.2.42",
			trusted: true,
			want:    "192.0.2.42",
		},
		{
			name:    "trusted proxy ignores invalid X-Real-IP and returns peer",
			remote:  "127.0.0.1:1234",
			xri:     "spoofed",
			trusted: true,
			want:    "127.0.0.1",
		},
		{
			name:    "IPv6 trusted loopback reads XFF",
			remote:  "[::1]:54321",
			xff:     "2001:db8::9",
			trusted: true,
			want:    "2001:db8::9",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://panel.example.test/api/session", nil)
			req.RemoteAddr = tc.remote
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.xri != "" {
				req.Header.Set("X-Real-IP", tc.xri)
			}
			var list = trusted
			if !tc.trusted {
				list = nil
			}
			if got := ClientIP(req, list); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSessionsPersistInPostgresAcrossRestartAndDevices(t *testing.T) {
	baseURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL session persistence tests")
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
		t.Fatalf("rand: %v", err)
	}
	schemaName := "sess_test_" + hex.EncodeToString(randBytes[:])
	quotedSchema := pgx.Identifier{schemaName}.Sanitize()

	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create temp schema %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if _, err := adminDB.ExecContext(cleanCtx, "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("drop temp schema %s: %v", schemaName, err)
		}
	})

	scopedURL, err := withSearchPath(baseURL, schemaName)
	if err != nil {
		t.Fatalf("build scoped url: %v", err)
	}

	db, err := OpenDatabase(ctx, scopedURL)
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
	cookie1, sess1, err := s1.Create(ctx, now, 9991, SessionMeta{IP: "127.0.0.1", UserAgent: "Chrome/131 Windows", Remember: false})
	if err != nil {
		t.Fatalf("Create 1 failed: %v", err)
	}
	cookie2, sess2, err := s1.Create(ctx, now.Add(time.Second), 9991, SessionMeta{IP: "127.0.0.2", UserAgent: "Safari/18 macOS", Remember: true})
	if err != nil {
		t.Fatalf("Create 2 failed: %v", err)
	}

	s2 := NewSessionsWithStores(db, nil, secret)
	req := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: cookie1})
	loaded1, err := s2.Authenticate(httptest.NewRecorder(), req, origin, now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Authenticate after restart failed: %v", err)
	}
	if loaded1.OperatorID() != 9991 || loaded1.DBID() != sess1.DBID() {
		t.Fatalf("unexpected loaded session: op=%d id=%d", loaded1.OperatorID(), loaded1.DBID())
	}

	devices, err := s2.ListOperatorSessions(ctx, 9991, loaded1, now.Add(2*time.Hour))
	if err != nil || len(devices) < 2 {
		t.Fatalf("ListOperatorSessions got len=%d err=%v", len(devices), err)
	}

	n, err := s2.RevokeOtherOperatorSessions(ctx, 9991, loaded1, now.Add(2*time.Hour))
	if err != nil || n < 1 {
		t.Fatalf("RevokeOtherOperatorSessions n=%d err=%v", n, err)
	}
	s3 := NewSessionsWithStores(db, nil, secret)
	req2 := httptest.NewRequest(http.MethodGet, origin+"/api/session", nil)
	req2.AddCookie(&http.Cookie{Name: CookieName, Value: cookie2})
	if _, err := s3.Authenticate(nil, req2, origin, now.Add(3*time.Hour)); err == nil {
		t.Fatalf("expected revoked session %d to stay revoked after restart", sess2.DBID())
	}
}

func TestChallengesSingleUseAcrossRestartAndEncrypted(t *testing.T) {
	kv := newFakeKV()
	secret := "0123456789abcdef0123456789abcdef-test-secret"
	now := time.Now()

	s1 := NewSessionsWithStores(nil, kv, secret)
	cid, err := s1.Challenge(now, ChallengePayload{OperatorID: 42, Remember: true})
	if err != nil {
		t.Fatalf("Challenge failed: %v", err)
	}
	for k, e := range kv.data {
		if strings.Contains(e.val, `"op_id":42`) {
			t.Fatalf("plaintext challenge leaked into KV key %s", k)
		}
	}

	s2 := NewSessionsWithStores(nil, kv, secret)
	payload, err := s2.TakeChallenge(cid, now.Add(5*time.Second))
	if err != nil || payload.OperatorID != 42 || !payload.Remember {
		t.Fatalf("TakeChallenge across restart failed: payload=%+v err=%v", payload, err)
	}
	if _, err := s2.TakeChallenge(cid, now.Add(6*time.Second)); err == nil {
		t.Fatal("expected second TakeChallenge to fail")
	}
}
