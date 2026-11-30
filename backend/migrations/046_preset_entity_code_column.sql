-- 046: name the preset entity column by its code (2026-11-30).
--
-- sys_translation stores the entity code (renamed in 044), but the catalog view
-- v_preset_entity still called the same value entity_key. Rename it so every
-- layer -- table, view, queries and handlers -- speaks "code".
--
-- Guarded: fresh installs already build the view with the new name from
-- schema/tables.sql, and the replace only runs where the old column exists.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'v_preset_entity'
      AND column_name = 'entity_key'
  ) THEN
    CREATE OR REPLACE VIEW v_preset_entity AS
      SELECT 'menu.' || code AS code, name AS source, updated_at FROM sys_menu
        WHERE deleted_at IS NULL AND type IN ('page', 'directory')
      UNION ALL
      SELECT 'perm.' || code, name, updated_at FROM sys_menu
        WHERE deleted_at IS NULL AND type = 'button'
      UNION ALL
      SELECT 'dict.' || dt.code || '.' || di.value, di.label, di.updated_at
        FROM sys_dict_item di JOIN sys_dict_type dt ON dt.id = di.dict_type_id
        WHERE di.deleted_at IS NULL AND dt.deleted_at IS NULL AND dt.is_system = TRUE;
  END IF;
END $$;

COMMIT;
