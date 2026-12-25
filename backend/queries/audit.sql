-- name: InsertOperationLog :exec
INSERT INTO sys_operation_log
  (user_id, username, module, action, permission, method, path, target_type,
   target_id, target_name, request_id, ip, user_agent, success, status_code, duration_ms,
   before_json, after_json, error_code, error_message, created_by)
VALUES (NULLIF(sqlc.arg(user_id)::bigint, 0), sqlc.arg(username), sqlc.arg(module), sqlc.arg(action),
  sqlc.arg(permission), sqlc.arg(method), sqlc.arg(path), sqlc.arg(target_type),
  sqlc.arg(target_id), sqlc.arg(target_name), sqlc.arg(request_id), sqlc.arg(ip), sqlc.arg(user_agent),
  sqlc.arg(success), sqlc.arg(status_code), sqlc.arg(duration_ms),
  sqlc.narg(before_json), sqlc.narg(after_json),
  sqlc.arg(error_code), sqlc.arg(error_message), COALESCE(sqlc.arg(user_id)::bigint, 0));

-- name: GetDashboardSummary :one
-- Users and sessions follow the tenant: sys_user is a global table, so tenant
-- membership must be part of the count (same rule as CountUsersFiltered), and
-- sys_refresh_token has no RLS policy. A NULL tenant_id is the platform view
-- used for super admins. Tokens issued before 017 have no tenant recorded and
-- are therefore excluded from tenant-scoped session counts.
SELECT
  (SELECT COUNT(*) FROM sys_user u
    WHERE u.deleted_at IS NULL
      AND (sqlc.narg('tenant_id')::bigint IS NULL OR EXISTS (
        SELECT 1 FROM sys_tenant_member m
        WHERE m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id') AND m.enabled = TRUE
      ))) AS users,
  (SELECT COUNT(*) FROM sys_user u
    WHERE u.deleted_at IS NULL AND u.enabled = TRUE
      AND (sqlc.narg('tenant_id')::bigint IS NULL OR EXISTS (
        SELECT 1 FROM sys_tenant_member m
        WHERE m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id') AND m.enabled = TRUE
      ))) AS enabled_users,
  (SELECT COUNT(*) FROM sys_refresh_token rt
    WHERE rt.revoked_at IS NULL AND rt.expires_at > NOW()
      AND (sqlc.narg('tenant_id')::bigint IS NULL OR rt.tenant_id = sqlc.narg('tenant_id')::bigint)) AS online_sessions,
  (SELECT COUNT(*) FROM sys_department WHERE deleted_at IS NULL) AS departments,
  (SELECT COUNT(*) FROM sys_role WHERE deleted_at IS NULL) AS roles,
  (SELECT COUNT(*) FROM sys_file WHERE deleted_at IS NULL AND status = 'ready') AS files,
  (SELECT COALESCE(SUM(size), 0)::bigint FROM sys_file WHERE deleted_at IS NULL AND status = 'ready') AS storage_bytes,
  public.dragz_count_unread_notices(sqlc.arg('user_id')::bigint) AS unread_notices,
  public.dragz_count_unread_notifications(sqlc.arg('user_id')::bigint) AS unread_notifications,
  (SELECT COUNT(*) FROM sys_login_log WHERE success = TRUE AND created_at >= CURRENT_DATE) AS today_logins,
  (SELECT COUNT(*) FROM sys_login_log WHERE success = FALSE AND created_at >= CURRENT_DATE) AS today_failures;

-- name: ListLoginTrendLast7Days :many
SELECT TO_CHAR(created_at::date, 'YYYY-MM-DD') AS date, success, COUNT(*) AS count
FROM sys_login_log
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY created_at::date, success
ORDER BY created_at::date;

