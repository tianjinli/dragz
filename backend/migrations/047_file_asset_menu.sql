-- 047: S3 path_style + avatar lookup index (2026-11-30).
--
-- Menu structure stays under 系统管理 / 配置管理 (unchanged). This migration only
-- adds storage path_style for MinIO-compatible S3 and indexes avatar_file_id for
-- business-object resolution on the file list.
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
