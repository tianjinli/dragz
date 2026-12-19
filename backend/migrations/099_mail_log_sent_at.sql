-- 099: mail log records the send-attempt start time (2026-12-16).
--
-- created_at is the row-write time, which trails the attempt by the whole
-- SMTP conversation (noticeable on a slow relay). sent_at records when the
-- system started trying to deliver; NULL for rows written before 099.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_mail_log
  ADD COLUMN IF NOT EXISTS sent_at TIMESTAMPTZ NULL;

COMMIT;
