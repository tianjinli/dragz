-- 054: move 文件管理 under 运维审计 (2026-12-02).
--
-- The file page used to sit under 系统管理 as 文件列表. Move it into the
-- operations directory next to jobs and give it the canonical 文件管理 label.
-- An early IA experiment also left a disabled top-level file_assets directory
-- behind; retire it so there is only one file menu.
--
-- Idempotent: existing databases receive the same fix via bootstrap seedStatements.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

UPDATE sys_menu m
SET parent_id = p.id, name = '文件管理', route_path = '/operations/files',
    sort = 55, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_file' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.name <> '文件管理'
       OR m.route_path <> '/operations/files' OR m.sort <> 55);

UPDATE sys_translation SET value = 'File Management', updated_at = NOW()
WHERE code = 'menu.system_file' AND lang = 'en' AND value <> 'File Management';

DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'file_assets'
);
DELETE FROM sys_menu WHERE code = 'file_assets';
DELETE FROM sys_translation WHERE code = 'menu.file_assets';

COMMIT;
