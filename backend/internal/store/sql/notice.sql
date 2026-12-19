-- name: ValidateNoticeTargetsSelectSysUser
SELECT COUNT(*)
FROM sys_user u
JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.enabled = TRUE
 AND ($1::bigint IS NULL OR m.tenant_id = $1::bigint)
WHERE u.id = ANY($2::bigint[])
  AND u.deleted_at IS NULL AND u.enabled = TRUE

-- name: ValidateNoticeTargetsSelectSysDepartment
SELECT COUNT(*)
FROM sys_department d
WHERE d.id = ANY($2::bigint[])
  AND d.deleted_at IS NULL AND d.enabled = TRUE
  AND ($1::bigint IS NULL OR d.tenant_id = $1::bigint)

-- name: ValidateNoticeTargetsSelectSysRole
SELECT COUNT(*)
FROM sys_role r
WHERE r.id = ANY($2::bigint[])
  AND r.deleted_at IS NULL AND r.enabled = TRUE
  AND ($1::bigint IS NULL OR r.tenant_id = $1::bigint)

