-- 097: sender display name / address on mail configs (2026-12-16).
--
-- 发件人 / 发件邮箱 let an SMTP account present a friendly From header and an
-- envelope address that differs from the auth username (some providers require
-- them to match, others allow an alias). Both are optional; when empty the
-- mailer keeps deriving the sender from the username as before.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_mail_config
  ADD COLUMN IF NOT EXISTS sender_name VARCHAR(128) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS sender_email VARCHAR(255) NOT NULL DEFAULT '';

COMMIT;
