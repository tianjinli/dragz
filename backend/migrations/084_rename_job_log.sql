-- Align the scheduled-job attempt log with its parent table name:
--   sys_job_log -> sys_scheduled_job_log
--
-- Idempotent on purpose: the application bootstrap performs the same rename on
-- startup for databases created before this migration existed.
DO $$
BEGIN
  IF to_regclass('sys_job_log') IS NOT NULL
     AND to_regclass('sys_scheduled_job_log') IS NULL THEN
    ALTER TABLE sys_job_log RENAME TO sys_scheduled_job_log;
  END IF;
END $$;
