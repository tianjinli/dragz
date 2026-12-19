-- name: CreateNotification :one
INSERT INTO sys_notification (user_id, channel, title, content, biz_type, biz_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, user_id, channel, title, content, biz_type, biz_id, read_at, created_at;

-- name: ListMyNotifications :many
SELECT id, user_id, channel, title, content, biz_type, biz_id, read_at, created_at
FROM sys_notification
WHERE user_id = sqlc.arg(user_id)
  AND (NOT sqlc.arg(unread_only)::boolean OR read_at IS NULL)
  AND (sqlc.narg(channel)::text IS NULL OR channel = sqlc.narg(channel))
ORDER BY created_at DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: CountMyNotifications :one
SELECT COUNT(*) FROM sys_notification
WHERE user_id = sqlc.arg(user_id)
  AND (NOT sqlc.arg(unread_only)::boolean OR read_at IS NULL)
  AND (sqlc.narg(channel)::text IS NULL OR channel = sqlc.narg(channel));

-- name: MarkNotificationRead :execrows
UPDATE sys_notification
SET read_at = NOW()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND read_at IS NULL;

-- name: MarkAllNotificationsRead :execrows
UPDATE sys_notification
SET read_at = NOW()
WHERE user_id = sqlc.arg(user_id) AND read_at IS NULL
  AND (sqlc.narg(channel)::text IS NULL OR channel = sqlc.narg(channel));

-- name: GetNotificationForUser :one
SELECT id, user_id, channel, title, content, biz_type, biz_id, read_at, created_at
FROM sys_notification
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: CountUnreadNotifications :one
SELECT COUNT(*) FROM sys_notification
WHERE user_id = sqlc.arg(user_id) AND read_at IS NULL;

-- name: ListNoticeAudienceUserIDs :many
-- Inverse of NoticeAllowedForUser: the active users a published notice targets.
SELECT u.id
FROM sys_user u
WHERE u.deleted_at IS NULL AND u.enabled = TRUE
  AND EXISTS (
    SELECT 1 FROM sys_notice n
    WHERE n.id = sqlc.arg(notice_id)
      AND n.deleted_at IS NULL
      AND n.status = 'published'
      AND n.publish_at <= NOW()
      AND (
        n.target_type = 'all'
        OR (n.target_type = 'user' AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(u.id))
        OR (n.target_type = 'department' AND EXISTS (
          SELECT 1 FROM sys_tenant_member m
          WHERE m.user_id = u.id AND m.tenant_id = n.tenant_id
            AND m.department_id IS NOT NULL
            AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(m.department_id)))
        OR (n.target_type = 'role' AND EXISTS (
          SELECT 1 FROM sys_user_role ur
          WHERE ur.user_id = u.id
            AND COALESCE(n.target_ids, '[]'::jsonb) @> jsonb_build_array(ur.role_id)))
      )
  );
