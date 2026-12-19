-- 075: keep a short mail-body preview on each audit row (2026-12-05).
--
-- The error text stays for the failed-status tooltip, but the list shows a
-- content column instead. Existing rows keep an empty preview.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_mail_log
  ADD COLUMN IF NOT EXISTS content TEXT NOT NULL DEFAULT '';

COMMIT;
