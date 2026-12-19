-- 074: split platform config from tenant overrides (2026-12-05).
--
-- sys_config becomes a platform-only catalogue (no tenant_id, no RLS).
-- Per-tenant overrides move to sys_tenant_config. Existing keys stay on the
-- platform table; any leftover tenant_id > 0 rows are dropped, not migrated.
--
-- Idempotent: safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE TABLE IF NOT EXISTS sys_tenant_config (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  config_group VARCHAR(64) NOT NULL,
  config_key VARCHAR(128) NOT NULL,
  config_value TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  CONSTRAINT uk_tenant_config_key UNIQUE (tenant_id, config_key)
);

CREATE INDEX IF NOT EXISTS idx_tenant_config_tenant
  ON sys_tenant_config (tenant_id);

DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_tenant_config;
CREATE TRIGGER trg_fill_tenant_id
  BEFORE INSERT ON sys_tenant_config
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();

ALTER TABLE sys_tenant_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE sys_tenant_config FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON sys_tenant_config;
CREATE POLICY tenant_isolation ON sys_tenant_config
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

ALTER TABLE sys_config_log
  ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL DEFAULT 0;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_config'
      AND column_name = 'tenant_id'
  ) THEN
    -- Keep platform rows only; do not copy tenant overrides into the new table.
    DELETE FROM sys_config WHERE tenant_id <> 0;

    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config;
    DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config;
    DROP POLICY IF EXISTS tenant_isolation ON sys_config;
    ALTER TABLE sys_config NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_config DISABLE ROW LEVEL SECURITY;

    ALTER TABLE sys_config DROP CONSTRAINT IF EXISTS uk_config_key;
    DROP INDEX IF EXISTS uk_config_key;
    ALTER TABLE sys_config DROP CONSTRAINT IF EXISTS uk_sys_config_key;
    DROP INDEX IF EXISTS uk_sys_config_key;

    ALTER TABLE sys_config DROP COLUMN tenant_id;

    ALTER TABLE sys_config
      ADD CONSTRAINT uk_sys_config_key UNIQUE (config_key);
  ELSIF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'uk_sys_config_key'
      AND conrelid = 'sys_config'::regclass
  ) THEN
    ALTER TABLE sys_config DROP CONSTRAINT IF EXISTS uk_config_key;
    DROP INDEX IF EXISTS uk_config_key;
    ALTER TABLE sys_config
      ADD CONSTRAINT uk_sys_config_key UNIQUE (config_key);
  END IF;
END $$;

DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config;
DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config;
DROP POLICY IF EXISTS tenant_isolation ON sys_config;
ALTER TABLE sys_config NO FORCE ROW LEVEL SECURITY;
ALTER TABLE sys_config DISABLE ROW LEVEL SECURITY;
DROP FUNCTION IF EXISTS app_fill_config_tenant_id();

COMMIT;
