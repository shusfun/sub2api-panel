package testkit

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/platform/pgtest"
)

// setupOperatorFixture initializes a PostgreSQL-backed fixture in an isolated
// temporary schema with seeded preview operators, sites, and roles (matching
// preview_fleet_seed.go, all operators without TOTP). When withGates is true,
// in-process Gate agents are started for all online preview sites so
// site.query/site.mutate execute end to end against the fixture's mock upstream.
func setupOperatorFixture(t testing.TB, withGates bool) *fixture {
	t.Helper()
	scopedURL := pgtest.IsolatedURL(t, "testkit_fx")
	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := seedFleetPreview(ctx, f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seed fleet preview: %v", err)
	}
	if withGates {
		if _, _, err := f.startPreviewGates(t, context.Background()); err != nil {
			t.Fatalf("startPreviewGates: %v", err)
		}
	}
	return f
}

// operatorBrowser logs in a seeded preview operator via /api/session/login
// (no TOTP required for preview accounts) and returns a fixtureBrowser using
// fixtureOrigin with valid cookie and CSRF token.
func operatorBrowser(t *testing.T, app http.Handler, email string) *fixtureBrowser {
	t.Helper()
	b, _, _ := loginPreviewOperator(t, app, fixtureOrigin, email)
	return b
}

// withSiteKey appends site_key=<siteKey> to a relative /api path.
func withSiteKey(path, siteKey string) string {
	if strings.Contains(path, "?") {
		return path + "&site_key=" + url.QueryEscape(siteKey)
	}
	return path + "?site_key=" + url.QueryEscape(siteKey)
}
