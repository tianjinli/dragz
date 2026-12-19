-- 050: make scheduled jobs platform-wide (2026-12-01).
--
-- sys_scheduled_job / sys_job_log used to carry tenant_id with per-tenant RLS,
-- composite FKs and a unique key on (tenant_id, code). Jobs are now one shared
-- catalog like dictionaries and translations: one row per code, no tenant_id,
-- no RLS. Maintenance handlers that touch tenant tables run with RLS bypass
-- and clean every tenant in one pass.
--
-- Existing data is merged: for each code the live job from the highest tenant
-- id wins, job_log rows are repointed to it, then duplicates are dropped.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_scheduled_job'
      AND column_name = 'tenant_id'
  ) THEN
    ALTER TABLE sys_job_log DROP CONSTRAINT IF EXISTS fk_job_log_job_tenant;
    ALTER TABLE sys_scheduled_job DROP CONSTRAINT IF EXISTS uk_scheduled_job_code;
    ALTER TABLE sys_scheduled_job DROP CONSTRAINT IF EXISTS uk_scheduled_job_tenant_id;
    DROP INDEX IF EXISTS uk_scheduled_job_code;
    DROP INDEX IF EXISTS uk_scheduled_job_tenant_id;
    DROP INDEX IF EXISTS idx_job_log_tenant_job;

    -- Repoint every log at the surviving job for its code.
    WITH keep AS (
      SELECT id,
        FIRST_VALUE(id) OVER (
          PARTITION BY code
          ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
        ) AS keep_id
      FROM sys_scheduled_job
    )
    UPDATE sys_job_log jl
       SET job_id = k.keep_id,
           tenant_id = j.tenant_id
      FROM keep k
      JOIN sys_scheduled_job j ON j.id = k.keep_id
     WHERE jl.job_id = k.id
       AND jl.job_id <> k.keep_id;

    DELETE FROM sys_scheduled_job j
     USING (
       SELECT id,
         FIRST_VALUE(id) OVER (
           PARTITION BY code
           ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
         ) AS keep_id
       FROM sys_scheduled_job
     ) k
     WHERE j.id = k.id
       AND j.id <> k.keep_id;

    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_scheduled_job;
    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_job_log;
    DROP POLICY IF EXISTS tenant_isolation ON sys_scheduled_job;
    DROP POLICY IF EXISTS tenant_isolation ON sys_job_log;
    ALTER TABLE sys_scheduled_job NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_scheduled_job DISABLE ROW LEVEL SECURITY;
    ALTER TABLE sys_job_log NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_job_log DISABLE ROW LEVEL SECURITY;

    ALTER TABLE sys_scheduled_job DROP COLUMN tenant_id;
    ALTER TABLE sys_job_log DROP COLUMN tenant_id;

    CREATE UNIQUE INDEX uk_scheduled_job_code
      ON sys_scheduled_job (code) WHERE deleted_at IS NULL;
    CREATE INDEX IF NOT EXISTS idx_job_log_job
      ON sys_job_log (job_id, started_at);
    ALTER TABLE sys_job_log ADD CONSTRAINT fk_job_log_job
      FOREIGN KEY (job_id) REFERENCES sys_scheduled_job (id) ON DELETE CASCADE;
  END IF;
END $$;

COMMIT;
