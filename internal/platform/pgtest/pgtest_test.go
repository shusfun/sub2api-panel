package pgtest

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRequireURLFailsWhenRequiredAndUnset(t *testing.T) {
	if os.Getenv("PANEL_TEST_REQUIRE_DB_SUBPROCESS") == "1" {
		_ = RequireURL(t, "missing test db url")
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRequireURLFailsWhenRequiredAndUnset$")
	cmd.Env = append(cleanDBEnv(), "PANEL_TEST_REQUIRE_DB_SUBPROCESS=1", envRequireDB+"=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit when %s=1 and %s is unset, got output:\n%s", envRequireDB, envDatabaseURL, out)
	}
	if !strings.Contains(string(out), "PANEL_REQUIRE_DB_TESTS=1 requires PANEL_TEST_DATABASE_URL") {
		t.Fatalf("unexpected failure output:\n%s", out)
	}
}

func TestRequireURLSkipsWhenOptionalAndUnset(t *testing.T) {
	if os.Getenv("PANEL_TEST_SKIP_DB_SUBPROCESS") == "1" {
		_ = RequireURL(t, "optional skip reason")
		return
	}
	cmd := exec.Command(os.Args[0], "-test.v", "-test.run=^TestRequireURLSkipsWhenOptionalAndUnset$")
	cmd.Env = append(cleanDBEnv(), "PANEL_TEST_SKIP_DB_SUBPROCESS=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("expected exit 0 skip when %s and %s are unset, got err=%v output:\n%s", envRequireDB, envDatabaseURL, err, out)
	}
	if !strings.Contains(string(out), "--- SKIP: TestRequireURLSkipsWhenOptionalAndUnset") {
		t.Fatalf("expected skip output, got:\n%s", out)
	}
}

func TestIsolatedSchemaPreservesExistingSearchPath(t *testing.T) {
	const raw = "postgres://panel:secret@127.0.0.1:5432/testdb?sslmode=disable&search_path=custom_schema"
	t.Setenv(envDatabaseURL, raw)

	gotURL, gotSchema := IsolatedSchema(t, "ignored_prefix")
	if gotURL != raw {
		t.Fatalf("expected URL unchanged when search_path already set: got %q want %q", gotURL, raw)
	}
	if gotSchema != "custom_schema" {
		t.Fatalf("expected schema custom_schema, got %q", gotSchema)
	}
	if got := IsolatedURL(t, "ignored_prefix"); got != raw {
		t.Fatalf("IsolatedURL expected %q, got %q", raw, got)
	}
}

func TestIsolatedURLRejectsInvalidInput(t *testing.T) {
	if mode := os.Getenv("PANEL_TEST_INVALID_ISO_MODE"); mode != "" {
		switch mode {
		case "empty_prefix":
			_, _ = isolateSchema(t, "postgres://u:p@127.0.0.1:5432/db?sslmode=disable", "")
		case "bad_prefix":
			_, _ = isolateSchema(t, "postgres://u:p@127.0.0.1:5432/db?sslmode=disable", "Bad-Prefix")
		case "long_prefix":
			_, _ = isolateSchema(t, "postgres://u:p@127.0.0.1:5432/db?sslmode=disable", strings.Repeat("a", maxPrefixLen+1))
		case "bad_scheme":
			_, _ = isolateSchema(t, "mysql://u:p@127.0.0.1:3306/db", "valid_prefix")
		case "empty_host":
			_, _ = isolateSchema(t, "postgres:///db", "valid_prefix")
		case "bad_url":
			_, _ = isolateSchema(t, "://broken", "valid_prefix")
		}
		return
	}
	for _, mode := range []string{"empty_prefix", "bad_prefix", "long_prefix", "bad_scheme", "empty_host", "bad_url"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestIsolatedURLRejectsInvalidInput$")
			cmd.Env = append(cleanDBEnv(), "PANEL_TEST_INVALID_ISO_MODE="+mode)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("expected mode %s to fail loudly, got output:\n%s", mode, out)
			}
		})
	}
}

func TestIsolatedURLCreatesAndDropsSchema(t *testing.T) {
	baseURL := RequireURL(t, "configure PANEL_TEST_DATABASE_URL for pgtest cleanup verification")

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	var createdSchema string
	t.Run("scoped", func(st *testing.T) {
		scopedURL, schemaName := IsolatedSchema(st, "pgtest_cleanup")
		createdSchema = schemaName
		if !strings.Contains(scopedURL, "search_path="+schemaName) {
			st.Fatalf("expected search_path=%s in %q", schemaName, scopedURL)
		}
		if !schemaExists(st, adminDB, schemaName) {
			st.Fatalf("expected temp schema %s to exist during subtest", schemaName)
		}
	})

	if createdSchema == "" {
		t.Fatal("subtest did not record created schema name")
	}
	if schemaExists(t, adminDB, createdSchema) {
		t.Fatalf("temp schema %s leaked in pg_namespace after cleanup", createdSchema)
	}

	var count int
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := adminDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_namespace WHERE nspname LIKE 'pgtest_cleanup_%'`).Scan(&count); err != nil {
		t.Fatalf("query pg_namespace for pgtest_cleanup_ residue: %v", err)
	}
	if count != 0 {
		t.Fatalf("found %d leaked pgtest_cleanup_* schemas in pg_namespace", count)
	}
}

func schemaExists(t testing.TB, db *sql.DB, name string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, name).Scan(&exists); err != nil {
		t.Fatalf("check pg_namespace for %s: %v", name, err)
	}
	return exists
}

func cleanDBEnv() []string {
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, envDatabaseURL+"=") || strings.HasPrefix(entry, envRequireDB+"=") {
			continue
		}
		env = append(env, entry)
	}
	return env
}
