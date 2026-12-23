-- Let compiled-in plugins contribute tenant-overridable settings without
-- changing core config handlers or the tenant-settings page. owner_plugin marks
-- declarative rows ('' = core); plugin_meta carries the validation bounds and
-- the localized section label so both the API and the form can render unknown
-- keys generically. Idempotent.
BEGIN;

ALTER TABLE public.sys_config
  ADD COLUMN IF NOT EXISTS owner_plugin VARCHAR(32) NOT NULL DEFAULT '';

ALTER TABLE public.sys_config
  ADD COLUMN IF NOT EXISTS plugin_meta JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE INDEX IF NOT EXISTS idx_sys_config_owner_plugin
  ON public.sys_config (owner_plugin)
  WHERE owner_plugin <> '';

COMMIT;
