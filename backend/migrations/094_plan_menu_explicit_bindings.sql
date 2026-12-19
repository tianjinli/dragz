-- 094: make plan menu bindings explicit at button level.
--
-- The bound resolver used to expand every descendant of a bound page, so a
-- button the operator deliberately left unchecked was still inside the plan
-- and remained grantable by tenant administrators. Going forward only the
-- rows stored in sys_plan_menu are authorized (ancestors are still added for
-- tree shape).
--
-- Legacy plans that were created before buttons became individually pickable
-- bind pages/directories only (zero button rows). Materialise their current
-- descendants once so their effective entitlement does not shrink on upgrade;
-- plans that already bind at least one button are already explicit and are
-- left untouched. Plans with no rows at all keep using the resolver fallback.
--
-- Idempotent: ON CONFLICT DO NOTHING.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

WITH RECURSIVE
platform_tree AS (
  SELECT id FROM sys_menu WHERE code = 'platform' AND deleted_at IS NULL
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN platform_tree parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
),
plan_buttons AS (
  SELECT DISTINCT pm.plan_id
  FROM sys_plan_menu pm
  INNER JOIN sys_menu m ON m.id = pm.menu_id
  WHERE m.type = 'button'
    AND m.deleted_at IS NULL
),
legacy_roots AS (
  SELECT pm.plan_id, m.id, m.parent_id
  FROM sys_plan_menu pm
  INNER JOIN sys_menu m ON m.id = pm.menu_id
  WHERE m.deleted_at IS NULL
    AND m.id NOT IN (SELECT id FROM platform_tree)
    AND pm.plan_id NOT IN (SELECT plan_id FROM plan_buttons)
),
descendants AS (
  SELECT plan_id, id, parent_id FROM legacy_roots
  UNION
  SELECT d.plan_id, m.id, m.parent_id
  FROM sys_menu m
  INNER JOIN descendants d ON m.parent_id = d.id
  WHERE m.deleted_at IS NULL
    AND m.id NOT IN (SELECT id FROM platform_tree)
)
INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT DISTINCT plan_id, id FROM descendants
ON CONFLICT (plan_id, menu_id) DO NOTHING;

COMMIT;
