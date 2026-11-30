-- 043: simplify the translation record (2026-11-30).
--
-- sys_translation no longer keeps a source hash: staleness was a review aid
-- tied to a schema column, and the management page now shows only the current
-- Chinese source next to the English value. The entity key is renamed to
-- "key", which is what the delete-by-key endpoint and the list response call
-- it. The unique constraint keeps its historical name so existing installs do
-- not have to rebuild it.
--
-- Guarded so the file is safe on databases whose schema never had the old
-- column names (fresh installs built from schema/tables.sql).

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_translation DROP COLUMN IF EXISTS source_hash;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'entity_key'
  ) THEN
    ALTER TABLE sys_translation RENAME COLUMN entity_key TO "key";
  END IF;
END $$;

COMMIT;
