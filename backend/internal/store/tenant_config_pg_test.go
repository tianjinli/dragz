package store

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestTenantConfigOverrideMergeAgainstPostgres pins the merged read semantics
// of GetEffectiveConfigValue / the tenant override write path against real RLS.
// It rebuilds the two tables in a probe schema with the same functions, trigger
// and policies the migrations install, so it exercises the SQL contract rather
// than the sqlc wrappers.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database. Also skipped
// for superuser/BYPASSRLS roles, where FORCE RLS is not applied.
func TestTenantConfigOverrideMergeAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping tenant config merge test")
	}

	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var bypasses bool
	if err := db.QueryRowContext(ctx, `
SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypasses); err != nil {
		t.Fatalf("role attributes: %v", err)
	}
	if bypasses {
		t.Skip("current role bypasses row level security; the predicate cannot be observed")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range []string{
		`CREATE SCHEMA IF NOT EXISTS tenant_config_probe`,
		`SET LOCAL search_path TO tenant_config_probe`,
		`CREATE FUNCTION app_current_tenant_id()
RETURNS BIGINT LANGUAGE sql STABLE AS $$
  SELECT CASE
    WHEN current_setting('app.tenant_id', true) IS NULL THEN NULL
    WHEN btrim(current_setting('app.tenant_id', true)) = '' THEN NULL
    ELSE btrim(current_setting('app.tenant_id', true))::BIGINT
  END
$$`,
		`CREATE FUNCTION app_rls_bypass()
RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
  SELECT lower(COALESCE(current_setting('app.rls_bypass', true), '')) IN ('on', 'true', '1')
$$`,
		`CREATE FUNCTION app_fill_tenant_id()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.tenant_id IS NULL OR NEW.tenant_id = 0 THEN
    NEW.tenant_id := app_current_tenant_id();
  END IF;
  IF NEW.tenant_id IS NULL THEN
    RAISE EXCEPTION 'tenant-scoped write requires a tenant';
  END IF;
  RETURN NEW;
END
$$`,
		`CREATE TABLE sys_config (
  id BIGSERIAL PRIMARY KEY,
  config_group VARCHAR(64) NOT NULL,
  config_key VARCHAR(128) NOT NULL,
  config_value TEXT NOT NULL,
  tenant_overridable BOOLEAN NOT NULL DEFAULT FALSE,
  CONSTRAINT uk_sys_config_key UNIQUE (config_key)
)`,
		`CREATE TABLE sys_tenant_config (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  config_group VARCHAR(64) NOT NULL,
  config_key VARCHAR(128) NOT NULL,
  config_value TEXT NOT NULL,
  CONSTRAINT uk_tenant_config_key UNIQUE (tenant_id, config_key)
)`,
		`CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON sys_tenant_config
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id()`,
		`ALTER TABLE sys_tenant_config ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE sys_tenant_config FORCE ROW LEVEL SECURITY`,
		`CREATE POLICY tenant_isolation ON sys_tenant_config
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())`,
		`INSERT INTO sys_config (config_group, config_key, config_value, tenant_overridable) VALUES
  ('notice', 'notice.revokeWindowMinutes', '5', TRUE),
  ('security', 'security.login.maxAttempts', '5', FALSE)`,
		// Seed overrides for tenants 1 and 2 with the bypass on, mirroring how
		// migration fixtures or platform tooling would backfill rows.
		`SELECT set_config('app.rls_bypass', 'on', true)`,
		`INSERT INTO sys_tenant_config (tenant_id, config_group, config_key, config_value) VALUES
  (1, 'notice', 'notice.revokeWindowMinutes', '30'),
  (2, 'notice', 'notice.revokeWindowMinutes', '60'),
  (1, 'security', 'security.login.maxAttempts', '9')`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare (%s): %v", statement[:min(40, len(statement))], err)
		}
	}

	effective := func(tenantID uint64) string {
		t.Helper()
		var value string
		err := tx.QueryRowContext(ctx, `
