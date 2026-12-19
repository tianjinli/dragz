-- 103: fold 邮件模板 into 配置管理 (2026-12-17).
--
-- The mail template catalogue is now a tab of 平台管理 → 配置管理
-- (/platform/config?tab=mail-template) next to 邮件配置, so the standalone
-- 平台管理 → 邮件模板 page row is retired. The permission buttons
-- system:mail-template:query/update stay (the routes still guard the tab) and
-- are re-parented under system_config; routes.go declares
-- MenuCode: system_config so the boot-time sync keeps them there.
--
-- Idempotent: re-running matches nothing once the page row is gone.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- Re-parent the permission buttons onto 配置管理 before removing the page.
UPDATE sys_menu child
SET parent_id = p.id,
    updated_at = NOW()
FROM sys_menu p
WHERE p.code = 'system_config' AND p.deleted_at IS NULL
  AND child.parent_id IN (
    SELECT id FROM sys_menu
    WHERE code = 'system_mail_template' AND deleted_at IS NULL
  )
  AND child.deleted_at IS NULL
  AND child.parent_id IS DISTINCT FROM p.id;

-- Remove grants tied to the retired page row itself (its buttons keep theirs).
DELETE FROM sys_role_menu
WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'system_mail_template'
);
DELETE FROM sys_plan_menu
WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'system_mail_template'
);

DELETE FROM sys_menu
WHERE code = 'system_mail_template'
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu child
    WHERE child.parent_id = sys_menu.id AND child.deleted_at IS NULL
  );

DELETE FROM sys_translation WHERE code = 'menu.system_mail_template';

COMMIT;
