-- 098: mail log references the SMTP account that delivered it (2026-12-16).
--
-- sys_mail_log previously had no link to sys_mail_config, so with multiple
-- SMTP accounts an operator could not tell which account sent — or failed to
-- send — a message. mail_config_id records the sys_mail_config row used for
-- the attempt; 0 means unknown (legacy rows) or "no persisted account":
-- a skipped send with nothing configured, or the throwaway form-based test.
--
-- No FOREIGN KEY on purpose: the log is an audit trail and must survive even
-- if a config row were ever hard-deleted; the list page resolves the display
-- name through a LEFT JOIN that ignores deleted_at.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_mail_log
  ADD COLUMN IF NOT EXISTS mail_config_id BIGINT NOT NULL DEFAULT 0;

COMMIT;