SELECT COALESCE(tc.config_value, c.config_value)
FROM sys_config c
LEFT JOIN sys_tenant_config tc
  ON tc.config_key = c.config_key AND tc.tenant_id = $2 AND c.tenant_overridable
WHERE c.config_key = $1`, "notice.revokeWindowMinutes", tenantID).Scan(&value)
		if err != nil {
			t.Fatalf("effective read (tenant %d): %v", tenantID, err)
		}
		return value
	}

	// Tenant 1 session sees its own override.
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.rls_bypass', 'off', true)`); err != nil {
		t.Fatalf("bypass off: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_id', '1', true)`); err != nil {
		t.Fatalf("tenant 1: %v", err)
	}
	if got := effective(1); got != "30" {
		t.Fatalf("tenant 1 effective = %q, want 30", got)
	}

	// Cross-tenant parameter cannot read tenant 2's row: the join filters it
	// out under RLS and the platform value comes through.
	if got := effective(2); got != "5" {
		t.Fatalf("tenant 1 session with tenant_id=2 effective = %q, want 5 (platform)", got)
	}

	// A non-overridable key ignores even its own override row (gate in the
	// join condition).
	var attempts string
	if err := tx.QueryRowContext(ctx, `
SELECT COALESCE(tc.config_value, c.config_value)
FROM sys_config c
LEFT JOIN sys_tenant_config tc
  ON tc.config_key = c.config_key AND tc.tenant_id = $2 AND c.tenant_overridable
WHERE c.config_key = $1`, "security.login.maxAttempts", uint64(1)).Scan(&attempts); err != nil {
		t.Fatalf("non-overridable read: %v", err)
	}
	if attempts != "5" {
		t.Fatalf("non-overridable effective = %q, want 5 (platform)", attempts)
	}

	// No tenant GUC (jobs/pool path): every override row is invisible, so the
	// read fails closed to the platform value.
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_id', '', true)`); err != nil {
		t.Fatalf("clear tenant: %v", err)
	}
	if got := effective(1); got != "5" {
		t.Fatalf("no-GUC effective = %q, want 5 (fail closed to platform)", got)
	}

	// Bypass with an explicit parameter resolves the target tenant (the
	// platform tenant console read path).
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.rls_bypass', 'on', true)`); err != nil {
		t.Fatalf("bypass on: %v", err)
	}
	if got := effective(2); got != "60" {
		t.Fatalf("bypass tenant_id=2 effective = %q, want 60", got)
	}

	// Upsert under tenant 0: the fill trigger raises because neither the row
	// nor the session carries a tenant.
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.rls_bypass', 'off', true)`); err != nil {
		t.Fatalf("bypass off 2: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `SAVEPOINT before_bad_upsert`); err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO sys_tenant_config (tenant_id, config_group, config_key, config_value)
VALUES (0, 'notice', 'notice.revokeWindowMinutes', '15')
ON CONFLICT (tenant_id, config_key) DO UPDATE
SET config_value = EXCLUDED.config_value`)
	if err == nil {
		t.Fatal("tenant 0 upsert must be refused by the fill trigger")
	}
	// The rejected INSERT aborts the transaction until its savepoint is rolled back.
	if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT before_bad_upsert`); err != nil {
		t.Fatalf("rollback to savepoint: %v", err)
	}

	// Reset deletes exactly the tenant's row.
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_id', '1', true)`); err != nil {
		t.Fatalf("tenant 1 again: %v", err)
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM sys_tenant_config WHERE tenant_id = $1 AND config_key = $2`,
		uint64(1), "notice.revokeWindowMinutes")
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("reset affected %d rows, want 1", n)
	}
	if got := effective(1); got != "5" {
		t.Fatalf("after reset effective = %q, want 5 (platform)", got)
	}
	// A second reset finds nothing (the store maps this to ErrNotFound).
	res, err = tx.ExecContext(ctx,
		`DELETE FROM sys_tenant_config WHERE tenant_id = $1 AND config_key = $2`,
		uint64(1), "notice.revokeWindowMinutes")
	if err != nil {
		t.Fatalf("second reset: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 0 {
		t.Fatalf("second reset affected %d rows, want 0", n)
	}
}
