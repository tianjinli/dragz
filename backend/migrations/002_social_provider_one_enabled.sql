-- At most one enabled social config per (user_type, provider_type).
--
-- Several configs of the same provider type may coexist (credentials rotation,
-- staging app), but only one may be enabled for a given account type at a time.
-- Disabled and soft-deleted rows are excluded by the partial index, so an
-- operator can disable the old config and then enable the new one, or delete a
-- config and recreate it. Idempotent: a crash between applying the file and
-- recording it in schema_migration can replay this file safely.
BEGIN;

CREATE UNIQUE INDEX IF NOT EXISTS uk_social_provider_one_enabled
  ON public.sys_social_provider (user_type, provider_type)
  WHERE enabled AND deleted_at IS NULL;

COMMIT;
