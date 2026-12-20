package testkit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// ensureIsolatedTestSchema wraps baseURL in a freshly created temporary
// PostgreSQL schema when baseURL does not already carry a search_path query
// parameter. The schema is dropped on test cleanup so concurrent runs never
// share tables or leave residue in the target database's public schema.
func ensureIsolatedTestSchema(t testing.TB, baseURL, prefix string) string {
	t.Helper()
	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse PANEL_TEST_DATABASE_URL: %v", err)
	}
	q := u.Query()
	if strings.TrimSpace(q.Get("search_path")) != "" {
		return baseURL
	}
	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db for temp schema: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatalf("rand temp schema suffix: %v", err)
	}
	schemaName := prefix + "_" + hex.EncodeToString(randBytes[:])
	quotedSchema := pgx.Identifier{schemaName}.Sanitize()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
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
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	return u.String()
}

// setupOperatorFixture initializes a PostgreSQL-backed fixture in an isolated
// temporary schema with seeded preview operators, sites, and roles (matching
// preview_fleet_seed.go, all operators without TOTP). When withGates is true,
// in-process Gate agents are started for all online preview sites so
// site.query/site.mutate execute end to end against the fixture's mock upstream.
func setupOperatorFixture(t testing.TB, withGates bool) *fixture {
	t.Helper()
	baseURL := requireTestDatabaseURL(t, "configure PANEL_TEST_DATABASE_URL for PostgreSQL integration tests")
	scopedURL := ensureIsolatedTestSchema(t, baseURL, "testkit_fx")
	t.Setenv("PANEL_TEST_DATABASE_URL", scopedURL)
	f := setupFixture(t, http.NotFoundHandler())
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
