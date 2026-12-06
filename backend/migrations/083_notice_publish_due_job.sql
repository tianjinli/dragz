-- 083: auto-publish scheduled notices (2026-12-06).
--
-- A draft may carry a future publish_at. Previously nothing promoted it to
-- published, so the due-notify dispatcher never saw it. This job flips due
-- drafts every minute; notice.notify_due then pushes them to their audience.
-- Idempotent: safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, status, next_run_at)
SELECT
  '自动发布到期公告', 'notice.publish_due',
  '* * * * *', '{}'::jsonb, 60, 1, 1, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'notice.publish_due' AND deleted_at IS NULL
);

COMMIT;
