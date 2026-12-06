package store

import (
	"context"
	"fmt"

	"github.com/lib/pq"
)

// tenantAdminPageCodes is the built-in tenant menu set.
//
// It is no longer the authority: a plan's sys_plan_menu rows decide what a
// tenant sees, and this list is (a) what the built-in free plan is seeded with
// and (b) the fallback when a tenant's plan has no binding rows at all. Without
// the fallback, a catalogue edited down to nothing would blank every menu.
//
// Directories are not listed on purpose: walking down from "settings" would
// also grant the platform-only pages now hanging under "platform". Pages are
// expanded to their button children, then walked up to the directories that
// make the menu tree renderable.
func tenantAdminPageCodes() []string {
	return []string{
		"dashboard",
		"system_member",
		"system_invite",
		"system_department",
		"system_position",
		"system_role",
		"system_notice",
		"system_file",
		"system_online",
		"system_mail_log",
		"system_login_log",
		"system_operation_log",
		"system_tenant_config",
	}
}

// syncTenantAdminRoleMenus makes every live tenant_admin role match its plan's
// menu bound: revoke grants outside it, then insert any missing page/button/
// ancestor directory rows.
//
// The bound is resolved once per plan and reused across the tenants on it. A
// tenant with no open subscription resolves plan 0, which is the built-in
// fallback list. Used on boot so a plan edit (or an upgrade) cannot leave a
// tenant with platform or menu-management rights.
func syncTenantAdminRoleMenus(ctx context.Context, tx *Tx) error {
	rows, err := tx.QueryContext(ctx, `
SELECT r.id, r.tenant_id,
       COALESCE((
         SELECT s.plan_id FROM sys_tenant_subscription s
         WHERE s.tenant_id = r.tenant_id AND s.status IN ('trial', 'active', 'overdue')
         ORDER BY s.id DESC
         LIMIT 1
       ), 0)
FROM sys_role r
WHERE r.code = 'tenant_admin' AND r.deleted_at IS NULL
ORDER BY r.tenant_id`)
	if err != nil {
		return fmt.Errorf("list tenant_admin roles: %w", err)
	}
	type adminRole struct {
		roleID   uint64
		tenantID uint64
		planID   uint64
	}
	var roles []adminRole
	for rows.Next() {
		var role adminRole
		if err := rows.Scan(&role.roleID, &role.tenantID, &role.planID); err != nil {
			_ = rows.Close()
			return err
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	boundByPlan := make(map[uint64][]uint64)
	for _, role := range roles {
		bound, ok := boundByPlan[role.planID]
		if !ok {
			var err error
			bound, err = resolveMenuBound(ctx, tx, role.planID)
			if err != nil {
				return err
			}
			boundByPlan[role.planID] = bound
		}
		if err := replaceTenantAdminRoleMenus(ctx, tx, role.tenantID, role.roleID, bound); err != nil {
			return err
		}
	}
	return nil
}

// grantTenantAdminRoleMenus seeds one freshly provisioned tenant_admin role
// with its plan's bound. Prefer this over syncTenantAdminRoleMenus during
// provisioning so other tenants are not rewritten mid-transaction. Like the
// sync, it does not look at sys_menu.status — a disabled page is still granted,
// because status only hides a node from the sidebar.
func grantTenantAdminRoleMenus(ctx context.Context, tx *Tx, tenantID, roleID, planID uint64) error {
	bound, err := resolveMenuBound(ctx, tx, planID)
	if err != nil {
		return err
	}
	return replaceTenantAdminRoleMenus(ctx, tx, tenantID, roleID, bound)
}

// replaceTenantAdminRoleMenus converges one role onto the given bound.
func replaceTenantAdminRoleMenus(ctx context.Context, tx *Tx, tenantID, roleID uint64, bound []uint64) error {
	if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_role_menu rm
WHERE rm.role_id = $1
  AND NOT (rm.menu_id = ANY($2::bigint[]))`, roleID, pq.Array(bound)); err != nil {
		return fmt.Errorf("revoke tenant_admin menus outside plan: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT $1, $2, unnest($3::bigint[])
ON CONFLICT (role_id, menu_id) DO NOTHING`, tenantID, roleID, pq.Array(bound)); err != nil {
		return fmt.Errorf("grant tenant_admin plan menus for role %d: %w", roleID, err)
	}
	return nil
}