-- name: CountOnlineUsersFiltered :one
-- One row per account that still has at least one live refresh token.
-- Location filters map ipgeo kinds onto IP-class predicates (location is not stored).
SELECT COUNT(*) FROM (
  SELECT DISTINCT ON (rt.user_id)
    COALESCE(rt.last_used_at, rt.created_at) AS last_login_at
  FROM sys_refresh_token rt
  INNER JOIN sys_user u ON u.id = rt.user_id
  WHERE rt.revoked_at IS NULL AND rt.expires_at > NOW() AND u.deleted_at IS NULL
    -- NULL tenant_id = platform view (super admins see every tenant); a
    -- non-platform caller only sees tokens issued under their tenant.
    AND (sqlc.narg('tenant_id')::bigint IS NULL OR rt.tenant_id = sqlc.narg('tenant_id')::bigint)
    AND (sqlc.narg('username_pattern')::text IS NULL OR u.username LIKE sqlc.narg('username_pattern'))
    AND (sqlc.narg('nickname_pattern')::text IS NULL OR u.nickname LIKE sqlc.narg('nickname_pattern'))
    AND (sqlc.narg('ip_pattern')::text IS NULL OR rt.ip LIKE sqlc.narg('ip_pattern'))
    AND (sqlc.narg('location_none')::boolean IS NOT TRUE)
    AND (
      sqlc.narg('location_any')::boolean IS NOT TRUE
      OR (
        (sqlc.narg('location_private')::boolean IS TRUE AND (
          rt.ip LIKE '10.%'
          OR rt.ip LIKE '192.168.%'
          OR rt.ip ~ '^172\.(1[6-9]|2[0-9]|3[0-1])\.'))
        OR (sqlc.narg('location_loopback')::boolean IS TRUE AND (
          rt.ip LIKE '127.%' OR rt.ip = '::1'))
        OR (sqlc.narg('location_link_local')::boolean IS TRUE AND (
          rt.ip LIKE '169.254.%' OR lower(rt.ip) LIKE 'fe80:%'))
        OR (sqlc.narg('location_unspecified')::boolean IS TRUE AND (
          rt.ip IN ('0.0.0.0', '::')))
        OR (sqlc.narg('location_public')::boolean IS TRUE AND NOT (
          rt.ip LIKE '10.%'
          OR rt.ip LIKE '192.168.%'
          OR rt.ip ~ '^172\.(1[6-9]|2[0-9]|3[0-1])\.'
          OR rt.ip LIKE '127.%'
          OR rt.ip = '::1'
          OR rt.ip LIKE '169.254.%'
          OR lower(rt.ip) LIKE 'fe80:%'
          OR rt.ip IN ('0.0.0.0', '::')))
      )
    )
  ORDER BY rt.user_id, COALESCE(rt.last_used_at, rt.created_at) DESC
) online
WHERE (sqlc.narg('login_from')::timestamptz IS NULL OR last_login_at >= sqlc.narg('login_from'))
  AND (sqlc.narg('login_to')::timestamptz IS NULL OR last_login_at <= sqlc.narg('login_to'));

-- name: ListOnlineUsersFiltered :many
-- Latest live session per account, plus how many tokens that account still holds.
SELECT * FROM (
  SELECT DISTINCT ON (rt.user_id)
    rt.id, rt.user_id, u.username, u.nickname,
    rt.device_id, rt.device_name, rt.login_method, rt.ip, rt.user_agent, rt.expires_at,
    rt.last_used_at, rt.created_at,
    (SELECT COUNT(*)::bigint FROM sys_refresh_token t
      WHERE t.user_id = rt.user_id AND t.revoked_at IS NULL AND t.expires_at > NOW()
        AND (sqlc.narg('tenant_id')::bigint IS NULL OR t.tenant_id = sqlc.narg('tenant_id')::bigint)) AS token_count
  FROM sys_refresh_token rt
  INNER JOIN sys_user u ON u.id = rt.user_id
  WHERE rt.revoked_at IS NULL AND rt.expires_at > NOW() AND u.deleted_at IS NULL
    -- NULL tenant_id = platform view (super admins see every tenant); a
    -- non-platform caller only sees tokens issued under their tenant.
    AND (sqlc.narg('tenant_id')::bigint IS NULL OR rt.tenant_id = sqlc.narg('tenant_id')::bigint)
    AND (sqlc.narg('username_pattern')::text IS NULL OR u.username LIKE sqlc.narg('username_pattern'))
    AND (sqlc.narg('nickname_pattern')::text IS NULL OR u.nickname LIKE sqlc.narg('nickname_pattern'))
    AND (sqlc.narg('ip_pattern')::text IS NULL OR rt.ip LIKE sqlc.narg('ip_pattern'))
    AND (sqlc.narg('location_none')::boolean IS NOT TRUE)
    AND (
      sqlc.narg('location_any')::boolean IS NOT TRUE
      OR (
        (sqlc.narg('location_private')::boolean IS TRUE AND (
          rt.ip LIKE '10.%'
          OR rt.ip LIKE '192.168.%'
          OR rt.ip ~ '^172\.(1[6-9]|2[0-9]|3[0-1])\.'))
        OR (sqlc.narg('location_loopback')::boolean IS TRUE AND (
          rt.ip LIKE '127.%' OR rt.ip = '::1'))
        OR (sqlc.narg('location_link_local')::boolean IS TRUE AND (
          rt.ip LIKE '169.254.%' OR lower(rt.ip) LIKE 'fe80:%'))
        OR (sqlc.narg('location_unspecified')::boolean IS TRUE AND (
          rt.ip IN ('0.0.0.0', '::')))
        OR (sqlc.narg('location_public')::boolean IS TRUE AND NOT (
          rt.ip LIKE '10.%'
          OR rt.ip LIKE '192.168.%'
          OR rt.ip ~ '^172\.(1[6-9]|2[0-9]|3[0-1])\.'
          OR rt.ip LIKE '127.%'
          OR rt.ip = '::1'
          OR rt.ip LIKE '169.254.%'
          OR lower(rt.ip) LIKE 'fe80:%'
          OR rt.ip IN ('0.0.0.0', '::')))
      )
    )
  ORDER BY rt.user_id, COALESCE(rt.last_used_at, rt.created_at) DESC
) online
WHERE (sqlc.narg('login_from')::timestamptz IS NULL OR COALESCE(last_used_at, created_at) >= sqlc.narg('login_from'))
  AND (sqlc.narg('login_to')::timestamptz IS NULL OR COALESCE(last_used_at, created_at) <= sqlc.narg('login_to'))
