-- 102: drop sys_mail_config.test_to (2026-12-17).
--
-- A test send now goes to the account's own sender address (发件邮箱, falling
-- back to the username-derived sender), so a separate test recipient column is
-- dead weight. Idempotent.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_mail_config DROP COLUMN IF EXISTS test_to;

COMMIT;
