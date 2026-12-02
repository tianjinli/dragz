-- Retire the platform staff directory (2026-12-03).
--
-- The platform console is now gated by sys_user.is_super_admin alone, so the
-- staff directory, its API endpoints and its page are gone. Membership no
-- longer carries a platform flag either: the 019 backfill already moved it
-- here, and nothing reads the column any more.
--
-- Repeated in retiredModuleStatements because migrations only run against an
-- empty volume; existing databases get the same drops from the boot-time
-- cleanup in store.PluginRepository.Seed.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'platform_operators'
);
DELETE FROM sys_menu WHERE code = 'platform_operators';
DELETE FROM sys_translation WHERE code = 'menu.platform_operators';

DROP TABLE IF EXISTS sys_platform_operator;
ALTER TABLE sys_tenant_member DROP COLUMN IF EXISTS is_platform_operator;

COMMIT;
