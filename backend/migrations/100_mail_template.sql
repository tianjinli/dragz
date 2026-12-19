-- 100: mail template system (2026-12-16).
--
-- Mail bodies used to be hardcoded in Go and backend i18n bundles. The code
-- registry (internal/mailtemplate) stays the single source of truth for the
-- template catalogue (code, category, variable whitelist, HTML shell, default
-- content); these tables hold the operator-editable state:
--
--   sys_mail_template          one row per registered template (seeded below;
--                              rows are never created or deleted from the UI)
--   sys_mail_template_content  per-language overrides; an absent row means
--                              "use the code default" — exactly like
--                              sys_tenant_config on top of sys_config.
--
-- Platform-global tables: no tenant_id and no RLS (same as sys_mail_config /
-- sys_translation). Idempotent: guarded by IF NOT EXISTS / ON CONFLICT.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE TABLE IF NOT EXISTS sys_mail_template (
  id BIGSERIAL PRIMARY KEY,
  code VARCHAR(100) NOT NULL UNIQUE,
  category VARCHAR(32) NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS sys_mail_template_content (
  id BIGSERIAL PRIMARY KEY,
  template_id BIGINT NOT NULL REFERENCES sys_mail_template(id) ON DELETE CASCADE,
  lang VARCHAR(16) NOT NULL,
  subject VARCHAR(500) NOT NULL DEFAULT '',
  content TEXT NOT NULL DEFAULT '',
  text_content TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  UNIQUE (template_id, lang)
);

-- Catalogue seed: code/category only. Content rows are created on demand by
-- the first edit; an absent row is "use code default".
INSERT INTO sys_mail_template (code, category)
VALUES
  ('user_register_code', 'security'),
  ('password_reset_code', 'security'),
  ('email_change_code', 'security'),
  ('tenant_member_invite', 'member'),
  ('mail_config_test', 'system')
ON CONFLICT (code) DO NOTHING;

-- Audit trail: which template (and language) produced each message.
ALTER TABLE sys_mail_log ADD COLUMN IF NOT EXISTS template_code VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE sys_mail_log ADD COLUMN IF NOT EXISTS template_lang VARCHAR(16) NOT NULL DEFAULT '';

-- 平台管理 → 邮件模板 page, after 执行日志 (80). Platform-console page:
-- same placement rules as the pages moved by 069 — no plan binding and no
-- tenant-role grant (only the built-in super administrator keeps access).
INSERT INTO sys_menu
  (parent_id, type, name, code, route_name, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '邮件模板', 'system_mail_template', 'SystemMailTemplate',
       '/platform/mail-templates', '/system/mail-template/index', '', 'lucide:mails', 81, TRUE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_mail_template' AND deleted_at IS NULL
  );

-- Heal a row seeded before the page moved under 平台管理.
UPDATE sys_menu m
SET parent_id = p.id,
    route_path = '/platform/mail-templates',
    component = '/system/mail-template/index',
    icon = 'lucide:mails',
    sort = 81,
    updated_at = NOW()
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND m.code = 'system_mail_template' AND m.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/mail-templates'
       OR m.component IS DISTINCT FROM '/system/mail-template/index'
       OR m.icon IS DISTINCT FROM 'lucide:mails'
       OR m.sort IS DISTINCT FROM 81);

-- Platform pages are not sold in plans and not granted to tenant roles.
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code = 'system_mail_template' AND deleted_at IS NULL
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved);

WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code = 'system_mail_template' AND deleted_at IS NULL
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

INSERT INTO sys_translation (code, lang, value)
VALUES ('menu.system_mail_template', 'en', 'Mail Templates')
ON CONFLICT (code, lang) DO NOTHING;

COMMIT;
