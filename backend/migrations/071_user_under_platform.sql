-- Menu IA: 用户管理 is a platform-console page. It sits in 平台管理, above
-- 菜单管理.
--
-- Like migration 069: the page's routes are ordinary Permission routes (no
-- Platform:true), so re-parenting alone would leave tenant admins with a grant
-- to a page they can no longer legitimately reach. Drop its plan bindings and
-- every non-superadmin role grant, including the button subtree —
-- PermissionCodes reads button rows, so leaving them would keep the user
-- APIs reachable after the page disappears from the tenant sidebar. The
-- matching idempotent statements live in plugin.go seedStatements.
BEGIN;

-- Final platform ordering (2026-12-04): 租户 71 / 套餐 72 / 用户 73 / 菜单 74 /
-- 字典 75 / 翻译 76 / 配置 77 / 插件 78 / 定时任务 79 / 执行日志(hidden) 80.
-- 069/070 seeded 73-79; this migration renumbers the whole directory so
-- 用户管理 lands between 套餐管理 and 菜单管理 without a sort collision.
UPDATE sys_menu m
SET parent_id = p.id,
    route_path = v.route_path,
    sort = v.sort,
    updated_at = NOW()
FROM sys_menu p
CROSS JOIN (VALUES
  ('system_user', '/platform/users', 73),
  ('system_menu', '/platform/menus', 74),
  ('system_dict', '/platform/dictionaries', 75),
  ('system_translation', '/platform/translations', 76),
  ('system_config', '/platform/config', 77),
  ('system_plugin', '/platform/plugins', 78),
  ('system_job', '/platform/jobs', 79),
  ('system_job_log', '/platform/job-logs', 80)
) AS v(code, route_path, sort)
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND m.code = v.code AND m.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM v.route_path
       OR m.sort IS DISTINCT FROM v.sort);

-- 系统管理 loses its first page; land it on the next one.
UPDATE sys_menu
SET redirect = '/settings/departments', updated_at = NOW()
WHERE code = 'settings' AND deleted_at IS NULL
  AND redirect IS DISTINCT FROM '/settings/departments';

WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code = 'system_user'
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu
WHERE menu_id IN (SELECT id FROM moved);
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code = 'system_user'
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
