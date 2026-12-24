package backend

import (
	"context"
	"database/sql"
)

// Append new schema changes here. Never edit or reorder an entry that has shipped.
var migrations = []string{
	`ALTER TABLE owner ADD COLUMN session_version BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE watchlist ADD COLUMN metadata_checked_at TIMESTAMPTZ`,
	`ALTER TABLE release_reminders ADD COLUMN follow_schedule BOOLEAN NOT NULL DEFAULT false`,
}

func migrate(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	var current int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	for version := current + 1; version <= len(migrations); version++ {
		if _, err := tx.ExecContext(ctx, migrations[version-1]); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
			return err
		}
	}
	return nil
}
