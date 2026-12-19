-- name: CreatePendingFile :one
INSERT INTO sys_file
  (storage_id, original_name, object_key, extension, mime_type, size, access_type, status, uploader_id,
   created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $8, $8)
RETURNING id;

-- name: CompleteFile :execrows
UPDATE sys_file SET status = 'ready', sha256 = $1, uploaded_at = NOW()
WHERE id = $2 AND status = 'pending';

-- name: FailFile :exec
UPDATE sys_file SET status = 'failed', purge_error = $1
WHERE id = $2 AND status = 'pending';

-- name: GetFileByID :one
SELECT f.id, f.storage_id, s.name AS storage_name, s.storage_type,
  f.original_name, f.object_key, f.extension, f.mime_type, f.size, f.sha256, f.access_type, f.status,
  f.quota_consumed,
  f.uploader_id, COALESCE(u.nickname, '') AS uploader_name, f.uploaded_at, f.recycle_at, f.purge_after,
  ((SELECT COUNT(*) FROM sys_file_reference fr WHERE fr.file_id = f.id)
    + (SELECT COUNT(*) FROM sys_user au WHERE au.avatar_file_id = f.id AND au.deleted_at IS NULL))::bigint AS reference_count,
  f.created_at, f.updated_at
FROM sys_file f
INNER JOIN sys_storage_config s ON s.id = f.storage_id
LEFT JOIN sys_user u ON u.id = f.uploader_id
WHERE f.id = $1 AND f.deleted_at IS NULL;

-- name: MarkFileQuotaConsumed :exec
-- Flags that this file's bytes were charged against the tenant's storage
-- quota, so the delete path releases exactly what it consumed (089).
UPDATE sys_file SET quota_consumed = TRUE WHERE id = $1;

-- name: DeleteFileReferences :exec
DELETE FROM sys_file_reference WHERE file_id = $1;

-- name: PurgeFileRecord :execrows
UPDATE sys_file SET deleted_at = NOW(), status = 'purged'
WHERE id = $1 AND status IN ('ready', 'recycled', 'failed') AND deleted_at IS NULL;

-- name: RenameFile :execrows
-- 行内改名只动展示名；updated_at 由 trg_touch_updated_at 触发器维护。
UPDATE sys_file SET original_name = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: AddFileReference :one
INSERT INTO sys_file_reference (file_id, business_type, business_id, field_name, created_by)
SELECT sqlc.arg(file_id), sqlc.arg(business_type), sqlc.arg(business_id), sqlc.arg(field_name), sqlc.arg(created_by)
FROM sys_file f
WHERE f.id = sqlc.arg(file_id) AND f.status = 'ready' AND f.deleted_at IS NULL
RETURNING id;

-- name: DeleteFileReference :execrows
DELETE FROM sys_file_reference WHERE id = $1;

-- name: ListFileReferences :many
SELECT fr.id, fr.file_id, fr.business_type, fr.business_id, fr.field_name, fr.created_by, fr.created_at,
  CASE
    WHEN fr.business_type IN ('user', 'user_avatar') THEN COALESCE(bu.nickname, fr.business_id)
    ELSE fr.business_id
  END::text AS business_name
FROM sys_file_reference fr
LEFT JOIN sys_user bu ON fr.business_type IN ('user', 'user_avatar')
  AND bu.id::text = fr.business_id AND bu.deleted_at IS NULL
WHERE fr.file_id = $1
ORDER BY fr.id;

-- name: ListAvatarReferences :many
SELECT u.id AS user_id, COALESCE(u.nickname, u.username) AS nickname
FROM sys_user u
WHERE u.avatar_file_id = $1 AND u.deleted_at IS NULL
ORDER BY u.id;

