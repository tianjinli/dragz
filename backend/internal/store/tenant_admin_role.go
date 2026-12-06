package store

import (
	"context"
	"database/sql"
	"errors"
)

// tenantAdminRoleCode is the built-in per-tenant administrator role created by
// provisionTenant. Menus and button codes come from this role's grants — the
// membership flag is_tenant_admin alone never grants access.
const tenantAdminRoleCode = "tenant_admin"

func tenantAdminRoleID(ctx context.Context, tx *Tx, tenantID uint64) (uint64, error) {
	var id uint64
	err := tx.QueryRowContext(ctx, `
SELECT id FROM sys_role
WHERE tenant_id = $1 AND code = $2 AND deleted_at IS NULL
LIMIT 1`, tenantID, tenantAdminRoleCode).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	// Self-heal. provisionTenant seeds this role, but a tenant that predates it
	// never got one — the bootstrap tenant (id 1) is exactly that case. Without
	// the repair, every membership write that couples the flag to the role
	// failed, and the caller saw the failure as "member not found".
	return createTenantAdminRole(ctx, tx, tenantID)
}

// createTenantAdminRole seeds the built-in role for a tenant that has none and
// grants it the tenant's plan-bounded menus, mirroring provisionTenant. Menu
// grants matter: the flag alone never grants access, so a role created without
// them would leave the administrator with an empty sidebar.
func createTenantAdminRole(ctx context.Context, tx *Tx, tenantID uint64) (uint64, error) {
	var id uint64
	err := tx.QueryRowContext(ctx, `
INSERT INTO sys_role (tenant_id, code, name, data_scope, sort, status, is_system, remark)
VALUES ($1, $2, '租户管理员', 0, 0, 1, TRUE, '租户内置管理员角色')
ON CONFLICT DO NOTHING
RETURNING id`, tenantID, tenantAdminRoleCode).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		// A concurrent transaction inserted it first; adopt that row.
		err = tx.QueryRowContext(ctx, `
SELECT id FROM sys_role
WHERE tenant_id = $1 AND code = $2 AND deleted_at IS NULL
LIMIT 1`, tenantID, tenantAdminRoleCode).Scan(&id)
	}
	if err != nil {
		return 0, err
	}
	var planID uint64
	if err := tx.QueryRowContext(ctx, `
SELECT COALESCE((
  SELECT s.plan_id FROM sys_tenant_subscription s
  WHERE s.tenant_id = $1 AND s.status IN ('trial', 'active', 'overdue')
  ORDER BY s.id DESC
  LIMIT 1
), 0)`, tenantID).Scan(&planID); err != nil {
		return 0, err
	}
	if err := grantTenantAdminRoleMenus(ctx, tx, tenantID, id, planID); err != nil {
		return 0, err
	}
	return id, nil
}

// ensureTenantAdminRole binds the built-in tenant_admin role to the member.
// Callers use it whenever is_tenant_admin is (or stays) true so the sidebar
// cannot go empty while the admin flag is on.
func ensureTenantAdminRole(ctx context.Context, tx *Tx, tenantID, userID uint64) error {
	roleID, err := tenantAdminRoleID(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, role_id) DO NOTHING`,
		tenantID, userID, roleID, actorID(ctx))
	return err
}

// revokeTenantAdminRole drops the built-in admin role grant. Used when
// is_tenant_admin flips to false so demotion actually removes menu access.
func revokeTenantAdminRole(ctx context.Context, tx *Tx, tenantID, userID uint64) error {
	roleID, err := tenantAdminRoleID(ctx, tx, tenantID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
DELETE FROM sys_user_role
WHERE tenant_id = $1 AND user_id = $2 AND role_id = $3`,
		tenantID, userID, roleID)
	return err
}

// withTenantAdminRoleID appends adminRoleID when missing so invite.role_ids
// carry the built-in admin role the same way platform create does.
func withTenantAdminRoleID(roleIDs []int64, adminRoleID uint64) []int64 {
	if adminRoleID == 0 {
		return roleIDs
	}
	want := int64(adminRoleID)
	for _, id := range roleIDs {
		if id == want {
			return roleIDs
		}
	}
	out := make([]int64, 0, len(roleIDs)+1)
	out = append(out, roleIDs...)
	return append(out, want)
}

// syncTenantAdminRoleGrant reconciles the built-in role with the membership
// flag: admin members always keep the role; non-admins never keep it.
func syncTenantAdminRoleGrant(ctx context.Context, tx *Tx, tenantID, userID uint64, isAdmin bool) error {
	if isAdmin {
		return ensureTenantAdminRole(ctx, tx, tenantID, userID)
	}
	return revokeTenantAdminRole(ctx, tx, tenantID, userID)
}
