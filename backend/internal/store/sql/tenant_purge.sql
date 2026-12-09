-- name: ExportTenantSelectSysTenantMember
SELECT m.user_id, COALESCE(u.username, ''), COALESCE(u.nickname, ''),
       m.department_id, m.is_tenant_admin, m.enabled
FROM sys_tenant_member m
LEFT JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.tenant_id = $1
ORDER BY m.user_id
LIMIT $2

-- name: ExportTenantSelectSysDepartment
SELECT id, code, name, parent_id, enabled
FROM sys_department
WHERE tenant_id = $1 AND deleted_at IS NULL
ORDER BY id
LIMIT $2

-- name: ExportTenantSelectSysRole
SELECT id, code, name, enabled
FROM sys_role
WHERE tenant_id = $1 AND deleted_at IS NULL
ORDER BY id
LIMIT $2

-- name: ExportTenantSelectSysTenantSubscription
SELECT id, plan_id, status, started_at, ended_at, trial_ends_at, grace_ends_at
FROM sys_tenant_subscription
WHERE tenant_id = $1
ORDER BY id DESC
LIMIT 1

-- name: ScheduleTenantPurgeUpdateSysTenant
UPDATE sys_tenant
SET purge_status = 'pending_delete',
    purge_after = NOW() + make_interval(days => $2),
    enabled = FALSE,
    updated_at = NOW(),
    updated_by = $3
WHERE id = $1 AND deleted_at IS NULL AND purge_status <> 'purged'

-- name: CancelTenantPurgeUpdateSysTenant
UPDATE sys_tenant
SET purge_status = '',
    purge_after = NULL,
    updated_at = NOW(),
    updated_by = $2
WHERE id = $1
  AND deleted_at IS NULL
  AND purge_status = 'pending_delete'
  AND purge_after IS NOT NULL
  AND purge_after > NOW()

-- name: CancelTenantPurgeSelectSysTenant
SELECT EXISTS (SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL)

-- name: PurgeDueTenantsSelectSysTenant
SELECT id
FROM sys_tenant
WHERE deleted_at IS NULL
  AND purge_status = 'pending_delete'
  AND purge_after IS NOT NULL
  AND purge_after <= NOW()
  AND id <> 1
ORDER BY id

-- name: PurgeDueTenantsUpdateSysDepartment
UPDATE sys_department SET deleted_at = NOW(), updated_at = NOW() WHERE tenant_id = $1 AND deleted_at IS NULL

-- name: PurgeDueTenantsUpdateSysRole
UPDATE sys_role SET deleted_at = NOW(), updated_at = NOW() WHERE tenant_id = $1 AND deleted_at IS NULL

-- name: PurgeDueTenantsUpdateSysPosition
UPDATE sys_position SET deleted_at = NOW(), updated_at = NOW() WHERE tenant_id = $1 AND deleted_at IS NULL

-- name: PurgeDueTenantsDeleteSysUserRole
DELETE FROM sys_user_role WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysRoleMenu
DELETE FROM sys_role_menu WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysRoleDepartment
DELETE FROM sys_role_department WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysUserPosition
DELETE FROM sys_user_position WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysNoticeRead
DELETE FROM sys_notice_read WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysFileReference
DELETE FROM sys_file_reference WHERE tenant_id = $1

-- name: PurgeDueTenantsUpdateSysNotice
UPDATE sys_notice SET deleted_at = NOW(), updated_at = NOW() WHERE tenant_id = $1 AND deleted_at IS NULL

-- name: PurgeDueTenantsUpdateSysFile
UPDATE sys_file SET deleted_at = NOW(), updated_at = NOW(), status = 'purged' WHERE tenant_id = $1 AND deleted_at IS NULL

-- name: PurgeDueTenantsDeleteSysNotification
DELETE FROM sys_notification WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysOutbox
DELETE FROM sys_outbox WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantMember
DELETE FROM sys_tenant_member WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantSubscription
DELETE FROM sys_tenant_subscription WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantQuota
DELETE FROM sys_tenant_quota WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantDomain
DELETE FROM sys_tenant_domain WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantConfig
DELETE FROM sys_tenant_config WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysLoginLog
DELETE FROM sys_login_log WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysOperationLog
DELETE FROM sys_operation_log WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysConfigLog
DELETE FROM sys_config_log WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysMailLog
DELETE FROM sys_mail_log WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysPageView
DELETE FROM sys_page_view WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantInvite
DELETE FROM sys_tenant_invite WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysRefreshToken
DELETE FROM sys_refresh_token WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysUsageCounter
DELETE FROM sys_usage_counter WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysTenantImpersonation
DELETE FROM sys_tenant_impersonation WHERE tenant_id = $1

-- name: PurgeDueTenantsDeleteSysExampleItem
DELETE FROM sys_example_item WHERE tenant_id = $1

-- name: purgeTenantDataUpdateSysTenant
UPDATE sys_tenant
SET deleted_at = NOW(), purge_status = 'purged', enabled = FALSE, updated_at = NOW()
WHERE id = $1 AND id <> 1 AND deleted_at IS NULL

