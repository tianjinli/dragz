-- 048: restore file/storage menu placement (2026-11-30).
--
-- Undoes the short-lived top-level file_assets directory: 文件管理 goes back
-- under 系统管理, and storage stays inside 配置管理 (no separate storage page).

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- Put 文件管理 back under 系统管理.
UPDATE sys_menu m
SET parent_id = p.id, name = '文件管理', route_name = 'SystemFile',
    route_path = '/settings/files', component = '/system/file/index', sort = 23, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_file' AND m.deleted_at IS NULL
  AND p.code = 'settings' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.name <> '文件管理' OR m.route_name <> 'SystemFile'
       OR m.route_path <> '/settings/files' OR m.component <> '/system/file/index' OR m.sort <> 23);

UPDATE sys_translation SET value = 'File Management', updated_at = NOW()
WHERE code = 'menu.system_file' AND lang = 'en' AND value <> 'File Management';

-- Drop the temporary top-level directory and storage page.
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code IN ('file_assets', 'system_file_storage')
);
DELETE FROM sys_menu WHERE code IN ('file_assets', 'system_file_storage');
DELETE FROM sys_translation WHERE code IN (
  'menu.file_assets', 'menu.system_file_storage'
);

COMMIT;
