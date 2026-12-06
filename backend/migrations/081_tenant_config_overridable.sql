-- 081: tenant-overridable config gate + tenant settings page (2026-12-06).
--
-- sys_config gains tenant_overridable; five business-behaviour keys are
-- allowlisted for per-tenant overrides in sys_tenant_config (table created by
-- migration 074). Security login policy, mail SMTP credentials and site
-- branding stay platform-only.
--
-- Idempotent: safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_config
  ADD COLUMN IF NOT EXISTS tenant_overridable BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE sys_config SET tenant_overridable = TRUE
WHERE config_key IN (
  'notice.revokeWindowMinutes',
  'security.inviteTtlHours',
  'system.scheduledPurgeDays',
  'mail.invite.baseUrl',
  'system.dateTimeFormat'
)
  AND tenant_overridable = FALSE;

-- 租户设置 page under 系统管理, after 成员管理 (27).
INSERT INTO sys_menu
  (parent_id, type, name, code, route_name, route_path, component, redirect, icon, sort, status, plugin_id)
SELECT p.id, 'page', '租户设置', 'system_tenant_config', 'SystemTenantConfig',
       '/settings/tenant-config', '/system/tenant-config/index', '', 'lucide:sliders-vertical', 28, 1, ''
FROM sys_menu p
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_tenant_config' AND deleted_at IS NULL
  );

INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_tenant_config' AND deleted_at IS NULL
ON CONFLICT DO NOTHING;

INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT p.id, m.id
FROM sys_plan p
CROSS JOIN sys_menu m
WHERE p.code = 'free'
  AND m.code = 'system_tenant_config'
  AND m.deleted_at IS NULL
ON CONFLICT DO NOTHING;

INSERT INTO sys_translation (code, lang, value)
VALUES ('menu.system_tenant_config', 'en', 'Tenant Settings')
ON CONFLICT (code, lang) DO NOTHING;

COMMIT;
