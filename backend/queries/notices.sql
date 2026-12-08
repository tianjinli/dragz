-- name: BackfillLegacyNoticeNotified :execrows
UPDATE sys_notice
SET notified_at = COALESCE(publish_at, updated_at, created_at)
WHERE deleted_at IS NULL
  AND status = 'published'
  AND notified_at IS NULL
  AND publish_at IS NOT NULL
  AND publish_at <= NOW() - INTERVAL '2 minutes';

-- name: CountMyNotices :one
SELECT COUNT(*) FROM sys_notice n
WHERE n.deleted_at IS NULL AND n.status = 'published' AND n.publish_at <= NOW()
  AND (n.target_type = 'all'
    OR (n.target_type = 'user' AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(sqlc.arg(user_id)::bigint))
    OR (n.target_type = 'department' AND EXISTS(
      SELECT 1 FROM sys_tenant_member m
      WHERE m.user_id = sqlc.arg(user_id) AND m.tenant_id = n.tenant_id
        AND m.department_id IS NOT NULL
        AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(m.department_id)))
    OR (n.target_type = 'role' AND EXISTS(
      SELECT 1 FROM sys_user_role ur WHERE ur.user_id = sqlc.arg(user_id) AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(ur.role_id))))
  AND (NOT sqlc.arg('unread_only')::boolean OR NOT EXISTS (
    SELECT 1 FROM sys_notice_read nr WHERE nr.notice_id = n.id AND nr.user_id = sqlc.arg(user_id)));

