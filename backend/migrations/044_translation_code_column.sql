-- 044: name the translation record by its code (2026-11-30).
--
-- The key column introduced in 043 is really the code of the preset entity the
-- translation belongs to (menu.<code>, perm.<code>, dict.<type>.<value>). Name
-- it accordingly so the delete endpoint and the management page speak the same
-- language. The unique constraint keeps its historical name; renaming a column
-- already updates its definitions in PostgreSQL.
--
-- Guarded so the file is safe on installations whose schema never had the
-- intermediate "key" name.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'key'
  ) THEN
    ALTER TABLE sys_translation RENAME COLUMN "key" TO code;
  END IF;
END $$;

COMMIT;
