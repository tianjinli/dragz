-- 邮件日志：记录每一次系统发信（邀请邮件、配置页测试邮件）的结果。
-- 运维审计 → 邮件日志 与邀请记录同目录，租户管理员只看本租户的邀请邮件；
-- tenant_id 0 的行（平台测试邮件）仅平台身份可见。
BEGIN;

-- Migrations run as the schema owner, not as a tenant session. Role/plan
-- grant rows are RLS-protected, so opt out explicitly for this transaction.
SELECT set_config('app.rls_bypass', 'on', true);

CREATE TABLE IF NOT EXISTS sys_mail_log (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  source VARCHAR(32) NOT NULL DEFAULT '',
  recipient VARCHAR(255) NOT NULL DEFAULT '',
  subject VARCHAR(255) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'sent',
  error VARCHAR(1000) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_mail_log_tenant_created
  ON sys_mail_log (tenant_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_mail_log_created
  ON sys_mail_log (created_at DESC, id DESC);

ALTER TABLE sys_mail_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE sys_mail_log FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON sys_mail_log;
CREATE POLICY tenant_isolation ON sys_mail_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

-- 邀请记录 (50) 之后插入邮件日志 (51)，原有运维页顺延。
INSERT INTO sys_menu
  (parent_id, type, name, code, route_name, route_path, component, redirect, icon, sort, status, plugin_id)
SELECT p.id, 'page', '邮件日志', 'system_mail_log', 'SystemMailLog',
       '/operations/mail-logs', '/system/mail-log/index', '', 'lucide:mail-check', 51, 1, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_mail_log' AND deleted_at IS NULL
  );

UPDATE sys_menu
SET sort = 52, updated_at = NOW()
WHERE code = 'system_online' AND deleted_at IS NULL AND sort <> 52;
UPDATE sys_menu
SET sort = 53, updated_at = NOW()
WHERE code = 'system_login_log' AND deleted_at IS NULL AND sort <> 53;
UPDATE sys_menu
SET sort = 54, updated_at = NOW()
WHERE code = 'system_operation_log' AND deleted_at IS NULL AND sort <> 54;

INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_mail_log' AND deleted_at IS NULL
ON CONFLICT DO NOTHING;

INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT p.id, m.id
FROM sys_plan p
CROSS JOIN sys_menu m
WHERE p.code = 'free'
  AND m.code = 'system_mail_log'
  AND m.deleted_at IS NULL
ON CONFLICT DO NOTHING;

INSERT INTO sys_translation (code, lang, value)
VALUES ('menu.system_mail_log', 'en', 'Mail Logs')
ON CONFLICT (code, lang) DO NOTHING;

-- 测试邮箱：配置页最后一行的收件人，只被“发送测试邮件”按钮使用。
INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, is_secret, remark)
SELECT 'mail', 'mail.smtp.testTo', 'config.label.mail_smtp_testTo', 'string', '', '', FALSE,
       'config.desc.mail_smtp_testTo'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'mail.smtp.testTo'
);

-- 邮件服务已永久开启，旧开关行不再有任何消费者。
DELETE FROM sys_config WHERE config_key = 'mail.smtp.enabled';

COMMIT;
