package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/platform"
)

type fixtureBrowser struct {
	t      *testing.T
	app    http.Handler
	cookie *http.Cookie
	csrf   string
}

func browserLogin(t *testing.T, app http.Handler, name string) *fixtureBrowser {
	t.Helper()
	b := &fixtureBrowser{t: t, app: app}
	result := b.request("POST", "/session/login", fmt.Sprintf(`{"email":%q,"password":%q}`, name+"@example.test", fixturePassword))
	checkResponse(t, result, 200)
	if name == "admin" {
		pending := object(t, result.Body.Bytes())["pending"]
		result = b.request("POST", "/session/verify", fmt.Sprintf(`{"pending":%q,"otp":"123456"}`, pending))
		checkResponse(t, result, 200)
	}
	cookies := result.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one cookie, got %d", len(cookies))
	}
	b.cookie = cookies[0]
	wantMaxAge := int(platform.DefaultSessionTTL.Seconds())
	if b.cookie.Name != platform.CookieName || b.cookie.Domain != "" || b.cookie.Path != "/" || !b.cookie.HttpOnly || !b.cookie.Secure ||
		b.cookie.SameSite != http.SameSiteLaxMode || b.cookie.MaxAge != wantMaxAge {
		t.Fatalf("unexpected cookie policy: %+v", b.cookie)
	}
	self := b.expect("GET", "/session", "", 200)
	b.csrf, _ = self["csrf"].(string)
	if b.csrf == "" || self["admin"] != (name == "admin") || self["expires_at"] == "" {
		t.Fatalf("unexpected session fields: %v", self)
	}
	return b
}

func (b *fixtureBrowser) signRequest(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, fixtureOrigin+"/api"+path, strings.NewReader(body))
	if method != "GET" && method != "HEAD" {
		r.Header.Set("Origin", fixtureOrigin)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if b.cookie != nil {
		r.AddCookie(b.cookie)
	}
	if b.csrf != "" {
		r.Header.Set("X-CSRF-Token", b.csrf)
	}
	return r
}

func (b *fixtureBrowser) send(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	b.app.ServeHTTP(w, r)
	return w
}

func (b *fixtureBrowser) request(method, path, body string) *httptest.ResponseRecorder {
	return b.send(b.signRequest(method, path, body))
}

func (b *fixtureBrowser) expect(method, path, body string, status int) map[string]any {
	b.t.Helper()
	res := b.request(method, path, body)
	checkResponse(b.t, res, status)
	return object(b.t, res.Body.Bytes())
}

func checkResponse(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status || !platform.TraceHex.MatchString(w.Header().Get("X-Request-ID")) {
		t.Fatalf("status %d, want %d, body %s", w.Code, status, w.Body.String())
	}
	if strings.Contains(w.Body.String(), fixtureLeak) && !strings.Contains(w.Body.String(), `{"key":"`+fixtureLeak+`abcd"}`) {
		t.Fatal("unexpected upstream field reached the client")
	}
	if w.Code >= 400 {
		prob := object(t, w.Body.Bytes())
		if len(prob) != 3 || prob["hint"] == nil || prob["code"] == nil || prob["request_id"] != w.Header().Get("X-Request-ID") {
			t.Fatal("invalid error projection")
		}
	}
}

func object(t *testing.T, value []byte) map[string]any {
	t.Helper()
	var data map[string]any
	if json.Unmarshal(value, &data) != nil || data == nil {
		t.Fatalf("invalid JSON: %s", value)
	}
	return data
}

func operation(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func issueBody(n int, kind string, cents int) string {
	return fmt.Sprintf(`{"operation_id":%q,"kind":%q,"amount_cents":%d}`, operation(n), kind, cents)
}
