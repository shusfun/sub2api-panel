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
	return client.Schema.Create(ctx,
		migrate.WithDropColumn(true),
		migrate.WithDropIndex(true),
	)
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
