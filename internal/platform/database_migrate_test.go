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

	"sub2api-panel/ent/gatecommand"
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

	// Verify legacy gate_commands migration converted payload to text NOT NULL,
	// cleared all historical plaintext payloads, added payload_sha256 and expiry index,
	// and expired legacy non-terminal commands.
	var payloadType string
	if err := verifyDB.QueryRowContext(ctx, `
		SELECT data_type FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = 'gate_commands' AND column_name = 'payload'`, schemaName).Scan(&payloadType); err != nil {
		t.Fatalf("check gate_commands.payload type: %v", err)
	}
	if payloadType != "text" || !columnNotNull(t, ctx, verifyDB, schemaName, "gate_commands", "payload") {
		t.Fatalf("expected gate_commands.payload to be text NOT NULL, got %q", payloadType)
	}
	if !columnExists(t, ctx, verifyDB, schemaName, "gate_commands", "payload_sha256") {
		t.Fatal("expected gate_commands.payload_sha256 to exist")
	}
	if !indexExists(t, ctx, verifyDB, schemaName, "gate_commands", "gatecommand_status_expires_at") {
		t.Fatal("expected index gatecommand_status_expires_at to exist")
	}
	var dirtyPayloads int
	if err := verifyDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM gate_commands WHERE payload <> ''").Scan(&dirtyPayloads); err != nil {
		t.Fatalf("count non-empty gate_commands payloads: %v", err)
	}
	if dirtyPayloads != 0 {
		t.Fatalf("expected all legacy gate_commands payloads cleared, got %d", dirtyPayloads)
	}
	var pendingStatus, pendingErrCode string
	if err := verifyDB.QueryRowContext(ctx, "SELECT status, error_code FROM gate_commands WHERE command_id = 'cmd_legacy_pending'").Scan(&pendingStatus, &pendingErrCode); err != nil {
		t.Fatalf("check legacy pending command: %v", err)
	}
	if pendingStatus != "expired" || pendingErrCode != "command_expired" {
		t.Fatalf("expected legacy pending command expired, got status=%q err=%q", pendingStatus, pendingErrCode)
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

	// Second migration must be idempotent and must NOT wipe new-schema sessions or encrypted commands.
	if _, err := client.GateCommand.Create().
		SetCommandID("cmd_new_encrypted").
		SetOpID("op-new-encrypted-0001").
		SetDeviceID("dev-1").
		SetSiteKey("site-1").
		SetKind("site.query").
		SetPayload("base64ciphertext==").
		SetPayloadSha256("abc123").
		SetKeyID("k1").
		SetSignature("sig").
		SetIssuedAt(now).
		SetExpiresAt(now + 300).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(ctx); err != nil {
		t.Fatalf("create new gate command: %v", err)
	}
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
	survivingCmd, err := client.GateCommand.Query().Where(gatecommand.CommandIDEQ("cmd_new_encrypted")).Only(ctx)
	if err != nil || survivingCmd.Payload != "base64ciphertext==" {
		t.Fatalf("expected encrypted command payload to survive idempotent migrate, got cmd=%+v err=%v", survivingCmd, err)
	}
}