-- name: CountNoticesFiltered :one
SELECT COUNT(*) FROM sys_notice n
WHERE n.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL
       OR n.title LIKE sqlc.narg('keyword_pattern')
       OR n.content LIKE sqlc.narg('keyword_pattern'))
  AND (sqlc.narg('status')::text IS NULL OR n.status = sqlc.narg('status'))
  AND (sqlc.narg('scheduled')::boolean IS NULL
       OR (sqlc.narg('scheduled')::boolean IS TRUE
           AND n.status = 'published' AND n.publish_at > NOW())
       OR (sqlc.narg('scheduled')::boolean IS FALSE
           AND NOT (n.status = 'published' AND n.publish_at > NOW())))
  AND (sqlc.narg('notice_type')::text IS NULL
       OR n.notice_type = sqlc.narg('notice_type')
       OR (sqlc.narg('notice_type') = 'announcement' AND n.notice_type = 'notice'))
  AND (sqlc.narg('priority')::text IS NULL OR n.priority = sqlc.narg('priority'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR n.created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR n.created_at <= sqlc.narg('created_to'));

-- name: CreateNotice :one
INSERT INTO sys_notice
  (title, notice_type, priority, content, target_type, target_ids, status,
   is_pinned, publish_at, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, 'draft', $7, $8, $9, $9)
RETURNING id;

-- name: GetNoticeDetail :one
SELECT n.id, n.title, n.notice_type, n.priority, n.content,
  n.target_type, COALESCE(n.target_ids, '[]'::jsonb) AS target_ids, n.status, n.is_pinned,
  n.publish_at, n.published_by, n.notified_at, n.revoked_at, n.revoked_by,
  n.created_by, COALESCE(u.nickname, '') AS creator_name,
  COALESCE(p.nickname, '') AS publisher_name,
  COALESCE(r.nickname, '') AS revoker_name,
  n.updated_by, COALESCE(ub.nickname, '') AS updater_name,
  EXISTS(SELECT 1 FROM sys_notice_read nr WHERE nr.notice_id = n.id AND nr.user_id = $1) AS is_read,
  (SELECT COUNT(*) FROM sys_notice_read nr WHERE nr.notice_id = n.id) AS read_count,
  n.created_at, n.updated_at
FROM sys_notice n
LEFT JOIN sys_user u ON u.id = n.created_by
LEFT JOIN sys_user p ON p.id = n.published_by
LEFT JOIN sys_user r ON r.id = n.revoked_by
LEFT JOIN sys_user ub ON ub.id = n.updated_by
WHERE n.id = $2 AND n.deleted_at IS NULL;

-- name: ListDueNoticesForNotify :many
SELECT n.id, n.tenant_id, n.title, n.notice_type, n.priority, n.content, n.target_type, n.publish_at, n.published_by,
  COALESCE(p.nickname, '') AS publisher_name,
  COALESCE(p.avatar_file_id, 0) AS publisher_avatar_file_id
FROM sys_notice n
LEFT JOIN sys_user p ON p.id = n.published_by
WHERE n.deleted_at IS NULL
  AND n.status = 'published'
  AND n.publish_at IS NOT NULL
  AND n.publish_at <= NOW()
  AND n.notified_at IS NULL
ORDER BY n.publish_at ASC
LIMIT $1;

-- name: ListMyNotices :many
SELECT n.id, n.title, n.notice_type, n.priority, n.content,
  n.target_type, COALESCE(n.target_ids, '[]'::jsonb) AS target_ids, n.status, n.is_pinned,
  n.publish_at, n.published_by, n.created_by, COALESCE(u.nickname, '') AS creator_name,
  COALESCE(p.nickname, '') AS publisher_name,
  COALESCE(p.avatar_file_id, 0) AS publisher_avatar_file_id,
  EXISTS(SELECT 1 FROM sys_notice_read nr WHERE nr.notice_id = n.id AND nr.user_id = sqlc.arg(user_id)) AS is_read,
  (SELECT nr.read_at FROM sys_notice_read nr WHERE nr.notice_id = n.id AND nr.user_id = sqlc.arg(user_id) LIMIT 1) AS read_at,
  n.created_at, n.updated_at
FROM sys_notice n
LEFT JOIN sys_user u ON u.id = n.created_by
LEFT JOIN sys_user p ON p.id = n.published_by
WHERE n.deleted_at IS NULL AND n.status = 'published' AND n.publish_at <= NOW()
  AND (n.target_type = 'all'
    OR (n.target_type = 'user' AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(sqlc.arg(user_id)::bigint))
    OR (n.target_type = 'department' AND EXISTS(
      SELECT 1 FROM sys_tenant_member m
      WHERE m.user_id = sqlc.arg(user_id) AND m.tenant_id = n.tenant_id
        AND m.department_id IS NOT NULL
        AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(m.department_id)))
    OR (n.target_type = 'role' AND EXISTS(
      SELECT 1 FROM sys_user_role ur WHERE ur.user_id = sqlc.arg(user_id) AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(ur.role_id))))
  AND (NOT sqlc.arg('unread_only')::boolean OR NOT EXISTS (
    SELECT 1 FROM sys_notice_read nr WHERE nr.notice_id = n.id AND nr.user_id = sqlc.arg(user_id)))
ORDER BY n.is_pinned DESC, n.publish_at DESC
LIMIT $1 OFFSET $2;

-- name: ListNoticesFiltered :many
SELECT n.id, n.title, n.notice_type, n.priority,
  n.target_type, COALESCE(n.target_ids, '[]'::jsonb) AS target_ids, n.status, n.is_pinned,
  n.publish_at, n.published_by, n.created_by, COALESCE(u.nickname, '') AS creator_name,
  COALESCE(p.nickname, '') AS publisher_name,
  (SELECT COUNT(*) FROM sys_notice_read nr WHERE nr.notice_id = n.id) AS read_count,
  n.created_at, n.updated_at
FROM sys_notice n
LEFT JOIN sys_user u ON u.id = n.created_by
LEFT JOIN sys_user p ON p.id = n.published_by
WHERE n.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL
       OR n.title LIKE sqlc.narg('keyword_pattern')
       OR n.content LIKE sqlc.narg('keyword_pattern'))
  AND (sqlc.narg('status')::text IS NULL OR n.status = sqlc.narg('status'))
  AND (sqlc.narg('scheduled')::boolean IS NULL
       OR (sqlc.narg('scheduled')::boolean IS TRUE
           AND n.status = 'published' AND n.publish_at > NOW())
       OR (sqlc.narg('scheduled')::boolean IS FALSE
           AND NOT (n.status = 'published' AND n.publish_at > NOW())))
  AND (sqlc.narg('notice_type')::text IS NULL
       OR n.notice_type = sqlc.narg('notice_type')
       OR (sqlc.narg('notice_type') = 'announcement' AND n.notice_type = 'notice'))
  AND (sqlc.narg('priority')::text IS NULL OR n.priority = sqlc.narg('priority'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR n.created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR n.created_at <= sqlc.narg('created_to'))
-- 管理端列表默认按创建时间倒序；置顶只影响用户侧 ListMyNotices 的排序。
ORDER BY n.created_at DESC
LIMIT $1 OFFSET $2;

-- name: MarkNoticeNotified :execrows
UPDATE sys_notice SET notified_at = NOW()
WHERE id = $1 AND deleted_at IS NULL AND notified_at IS NULL;

-- name: MarkNoticeRead :exec
INSERT INTO sys_notice_read (notice_id, user_id)
VALUES ($1, $2)
ON CONFLICT (notice_id, user_id) DO NOTHING;

-- name: NoticeAllowedForUser :one
SELECT EXISTS(
  SELECT 1 FROM sys_notice n WHERE n.id = sqlc.arg(notice_id) AND n.deleted_at IS NULL
    AND n.status = 'published' AND n.publish_at <= NOW()
    AND (n.target_type = 'all'
      OR (n.target_type = 'user' AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(sqlc.arg(user_id)::bigint))
      OR (n.target_type = 'department' AND EXISTS(
        SELECT 1 FROM sys_tenant_member m
        WHERE m.user_id = sqlc.arg(user_id) AND m.tenant_id = n.tenant_id
          AND m.department_id IS NOT NULL
          AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(m.department_id)))
      OR (n.target_type = 'role' AND EXISTS(
        SELECT 1 FROM sys_user_role ur WHERE ur.user_id = sqlc.arg(user_id) AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(ur.role_id))))
);

-- name: PublishNotice :execrows
-- Keep a scheduled (future) publish_at; only backfill when none was planned.
UPDATE sys_notice SET status = 'published',
  publish_at = COALESCE(publish_at, NOW()), published_by = $1, revoked_at = NULL,
  notified_at = NULL, updated_by = $1
WHERE id = $2 AND deleted_at IS NULL AND status = 'draft';

-- name: RevokeNotice :execrows
UPDATE sys_notice SET status = 'revoked', revoked_at = NOW(), revoked_by = $2, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL AND status = 'published';

-- name: SoftDeleteNotice :execrows
UPDATE sys_notice SET deleted_at = NOW(), updated_by = $2
WHERE id = $1 AND deleted_at IS NULL AND status IN ('draft', 'revoked');

-- name: UpdateNoticeDraft :execrows
UPDATE sys_notice SET title = $1, notice_type = $2,
  priority = $3, content = $4, target_type = $5, target_ids = $6, is_pinned = $7, publish_at = $8,
  updated_by = $9
WHERE id = $10 AND deleted_at IS NULL AND status = 'draft';
