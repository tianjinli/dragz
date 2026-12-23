-- Social binding event queries (sys_social_bind_log). Provider config changes
-- are NOT stored here — those routes land in the operation log automatically.

-- name: LogSocialBindLogInsert
INSERT INTO sys_social_bind_log (
    tenant_id, event, provider_id, provider_type, provider_name,
    user_id, username, external_user_id, success, failure_reason,
    ip, location, user_agent, device_name, created_by
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)

-- name: ListSocialBindLogsCount
SELECT COUNT(*) FROM sys_social_bind_log
WHERE event IN ('login', 'bind', 'unbind')
  AND ($1 = '' OR event = $1)
  AND ($2 = '' OR provider_type = $2)
  AND ($3 = '' OR success::text = $3)
  AND ($4 = '' OR username ILIKE '%' || $4 || '%'
       OR external_user_id ILIKE '%' || $4 || '%')

-- name: ListSocialBindLogsRows
SELECT id, tenant_id, event, provider_id, provider_type, provider_name,
       user_id, username, external_user_id, success, failure_reason,
       ip, location, user_agent, device_name, created_at, created_by
FROM sys_social_bind_log
WHERE event IN ('login', 'bind', 'unbind')
  AND ($1 = '' OR event = $1)
  AND ($2 = '' OR provider_type = $2)
  AND ($3 = '' OR success::text = $3)
  AND ($4 = '' OR username ILIKE '%' || $4 || '%'
       OR external_user_id ILIKE '%' || $4 || '%')
ORDER BY created_at DESC, id DESC
LIMIT $5 OFFSET $6
