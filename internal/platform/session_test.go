package platform

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

func signTestRequest(t *testing.T, priv *ecdsa.PrivateKey, method, origin, path, cookieVal, csrf, nonce string, now time.Time) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, origin+path, bytes.NewReader(nil))
	req.AddCookie(&http.Cookie{Name: CookieName, Value: cookieVal})
	if method != "GET" {
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", csrf)
	}
	sum := sha256.Sum256(nil)
	digest := "sha-256=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
	params := fmt.Sprintf(`("@method" "@target-uri" "content-digest");created=%d;nonce="%s"`, now.Unix(), nonce)
	base := "\"@method\": " + method + "\n\"@target-uri\": " + origin + path +
		"\n\"content-digest\": " + digest + "\n\"@signature-params\": " + params
	hash := sha256.Sum256([]byte(base))
	r, s, err := ecdsa.Sign(rand.Reader, priv, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	req.Header.Set("Content-Digest", digest)
	req.Header.Set("Signature-Input", "panel="+params)
	req.Header.Set("Signature", "panel=:"+base64.StdEncoding.EncodeToString(sig)+":")
	return req
}

func TestSessionsPersistAcrossRestartAndPreventLeakage(t *testing.T) {
	kv := newFakeKV()
	secret := "0123456789abcdef0123456789abcdef-test-secret"
	origin := "http://127.0.0.1:28741"
	now := time.Now()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	s1 := NewSessionsWithStore(kv, secret)
	cookieID, err := s1.Create(now, &priv.PublicKey, Identity{ID: 7, Role: "admin"}, Credentials{
		Access:  "secret-access-token-xyz",
		Refresh: "secret-refresh-token-xyz",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Verify no plaintext credential leakage in KV.
	for k, e := range kv.data {
		if strings.Contains(e.val, "secret-access-token-xyz") || strings.Contains(e.val, "secret-refresh-token-xyz") {
			t.Fatalf("plaintext credentials leaked into KV key %s", k)
		}
	}

	// Simulate process restart: brand new Sessions instance sharing the same KV & secret.
	s2 := NewSessionsWithStore(kv, secret)
	csrf := s2.CSRFFor(cookieID)
	if csrf == "" {
		t.Fatal("expected CSRF token to survive restart")
	}

	nonce1 := "0123456789abcdef0123456789abcdef"
	req1 := signTestRequest(t, priv, "GET", origin, "/api/session", cookieID, csrf, nonce1, now.Add(time.Second))
	active, err := s2.Authenticate(req1, origin, now.Add(time.Second))
	if err != nil {
		t.Fatalf("Authenticate after restart failed: %v", err)
	}
	if active.id != 7 {
		t.Fatalf("expected user id 7, got %d", active.id)
	}

	// Replay the same nonce on a third restarted instance must be rejected.
	s3 := NewSessionsWithStore(kv, secret)
	reqReplay := signTestRequest(t, priv, "GET", origin, "/api/session", cookieID, csrf, nonce1, now.Add(2*time.Second))
	if _, err := s3.Authenticate(reqReplay, origin, now.Add(2*time.Second)); err == nil {
		t.Fatal("expected replayed nonce to fail across restart")
	}

	// Ciphertext swap to another cookie ID must fail AAD verification.
	otherCookie := RandomToken()
	origKey := sessionRedisKey(sha256.Sum256([]byte(cookieID)))
	otherKey := sessionRedisKey(sha256.Sum256([]byte(otherCookie)))
	kv.data[otherKey] = kv.data[origKey]
	if got := s3.CSRFFor(otherCookie); got != "" {
		t.Fatal("expected swapped ciphertext to fail AAD check")
	}

	// Revoke must delete from KV so a restarted instance cannot resurrect it.
	s2.Revoke(active)
	s4 := NewSessionsWithStore(kv, secret)
	nonce2 := "fedcba9876543210fedcba9876543210"
	reqAfterRevoke := signTestRequest(t, priv, "GET", origin, "/api/session", cookieID, csrf, nonce2, now.Add(3*time.Second))
	if _, err := s4.Authenticate(reqAfterRevoke, origin, now.Add(3*time.Second)); err == nil {
		t.Fatal("expected revoked session to stay revoked after restart")
	}
}

func TestChallengesSingleUseAcrossRestartAndEncrypted(t *testing.T) {
	kv := newFakeKV()
	secret := "0123456789abcdef0123456789abcdef-test-secret"
	now := time.Now()

	s1 := NewSessionsWithStore(kv, secret)
	cid, err := s1.Challenge(now, "browser-key-1", "temp-otp-secret-999")
	if err != nil {
		t.Fatalf("Challenge failed: %v", err)
	}
	for k, e := range kv.data {
		if strings.Contains(e.val, "temp-otp-secret-999") {
			t.Fatalf("plaintext OTP leaked into KV key %s", k)
		}
	}

	s2 := NewSessionsWithStore(kv, secret)
	otp, err := s2.TakeChallenge(cid, now.Add(5*time.Second), "browser-key-1", true)
	if err != nil || otp != "temp-otp-secret-999" {
		t.Fatalf("TakeChallenge across restart failed: otp=%q err=%v", otp, err)
	}
	if _, err := s2.TakeChallenge(cid, now.Add(6*time.Second), "browser-key-1", true); err == nil {
		t.Fatal("expected second TakeChallenge to fail")
	}
}
