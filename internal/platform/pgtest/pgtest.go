package pgtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	envDatabaseURL = "PANEL_TEST_DATABASE_URL"
	envRequireDB   = "PANEL_REQUIRE_DB_TESTS"
	maxPrefixLen   = 40
)

var validPrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// RequireURL returns PANEL_TEST_DATABASE_URL. When it is unset:
//   - If PANEL_REQUIRE_DB_TESTS=1, the test fails immediately so CI / sign-off
//     runs can never silently skip PostgreSQL integration tests.
//   - Otherwise the test is skipped with reason.
func RequireURL(t testing.TB, reason string) string {
	t.Helper()
	databaseURL := strings.TrimSpace(os.Getenv(envDatabaseURL))
	if databaseURL != "" {
		return databaseURL
	}
	if strings.TrimSpace(os.Getenv(envRequireDB)) == "1" {
		t.Fatalf("%s=1 requires %s (%s)", envRequireDB, envDatabaseURL, reason)
	}
	t.Skip(reason)
	return ""
}

// IsolatedURL wraps PANEL_TEST_DATABASE_URL in a freshly created temporary
// PostgreSQL schema and registers t.Cleanup to drop it with CASCADE. If the
// URL already carries a search_path query parameter it is returned unchanged.
func IsolatedURL(t testing.TB, prefix string) string {
	t.Helper()
	scopedURL, _ := IsolatedSchema(t, prefix)
	return scopedURL
}

// IsolatedSchema behaves like IsolatedURL and also returns the active schema
// name (either the freshly created temporary schema or the existing
// search_path query value when one was already supplied).
func IsolatedSchema(t testing.TB, prefix string) (scopedURL, schemaName string) {
	t.Helper()
	baseURL := RequireURL(t, "configure PANEL_TEST_DATABASE_URL for PostgreSQL integration tests")
	return isolateSchema(t, baseURL, prefix)
}

func isolateSchema(t testing.TB, baseURL, prefix string) (string, string) {
	t.Helper()
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		t.Fatalf("invalid %s: %v", envDatabaseURL, err)
	}
	q := u.Query()
	if existing := strings.TrimSpace(q.Get("search_path")); existing != "" {
		return baseURL, existing
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || len(prefix) > maxPrefixLen || !validPrefixPattern.MatchString(prefix) {
		t.Fatalf("invalid temp schema prefix %q: must match %s and be <= %d chars", prefix, validPrefixPattern.String(), maxPrefixLen)
	}

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db for temp schema: %v", err)
	}
	adminDB.SetMaxOpenConns(1)
	adminDB.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = adminDB.Close() })

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer pingCancel()
	if err := adminDB.PingContext(pingCtx); err != nil {
		t.Fatalf("ping admin db for temp schema: %v", err)
	}

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatalf("rand temp schema suffix: %v", err)
	}
	schemaName := prefix + "_" + hex.EncodeToString(randBytes[:])
	quotedSchema := pgx.Identifier{schemaName}.Sanitize()

	createCtx, createCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer createCancel()
	if _, err := adminDB.ExecContext(createCtx, "CREATE SCHEMA "+quotedSchema); err != nil {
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
	return u.String(), schemaName
}
