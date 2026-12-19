-- Mail configuration invariants:
--   many accounts may coexist, none (and no default) is required, at most one
--   default exists and it must stay enabled. Unlike storage, an empty set is a
--   valid state: mail-only features simply refuse to send until one exists.
--
-- Delivery history is independent of the configuration record. mail_config_id
-- is kept for reference, but the account name is snapshotted onto each log row
-- so deleting (or later purging) an account never rewrites history.
BEGIN;

-- Repair legacy databases where direct SQL left more than one default or a
-- disabled default. Keep the oldest default; re-enable it so a usable sender
-- remains. No "at least one" trigger: zero configurations is allowed.
UPDATE public.sys_mail_config
SET is_default = FALSE
WHERE is_default = TRUE
  AND deleted_at IS NULL
  AND id <> (
    SELECT MIN(id) FROM public.sys_mail_config
    WHERE is_default = TRUE AND deleted_at IS NULL
  );

UPDATE public.sys_mail_config
SET enabled = TRUE
WHERE is_default = TRUE AND deleted_at IS NULL AND enabled = FALSE;

CREATE UNIQUE INDEX IF NOT EXISTS uk_mail_config_default
  ON public.sys_mail_config ((is_default))
  WHERE is_default = TRUE AND deleted_at IS NULL;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'ck_mail_config_default_enabled'
      AND conrelid = 'public.sys_mail_config'::regclass
  ) THEN
    ALTER TABLE public.sys_mail_config
      ADD CONSTRAINT ck_mail_config_default_enabled
      CHECK (NOT is_default OR enabled);
  END IF;
END $$;

-- Snapshot column: no FK, no ON DELETE action. Existing rows get the current
-- account name; new writes carry the name from the config that actually sent.
ALTER TABLE public.sys_mail_log
  ADD COLUMN IF NOT EXISTS mail_config_name VARCHAR(128) NOT NULL DEFAULT '';

UPDATE public.sys_mail_log l
SET mail_config_name = LEFT(c.name, 128)
FROM public.sys_mail_config c
WHERE c.id = l.mail_config_id
  AND l.mail_config_name = '';

COMMIT;
