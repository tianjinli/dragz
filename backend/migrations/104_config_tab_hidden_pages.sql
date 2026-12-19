-- 104: config management tabs become hidden menu pages (2026-12-17).
--
-- 配置管理 (/platform/config) renders four tabs inside one page: 网站配置,
-- 邮件配置, 邮件模板 and 存储配置. Each tab owns its own permission buttons
-- (system:config:query/update, system:config:mail, system:mail-template:*,
-- system:config:storage), so give every tab a hidden page row under
-- system_config (visible = FALSE): the sidebar stays exactly as it is, while
-- the menu tree / role grant tree shows the tab as the parent of its buttons.
-- Every permission-protected route therefore remains visible and assignable
-- from the menu.
--
-- routes.go declares MenuCode for the matching routes so the boot-time sync
-- keeps the buttons under these rows. Idempotent: NOT EXISTS guards the
-- inserts and the re-parent UPDATE matches nothing once done.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

INSERT INTO sys_menu
  (parent_id, type, name, code, route_name, route_path, component, redirect, icon, sort, enabled, visible, plugin_id)
SELECT p.id, 'page', v.name, v.code, v.route_name, v.route_path,
       '/system/config/index', '', v.icon, v.sort, TRUE, FALSE, ''
FROM sys_menu p
CROSS JOIN (VALUES
  ('网站配置', 'system_config_website', 'SystemConfigWebsite', '/platform/config?tab=website', 'lucide:globe', 1),
  ('邮件配置', 'system_config_mail', 'SystemConfigMail', '/platform/config?tab=mail', 'lucide:mail', 2),
  ('邮件模板', 'system_config_mail_template', 'SystemConfigMailTemplate', '/platform/config?tab=mail-template', 'lucide:mails', 3),
  ('存储配置', 'system_config_storage', 'SystemConfigStorage', '/platform/config?tab=storage', 'lucide:database-zap', 4)
) AS v(name, code, route_name, route_path, icon, sort)
WHERE p.code = 'system_config' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu m WHERE m.code = v.code AND m.deleted_at IS NULL
  );

-- Move the existing permission buttons under their tab page. The boot-time
-- sync repeats this through routes.go MenuCode.
UPDATE sys_menu child
SET parent_id = p.id,
    updated_at = NOW()
FROM (VALUES
  ('system_config_website', 'system:config:query'),
  ('system_config_website', 'system:config:update'),
  ('system_config_website', 'system:config:auth-provider'),
  ('system_config_mail', 'system:config:mail'),
  ('system_config_mail_template', 'system:mail-template:query'),
  ('system_config_mail_template', 'system:mail-template:update'),
  ('system_config_storage', 'system:config:storage')
) AS v(parent_code, child_code)
JOIN sys_menu p ON p.code = v.parent_code AND p.deleted_at IS NULL
WHERE child.code = v.child_code
  AND child.type = 'button'
  AND child.deleted_at IS NULL
  AND child.parent_id IS DISTINCT FROM p.id;

INSERT INTO sys_translation (code, lang, value)
VALUES
  ('menu.system_config_website', 'en', 'Website Config'),
  ('menu.system_config_mail', 'en', 'Mail Config'),
  ('menu.system_config_mail_template', 'en', 'Mail Templates'),
  ('menu.system_config_storage', 'en', 'Storage Config')
ON CONFLICT (code, lang) DO NOTHING;

COMMIT;
