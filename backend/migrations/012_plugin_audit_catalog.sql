-- Replace the hard-coded operation-log CHECK lists with a catalogue table so
-- compiled-in plugins can declare their own modules/actions via plugin.Meta.
-- Core codes are seeded here; admin-api syncs this table with the active Go
-- catalogue (core + all compiled plugins) on every startup.
--
-- Existing rows are untouched: the function-backed CHECK validates new writes
-- against the same catalogue that already satisfied migration 010. Idempotent.
BEGIN;

CREATE TABLE IF NOT EXISTS public.sys_audit_catalog (
  kind         text NOT NULL CHECK (kind IN ('module', 'action')),
  code         text NOT NULL,
  label_zh     text NOT NULL DEFAULT '',
  label_en     text NOT NULL DEFAULT '',
  owner_plugin text NOT NULL DEFAULT '', -- '' = core; otherwise plugin.Meta().ID
  PRIMARY KEY (kind, code)
);

INSERT INTO public.sys_audit_catalog (kind, code, label_zh, label_en, owner_plugin) VALUES
  ('module', 'auth.session', '登录会话', 'Authentication', ''),
  ('module', 'auth.profile', '个人资料', 'Profile', ''),
  ('module', 'auth.password', '登录密码', 'Password', ''),
  ('module', 'auth.contact', '联系方式', 'Contact Info', ''),
  ('module', 'auth.register', '账号注册', 'Registration', ''),
  ('module', 'system.user', '用户管理', 'User Management', ''),
  ('module', 'system.department', '部门管理', 'Departments', ''),
  ('module', 'system.position', '岗位管理', 'Positions', ''),
  ('module', 'system.role', '角色管理', 'Roles', ''),
  ('module', 'system.menu', '菜单管理', 'Menus', ''),
  ('module', 'system.dict', '字典管理', 'Dictionaries', ''),
  ('module', 'system.config', '系统配置', 'System Settings', ''),
  ('module', 'system.translation', '翻译管理', 'Translations', ''),
  ('module', 'system.notice', '通知公告', 'Notices', ''),
  ('module', 'system.file', '文件管理', 'Files', ''),
  ('module', 'system.member', '成员管理', 'Members', ''),
  ('module', 'system.session', '在线用户', 'Sessions', ''),
  ('module', 'system.job', '定时任务', 'Scheduled Jobs', ''),
  ('module', 'system.plugin', '插件管理', 'Plugins', ''),
  ('module', 'system.tenantconfig', '租户设置', 'Tenant Settings', ''),
  ('module', 'system.mail_template', '邮件模板', 'Mail Templates', ''),
  ('module', 'system.sms_template', '短信模板', 'SMS Templates', ''),
  ('module', 'platform.tenant', '租户管理', 'Tenants', ''),
  ('module', 'platform.plan', '套餐管理', 'Plans', ''),
  ('action', 'create', '新增记录', 'Create Record', ''),
  ('action', 'update', '修改记录', 'Update Record', ''),
  ('action', 'delete', '删除记录', 'Delete Record', ''),
  ('action', 'batch_delete', '批量删除', 'Bulk Delete', ''),
  ('action', 'batch_update', '批量修改', 'Bulk Update', ''),
  ('action', 'publish', '发布公告', 'Publish Notice', ''),
  ('action', 'revoke', '撤回公告', 'Revoke Notice', ''),
  ('action', 'grant', '授予权限', 'Grant Permission', ''),
  ('action', 'invite', '邀请成员', 'Invite Member', ''),
  ('action', 'upload', '上传文件', 'Upload File', ''),
  ('action', 'import', '导入数据', 'Import Data', ''),
  ('action', 'export', '导出数据', 'Export Data', ''),
  ('action', 'login', '账号登录', 'Account Sign In', ''),
  ('action', 'logout', '退出登录', 'Sign Out', ''),
  ('action', 'refresh', '刷新令牌', 'Refresh Token', ''),
  ('action', 'reset', '恢复默认', 'Restore Defaults', ''),
  ('action', 'reset_password', '重置密码', 'Reset Password', ''),
  ('action', 'change_password', '修改密码', 'Change Password', ''),
  ('action', 'change_email', '修改邮箱', 'Change Email', ''),
  ('action', 'change_mobile', '修改手机', 'Change Mobile', ''),
  ('action', 'change_contact', '修改联系方式', 'Change Contact Info', ''),
  ('action', 'force_logout', '强制下线', 'Force Sign Out', ''),
  ('action', 'impersonate', '模拟登录', 'Impersonate', ''),
  ('action', 'revoke_impersonation', '撤销模拟登录', 'Revoke Impersonation', ''),
  ('action', 'unbind_oauth', '解绑社交账号', 'Unbind Social Account', ''),
  ('action', 'switch_tenant', '切换租户', 'Switch Tenant', ''),
  ('action', 'execute', '执行请求', 'Execute Request', '')
ON CONFLICT (kind, code) DO UPDATE
  SET label_zh = EXCLUDED.label_zh,
      label_en = EXCLUDED.label_en,
      owner_plugin = EXCLUDED.owner_plugin;

CREATE OR REPLACE FUNCTION public.dragz_audit_module_valid(p_module text)
RETURNS boolean
LANGUAGE sql
STABLE
SET search_path = public, pg_temp
AS $fn$
  SELECT EXISTS (
    SELECT 1 FROM public.sys_audit_catalog
    WHERE kind = 'module' AND code = p_module
  );
$fn$;

CREATE OR REPLACE FUNCTION public.dragz_audit_action_valid(p_action text)
RETURNS boolean
LANGUAGE sql
STABLE
SET search_path = public, pg_temp
AS $fn$
  SELECT EXISTS (
    SELECT 1 FROM public.sys_audit_catalog
    WHERE kind = 'action' AND code = p_action
  );
$fn$;

ALTER TABLE public.sys_operation_log
  DROP CONSTRAINT IF EXISTS ck_sys_operation_log_module_catalog;
ALTER TABLE public.sys_operation_log
  ADD CONSTRAINT ck_sys_operation_log_module_catalog
  CHECK (public.dragz_audit_module_valid(module));

ALTER TABLE public.sys_operation_log
  DROP CONSTRAINT IF EXISTS ck_sys_operation_log_action_catalog;
ALTER TABLE public.sys_operation_log
  ADD CONSTRAINT ck_sys_operation_log_action_catalog
  CHECK (public.dragz_audit_action_valid(action));

GRANT SELECT, INSERT, UPDATE, DELETE ON public.sys_audit_catalog TO dragz_platform;

COMMIT;
