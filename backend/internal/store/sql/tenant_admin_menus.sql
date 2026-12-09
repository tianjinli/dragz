-- name: syncTenantAdminRoleMenusSelectSysTenantSubscription
SELECT r.id, r.tenant_id,
       COALESCE((
         SELECT s.plan_id FROM sys_tenant_subscription s
         WHERE s.tenant_id = r.tenant_id AND s.status IN ('trial', 'active', 'overdue')
         ORDER BY s.id DESC
         LIMIT 1
       ), 0)
FROM sys_role r
WHERE r.code = 'tenant_admin' AND r.deleted_at IS NULL
ORDER BY r.tenant_id

-- name: replaceTenantAdminRoleMenusDeleteSysRoleMenu
DELETE FROM sys_role_menu rm
WHERE rm.role_id = $1
  AND NOT (rm.menu_id = ANY($2::bigint[]))

-- name: replaceTenantAdminRoleMenusInsertSysRoleMenu
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT $1, $2, unnest($3::bigint[])
ON CONFLICT (role_id, menu_id) DO NOTHING