-- name: ClearAvatarFileByFileID :exec
-- Detaches profiles pointing at a purged file so no user row keeps a dead
-- avatar reference after deletion (runs inside PurgeFileRecord's tx).
UPDATE sys_user SET avatar_file_id = NULL WHERE avatar_file_id = $1;

-- name: ListFileBusinessTypes :many
SELECT DISTINCT business_type
FROM sys_file_reference
ORDER BY business_type;

-- name: FileReadyStats :one
SELECT
  COUNT(*)::bigint AS total_count,
  COALESCE(SUM(size), 0)::bigint AS total_bytes,
  COUNT(*) FILTER (WHERE mime_type LIKE 'image/%')::bigint AS image_count,
  COUNT(*) FILTER (WHERE
    mime_type LIKE 'application/pdf%'
    OR mime_type LIKE 'application/msword%'
    OR mime_type LIKE 'application/vnd.%'
    OR mime_type LIKE 'text/%'
  )::bigint AS document_count
FROM sys_file
WHERE deleted_at IS NULL AND status = 'ready'
  AND object_key NOT LIKE '_storage-test/%';
-- sqlc maps pg int8 to uint64; store layer converts to signed stats.

-- name: CountFilesFiltered :one
SELECT COUNT(*)
FROM sys_file f
INNER JOIN sys_storage_config s ON s.id = f.storage_id
LEFT JOIN sys_user u ON u.id = f.uploader_id
WHERE f.deleted_at IS NULL
  AND f.object_key NOT LIKE '_storage-test/%'
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR f.original_name LIKE sqlc.narg('keyword_pattern') ESCAPE '\')
  AND (sqlc.narg('mime_pattern')::text IS NULL OR f.mime_type LIKE sqlc.narg('mime_pattern'))
  AND (sqlc.narg('status')::text IS NULL OR f.status = sqlc.narg('status'))
  AND (sqlc.narg('exclude_status')::text IS NULL OR f.status <> sqlc.narg('exclude_status'))
  AND (sqlc.narg('uploader_id')::bigint IS NULL OR f.uploader_id = sqlc.narg('uploader_id'))
  AND (sqlc.narg('uploader_pattern')::text IS NULL OR (
    u.nickname LIKE sqlc.narg('uploader_pattern') ESCAPE '\'
    OR u.username LIKE sqlc.narg('uploader_pattern') ESCAPE '\'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR f.uploaded_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR f.uploaded_at <= sqlc.narg('created_to'))
  AND (sqlc.narg('file_category')::text IS NULL OR (
    (sqlc.narg('file_category') = 'image' AND f.mime_type LIKE 'image/%')
    OR (sqlc.narg('file_category') = 'document' AND (
      f.mime_type LIKE 'application/pdf%'
      OR f.mime_type LIKE 'application/msword%'
      OR f.mime_type LIKE 'application/vnd.%'
      OR f.mime_type LIKE 'text/%'))
    OR (sqlc.narg('file_category') = 'other' AND NOT (
      f.mime_type LIKE 'image/%'
      OR f.mime_type LIKE 'application/pdf%'
      OR f.mime_type LIKE 'application/msword%'
      OR f.mime_type LIKE 'application/vnd.%'
      OR f.mime_type LIKE 'text/%'))
  ))
  AND (sqlc.narg('business_type')::text IS NULL OR (
    (sqlc.narg('business_type') = 'user_avatar' AND EXISTS (
      SELECT 1 FROM sys_user au WHERE au.avatar_file_id = f.id AND au.deleted_at IS NULL))
    OR EXISTS (
      SELECT 1 FROM sys_file_reference fr
      WHERE fr.file_id = f.id AND fr.business_type = sqlc.narg('business_type'))
  ));

-- name: ListFilesFiltered :many
SELECT f.id, f.storage_id, s.name AS storage_name, s.storage_type,
  f.original_name, f.extension, f.mime_type, f.size, f.sha256, f.access_type, f.status,
  f.uploader_id, COALESCE(u.nickname, '') AS uploader_name, f.uploaded_at, f.recycle_at, f.purge_after,
  ((SELECT COUNT(*) FROM sys_file_reference fr WHERE fr.file_id = f.id)
    + (SELECT COUNT(*) FROM sys_user au WHERE au.avatar_file_id = f.id AND au.deleted_at IS NULL))::bigint AS reference_count,
  COALESCE(biz.business_type, '') AS business_type,
  COALESCE(biz.business_id, '') AS business_id,
  COALESCE(biz.business_name, '') AS business_name,
  COALESCE(biz.field_name, '') AS field_name,
  f.created_at
FROM sys_file f
INNER JOIN sys_storage_config s ON s.id = f.storage_id
LEFT JOIN sys_user u ON u.id = f.uploader_id
LEFT JOIN LATERAL (
  SELECT x.business_type, x.business_id, x.field_name,
    CASE
      WHEN x.business_type IN ('user', 'user_avatar') THEN COALESCE(bu.nickname, x.business_id)
      ELSE x.business_id
    END::text AS business_name
  FROM (
    SELECT fr.business_type, fr.business_id, fr.field_name, 1 AS ord
    FROM sys_file_reference fr
    WHERE fr.file_id = f.id
    UNION ALL
    SELECT 'user_avatar', au.id::text, 'avatar', 0
    FROM sys_user au
    WHERE au.avatar_file_id = f.id AND au.deleted_at IS NULL
  ) x
  LEFT JOIN sys_user bu ON x.business_type IN ('user', 'user_avatar')
    AND bu.id::text = x.business_id AND bu.deleted_at IS NULL
  ORDER BY x.ord, x.business_type, x.business_id
  LIMIT 1
) biz ON TRUE
WHERE f.deleted_at IS NULL
  AND f.object_key NOT LIKE '_storage-test/%'
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR f.original_name LIKE sqlc.narg('keyword_pattern') ESCAPE '\')
  AND (sqlc.narg('mime_pattern')::text IS NULL OR f.mime_type LIKE sqlc.narg('mime_pattern'))
  AND (sqlc.narg('status')::text IS NULL OR f.status = sqlc.narg('status'))
  AND (sqlc.narg('exclude_status')::text IS NULL OR f.status <> sqlc.narg('exclude_status'))
  AND (sqlc.narg('uploader_id')::bigint IS NULL OR f.uploader_id = sqlc.narg('uploader_id'))
  AND (sqlc.narg('uploader_pattern')::text IS NULL OR (
    u.nickname LIKE sqlc.narg('uploader_pattern') ESCAPE '\'
    OR u.username LIKE sqlc.narg('uploader_pattern') ESCAPE '\'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR f.uploaded_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR f.uploaded_at <= sqlc.narg('created_to'))
  AND (sqlc.narg('file_category')::text IS NULL OR (
    (sqlc.narg('file_category') = 'image' AND f.mime_type LIKE 'image/%')
    OR (sqlc.narg('file_category') = 'document' AND (
      f.mime_type LIKE 'application/pdf%'
      OR f.mime_type LIKE 'application/msword%'
      OR f.mime_type LIKE 'application/vnd.%'
      OR f.mime_type LIKE 'text/%'))
    OR (sqlc.narg('file_category') = 'other' AND NOT (
      f.mime_type LIKE 'image/%'
      OR f.mime_type LIKE 'application/pdf%'
      OR f.mime_type LIKE 'application/msword%'
      OR f.mime_type LIKE 'application/vnd.%'
      OR f.mime_type LIKE 'text/%'))
  ))
  AND (sqlc.narg('business_type')::text IS NULL OR (
    (sqlc.narg('business_type') = 'user_avatar' AND EXISTS (
      SELECT 1 FROM sys_user au WHERE au.avatar_file_id = f.id AND au.deleted_at IS NULL))
    OR EXISTS (
      SELECT 1 FROM sys_file_reference fr
      WHERE fr.file_id = f.id AND fr.business_type = sqlc.narg('business_type'))
  ))
ORDER BY f.created_at DESC, f.id DESC
LIMIT $1 OFFSET $2;
