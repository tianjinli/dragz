-- name: tenantAdminRoleIDSelectSysRole
SELECT id FROM sys_role
WHERE tenant_id = $1 AND code = $2 AND deleted_at IS NULL
LIMIT 1

-- name: createTenantAdminRoleInsertSysRole
INSERT INTO sys_role (tenant_id, code, name, data_scope, sort, status, is_system, remark)
VALUES ($1, $2, '租户管理员', 0, 0, 1, TRUE, '租户内置管理员角色')
ON CONFLICT DO NOTHING
RETURNING id

-- name: createTenantAdminRoleSelectSysRole
SELECT id FROM sys_role
WHERE tenant_id = $1 AND code = $2 AND deleted_at IS NULL
LIMIT 1

-- name: createTenantAdminRoleSelectSysTenantSubscription
SELECT COALESCE((
  SELECT s.plan_id FROM sys_tenant_subscription s
  WHERE s.tenant_id = $1 AND s.status IN ('trial', 'active', 'overdue')
  ORDER BY s.id DESC
  LIMIT 1
), 0)

-- name: ensureTenantAdminRoleInsertSysUserRole
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, role_id) DO NOTHING

-- name: revokeTenantAdminRoleDeleteSysUserRole
DELETE FROM sys_user_role
WHERE tenant_id = $1 AND user_id = $2 AND role_id = $3

