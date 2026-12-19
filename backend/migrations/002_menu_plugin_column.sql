-- 002: sys_menu columns that later core migrations insert into.
--
-- Why this file exists at 002 and not at the end of the chain:
--
-- 073_mail_log.sql and 081_tenant_config_overridable.sql INSERT INTO sys_menu
-- and name `plugin_id` in the column list. That column is not created by any
-- core migration — it is added by the bootstrap DDL in
-- internal/store/plugin.go (`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS
-- plugin_id ...`), which runs AFTER applyCoreMigrations. On a database that
-- grew up alongside the code the column was already there, so nobody noticed.
-- On an empty database the chain dies at 073 with
--
--   ERROR: column "plugin_id" of relation "sys_menu" does not exist
--
-- which breaks every fresh install: a new Docker volume (initdb runs these
-- files in lexical order), deploy/scripts/verify-rls.sh, and a brand-new
-- production host. The migrations cannot be edited in place (an applied file's
-- checksum is pinned in schema_migration), so the repair lands here: 002 sorts
-- after 001_system_init.sql creates sys_menu and long before 073 needs it.
--
-- The column definition matches the bootstrap statement exactly, so on an
-- existing database this is a no-op and the two never disagree.
--
-- 002–008 were retired before this file existed; the number is free and this
-- file's version string (002_menu_plugin_column) collides with nothing in an
-- existing ledger.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS plugin_id VARCHAR(16) NOT NULL DEFAULT '';

COMMIT;
