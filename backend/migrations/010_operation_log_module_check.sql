-- Enforce the closed operation-log catalogue at the database boundary.
--
-- This is the P2 capstone after removing the generic "system" fallback:
--   module / action must belong to internal/auditlog.Modules() / Actions(),
--   which is also the source of the values listed below. On a fresh database
--   the table is empty when this migration runs. On an existing database run
--   `go run ./cmd/audit-backfill -dsn ... -apply -add-check` BEFORE deploying
--   this migration; otherwise historical coarse rows will make startup fail
--   until they are classified by hand.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conrelid = 'public.sys_operation_log'::regclass
      AND conname = 'ck_sys_operation_log_module_catalog'
  ) THEN
    ALTER TABLE public.sys_operation_log
      ADD CONSTRAINT ck_sys_operation_log_module_catalog
      CHECK (module IN (
        'auth.session', 'auth.profile', 'auth.password', 'auth.contact', 'auth.register',
        'system.user', 'system.department', 'system.position', 'system.role', 'system.menu',
        'system.dict', 'system.config', 'system.translation', 'system.notice', 'system.file',
        'system.member', 'system.session', 'system.job', 'system.plugin', 'system.tenantconfig',
        'system.mail_template', 'system.sms_template',
        'platform.tenant', 'platform.plan'
      ));
  END IF;
END $$;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conrelid = 'public.sys_operation_log'::regclass
      AND conname = 'ck_sys_operation_log_action_catalog'
  ) THEN
    ALTER TABLE public.sys_operation_log
      ADD CONSTRAINT ck_sys_operation_log_action_catalog
      CHECK (action IN (
        'create', 'update', 'delete', 'batch_delete', 'batch_update',
        'publish', 'revoke', 'grant', 'invite', 'upload', 'import', 'export',
        'login', 'logout', 'refresh', 'reset', 'reset_password', 'change_password',
        'change_email', 'change_mobile', 'change_contact', 'force_logout',
        'impersonate', 'revoke_impersonation', 'unbind_oauth', 'switch_tenant',
        'execute'
      ));
  END IF;
END $$;

COMMIT;
