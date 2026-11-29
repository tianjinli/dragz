-- 040: rename the 运维审计 directory from the "ops" abbreviation to its full
-- name "operations" (2026-11-29).
--
-- The menu code, route name and all child routes change together so existing
-- installs match the seed in 001_system_init.sql. The English translation key
-- moves with the code. All statements are idempotent and safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- Rename the directory itself. Guard against a pre-existing "operations" row
-- so re-running never violates the global unique code constraint.
UPDATE sys_menu
SET code = 'operations', route_name = 'Operations', route_path = '/operations',
    redirect = '/operations/online-users', updated_at = NOW()
WHERE code = 'ops' AND deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
  );

-- Refresh the directory fields even when the code was already renamed by a
-- previous run (or seeded fresh), keeping route values consistent.
UPDATE sys_menu
SET route_name = 'Operations', route_path = '/operations',
    redirect = '/operations/online-users', updated_at = NOW()
WHERE code = 'operations' AND deleted_at IS NULL
  AND (route_name <> 'Operations' OR route_path <> '/operations'
       OR redirect <> '/operations/online-users');

-- Move every child onto the new route prefix.
UPDATE sys_menu
SET route_path = '/operations/online-users', updated_at = NOW()
WHERE code = 'system_online' AND deleted_at IS NULL AND route_path <> '/operations/online-users';

UPDATE sys_menu
SET route_path = '/operations/login-logs', updated_at = NOW()
WHERE code = 'system_login_log' AND deleted_at IS NULL AND route_path <> '/operations/login-logs';

UPDATE sys_menu
SET route_path = '/operations/operation-logs', updated_at = NOW()
WHERE code = 'system_operation_log' AND deleted_at IS NULL AND route_path <> '/operations/operation-logs';

UPDATE sys_menu
SET route_path = '/operations/jobs', updated_at = NOW()
WHERE code = 'system_job' AND deleted_at IS NULL AND route_path <> '/operations/jobs';

UPDATE sys_menu
SET route_path = '/operations/cache', updated_at = NOW()
WHERE code = 'system_cache' AND deleted_at IS NULL AND route_path <> '/operations/cache';

-- Move the English translation to the new key and refresh its text.
UPDATE sys_translation
SET entity_key = 'menu.operations', updated_at = NOW()
WHERE entity_key = 'menu.ops'
  AND NOT EXISTS (
    SELECT 1 FROM sys_translation t
    WHERE t.entity_key = 'menu.operations' AND t.lang = sys_translation.lang
      AND t.tenant_id = sys_translation.tenant_id
  );

UPDATE sys_translation
SET value = 'Operations & Audit', updated_at = NOW()
WHERE entity_key = 'menu.operations' AND lang = 'en' AND value <> 'Operations & Audit';

COMMIT;
