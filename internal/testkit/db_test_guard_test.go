package testkit

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRequireTestDatabaseURLHelper(t *testing.T) {
	if os.Getenv("PANEL_TEST_REQUIRE_DB_SUBPROCESS") == "1" {
		_ = requireTestDatabaseURL(t, "missing test db url")
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRequireTestDatabaseURLHelper$")
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "PANEL_TEST_DATABASE_URL=") || strings.HasPrefix(entry, "PANEL_REQUIRE_DB_TESTS=") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "PANEL_TEST_REQUIRE_DB_SUBPROCESS=1", "PANEL_REQUIRE_DB_TESTS=1")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit when PANEL_REQUIRE_DB_TESTS=1 and PANEL_TEST_DATABASE_URL is unset, got output:\n%s", out)
	}
	if !strings.Contains(string(out), "PANEL_REQUIRE_DB_TESTS=1 requires PANEL_TEST_DATABASE_URL") {
		t.Fatalf("unexpected failure output:\n%s", out)
	}
}
