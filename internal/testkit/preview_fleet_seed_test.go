package testkit

import (
	"context"
	"testing"
	"time"

	"sub2api-panel/ent/operator"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
)

func TestSeedPreviewOperatorsConvergesLegacyTOTP(t *testing.T) {
	scopedURL := pgtest.IsolatedURL(t, "preview_seed")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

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
