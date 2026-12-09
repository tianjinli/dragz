package store

import (
	"context"
	"database/sql"
	"time"
)

// DefaultTenantID is the seeded tenant. Purge never deletes it.
const DefaultTenantID uint64 = 1

// tenantExportLimit caps each collection in the synchronous JSON snapshot.
// TODO: async zip export for tenants that do not fit in one response.
const tenantExportLimit = 200

// TenantPurgeAllowed reports whether a purge job may delete this tenant.
// Tenant 1 is the default tenant and is never eligible.
func TenantPurgeAllowed(tenantID uint64) bool {
	return tenantID > DefaultTenantID
}

// TenantMemberSnapshot is one membership row in an export.
type TenantMemberSnapshot struct {
	UserID        uint64  `json:"userId"`
	Username      string  `json:"username"`
	Nickname      string  `json:"Nickname"`
	DepartmentID  *uint64 `json:"departmentId,omitempty"`
	IsTenantAdmin bool    `json:"isTenantAdmin"`
	Enabled       bool    `json:"enabled"`
}

// TenantDepartmentSnapshot is one live department in an export.
type TenantDepartmentSnapshot struct {
	ID       uint64 `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	ParentID uint64 `json:"parentId"`
	Enabled  bool   `json:"enabled"`
}

// TenantRoleSnapshot is one live role in an export.
type TenantRoleSnapshot struct {
	ID      uint64 `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// TenantSubscriptionSnapshot is the latest subscription row, including a
// cancelled one.
type TenantSubscriptionSnapshot struct {
	ID          uint64  `json:"id"`
	PlanID      uint64  `json:"planId"`
	Status      string  `json:"status"`
	StartedAt   string  `json:"startedAt"`
	EndedAt     *string `json:"endedAt,omitempty"`
	TrialEndsAt *string `json:"trialEndsAt,omitempty"`
	GraceEndsAt *string `json:"graceEndsAt,omitempty"`
}

// TenantSnapshot is the synchronous export body.
// TODO: async zip export can replace this JSON snapshot for large tenants.
type TenantSnapshot struct {
	Tenant       PlatformTenant              `json:"tenant"`
	Members      []TenantMemberSnapshot      `json:"members"`
	Departments  []TenantDepartmentSnapshot  `json:"departments"`
	Roles        []TenantRoleSnapshot        `json:"roles"`
	Subscription *TenantSubscriptionSnapshot `json:"subscription"`
}

// ExportTenant returns a bounded JSON snapshot. A missing tenant is ErrNotFound.
func (r *TenantRepository) ExportTenant(ctx context.Context, tenantID uint64) (TenantSnapshot, error) {
	var snap TenantSnapshot
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		tenant, err := loadPlatformTenant(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		snap.Tenant = tenant
		members, err := tx.QueryContext(ctx, sqlQuery("ExportTenantSelectSysTenantMember"), tenantID, tenantExportLimit)
		if err != nil {
			return err
		}
		defer members.Close()
		snap.Members = make([]TenantMemberSnapshot, 0)
		for members.Next() {
			var (
				item TenantMemberSnapshot
				dept sql.NullInt64
			)
			if err := members.Scan(&item.UserID, &item.Username, &item.Nickname, &dept, &item.IsTenantAdmin, &item.Enabled); err != nil {
				return err
			}
			if dept.Valid && dept.Int64 > 0 {
				id := uint64(dept.Int64)
				item.DepartmentID = &id
			}
			snap.Members = append(snap.Members, item)
		}
		if err := members.Err(); err != nil {
			return err
		}
		departments, err := tx.QueryContext(ctx, sqlQuery("ExportTenantSelectSysDepartment"), tenantID, tenantExportLimit)
		if err != nil {
			return err
		}
		defer departments.Close()
		snap.Departments = make([]TenantDepartmentSnapshot, 0)
		for departments.Next() {
			var item TenantDepartmentSnapshot
			if err := departments.Scan(&item.ID, &item.Code, &item.Name, &item.ParentID, &item.Enabled); err != nil {
				return err
			}
			snap.Departments = append(snap.Departments, item)
		}
		if err := departments.Err(); err != nil {
			return err
		}
		roles, err := tx.QueryContext(ctx, sqlQuery("ExportTenantSelectSysRole"), tenantID, tenantExportLimit)
		if err != nil {
			return err
		}
		defer roles.Close()
		snap.Roles = make([]TenantRoleSnapshot, 0)
		for roles.Next() {
			var item TenantRoleSnapshot
			if err := roles.Scan(&item.ID, &item.Code, &item.Name, &item.Enabled); err != nil {
				return err
			}
			snap.Roles = append(snap.Roles, item)
		}
		if err := roles.Err(); err != nil {
			return err
		}
		var (
			sub         TenantSubscriptionSnapshot
			startedAt   sql.NullTime
			endedAt     sql.NullTime
			trialEndsAt sql.NullTime
			graceEndsAt sql.NullTime
		)
		err = tx.QueryRowContext(ctx, sqlQuery("ExportTenantSelectSysTenantSubscription"), tenantID).Scan(&sub.ID, &sub.PlanID, &sub.Status, &startedAt, &endedAt, &trialEndsAt, &graceEndsAt)
		if errorsIsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if startedAt.Valid {
			sub.StartedAt = startedAt.Time.UTC().Format(time.RFC3339)
		}
		sub.EndedAt = formatNullTime(endedAt)
		sub.TrialEndsAt = formatNullTime(trialEndsAt)
		sub.GraceEndsAt = formatNullTime(graceEndsAt)
		snap.Subscription = &sub
		return nil
	})
	return snap, err
}

