-- 085: rename maintenance.cleanup_* job handlers to cleanup.* (2026-12-06).
--
-- Handler names are the allowlist key in jobs.RunHandler, so the stored rows
-- must move with the code. Bootstrap runs before migrations and already seeds
-- the new names, while migration 001 still inserts the old ones on a fresh
-- database; keep the oldest live row per handler so schedules and job logs
-- stay attached to one job and the newer duplicate is only tombstoned.
--
-- Idempotent: safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

UPDATE sys_scheduled_job
SET handler = 'cleanup.' || substring(handler from length('maintenance.cleanup_') + 1),
    updated_at = NOW()
WHERE handler LIKE 'maintenance.cleanup_%';

UPDATE sys_scheduled_job
SET deleted_at = NOW()
WHERE deleted_at IS NULL
  AND handler IN (
    'cleanup.refresh_tokens',
    'cleanup.audit_logs',
    'cleanup.failed_uploads',
    'cleanup.storage_test_files',
    'cleanup.orphan_files',
    'cleanup.job_logs'
  )
  AND id NOT IN (
    SELECT MIN(id)
    FROM sys_scheduled_job
    WHERE deleted_at IS NULL
      AND handler IN (
        'cleanup.refresh_tokens',
        'cleanup.audit_logs',
        'cleanup.failed_uploads',
        'cleanup.storage_test_files',
        'cleanup.orphan_files',
        'cleanup.job_logs'
      )
    GROUP BY handler
  );

COMMIT;
