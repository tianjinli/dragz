-- Storage configuration invariants:
--   at least one active config, exactly one enabled default, and no state
--   without a storage target for new uploads.
--
-- The application layer enforces the same rules before writing; these
-- constraints keep them true for direct SQL and concurrent writers too.
BEGIN;

-- Repair legacy rows before adding the constraints. Keep the lowest id when a
-- broken database has more than one default; re-enable the surviving one when
-- a default was disabled.
UPDATE public.sys_storage_config
SET is_default = FALSE
WHERE is_default = TRUE
  AND deleted_at IS NULL
  AND id <> (
    SELECT MIN(id) FROM public.sys_storage_config
    WHERE is_default = TRUE AND deleted_at IS NULL
  );

UPDATE public.sys_storage_config
SET enabled = TRUE
WHERE is_default = TRUE AND deleted_at IS NULL AND enabled = FALSE;

-- At most one live default. The deferred trigger below supplies the "at least
-- one" half; together they make the default unique.
CREATE UNIQUE INDEX IF NOT EXISTS uk_storage_config_default
  ON public.sys_storage_config ((is_default))
  WHERE is_default = TRUE AND deleted_at IS NULL;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'ck_sys_storage_config_default_enabled'
      AND conrelid = 'public.sys_storage_config'::regclass
  ) THEN
    ALTER TABLE public.sys_storage_config
      ADD CONSTRAINT ck_sys_storage_config_default_enabled
      CHECK (NOT is_default OR enabled);
  END IF;
END $$;

-- Deferred so a single transaction may demote the old default before promoting
-- the replacement (create and set-default both do exactly that).
CREATE OR REPLACE FUNCTION public.ensure_default_storage_config()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM public.sys_storage_config
    WHERE is_default = TRUE AND enabled = TRUE AND deleted_at IS NULL
  ) THEN
    RAISE EXCEPTION 'at least one enabled default storage configuration is required';
  END IF;
  RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS trg_ensure_default_storage_config ON public.sys_storage_config;
CREATE CONSTRAINT TRIGGER trg_ensure_default_storage_config
AFTER INSERT OR UPDATE OF is_default, enabled, deleted_at OR DELETE
ON public.sys_storage_config
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION public.ensure_default_storage_config();

COMMIT;
