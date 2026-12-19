-- 101: widen sys_mail_log.template_code to match sys_mail_template.code (100).
--
-- 100 created sys_mail_template.code as VARCHAR(100) but snapshotted the code
-- onto sys_mail_log.template_code as VARCHAR(64): a registered code longer
-- than 64 characters would fail every mail-log write. Idempotent: re-running
-- the ALTER is a no-op once the column already has the target type.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_mail_log ALTER COLUMN template_code TYPE VARCHAR(100);

COMMIT;
