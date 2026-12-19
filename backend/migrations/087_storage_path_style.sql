-- 087: S3 path_style + avatar lookup index (2026-11-30).
--
-- Formerly 047_file_asset_menu.sql. The number was shared with
-- 047_drop_generic_dicts.sql; the prefix has to be unique. The change is an
-- additive column and index, so running it after every earlier file is safe.
--
-- Idempotent: existing databases also receive these via bootstrapStatements.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_storage_config
  ADD COLUMN IF NOT EXISTS path_style BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_user_avatar_file
  ON sys_user (avatar_file_id)
  WHERE avatar_file_id IS NOT NULL;

COMMIT;
