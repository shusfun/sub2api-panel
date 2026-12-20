package platform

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
)

func TestMigrateDatabaseUpgradesLegacySchema(t *testing.T) {
	baseURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL migration upgrade tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := adminDB.PingContext(ctx); err != nil {
		t.Fatalf("ping admin db: %v", err)
	}

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	schemaName := "mig_upgrade_" + hex.EncodeToString(randBytes[:])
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

	scopedURL, err := withSearchPath(baseURL, schemaName)
	if err != nil {
		t.Fatalf("build scoped url: %v", err)
	}

	legacyDB, err := openSQLDB(ctx, scopedURL)
	if err != nil {
		t.Fatalf("open scoped db: %v", err)
	}
	seedLegacyTables(t, ctx, legacyDB)
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	// First migration: truncate legacy panel_sessions, drop legacy columns/indexes,
	// add operator_id NOT NULL, and drop legacy unique constraint/index on patrol_policies.group_id.
	if err := MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("MigrateDatabase failed: %v", err)
	}

	verifyDB, err := openSQLDB(ctx, scopedURL)
	if err != nil {
		t.Fatalf("open verify db: %v", err)
	}
	defer verifyDB.Close()

	// Verify panel_sessions columns.
	for _, removed := range []string{"user_id", "creds_enc"} {
		if columnExists(t, ctx, verifyDB, schemaName, "panel_sessions", removed) {
			t.Fatalf("legacy column panel_sessions.%s should be dropped", removed)
		}
	}
	if !columnNotNull(t, ctx, verifyDB, schemaName, "panel_sessions", "operator_id") {
		t.Fatal("expected panel_sessions.operator_id to exist and be NOT NULL")
	}

	// Verify panel_sessions indexes.
	if indexExists(t, ctx, verifyDB, schemaName, "panel_sessions", "panelsession_user_id_revoked_at_expires_at") {
		t.Fatal("legacy index panelsession_user_id_revoked_at_expires_at should be dropped")
	}
	if !indexExists(t, ctx, verifyDB, schemaName, "panel_sessions", "panelsession_operator_id_revoked_at_expires_at") {
		t.Fatal("expected index panelsession_operator_id_revoked_at_expires_at to exist")
	}

	// Verify legacy panel_sessions rows were cleared.
	var sessionCount int
	if err := verifyDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM panel_sessions").Scan(&sessionCount); err != nil {
		t.Fatalf("count panel_sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("expected legacy panel_sessions to be emptied, got %d rows", sessionCount)
	}

	// Verify no unique index remains solely on patrol_policies(group_id).
	var uniqueGroupIdxCount int
	if err := verifyDB.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM pg_index ix
		JOIN pg_class tbl ON tbl.oid = ix.indrelid
		JOIN pg_namespace ns ON ns.oid = tbl.relnamespace
		JOIN pg_attribute att ON att.attrelid = tbl.oid AND att.attnum = ANY(ix.indkey)
		WHERE ns.nspname = $1
		  AND tbl.relname = 'patrol_policies'
		  AND ix.indisunique = true
		  AND ix.indnatts = 1
		  AND att.attname = 'group_id'`, schemaName).Scan(&uniqueGroupIdxCount); err != nil {
		t.Fatalf("check patrol_policies unique index: %v", err)
	}
	if uniqueGroupIdxCount != 0 {
		t.Fatalf("expected no unique index solely on patrol_policies.group_id, got %d", uniqueGroupIdxCount)
	}

	// Verify Ent writes work for both panel_sessions and multiple patrol_policies with the same group_id.
	client, err := OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatalf("open ent client: %v", err)
	}
	defer client.Close()

	now := time.Now().Unix()
	if _, err := client.PanelSession.Create().
		SetTokenHash("tok-new-session-hash").
		SetOperatorID(7).
		SetCsrfToken("csrf-token").
		SetTTLSeconds(3600).
		SetCreatedAt(now).
		SetLastSeenAt(now).
		SetExpiresAt(now + 3600).
		SetAbsoluteExpiresAt(now + 7200).
		Save(ctx); err != nil {
		t.Fatalf("create new panel session: %v", err)
	}

	for i := 0; i < 2; i++ {
		if _, err := client.PatrolPolicy.Create().
			SetGroupID(42).
			SetName("policy-" + string(rune('a'+i))).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			t.Fatalf("create patrol policy %d with duplicate group_id=42: %v", i+1, err)
		}
	}

	// Second migration must be idempotent and must NOT wipe new-schema sessions.
	if err := MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("second MigrateDatabase failed: %v", err)
	}
	afterCount, err := client.PanelSession.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count sessions after second migrate: %v", err)
	}
	if afterCount != 1 {
		t.Fatalf("expected new session to survive idempotent migrate, got %d", afterCount)
	}
}

func seedLegacyTables(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`CREATE TABLE panel_sessions (
			id bigint GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			token_hash character varying NOT NULL UNIQUE,
			user_id bigint NOT NULL,
			csrf_token character varying NOT NULL,
			creds_enc character varying NOT NULL,
			device_label character varying NOT NULL DEFAULT 'Browser',
			ip character varying NOT NULL DEFAULT '',
			user_agent character varying NOT NULL DEFAULT '',
			remember boolean NOT NULL DEFAULT false,
			ttl_seconds bigint NOT NULL,
			created_at bigint NOT NULL,
			last_seen_at bigint NOT NULL,
			expires_at bigint NOT NULL,
			absolute_expires_at bigint NOT NULL,
			revoked_at bigint NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX panelsession_user_id_revoked_at_expires_at ON panel_sessions (user_id, revoked_at, expires_at)`,
		`CREATE INDEX panelsession_expires_at ON panel_sessions (expires_at)`,
		`INSERT INTO panel_sessions (token_hash, user_id, csrf_token, creds_enc, ttl_seconds, created_at, last_seen_at, expires_at, absolute_expires_at)
		 VALUES ('legacy-token-hash', 1001, 'legacy-csrf', 'legacy-creds', 3600, 1700000000, 1700000000, 1700003600, 1700007200)`,
		`CREATE TABLE patrol_policies (
			id bigint GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			group_id bigint NOT NULL UNIQUE,
			group_name character varying NOT NULL DEFAULT '',
			platform character varying NOT NULL DEFAULT '',
			rate_multiplier double precision NOT NULL DEFAULT 1,
			enabled boolean NOT NULL DEFAULT true,
			public_visible boolean NOT NULL DEFAULT true,
			engine character varying NOT NULL DEFAULT 'lmfpd',
			template_id bigint NULL,
			model character varying NOT NULL DEFAULT '',
			protocol character varying NOT NULL DEFAULT 'responses',
			effort character varying NOT NULL DEFAULT '',
			inspector_preset character varying NOT NULL DEFAULT 'fast',
			patrol_api_key character varying NOT NULL DEFAULT '',
			window_minutes bigint NOT NULL DEFAULT 15,
			min_active_users bigint NOT NULL DEFAULT 3,
			min_window_requests bigint NOT NULL DEFAULT 15,
			peak_active_users bigint NOT NULL DEFAULT 15,
			interval_minutes bigint NOT NULL DEFAULT 30,
			peak_interval_minutes bigint NOT NULL DEFAULT 15,
			recheck_minutes bigint NOT NULL DEFAULT 5,
			daily_token_limit bigint NOT NULL DEFAULT 300000,
			daily_budget_cents bigint NOT NULL DEFAULT 200,
			next_check_at bigint NOT NULL DEFAULT 0,
			updated_at bigint NOT NULL
		)`,
		`CREATE INDEX patrolpolicy_enabled_next_check_at ON patrol_policies (enabled, next_check_at)`,
		`CREATE INDEX patrolpolicy_public_visible ON patrol_policies (public_visible)`,
		`INSERT INTO patrol_policies (group_id, updated_at) VALUES (99, 1700000000)`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed legacy schema failed on %q: %v", stmt, err)
		}
	}
}

func withSearchPath(raw, schemaName string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func columnExists(t *testing.T, ctx context.Context, db *sql.DB, schemaName, tableName, colName string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = $1 AND table_name = $2 AND column_name = $3
		)`, schemaName, tableName, colName).Scan(&exists); err != nil {
		t.Fatalf("check column %s.%s: %v", tableName, colName, err)
	}
	return exists
}

func columnNotNull(t *testing.T, ctx context.Context, db *sql.DB, schemaName, tableName, colName string) bool {
	t.Helper()
	var nullable string
	if err := db.QueryRowContext(ctx, `
		SELECT is_nullable
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2 AND column_name = $3`,
		schemaName, tableName, colName).Scan(&nullable); err != nil {
		t.Fatalf("check column nullability %s.%s: %v", tableName, colName, err)
	}
	return nullable == "NO"
}

func indexExists(t *testing.T, ctx context.Context, db *sql.DB, schemaName, tableName, indexName string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_indexes
			WHERE schemaname = $1 AND tablename = $2 AND indexname = $3
		)`, schemaName, tableName, indexName).Scan(&exists); err != nil {
		t.Fatalf("check index %s on %s: %v", indexName, tableName, err)
	}
	return exists
}
