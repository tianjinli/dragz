-- 042: make translations global (2026-11-30).
--
-- sys_translation used to carry a tenant_id with a platform default (tenant 0)
-- and per-tenant overrides. Translation management is now a single shared
-- catalog: one row per (entity_key, lang), no inherited defaults, no RLS and
-- no tenant-scoped save/delete. This migration collapses the old rows, keeping
-- the highest tenant_id (the row that used to win at runtime), then drops the
-- column and rebuilds the unique key / language index.
--
-- The DO block makes the migration safe on installations whose schema never
-- had the column (fresh installs built from schema/tables.sql).

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'tenant_id'
  ) THEN
    DELETE FROM sys_translation t
    USING (
      SELECT entity_key, lang, MAX(tenant_id) AS keep_tenant
      FROM sys_translation
      GROUP BY entity_key, lang
      HAVING count(*) > 1
    ) d
    WHERE t.entity_key = d.entity_key
      AND t.lang = d.lang
      AND t.tenant_id < d.keep_tenant;

    ALTER TABLE sys_translation DROP CONSTRAINT IF EXISTS uk_translation_entity_lang;
    DROP INDEX IF EXISTS idx_translation_lang;
    ALTER TABLE sys_translation DROP COLUMN tenant_id;

    IF NOT EXISTS (
      SELECT 1 FROM pg_constraint
      WHERE conname = 'uk_translation_entity_lang'
        AND conrelid = 'sys_translation'::regclass
    ) THEN
      ALTER TABLE sys_translation
        ADD CONSTRAINT uk_translation_entity_lang UNIQUE (entity_key, lang);
    END IF;

    CREATE INDEX IF NOT EXISTS idx_translation_lang ON sys_translation (lang);
  END IF;
END $$;

COMMIT;