// ScheduleTenantPurge marks the tenant for deletion after days and suspends it.
// Tenant 1 is ErrProtected. A missing or already-purged tenant is ErrNotFound.
func (r *TenantRepository) ScheduleTenantPurge(ctx context.Context, tenantID uint64, days int) error {
	if !TenantPurgeAllowed(tenantID) {
		return ErrProtected
	}
	if days < 1 || days > 730 {
		return ErrInvalidPurgeWindow
	}
	var affected int64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, sqlQuery("ScheduleTenantPurgeUpdateSysTenant"), tenantID, days, actorID(ctx))
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// CancelTenantPurge clears a future pending delete. A missing tenant is
// ErrNotFound. A purge that is not pending, or whose deadline has passed, is
// ErrPurgeNotCancelable. Status is left as the operator set it.
func (r *TenantRepository) CancelTenantPurge(ctx context.Context, tenantID uint64) error {
	var affected int64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, sqlQuery("CancelTenantPurgeUpdateSysTenant"), tenantID, actorID(ctx))
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		if err != nil || affected == 1 {
			return err
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, sqlQuery("CancelTenantPurgeSelectSysTenant"), tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return ErrPurgeNotCancelable
	})
	return err
}

// PurgeDueTenants deletes tenant-scoped data for every tenant whose purge
// deadline has arrived, then soft-deletes the tenant row. Tenant 1 is skipped
// even if a row claims to be due. Global sys_user accounts are not deleted.
func (r *TenantRepository) PurgeDueTenants(ctx context.Context) (int, error) {
	var purged int
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := tx.QueryContext(ctx, sqlQuery("PurgeDueTenantsSelectSysTenant"))
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []uint64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			if id > 0 {
				ids = append(ids, uint64(id))
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if !TenantPurgeAllowed(id) {
				continue
			}
			if err := purgeTenantData(ctx, tx, id); err != nil {
				return err
			}
			purged++
		}
		return nil
	})
	return purged, err
}

// purgeTenantStatements remove one tenant's rows. Tables with deleted_at are
// soft-deleted so a later row can reuse the code. Junction and billing rows
// are removed. sys_user is intentionally absent.
//
// AUDIT-TENANT-002: logs, invitations, tokens, usage counters, impersonation
// grants and the remaining junction rows are deleted too — a purged tenant
// must not leave rows that only a platform view (rls_bypass) can ever reach.
var purgeTenantStatements = []string{
	sqlQuery("PurgeDueTenantsUpdateSysDepartment"),
	sqlQuery("PurgeDueTenantsUpdateSysRole"),
	sqlQuery("PurgeDueTenantsUpdateSysPosition"),
	sqlQuery("PurgeDueTenantsDeleteSysUserRole"),
	sqlQuery("PurgeDueTenantsDeleteSysRoleMenu"),
	sqlQuery("PurgeDueTenantsDeleteSysRoleDepartment"),
	sqlQuery("PurgeDueTenantsDeleteSysUserPosition"),
	sqlQuery("PurgeDueTenantsDeleteSysNoticeRead"),
	sqlQuery("PurgeDueTenantsDeleteSysFileReference"),
	sqlQuery("PurgeDueTenantsUpdateSysNotice"),
	sqlQuery("PurgeDueTenantsUpdateSysFile"),
	sqlQuery("PurgeDueTenantsDeleteSysNotification"),
	sqlQuery("PurgeDueTenantsDeleteSysOutbox"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantMember"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantSubscription"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantQuota"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantDomain"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantConfig"),
	// AUDIT-TENANT-002 leftovers: audit/ops logs, invitations, tokens, usage
	// counters and impersonation grants. All hard deletes: they are append-only
	// or session state, and a purged tenant id can never come back.
	sqlQuery("PurgeDueTenantsDeleteSysLoginLog"),
	sqlQuery("PurgeDueTenantsDeleteSysOperationLog"),
	sqlQuery("PurgeDueTenantsDeleteSysConfigLog"),
	sqlQuery("PurgeDueTenantsDeleteSysMailLog"),
	sqlQuery("PurgeDueTenantsDeleteSysPageView"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantInvite"),
	sqlQuery("PurgeDueTenantsDeleteSysRefreshToken"),
	sqlQuery("PurgeDueTenantsDeleteSysUsageCounter"),
	sqlQuery("PurgeDueTenantsDeleteSysTenantImpersonation"),
	// Builtin plugin tables (sys_example_item) always exist: builtin plugins
	// cannot be uninstalled, so no to_regclass guard is needed.
	sqlQuery("PurgeDueTenantsDeleteSysExampleItem"),
}

func purgeTenantData(ctx context.Context, tx *Tx, tenantID uint64) error {
	if !TenantPurgeAllowed(tenantID) {
		return ErrProtected
	}
	for _, statement := range purgeTenantStatements {
		if _, err := tx.ExecContext(ctx, statement, tenantID); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, sqlQuery("purgeTenantDataUpdateSysTenant"), tenantID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

func loadPlatformTenant(ctx context.Context, tx *Tx, tenantID uint64) (PlatformTenant, error) {
	row := tx.QueryRowContext(ctx, platformTenantSelect+`
WHERE t.deleted_at IS NULL AND t.id = $1`, tenantID)
	item, err := scanPlatformTenant(row)
	if errorsIsNoRows(err) {
		return PlatformTenant{}, ErrNotFound
	}
	return item, err
}

func errorsIsNoRows(err error) bool {
	return err == sql.ErrNoRows
}

func formatNullTime(value sql.NullTime) *string {
	if !value.Valid {
		return nil
	}
	formatted := value.Time.UTC().Format(time.RFC3339)
	return &formatted
}
