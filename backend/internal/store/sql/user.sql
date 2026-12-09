-- name: addTenantMemberInsertSysTenantMember
INSERT INTO sys_tenant_member (tenant_id, user_id, department_id, is_tenant_admin, enabled,
  created_by, updated_by)
VALUES ($1, $2, $3, FALSE, TRUE, $4, $4)
ON CONFLICT (tenant_id, user_id) DO UPDATE
SET department_id = EXCLUDED.department_id,
    updated_at = NOW(),
    updated_by = EXCLUDED.updated_by

-- name: UpdateUserSelectSysTenantMember
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateUserSelectSysTenantMember2
SELECT department_id FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2

-- name: memberRoleIDsSelectSysUserRole
SELECT role_id FROM sys_user_role
WHERE tenant_id = $1 AND user_id = $2 ORDER BY role_id

-- name: memberPositionIDsSelectSysUserPosition
SELECT position_id FROM sys_user_position
WHERE tenant_id = $1 AND user_id = $2 ORDER BY position_id


-- name: ColumnEnabledSelect
SELECT enabled FROM %s WHERE id = $1 AND deleted_at IS NULL