ORDER BY COALESCE(last_used_at, created_at) DESC
LIMIT $1 OFFSET $2;

-- name: CountSessionsByUser :one
-- tenant_id follows the online-users page: NULL = platform view.
SELECT COUNT(*)
FROM sys_refresh_token rt
INNER JOIN sys_user u ON u.id = rt.user_id
WHERE rt.user_id = $1
  AND rt.revoked_at IS NULL AND rt.expires_at > NOW() AND u.deleted_at IS NULL
  AND (sqlc.narg('tenant_id')::bigint IS NULL OR rt.tenant_id = sqlc.narg('tenant_id')::bigint)
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (
    rt.ip LIKE sqlc.narg('keyword_pattern')
    OR rt.device_name LIKE sqlc.narg('keyword_pattern')
    OR rt.user_agent LIKE sqlc.narg('keyword_pattern')));

-- name: ListSessionsByUser :many
-- tenant_id follows the online-users page: NULL = platform view.
SELECT rt.id, rt.user_id, u.username, u.nickname,
  rt.device_id, rt.device_name, rt.login_method, rt.ip, rt.user_agent, rt.expires_at,
  rt.last_used_at, rt.created_at
FROM sys_refresh_token rt
INNER JOIN sys_user u ON u.id = rt.user_id
WHERE rt.user_id = $1
  AND rt.revoked_at IS NULL AND rt.expires_at > NOW() AND u.deleted_at IS NULL
  AND (sqlc.narg('tenant_id')::bigint IS NULL OR rt.tenant_id = sqlc.narg('tenant_id')::bigint)
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (
    rt.ip LIKE sqlc.narg('keyword_pattern')
    OR rt.device_name LIKE sqlc.narg('keyword_pattern')
    OR rt.user_agent LIKE sqlc.narg('keyword_pattern')))
ORDER BY COALESCE(rt.last_used_at, rt.created_at) DESC
LIMIT $2 OFFSET $3;

-- name: GetSessionByID :one
SELECT rt.id, rt.user_id, u.username, u.nickname,
  rt.device_id, rt.device_name, rt.login_method, rt.ip, rt.user_agent, rt.expires_at,
  rt.last_used_at, rt.created_at
FROM sys_refresh_token rt
INNER JOIN sys_user u ON u.id = rt.user_id
WHERE rt.id = $1 AND u.deleted_at IS NULL
LIMIT 1;

