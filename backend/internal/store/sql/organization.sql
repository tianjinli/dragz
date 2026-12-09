-- name: UpdateDepartmentSelectSysDepartment
SELECT leader_user_id FROM sys_department
WHERE id = $1 AND deleted_at IS NULL

-- name: validateDepartmentLeaderSelectSysUser
SELECT enabled FROM sys_user
WHERE id = $1 AND deleted_at IS NULL

-- name: assertDepartmentChainEnabledSelectSysDepartment
SELECT COUNT(*) FROM sys_department
WHERE deleted_at IS NULL AND enabled = FALSE
  AND id = ANY(string_to_array($1, ',')::bigint[])

