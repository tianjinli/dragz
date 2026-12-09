-- name: StmtSelectSysLoginLog
SELECT id, username, nickname, ip, created_at
FROM (
  SELECT DISTINCT ON (lower(l.username))
    l.id, l.username, COALESCE(u.nickname, '') AS nickname, l.ip, l.created_at
  FROM sys_login_log l
  LEFT JOIN sys_user u ON u.deleted_at IS NULL
    AND (u.id = l.user_id OR (l.user_id IS NULL AND u.username = l.username))
  WHERE l.success = TRUE
  ORDER BY lower(l.username), l.created_at DESC, l.id DESC
) latest
ORDER BY created_at DESC, id DESC
LIMIT $1

-- name: StmtSelectSysLoginLog2
SELECT l.id, l.username, COALESCE(u.nickname, '') AS nickname, l.ip, l.created_at
FROM sys_login_log l
LEFT JOIN sys_user u ON u.deleted_at IS NULL AND u.id = l.user_id
WHERE l.user_id = $1 AND l.success = TRUE
ORDER BY l.created_at DESC, l.id DESC
LIMIT 1

-- name: StmtSelectGenerateSeries
SELECT to_char(d.day, 'MM-DD') AS label,
  COUNT(v.id)::bigint AS count, COUNT(DISTINCT v.user_id)::bigint AS unique_count
FROM generate_series(CURRENT_DATE - INTERVAL '29 days', CURRENT_DATE, INTERVAL '1 day') d(day)
LEFT JOIN sys_page_view v ON v.created_at >= d.day AND v.created_at < d.day + INTERVAL '1 day'
GROUP BY d.day ORDER BY d.day

-- name: StmtSelectCreatedAt
SELECT to_char((FLOOR(EXTRACT(HOUR FROM created_at) / 2) * 2)::int, 'FM00') AS label,
  COUNT(*)::bigint AS count, 0::bigint AS unique_count
FROM sys_page_view
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY 1 ORDER BY 1

-- name: DashboardLastLoginSelectSysTenantMember
SELECT COUNT(*) FROM sys_tenant_member m
INNER JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.tenant_id = $1


-- name: StmtSelectAccessTerminals
SELECT CASE
  WHEN lower(user_agent) LIKE '%iphone%' THEN 'iphone'
  WHEN lower(user_agent) LIKE '%android%' THEN 'android'
  WHEN lower(user_agent) LIKE '%windows%' OR lower(user_agent) LIKE '%mac os x%'
    OR lower(user_agent) LIKE '%macintosh%' OR lower(user_agent) LIKE '%linux%'
    OR lower(user_agent) LIKE '%x11%' THEN 'pc'
  ELSE 'other' END AS label, COUNT(*)::bigint AS count, 0::bigint AS unique_count
FROM sys_page_view
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY 1 ORDER BY 2 DESC

-- name: StmtSelectAccessBrowsers
SELECT CASE
  WHEN lower(user_agent) LIKE '%edg/%' OR lower(user_agent) LIKE '%edge/%' THEN 'edge'
  WHEN lower(user_agent) LIKE '%quark%' THEN 'quark'
  WHEN lower(user_agent) LIKE '%opr/%' OR lower(user_agent) LIKE '%opera%' THEN 'opera'
  WHEN lower(user_agent) LIKE '%firefox/%' THEN 'firefox'
  WHEN lower(user_agent) LIKE '%chrome/%' THEN 'chrome'
  WHEN lower(user_agent) LIKE '%safari/%' THEN 'safari'
  ELSE 'other' END AS label, COUNT(*)::bigint AS count, 0::bigint AS unique_count
FROM sys_page_view
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY 1 ORDER BY 2 DESC
