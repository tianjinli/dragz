-- name: StmtWithSysMenu
-- A plan binding is explicit: only the menu rows in sys_plan_menu are
-- authorized, plus the ancestors that make the tree renderable (so a bound
-- button pulls in the page that owns it). Descendants are NOT implied — a
-- button the operator left unchecked must stay outside the bound even when its
-- parent page is bound. The fallback branch (a plan with no binding rows at
-- all) keeps the historical page-to-descendants expansion so the built-in
-- tenant_admin pages still bring their buttons.
WITH RECURSIVE
platform_tree AS (
  SELECT id FROM sys_menu WHERE code = 'platform' AND deleted_at IS NULL
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN platform_tree parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
),
plan_roots AS (
  SELECT m.id, m.parent_id
  FROM sys_plan_menu pm
  INNER JOIN sys_menu m ON m.id = pm.menu_id
  WHERE pm.plan_id = $1
    AND m.deleted_at IS NULL
    AND m.id NOT IN (SELECT id FROM platform_tree)
),
fallback_roots AS (
  SELECT m.id, m.parent_id FROM sys_menu m
  WHERE m.deleted_at IS NULL AND m.code = ANY($2)
    AND m.id NOT IN (SELECT id FROM platform_tree)
    AND NOT EXISTS (SELECT 1 FROM plan_roots)
),
plan_ancestors AS (
  SELECT id, parent_id FROM plan_roots
  UNION
  SELECT m.id, m.parent_id FROM sys_menu m
  INNER JOIN plan_ancestors a ON m.id = a.parent_id
  WHERE m.deleted_at IS NULL AND a.parent_id <> 0
),
fallback_descendants AS (
  SELECT id, parent_id FROM fallback_roots
  UNION
  SELECT m.id, m.parent_id FROM sys_menu m
  INNER JOIN fallback_descendants d ON m.parent_id = d.id
  WHERE m.deleted_at IS NULL
),
fallback_ancestors AS (
  SELECT id, parent_id FROM fallback_roots
  UNION
  SELECT m.id, m.parent_id FROM sys_menu m
  INNER JOIN fallback_ancestors a ON m.id = a.parent_id
  WHERE m.deleted_at IS NULL AND a.parent_id <> 0
)
SELECT id FROM plan_ancestors
UNION
SELECT id FROM fallback_descendants
UNION
SELECT id FROM fallback_ancestors

-- name: openPlanIDSelectSysTenantSubscription
SELECT plan_id FROM sys_tenant_subscription
WHERE tenant_id = $1 AND status IN ('trial', 'active', 'overdue')
ORDER BY id DESC
LIMIT 1

-- name: boundPermissionCodesSelectSysMenu
SELECT code FROM sys_menu
WHERE id = ANY($1::bigint[]) AND type = 'button' AND deleted_at IS NULL

-- name: replacePlanMenusDeleteSysPlanMenu
DELETE FROM sys_plan_menu WHERE plan_id = $1

-- name: replacePlanMenusInsertSysPlanMenu
INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT $1, unnest($2::bigint[])
ON CONFLICT (plan_id, menu_id) DO NOTHING

-- name: pruneGrantsOutsideBoundDeleteSysRoleMenu
DELETE FROM sys_role_menu rm
USING sys_role r
WHERE r.id = rm.role_id
  AND r.deleted_at IS NULL
  AND rm.menu_id <> ALL($1::bigint[])
  AND r.tenant_id IN (
    SELECT s.tenant_id FROM sys_tenant_subscription s
    WHERE s.status IN ('trial', 'active', 'overdue')
      AND s.plan_id = $2
      AND s.id = (
        SELECT MAX(s2.id) FROM sys_tenant_subscription s2
        WHERE s2.tenant_id = s.tenant_id
          AND s2.status IN ('trial', 'active', 'overdue')
      )
  )

-- name: pruneTenantGrantsOutsideBoundDeleteSysRoleMenu
DELETE FROM sys_role_menu rm
USING sys_role r
WHERE r.id = rm.role_id
  AND r.tenant_id = $2
  AND rm.menu_id <> ALL($1::bigint[])

-- name: listPlanMenuIDsSelectSysPlanMenu
SELECT menu_id FROM sys_plan_menu WHERE plan_id = $1 ORDER BY menu_id

-- name: validatePlanMenusSelectSysMenu
SELECT id FROM sys_menu
WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL

-- name: validatePlanMenusSelectSysMenu2
SELECT m.id FROM sys_menu m
LEFT JOIN sys_plugin p ON p.plugin_id = m.plugin_id
WHERE m.id = ANY($1::bigint[]) AND m.deleted_at IS NULL
  AND m.enabled = TRUE
  AND (m.plugin_id = '' OR COALESCE(p.enabled, FALSE))

-- name: platformMenuIDsWithSysMenu
WITH RECURSIVE platform_tree AS (
  SELECT id FROM sys_menu WHERE code = 'platform' AND deleted_at IS NULL
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN platform_tree parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
SELECT id FROM platform_tree WHERE id = ANY($1::bigint[])

-- name: pruneStalePlanMenusDeleteSysPlanMenu
-- Menu syncs soft delete retired rows (so a returning route keeps its role
-- grants), but a plan binding may only name live menus. Drop references to
-- tombstones: keeping them makes the next plan edit fail validation and shows
-- phantom ids in version snapshots.
DELETE FROM sys_plan_menu pm
WHERE NOT EXISTS (
  SELECT 1 FROM sys_menu m
  WHERE m.id = pm.menu_id AND m.deleted_at IS NULL
)

