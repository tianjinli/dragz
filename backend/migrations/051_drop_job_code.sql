-- 051: drop the scheduled-job code column (2026-12-01).
--
-- Job codes used to be the identity of a job: the scheduler keyed its entries
-- by code and translations were filed under job.<code>. Row id is already the
-- primary key and the only stable identity now, so both anchors move to
-- job.<id> before the column is removed. Job names stay translatable; the
-- scheduler switches its entry registry to id in the same release.
--
-- Idempotent: safe to re-run against a database where the column is gone.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_scheduled_job'
      AND column_name = 'code'
  ) THEN
    -- A target translation may already exist under job.<id> (for example a
    -- rerun of this migration). Keep that one and drop the stale code key.
    DELETE FROM sys_translation target
     USING sys_translation source
      JOIN sys_scheduled_job j ON source.code = 'job.' || j.code
     WHERE target.code = 'job.' || j.id::text
       AND target.lang = source.lang;

    UPDATE sys_translation t
       SET code = 'job.' || j.id::text
      FROM sys_scheduled_job j
     WHERE t.code = 'job.' || j.code;

    DELETE FROM sys_translation_hidden_code target
     USING sys_translation_hidden_code source
      JOIN sys_scheduled_job j ON source.code = 'job.' || j.code
     WHERE target.code = 'job.' || j.id::text;

    UPDATE sys_translation_hidden_code h
       SET code = 'job.' || j.id::text
      FROM sys_scheduled_job j
     WHERE h.code = 'job.' || j.code;

    -- The view must stop selecting the column before DROP COLUMN, otherwise
    -- Postgres refuses with a dependency error (or drops it with CASCADE).
    CREATE OR REPLACE VIEW v_preset_source_row AS
      SELECT 'menu'::text AS namespace, id, code AS code, name AS source,
             ''::text AS remark
      FROM sys_menu WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'role', id, code, name, remark FROM sys_role WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'dept', id, code, name, '' FROM sys_department WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'post', id, code, name, remark FROM sys_position WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'job', id, id::text, name, '' FROM sys_scheduled_job WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'storage', id, storage_type, name, '' FROM sys_storage_config
        WHERE deleted_at IS NULL;

    ALTER TABLE sys_scheduled_job DROP CONSTRAINT IF EXISTS uk_scheduled_job_code;
    DROP INDEX IF EXISTS uk_scheduled_job_code;
    ALTER TABLE sys_scheduled_job DROP COLUMN code;
  END IF;
END $$;

COMMIT;
