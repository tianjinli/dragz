-- 049: make dictionaries platform-wide (2026-12-01).
--
-- sys_dict_type / sys_dict_item used to carry tenant_id with per-tenant RLS,
-- unique keys and copies of the two built-in dictionaries in every tenant.
-- Dictionaries are now one shared catalog, like sys_menu and sys_translation:
-- one type per code, one item per (type, value), at most one default per type,
-- no tenant_id, no RLS, no per-tenant seeding.
--
-- Existing data is merged rather than dropped: for each code the live type
-- from the highest tenant id wins, all items are repointed to it, and duplicate
-- values / default flags are resolved deterministically (live rows first,
-- then lowest id). Business rows store dictionary *values*, not item ids, so
-- the merge does not change what they render.
--
-- The DO block makes the migration safe on installations whose schema never
-- had the column (fresh installs built from schema/tables.sql).

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- 047 added security_invoker only so the platform identity could see the
-- RLS-protected dictionary tables. Both joined tables are now global.
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM pg_class
    WHERE relname = 'v_preset_entity' AND relkind = 'v'
      AND relnamespace = 'public'::regnamespace
  ) THEN
    ALTER VIEW v_preset_entity RESET (security_invoker);
  END IF;
END $$;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_dict_type'
      AND column_name = 'tenant_id'
  ) THEN
    -- These constraints would reject the cross-tenant merge below. They are
    -- rebuilt in global form at the end of the block.
    ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS fk_dict_item_type_tenant;
    -- These keys exist as constraints on databases built from the old
    -- migrations and as partial indexes on ones built from schema/tables.sql.
    ALTER TABLE sys_dict_type DROP CONSTRAINT IF EXISTS uk_dict_type_code;
    ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_value;
    ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_default;
    ALTER TABLE sys_dict_type DROP CONSTRAINT IF EXISTS uk_dict_type_tenant_id;
    DROP INDEX IF EXISTS uk_dict_type_code;
    DROP INDEX IF EXISTS uk_dict_item_value;
    DROP INDEX IF EXISTS uk_dict_item_default;
    DROP INDEX IF EXISTS uk_dict_type_tenant_id;

    -- Repoint every item at the surviving type for its code.
    WITH keep AS (
      SELECT id,
        FIRST_VALUE(id) OVER (
          PARTITION BY code
          ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
        ) AS keep_id
      FROM sys_dict_type
    )
    UPDATE sys_dict_item di
       SET dict_type_id = k.keep_id
      FROM keep k
     WHERE di.dict_type_id = k.id
       AND di.dict_type_id <> k.keep_id;

    -- A live item supersedes a tombstone with the same value; equal rows keep
    -- the lowest id, which is what the UI already rendered as the default.
    DELETE FROM sys_dict_item di
     USING sys_dict_item live
     WHERE live.dict_type_id = di.dict_type_id
       AND live.value = di.value
       AND live.deleted_at IS NULL
       AND di.deleted_at IS NOT NULL;

    DELETE FROM sys_dict_item di
     USING sys_dict_item older
     WHERE older.dict_type_id = di.dict_type_id
       AND older.value = di.value
       AND older.id < di.id;

    DELETE FROM sys_dict_type d
     USING (
       SELECT id,
         FIRST_VALUE(id) OVER (
           PARTITION BY code
           ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
         ) AS keep_id
       FROM sys_dict_type
     ) k
     WHERE d.id = k.id
       AND d.id <> k.keep_id;

    -- Merging tenants can leave several default flags in one type.
    UPDATE sys_dict_item di
       SET is_default = FALSE
     WHERE di.is_default
       AND di.deleted_at IS NULL
       AND di.id <> (
         SELECT keep.id FROM sys_dict_item keep
          WHERE keep.dict_type_id = di.dict_type_id
            AND keep.is_default
            AND keep.deleted_at IS NULL
          ORDER BY keep.sort, keep.id
          LIMIT 1
       );

    -- The tenant trigger would read NEW.tenant_id on every future insert.
    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_dict_type;
    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_dict_item;
    DROP POLICY IF EXISTS tenant_isolation ON sys_dict_type;
    DROP POLICY IF EXISTS tenant_isolation ON sys_dict_item;
    ALTER TABLE sys_dict_type NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_dict_type DISABLE ROW LEVEL SECURITY;
    ALTER TABLE sys_dict_item NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_dict_item DISABLE ROW LEVEL SECURITY;

    ALTER TABLE sys_dict_type DROP COLUMN tenant_id;
    ALTER TABLE sys_dict_item DROP COLUMN tenant_id;

    CREATE UNIQUE INDEX uk_dict_type_code
      ON sys_dict_type (code) WHERE deleted_at IS NULL;
    CREATE UNIQUE INDEX uk_dict_item_value
      ON sys_dict_item (dict_type_id, value) WHERE deleted_at IS NULL;
    CREATE UNIQUE INDEX uk_dict_item_default
      ON sys_dict_item (dict_type_id) WHERE is_default = TRUE AND deleted_at IS NULL;
    ALTER TABLE sys_dict_item ADD CONSTRAINT fk_dict_item_type
      FOREIGN KEY (dict_type_id) REFERENCES sys_dict_type (id) ON DELETE CASCADE;
  END IF;
END $$;

COMMIT;
