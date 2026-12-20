package platform

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"sub2api-panel/ent"
	"sub2api-panel/ent/migrate"
)

func ValidateDatabaseURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" || parsed.Host == "" {
		return fmt.Errorf("invalid PostgreSQL database URL")
	}
	return nil
}

func openSQLDB(ctx context.Context, raw string) (*sql.DB, error) {
	if err := ValidateDatabaseURL(raw); err != nil {
		return nil, err
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func OpenDatabase(ctx context.Context, raw string) (*ent.Client, error) {
	db, err := openSQLDB(ctx, raw)
	if err != nil {
		return nil, err
	}
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db))), nil
}

func MigrateDatabase(ctx context.Context, raw string) error {
	db, err := openSQLDB(ctx, raw)
	if err != nil {
		return err
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	defer client.Close()
	if err := truncateLegacyPanelSessions(ctx, db); err != nil {
		return err
	}
	if err := migrateLegacyGateCommands(ctx, db); err != nil {
		return err
	}
	return client.Schema.Create(ctx,
		migrate.WithDropColumn(true),
		migrate.WithDropIndex(true),
	)
}

// migrateLegacyGateCommands clears plaintext JSON payloads from legacy gate_commands
// tables (where payload was json/jsonb) in bounded cursor batches before converting
// the column to encrypted text storage. Legacy non-terminal rows cannot be re-encrypted
// during `panel migrate` (no app secret) so they are expired and cleared safely.
func migrateLegacyGateCommands(ctx context.Context, db *sql.DB) error {
	var schemaName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&schemaName); err != nil {
		return err
	}
	if !schemaName.Valid || schemaName.String == "" {
		return nil
	}
	var legacy bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = $1
			  AND table_name = 'gate_commands'
			  AND column_name = 'payload'
			  AND data_type IN ('json', 'jsonb')
		)`, schemaName.String).Scan(&legacy)
	if err != nil {
		return err
	}
	if !legacy {
		return nil
	}

	table := pgx.Identifier{schemaName.String, "gate_commands"}.Sanitize()
	const batchSize = 500
	var lastID int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var maxID sql.NullInt64
		var batchCount int64
		err := db.QueryRowContext(ctx, `
			WITH batch AS (
				SELECT id
				FROM `+table+`
				WHERE id > $1 AND payload IS NOT NULL
				ORDER BY id ASC
				LIMIT $2
			),
			upd AS (
				UPDATE `+table+` t
				SET payload = NULL,
				    status = CASE
				        WHEN t.status IN ('pending', 'leased', 'running') THEN 'expired'
				        ELSE t.status
				    END,
				    lease_token_hash = CASE
				        WHEN t.status IN ('pending', 'leased', 'running') THEN ''
				        ELSE t.lease_token_hash
				    END,
				    lease_until = CASE
				        WHEN t.status IN ('pending', 'leased', 'running') THEN 0
				        ELSE t.lease_until
				    END,
				    error_code = CASE
				        WHEN t.status IN ('pending', 'leased', 'running') AND t.error_code = '' THEN 'command_expired'
				        ELSE t.error_code
				    END,
				    completed_at = CASE
				        WHEN t.status IN ('pending', 'leased', 'running') AND t.completed_at = 0 THEN t.updated_at
				        ELSE t.completed_at
				    END
				FROM batch
				WHERE t.id = batch.id
				RETURNING t.id
			)
			SELECT COUNT(*), MAX(id) FROM upd`, lastID, batchSize).Scan(&batchCount, &maxID)
		if err != nil {
			return err
		}
		if batchCount == 0 || !maxID.Valid || maxID.Int64 <= lastID {
			break
		}
		lastID = maxID.Int64
		if batchCount < batchSize {
			break
		}
	}

	_, err = db.ExecContext(ctx, `
		ALTER TABLE `+table+`
		ALTER COLUMN "payload" TYPE text USING '',
		ALTER COLUMN "payload" SET DEFAULT '',
		ALTER COLUMN "payload" SET NOT NULL`)
	return err
}

// truncateLegacyPanelSessions clears disposable login sessions before Atlas adds
// operator_id NOT NULL when upgrading pre-operator schemas (user_id / creds_enc).
func truncateLegacyPanelSessions(ctx context.Context, db *sql.DB) error {
	var schemaName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&schemaName); err != nil {
		return err
	}
	if !schemaName.Valid || schemaName.String == "" {
		return nil
	}
	var legacy bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = $1
			  AND table_name = 'panel_sessions'
			  AND column_name IN ('user_id', 'creds_enc')
		)`, schemaName.String).Scan(&legacy)
	if err != nil {
		return err
	}
	if !legacy {
		return nil
	}
	table := pgx.Identifier{schemaName.String, "panel_sessions"}.Sanitize()
	_, err = db.ExecContext(ctx, `TRUNCATE TABLE `+table)
	return err
}