func TestMigrateLegacyGateCommandsTextColumn(t *testing.T) {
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

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	schemaName := "mig_txt_" + hex.EncodeToString(randBytes[:])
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
	if err := MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("initial MigrateDatabase failed: %v", err)
	}

	db, err := openSQLDB(ctx, scopedURL)
	if err != nil {
		t.Fatalf("open scoped db: %v", err)
	}
	defer db.Close()

	// Seed already-text gate_commands containing:
	// 1. legacy plaintext terminal row (payload_sha256='') -> payload cleared, status unchanged
	// 2. legacy plaintext non-terminal row (payload_sha256='', status='pending') -> cleared & expired
	// 3. legacy plaintext non-terminal row (payload_sha256='', status='leased') -> cleared, expired, lease cleared
	// 4. new encrypted row (payload_sha256<>'', payload='enc:v1:...') -> untouched
	// 5. already-clean empty row (payload_sha256='', payload='') -> untouched
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gate_commands (
			command_id, op_id, device_id, site_key, kind, payload, payload_sha256,
			key_id, signature, issued_at, expires_at, status,
			lease_token_hash, lease_until, error_code, created_at, updated_at, completed_at
		) VALUES
		  ('cmd_txt_done',    'op_txt_done_0001',    'dev-1', 'site-1', 'site.mutate', '{"secret":"done"}',     '',            'k1', 's1', 1700000000, 1700000300, 'succeeded', '',         0,          '', 1700000000, 1700000010, 1700000010),
		  ('cmd_txt_pending', 'op_txt_pending_0002', 'dev-1', 'site-1', 'site.mutate', '{"secret":"pending"}',  '',            'k1', 's2', 1700000000, 1700000300, 'pending',   '',         0,          '', 1700000000, 1700000020, 0),
		  ('cmd_txt_leased',  'op_txt_leased_0003',  'dev-1', 'site-1', 'site.mutate', '{"secret":"leased"}',   '',            'k1', 's3', 1700000000, 1700000300, 'leased',    'hash-abc', 1700000200, '', 1700000000, 1700000030, 0),
		  ('cmd_txt_enc',     'op_txt_enc_0004',     'dev-1', 'site-1', 'site.query',  'enc:v1:keep-ciphertext','deadbeef0123','k1', 's4', 1700000000, 1700000300, 'pending',   'hash-enc', 1700000200, '', 1700000000, 1700000040, 0),
		  ('cmd_txt_clean',   'op_txt_clean_0005',   'dev-1', 'site-1', 'site.query',  '',                      '',            'k1', 's5', 1700000000, 1700000300, 'succeeded', '',         0,          '', 1700000000, 1700000050, 1700000050)
	`); err != nil {
		t.Fatalf("seed text gate_commands: %v", err)
	}

	if err := migrateLegacyGateCommands(ctx, db); err != nil {
		t.Fatalf("first migrateLegacyGateCommands (text) failed: %v", err)
	}

	type cmdRow struct {
		payload, sha, status, leaseHash, errCode string
		leaseUntil, completedAt                  int64
		xmin                                     uint32
	}
	load := func(id string) cmdRow {
		var r cmdRow
		if err := db.QueryRowContext(ctx, `
			SELECT payload, payload_sha256, status, lease_token_hash, lease_until, error_code, completed_at, xmin::text::bigint
			FROM gate_commands WHERE command_id = $1`, id).Scan(
			&r.payload, &r.sha, &r.status, &r.leaseHash, &r.leaseUntil, &r.errCode, &r.completedAt, &r.xmin,
		); err != nil {
			t.Fatalf("load %s: %v", id, err)
		}
		return r
	}

	doneRow := load("cmd_txt_done")
	if doneRow.payload != "" || doneRow.status != "succeeded" || doneRow.errCode != "" {
		t.Fatalf("cmd_txt_done unexpected: %+v", doneRow)
	}
	pendRow := load("cmd_txt_pending")
	if pendRow.payload != "" || pendRow.status != "expired" || pendRow.errCode != "command_expired" || pendRow.completedAt != 1700000020 {
		t.Fatalf("cmd_txt_pending unexpected: %+v", pendRow)
	}
	leaseRow := load("cmd_txt_leased")
	if leaseRow.payload != "" || leaseRow.status != "expired" || leaseRow.leaseHash != "" || leaseRow.leaseUntil != 0 || leaseRow.errCode != "command_expired" {
		t.Fatalf("cmd_txt_leased unexpected: %+v", leaseRow)
	}
	encRow := load("cmd_txt_enc")
	if encRow.payload != "enc:v1:keep-ciphertext" || encRow.sha != "deadbeef0123" || encRow.status != "pending" || encRow.leaseHash != "hash-enc" {
		t.Fatalf("cmd_txt_enc should be untouched: %+v", encRow)
	}
	cleanRow := load("cmd_txt_clean")
	if cleanRow.payload != "" || cleanRow.status != "succeeded" {
		t.Fatalf("cmd_txt_clean should be untouched: %+v", cleanRow)
	}

	// Capture xmin for all rows before second execution to prove zero writes.
	ids := []string{"cmd_txt_done", "cmd_txt_pending", "cmd_txt_leased", "cmd_txt_enc", "cmd_txt_clean"}
	beforeXmin := make(map[string]uint32, len(ids))
	for _, id := range ids {
		beforeXmin[id] = load(id).xmin
	}

	if err := migrateLegacyGateCommands(ctx, db); err != nil {
		t.Fatalf("second migrateLegacyGateCommands (text) failed: %v", err)
	}
	for _, id := range ids {
		after := load(id)
		if after.xmin != beforeXmin[id] {
			t.Fatalf("expected zero writes on second run for %s: xmin %d -> %d", id, beforeXmin[id], after.xmin)
		}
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
		`CREATE TABLE gate_commands (
			id bigint GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
			command_id character varying NOT NULL UNIQUE,
			op_id character varying NOT NULL UNIQUE,
			device_id character varying NOT NULL,
			site_key character varying NOT NULL,
			kind character varying NOT NULL,
			version bigint NOT NULL DEFAULT 1,
			payload jsonb NULL,
			key_id character varying NOT NULL,
			signature character varying NOT NULL,
			issued_at bigint NOT NULL,
			expires_at bigint NOT NULL,
			status character varying NOT NULL DEFAULT 'pending',
			attempt bigint NOT NULL DEFAULT 0,
			lease_token_hash character varying NOT NULL DEFAULT '',
			lease_until bigint NOT NULL DEFAULT 0,
			result jsonb NULL,
			error_code character varying NOT NULL DEFAULT '',
			error_message character varying NOT NULL DEFAULT '',
			created_at bigint NOT NULL,
			updated_at bigint NOT NULL,
			completed_at bigint NOT NULL DEFAULT 0
		)`,
		`INSERT INTO gate_commands (command_id, op_id, device_id, site_key, kind, payload, key_id, signature, issued_at, expires_at, status, created_at, updated_at, completed_at)
		 VALUES
		   ('cmd_legacy_done', 'op_legacy_done_001', 'dev-1', 'site-1', 'site.mutate', '{"session_key":"legacy-secret-1","api_key":"sk-legacy-1"}'::jsonb, 'k1', 'sig1', 1700000000, 1700000300, 'succeeded', 1700000000, 1700000010, 1700000010),
		   ('cmd_legacy_pending', 'op_legacy_pending_002', 'dev-1', 'site-1', 'site.mutate', '{"api_key":"sk-legacy-pending-2"}'::jsonb, 'k1', 'sig2', 1700000000, 1700000300, 'pending', 1700000000, 1700000000, 0)`,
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
