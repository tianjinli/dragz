-- Menu IA: the five admin pages are platform-console pages, and 组织权限 is
-- folded into 系统管理.
--
-- The pages moved below are still ordinary Permission routes (no
-- Platform:true), so simply re-parenting them would let tenant admins see a
-- 平台管理 folder holding only these pages while 租户管理/套餐管理 stay cut by
-- the plan bound. Migration 061 fixed the same failure for 成员管理. This
-- migration therefore also drops their plan bindings and every non-superadmin
-- role grant; the matching idempotent statements live in plugin.go
-- seedStatements so a bootstrap cannot put them back.
BEGIN;

UPDATE sys_menu m
SET parent_id = p.id,
    route_path = v.route_path,
    sort = v.sort,
    updated_at = NOW()
FROM sys_menu p
CROSS JOIN (VALUES
  ('system_menu', '/platform/menus', 73),
  ('system_dict', '/platform/dictionaries', 74),
  ('system_translation', '/platform/translations', 75),
  ('system_config', '/platform/config', 76),
  ('system_plugin', '/platform/plugins', 77)
) AS v(code, route_path, sort)
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND m.code = v.code AND m.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM v.route_path
       OR m.sort IS DISTINCT FROM v.sort);

UPDATE sys_menu m
SET parent_id = p.id,
    route_path = v.route_path,
    sort = v.sort,
    updated_at = NOW()
FROM sys_menu p
CROSS JOIN (VALUES
  ('system_user', '/settings/users', 21),
  ('system_department', '/settings/departments', 22),
  ('system_position', '/settings/positions', 23),
  ('system_role', '/settings/roles', 24),
  ('system_notice', '/settings/notices', 25),
  ('system_file', '/settings/files', 26),
  ('system_member', '/settings/members', 27)
) AS v(code, route_path, sort)
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND m.code = v.code AND m.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM v.route_path
       OR m.sort IS DISTINCT FROM v.sort);

UPDATE sys_menu
SET redirect = '/settings/users', updated_at = NOW()
WHERE code = 'settings' AND deleted_at IS NULL
  AND redirect IS DISTINCT FROM '/settings/users';

-- The old directory is now empty. Retire it and drop its grants so no role
-- keeps an ancestor that the sidebar can no longer resolve.
UPDATE sys_menu
SET deleted_at = NOW(), updated_at = NOW()
WHERE code = 'organization' AND deleted_at IS NULL;

DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM sys_menu WHERE code = 'organization');
DELETE FROM sys_plan_menu
WHERE menu_id IN (SELECT id FROM sys_menu WHERE code = 'organization');

-- Make the five moved pages platform-only: no plan grants them, and only the
-- built-in superadmin role keeps its grant. Buttons are separate sys_menu rows
-- with their own role_menu grants; leaving them would keep the API reachable
-- through PermissionCodes even after the page disappears from the sidebar.
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code IN ('system_menu', 'system_dict', 'system_translation', 'system_config', 'system_plugin')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu
WHERE menu_id IN (SELECT id FROM moved);
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code IN ('system_menu', 'system_dict', 'system_translation', 'system_config', 'system_plugin')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
AND role_id NOT IN (
  SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL
);

COMMIT;
