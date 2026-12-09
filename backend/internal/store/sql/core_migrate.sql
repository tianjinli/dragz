-- name: StmtCreateSchemaMigration
CREATE TABLE IF NOT EXISTS schema_migration (
  version VARCHAR(128) PRIMARY KEY,
  checksum CHAR(64) NOT NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- name: applyCoreMigrationsSelect
SELECT to_regclass('public.sys_user') IS NOT NULL

-- name: applyCoreMigrationsInsertSchemaMigration
INSERT INTO schema_migration (version, checksum) VALUES ($1, $2)

-- name: loadSchemaMigrationsSelectSchemaMigration
SELECT version, checksum FROM schema_migration

-- name: baselineSchemaMigrationsInsertSchemaMigration
INSERT INTO schema_migration (version, checksum) VALUES ($1, $2)

