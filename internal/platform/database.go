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

// migrateLegacyGateCommands clears plaintext payloads from legacy gate_commands
// rows in bounded cursor batches regardless of column type.
//   - If payload is still json/jsonb, all non-NULL payloads are cleared (non-terminal
//     rows expired) and the column is converted to text NOT NULL DEFAULT ''.
//   - If payload is already text, any row with payload_sha256 = '' and non-empty
//     payload is cleared (non-terminal rows expired). Rows with payload_sha256 <> ''
//     are encrypted commands and remain untouched. Re-running on a clean table performs
//     zero row updates.
func migrateLegacyGateCommands(ctx context.Context, db *sql.DB) error {
	var schemaName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&schemaName); err != nil {
		return err
	}
	if !schemaName.Valid || schemaName.String == "" {
		return nil
	}
	var dataType string
	err := db.QueryRowContext(ctx, `
		SELECT data_type
		FROM information_schema.columns
		WHERE table_schema = $1
		  AND table_name = 'gate_commands'
		  AND column_name = 'payload'`, schemaName.String).Scan(&dataType)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}

	table := pgx.Identifier{schemaName.String, "gate_commands"}.Sanitize()
	if dataType == "json" || dataType == "jsonb" {
		if err := clearLegacyGateCommandPayloads(ctx, db, table, `payload IS NOT NULL`, `NULL`); err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, `
			ALTER TABLE `+table+`
			ALTER COLUMN "payload" TYPE text USING '',
			ALTER COLUMN "payload" SET DEFAULT '',
			ALTER COLUMN "payload" SET NOT NULL`)
		return err
	}

	var hasSHA bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = $1
			  AND table_name = 'gate_commands'
			  AND column_name = 'payload_sha256'
		)`, schemaName.String).Scan(&hasSHA); err != nil {
		return err
	}
	if !hasSHA {
		return nil
	}
	return clearLegacyGateCommandPayloads(ctx, db, table, `payload_sha256 = '' AND payload IS NOT NULL AND payload <> ''`, `''`)
}

func clearLegacyGateCommandPayloads(ctx context.Context, db *sql.DB, table, predicate, emptyPayloadExpr string) error {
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
				WHERE id > $1 AND `+predicate+`
				ORDER BY id ASC
				LIMIT $2
			),
			upd AS (
				UPDATE `+table+` t
				SET payload = `+emptyPayloadExpr+`,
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
	return nil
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