-- name: CountLoginLogsFiltered :one
SELECT COUNT(*) FROM sys_login_log l
WHERE (sqlc.narg('keyword_pattern')::text IS NULL OR (
    l.username LIKE sqlc.narg('keyword_pattern')
    OR l.ip LIKE sqlc.narg('keyword_pattern')
    OR l.failure_reason LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('success')::boolean IS NULL OR l.success = sqlc.narg('success'))
  AND (sqlc.narg('username_pattern')::text IS NULL OR l.username LIKE sqlc.narg('username_pattern'))
  AND (sqlc.narg('ip_pattern')::text IS NULL OR l.ip LIKE sqlc.narg('ip_pattern'))
  AND (sqlc.narg('login_method')::text IS NULL OR l.login_method = sqlc.narg('login_method'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR l.created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR l.created_at <= sqlc.narg('created_to'));

-- name: ListLoginLogsFiltered :many
SELECT l.id, l.user_id, l.username, l.login_method, l.success,
  l.failure_reason, l.ip, l.location, l.user_agent, l.is_suspicious, l.created_at,
  COALESCE(u.nickname, '') AS nickname
FROM sys_login_log l
LEFT JOIN sys_user u ON u.deleted_at IS NULL
  AND (u.id = l.user_id OR (l.user_id IS NULL AND u.username = l.username))
WHERE (sqlc.narg('keyword_pattern')::text IS NULL OR (
    l.username LIKE sqlc.narg('keyword_pattern')
    OR l.ip LIKE sqlc.narg('keyword_pattern')
    OR l.failure_reason LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('success')::boolean IS NULL OR l.success = sqlc.narg('success'))
  AND (sqlc.narg('username_pattern')::text IS NULL OR l.username LIKE sqlc.narg('username_pattern'))
  AND (sqlc.narg('ip_pattern')::text IS NULL OR l.ip LIKE sqlc.narg('ip_pattern'))
  AND (sqlc.narg('login_method')::text IS NULL OR l.login_method = sqlc.narg('login_method'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR l.created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR l.created_at <= sqlc.narg('created_to'))
ORDER BY l.created_at DESC, l.id DESC
LIMIT $1 OFFSET $2;

-- resolved_module / resolved_action mirror auditlog.ResolveStored so that
-- module/action filters and the displayed labels agree on historical rows.
-- valid_modules / valid_actions come from auditlog.ModuleCodes() and
-- auditlog.ActionCodes() to avoid a drifting duplicate of the catalogues.
-- name: CountOperationLogsFiltered :one
WITH normalized AS (
  SELECT
    username, path, target_name, request_id, success, ip, permission, created_at,
    CASE
      WHEN replace(lower(btrim(module)), '-', '_') = ANY(sqlc.arg('valid_modules')::text[])
        THEN replace(lower(btrim(module)), '-', '_')
      WHEN split_part(btrim(permission), ':', 1) <> ''
       AND split_part(btrim(permission), ':', 2) <> ''
       AND replace(lower(split_part(btrim(permission), ':', 1) || '.' || split_part(btrim(permission), ':', 2)), '-', '_') = ANY(sqlc.arg('valid_modules')::text[])
        THEN replace(lower(split_part(btrim(permission), ':', 1) || '.' || split_part(btrim(permission), ':', 2)), '-', '_')
      WHEN position(':' in btrim(permission)) = 0 AND btrim(permission) <> ''
       AND replace(lower(btrim(permission)), '-', '_') = ANY(sqlc.arg('valid_modules')::text[])
        THEN replace(lower(btrim(permission)), '-', '_')
      ELSE replace(lower(btrim(module)), '-', '_')
    END::text AS resolved_module,
    CASE
      WHEN replace(lower(btrim(action)), '-', '_') IN ('unbind', 'social_unbind') THEN 'unbind_oauth'
      WHEN replace(lower(btrim(action)), '-', '_') = ANY(sqlc.arg('valid_actions')::text[])
        THEN replace(lower(btrim(action)), '-', '_')
      WHEN replace(lower(reverse(split_part(reverse(btrim(permission)), ':', 1))), '-', '_') = ANY(sqlc.arg('valid_actions')::text[])
        THEN replace(lower(reverse(split_part(reverse(btrim(permission)), ':', 1))), '-', '_')
      WHEN replace(lower(btrim(action)), '-', '_') IN ('', 'create_or_execute') THEN 'execute'
      ELSE replace(lower(btrim(action)), '-', '_')
    END::text AS resolved_action
  FROM sys_operation_log
)
SELECT COUNT(*) FROM normalized
WHERE (sqlc.narg('keyword_pattern')::text IS NULL OR (
    username LIKE sqlc.narg('keyword_pattern')
    OR path LIKE sqlc.narg('keyword_pattern')
    OR target_name LIKE sqlc.narg('keyword_pattern')
    OR request_id LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('module')::text IS NULL OR resolved_module = sqlc.narg('module'))
  AND (sqlc.narg('action')::text IS NULL OR resolved_action = sqlc.narg('action'))
  AND (sqlc.narg('success')::boolean IS NULL OR success = sqlc.narg('success'))
  AND (sqlc.narg('username_pattern')::text IS NULL OR username LIKE sqlc.narg('username_pattern'))
  AND (sqlc.narg('ip_pattern')::text IS NULL OR ip LIKE sqlc.narg('ip_pattern'))
  AND (sqlc.narg('permissions')::text[] IS NULL OR permission = ANY(sqlc.narg('permissions')::text[]))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR created_at <= sqlc.narg('created_to'));

-- name: ListOperationLogsFiltered :many
WITH normalized AS (
  SELECT
    id, user_id, username, permission, method, path, target_type, target_id,
    target_name, request_id, ip, user_agent, success, status_code, duration_ms,
    before_json, after_json, error_code, error_message, created_at,
    CASE
      WHEN replace(lower(btrim(module)), '-', '_') = ANY(sqlc.arg('valid_modules')::text[])
        THEN replace(lower(btrim(module)), '-', '_')
      WHEN split_part(btrim(permission), ':', 1) <> ''
       AND split_part(btrim(permission), ':', 2) <> ''
       AND replace(lower(split_part(btrim(permission), ':', 1) || '.' || split_part(btrim(permission), ':', 2)), '-', '_') = ANY(sqlc.arg('valid_modules')::text[])
        THEN replace(lower(split_part(btrim(permission), ':', 1) || '.' || split_part(btrim(permission), ':', 2)), '-', '_')
      WHEN position(':' in btrim(permission)) = 0 AND btrim(permission) <> ''
       AND replace(lower(btrim(permission)), '-', '_') = ANY(sqlc.arg('valid_modules')::text[])
        THEN replace(lower(btrim(permission)), '-', '_')
      ELSE replace(lower(btrim(module)), '-', '_')
    END::text AS resolved_module,
    CASE
      WHEN replace(lower(btrim(action)), '-', '_') IN ('unbind', 'social_unbind') THEN 'unbind_oauth'
      WHEN replace(lower(btrim(action)), '-', '_') = ANY(sqlc.arg('valid_actions')::text[])
        THEN replace(lower(btrim(action)), '-', '_')
      WHEN replace(lower(reverse(split_part(reverse(btrim(permission)), ':', 1))), '-', '_') = ANY(sqlc.arg('valid_actions')::text[])
        THEN replace(lower(reverse(split_part(reverse(btrim(permission)), ':', 1))), '-', '_')
      WHEN replace(lower(btrim(action)), '-', '_') IN ('', 'create_or_execute') THEN 'execute'
      ELSE replace(lower(btrim(action)), '-', '_')
    END::text AS resolved_action
  FROM sys_operation_log
)
SELECT id, user_id, username, resolved_module AS module, resolved_action AS action, permission,
  method, path, target_type, target_id, target_name, request_id, ip, user_agent,
  success, status_code, duration_ms,
  COALESCE(before_json, '{}'::jsonb) AS before_json,
  COALESCE(after_json, '{}'::jsonb) AS after_json,
  error_code, error_message, created_at
FROM normalized
WHERE (sqlc.narg('keyword_pattern')::text IS NULL OR (
    username LIKE sqlc.narg('keyword_pattern')
    OR path LIKE sqlc.narg('keyword_pattern')
    OR target_name LIKE sqlc.narg('keyword_pattern')
    OR request_id LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('module')::text IS NULL OR resolved_module = sqlc.narg('module'))
  AND (sqlc.narg('action')::text IS NULL OR resolved_action = sqlc.narg('action'))
  AND (sqlc.narg('success')::boolean IS NULL OR success = sqlc.narg('success'))
  AND (sqlc.narg('username_pattern')::text IS NULL OR username LIKE sqlc.narg('username_pattern'))
  AND (sqlc.narg('ip_pattern')::text IS NULL OR ip LIKE sqlc.narg('ip_pattern'))
  AND (sqlc.narg('permissions')::text[] IS NULL OR permission = ANY(sqlc.narg('permissions')::text[]))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR created_at <= sqlc.narg('created_to'))
ORDER BY id DESC
LIMIT $1 OFFSET $2;
