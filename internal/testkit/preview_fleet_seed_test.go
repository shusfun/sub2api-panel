package testkit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"sub2api-panel/ent/operator"
	"sub2api-panel/internal/platform"
)

func TestSeedPreviewOperatorsConvergesLegacyTOTP(t *testing.T) {
	baseURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL preview seed tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	schemaName := "preview_seed_" + hex.EncodeToString(randBytes[:])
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

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse db url: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	scopedURL := u.String()

	if err := platform.MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("migrate temp schema: %v", err)
	}
	db, err := platform.OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatalf("open temp db: %v", err)
	}
	defer db.Close()

	if err := platform.EnsureDefaultRoles(ctx, db, time.Unix(1700000000, 0).UTC()); err != nil {
		t.Fatalf("ensure default roles: %v", err)
	}

	// Pre-seed a legacy preview operator with TOTP enabled and a non-empty secret.
	hash, err := platform.HashPassword(fixturePassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if _, err := db.Operator.Create().
		SetEmail("admin@example.test").
		SetDisplayName("站长").
		SetPasswordHash(hash).
		SetTotpEnabled(true).
		SetTotpSecretEnc("legacy-encrypted-secret").
		SetStatus(operator.StatusActive).
		SetRoleCode(operator.RoleCode(platform.RoleOwner)).
		SetCreatedAt(1700000000).
		SetUpdatedAt(1700000000).
		Save(ctx); err != nil {
		t.Fatalf("seed legacy admin operator: %v", err)
	}

	firstUnix := int64(1700000100)
	if err := seedPreviewOperators(ctx, db, firstUnix); err != nil {
		t.Fatalf("first seedPreviewOperators failed: %v", err)
	}

	admin, err := db.Operator.Query().Where(operator.EmailEQ("admin@example.test")).Only(ctx)
	if err != nil {
		t.Fatalf("reload admin operator: %v", err)
	}
	if admin.TotpEnabled || admin.TotpSecretEnc != "" {
		t.Fatalf("expected legacy admin TOTP to be cleared, got enabled=%v secret=%q", admin.TotpEnabled, admin.TotpSecretEnc)
	}
	if admin.UpdatedAt != firstUnix {
		t.Fatalf("expected updated_at=%d after convergence, got %d", firstUnix, admin.UpdatedAt)
	}

	// Re-running on converged rows must not rewrite them (zero write amplification).
	secondUnix := int64(1700000200)
	if err := seedPreviewOperators(ctx, db, secondUnix); err != nil {
		t.Fatalf("second seedPreviewOperators failed: %v", err)
	}
	adminAfter, err := db.Operator.Query().Where(operator.EmailEQ("admin@example.test")).Only(ctx)
	if err != nil {
		t.Fatalf("reload admin operator after second seed: %v", err)
	}
	if adminAfter.UpdatedAt != firstUnix {
		t.Fatalf("expected converged operator not to be rewritten; updated_at changed from %d to %d", firstUnix, adminAfter.UpdatedAt)
	}
}
