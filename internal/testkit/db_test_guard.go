package testkit

import (
	"os"
	"strings"
	"testing"
)

// requireTestDatabaseURL returns PANEL_TEST_DATABASE_URL. When it is unset:
//   - If PANEL_REQUIRE_DB_TESTS=1, the test fails immediately so CI / sign-off
//     runs can never silently skip PostgreSQL integration tests.
//   - Otherwise the test is skipped with reason.
func requireTestDatabaseURL(t testing.TB, reason string) string {
	t.Helper()
	databaseURL := strings.TrimSpace(os.Getenv("PANEL_TEST_DATABASE_URL"))
	if databaseURL != "" {
		return databaseURL
	}
	if strings.TrimSpace(os.Getenv("PANEL_REQUIRE_DB_TESTS")) == "1" {
		t.Fatalf("PANEL_REQUIRE_DB_TESTS=1 requires PANEL_TEST_DATABASE_URL (%s)", reason)
	}
	t.Skip(reason)
	return ""
}
