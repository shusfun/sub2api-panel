package testkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests must never run against the shared PANEL_TEST_DATABASE_URL schema:
// leftover rows from other runs break migrations (e.g. new NOT NULL columns).
func TestFixturesUseIsolatedSchema(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name == "fixture_isolation_test.go" {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "setupFixtureWithKV(") {
			t.Errorf("%s calls setupFixtureWithKV; use pgtest.IsolatedSchema + setupFixtureWithURL", name)
		}
	}
}
