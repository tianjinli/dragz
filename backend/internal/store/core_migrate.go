package store

import (
	"context"
	"database/sql"
	"fmt"

	"dragz-admin/backend/migrations"
)

// schema_migration is the core ledger. Plugin migrations keep their own table.
// The runner creates this one itself so the first file does not have to.
const createSchemaMigrationSQL = `
CREATE TABLE IF NOT EXISTS schema_migration (
  version VARCHAR(128) PRIMARY KEY,
  checksum CHAR(64) NOT NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`

// applyCoreMigrations brings migrations/*.sql up to the files in this binary.
//
// An empty ledger on a database that already has sys_user is a baseline: every
// current file is stamped applied and not executed. Replaying history would
// repeat data deletes (retired dictionaries, feature flags). A database with
// no core tables runs every file. After that, only files missing from the
// ledger run, and an edited applied file refuses to start.
func (r *PluginRepository) applyCoreMigrations(ctx context.Context, conn *sql.Conn) error {
	files, err := migrations.List()
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, createSchemaMigrationSQL); err != nil {
		return fmt.Errorf("create schema_migration: %w", err)
	}

	applied, err := loadSchemaMigrations(ctx, conn)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		var ready bool
		if err := conn.QueryRowContext(ctx, `SELECT to_regclass('public.sys_user') IS NOT NULL`).Scan(&ready); err != nil {
			return fmt.Errorf("detect core schema: %w", err)
		}
		if ready {
			return baselineSchemaMigrations(ctx, conn, files)
		}
	}

	for _, file := range files {
		if sum, ok := applied[file.Version]; ok {
			if sum != file.Checksum {
				return fmt.Errorf("schema migration %s was edited after it was applied (applied %s, current %s)",
					file.Version, shortChecksum(sum), shortChecksum(file.Checksum))
			}
			continue
		}
		// The file has its own BEGIN/COMMIT. Run it as written, then record it.
		// A crash between the two re-runs the file, which is why each file stays
		// idempotent.
		if _, err := conn.ExecContext(ctx, file.SQL); err != nil {
			return fmt.Errorf("apply schema migration %s: %w", file.Version, err)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO schema_migration (version, checksum) VALUES ($1, $2)`,
			file.Version, file.Checksum,
		); err != nil {
			return fmt.Errorf("record schema migration %s: %w", file.Version, err)
		}
	}
	return nil
}

func loadSchemaMigrations(ctx context.Context, conn *sql.Conn) (map[string]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT version, checksum FROM schema_migration`)
	if err != nil {
		return nil, fmt.Errorf("load schema_migration: %w", err)
	}
	defer rows.Close()
	applied := make(map[string]string)
	for rows.Next() {
		var version, checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return nil, err
		}
		applied[version] = checksum
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return applied, nil
}

func baselineSchemaMigrations(ctx context.Context, conn *sql.Conn, files []migrations.File) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, file := range files {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migration (version, checksum) VALUES ($1, $2)`,
			file.Version, file.Checksum,
		); err != nil {
			return fmt.Errorf("baseline schema migration %s: %w", file.Version, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema migration baseline: %w", err)
	}
	return nil
}

func shortChecksum(checksum string) string {
	if len(checksum) <= 12 {
		return checksum
	}
	return checksum[:12]
}
