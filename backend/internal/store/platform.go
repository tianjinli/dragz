package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"

	"github.com/lib/pq"
)

// PlatformTenant is one sys_tenant row as the operator console lists it.
type PlatformTenant struct {
	ID     uint64 `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status int16  `json:"status"`
	Remark string `json:"remark"`
	Slug   string `json:"slug"`
	// Domains is every custom host bound to the tenant, oldest first. slug is
	// the primary label and stays in its own field; the console merges both.
	Domains     []string   `json:"domains"`
	CreatedAt   time.Time  `json:"createdAt"`
	PurgeAfter  *time.Time `json:"purgeAfter,omitempty"`
	PurgeStatus string     `json:"purgeStatus"`

	// Plan of the open subscription. Empty when the tenant has none, which the
	// list renders as a dash rather than failing the query.
	PlanID             uint64 `json:"planId"`
	PlanName           string `json:"planName"`
	SubscriptionStatus string `json:"subscriptionStatus"`
	// ExpiresAt is when the current plan term ends (subscription ended_at, or
	// trial_ends_at for older trial rows). Nil means no scheduled end.
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	TrialEndsAt *time.Time `json:"trialEndsAt,omitempty"`
	// Seat usage from sys_tenant_quota. SeatsLimit 0 means the plan does not
	// cap seats.
	SeatsUsed  uint64 `json:"seatsUsed"`
	SeatsLimit uint64 `json:"seatsLimit"`
}

// PlatformTenantPage is one page of the tenant console list.
type PlatformTenantPage struct {
	Items    []PlatformTenant `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

// PlanEntitlement is one feature line on a plan.
type PlanEntitlement struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// PlatformPlan is a plan plus the entitlements and menus attached to it.
//
// Seats and StorageBytes are derived from the quota.* entitlements so the UI
// does not have to parse strings; 0 means "not limited".
type PlatformPlan struct {
	ID           uint64            `json:"id"`
	Code         string            `json:"code"`
	Name         string            `json:"name"`
	Remark       string            `json:"remark"`
	Status       int16             `json:"status"`
	Sort         int               `json:"sort"`
	CreatedAt    time.Time         `json:"createdAt"`
	Entitlements []PlanEntitlement `json:"entitlements"`
	Menus        []uint64          `json:"menus"`
	Seats        uint64            `json:"seats"`
	StorageBytes uint64            `json:"storageBytes"`
}

// SetPlatformDB installs the pool used for cross-tenant platform work.
// Production sets it to a role with BYPASSRLS, so platform reads do not depend
// on the application role's app.rls_bypass GUC. A nil value keeps the shared
// application pool for local development and tests.
func (r *TenantRepository) SetPlatformDB(db *DB) {
	if db != nil {
		r.platformDB = db
	}
}

func (r *TenantRepository) platformHandle() *DB {
	if r != nil && r.platformDB != nil {
		return r.platformDB
	}
	if r == nil {
		return nil
	}
	return r.db
}

// platformTx runs fn in a fresh transaction on the platform pool. It does not
// reuse a request transaction: platform queries must cross tenant boundaries
// using the platform database identity, even when the HTTP request itself has
// an application-role transaction open.
func (r *TenantRepository) platformTx(ctx context.Context, fn func(context.Context, *Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	// Drop the request transaction so BeginTx opens a real transaction on the
	// platform pool instead of a savepoint on the application connection.
	ctx = ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// readPlatform is the read-only form of platformTx.
func (r *TenantRepository) readPlatform(ctx context.Context, fn func(context.Context, *Tx) error) error {
	return r.platformTx(ctx, fn)
}

// sessionTx runs fn on the caller's tenant session. It does not turn row-level
// security bypass on, so a tenant member only sees rows their policy allows.
// A request transaction is reused through a savepoint.
func (r *TenantRepository) sessionTx(ctx context.Context, fn func(context.Context, *Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Exists reports whether a non-deleted tenant has this id.
func (r *TenantRepository) Exists(ctx context.Context, tenantID uint64) (bool, error) {
	var found bool
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL
)`, tenantID).Scan(&found)
		return err
	})
	return found, err
}

// platformTenantSelect is the console row shape: the tenant, its open
// subscription and the seat quota. LATERAL keeps it to one row per tenant even
// though history holds many subscriptions.
const platformTenantSelect = `
SELECT t.id, t.code, t.name, t.status, t.remark, t.created_at, t.purge_after, t.purge_status, t.slug,
       COALESCE(sub.plan_id, 0), COALESCE(p.name, ''), COALESCE(sub.status, ''),
       COALESCE(sub.ended_at, sub.trial_ends_at), sub.trial_ends_at,
       COALESCE(q.used_value, 0), COALESCE(q.limit_value, 0)
FROM sys_tenant t
LEFT JOIN LATERAL (
  SELECT plan_id, status, trial_ends_at, ended_at
  FROM sys_tenant_subscription
  WHERE tenant_id = t.id AND status IN ('trial', 'active', 'overdue')
  ORDER BY id DESC
  LIMIT 1
) sub ON TRUE
LEFT JOIN sys_plan p ON p.id = sub.plan_id
LEFT JOIN sys_tenant_quota q ON q.tenant_id = t.id AND q.quota_key = 'seats'`

// ListPlatformTenants returns one page of live tenants, oldest id first.
// keyword matches code or name; empty means no filter. statusFilter nil means
// any status; 0 or 1 filters sys_tenant.status.
func (r *TenantRepository) ListPlatformTenants(ctx context.Context, keyword string, statusFilter *int16, page, pageSize int) (PlatformTenantPage, error) {
	page, pageSize = normalizePage(page, pageSize)
	keyword = strings.TrimSpace(keyword)
	pattern := "%" + keyword + "%"
	out := PlatformTenantPage{Items: []PlatformTenant{}, Page: page, PageSize: pageSize}
	var statusValue int16
	var statusSet bool
	if statusFilter != nil && (*statusFilter == 0 || *statusFilter == 1) {
		statusValue = *statusFilter
		statusSet = true
	}
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_tenant
WHERE deleted_at IS NULL
  AND ($1 = '' OR code ILIKE $2 OR name ILIKE $2)
  AND (NOT $3::boolean OR status = $4)`,
			keyword, pattern, statusSet, statusValue).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, platformTenantSelect+`
WHERE t.deleted_at IS NULL
  AND ($1 = '' OR t.code ILIKE $2 OR t.name ILIKE $2)
  AND (NOT $3::boolean OR t.status = $4)
ORDER BY t.id
LIMIT $5 OFFSET $6`,
			keyword, pattern, statusSet, statusValue, pageSize, (page-1)*pageSize)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanPlatformTenant(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		// One batched read for the whole page instead of N queries: the console
		// must show every domain, not just the primary slug.
		return fillTenantDomains(ctx, tx, out.Items)
	})
	return out, err
}

// fillTenantDomains attaches every custom host to its tenant in a single
// query. Domains are ordered by id so the primary-first order the console
// shows in the editor stays stable here too.
func fillTenantDomains(ctx context.Context, tx *Tx, items []PlatformTenant) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uint64, len(items))
	index := make(map[uint64]int, len(items))
	for i := range items {
		items[i].Domains = []string{}
		ids[i] = items[i].ID
		index[items[i].ID] = i
	}
	rows, err := tx.QueryContext(ctx, `
SELECT tenant_id, host FROM sys_tenant_domain
WHERE tenant_id = ANY($1::bigint[])
ORDER BY tenant_id, id`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tenantID uint64
		var host string
		if err := rows.Scan(&tenantID, &host); err != nil {
			return err
		}
		if at, ok := index[tenantID]; ok {
			items[at].Domains = append(items[at].Domains, host)
		}
	}
	return rows.Err()
}

// CreatePlatformTenantInput is one console-side tenant creation.
//
// PlanID and ExpiresAt are required: the operator picks the plan and when the
// term ends in the same form. Status defaults to enabled when zero is not
// explicitly chosen — callers pass 0 or 1.
// AdminEmail seeds the initial tenant-admin invite and is required: an
// anonymous invite would let any signed-in account claim tenant admin.
type CreatePlatformTenantInput struct {
	Code       string
	Name       string
	Slug       string
	Remark     string
	PlanID     uint64
	ExpiresAt  time.Time
	Status     int16
	AdminEmail string
	InvitedBy  uint64
}

// CreatePlatformTenantResult is the created tenant plus the one-time invite
// token for the initial admin. The token is only surfaced in development; in
// production the invite reaches the admin by email.
type CreatePlatformTenantResult struct {
	Tenant      PlatformTenant `json:"tenant"`
	InviteToken string         `json:"inviteToken"`
	// InviteDelivery is the mail outcome (sent / failed / skipped).
	InviteDelivery string `json:"inviteDelivery,omitempty"`
}

// UpdatePlatformTenantInput is the console edit payload. Code stays immutable
// after create; slug/domain, plan and expiry can change with the rest.
type UpdatePlatformTenantInput struct {
	Name      string
	Slug      string
	Remark    string
	PlanID    uint64
	ExpiresAt time.Time
	Status    int16
}

// CreatePlatformTenant inserts a tenant, provisions it, and issues the initial
// tenant-admin invite. slug is whatever the console supplied; an empty slug
// stays empty (no host is derived from the code). A live code or slug collision
// is ErrDuplicateEntry; a missing or disabled plan is ErrNotFound.
func (r *TenantRepository) CreatePlatformTenant(ctx context.Context, in CreatePlatformTenantInput) (CreatePlatformTenantResult, error) {
	in.AdminEmail = strings.TrimSpace(in.AdminEmail)
	if in.AdminEmail == "" {
		return CreatePlatformTenantResult{}, ErrInviteEmailRequired
	}
	status := in.Status
	if status != 0 && status != 1 {
		status = 1
	}
	var out CreatePlatformTenantResult
	invitedBy := in.InvitedBy
	if invitedBy == 0 {
		invitedBy = actorID(ctx)
	}
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var id uint64
		err := tx.QueryRowContext(ctx, `
INSERT INTO sys_tenant (code, name, status, slug, remark, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING id`, in.Code, in.Name, status, in.Slug, in.Remark, actorID(ctx)).Scan(&id)
		if err != nil {
			return wrapDuplicate(err)
		}
		provision, err := provisionTenant(ctx, tx, id, ProvisionPlan{ID: in.PlanID, ExpiresAt: in.ExpiresAt})
		if err != nil {
			return err
		}
		invite, token, err := createInviteTx(ctx, tx, InviteInput{
			TenantID: id, Email: in.AdminEmail,
			RoleIDs: []int64{int64(provision.adminRoleID)}, TenantAdmin: true,
			InvitedBy: invitedBy,
		})
		if err != nil {
			return err
		}
		out.InviteToken = token
		_ = invite
		out.Tenant, err = loadPlatformTenant(ctx, tx, id)
		return err
	})
	return out, err
}

// UpdatePlatformTenant writes the editable tenant fields and keeps the open
// subscription on the chosen plan with the given expiry. Enabling the tenant
// (status=1) also clears a future pending purge. A missing row is ErrNotFound;
// a missing or disabled plan is ErrNotFound.
func (r *TenantRepository) UpdatePlatformTenant(ctx context.Context, tenantID uint64, in UpdatePlatformTenantInput) (PlatformTenant, error) {
	status := in.Status
	if status != 0 && status != 1 {
		status = 1
	}
	var item PlatformTenant
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE sys_tenant
SET name = $2,
    remark = $3,
    slug = $4,
    status = $5::smallint,
    purge_status = CASE
      WHEN $5::smallint = 1 AND purge_status = 'pending_delete'
           AND purge_after IS NOT NULL AND purge_after > NOW()
        THEN ''
      ELSE purge_status
    END,
    purge_after = CASE
      WHEN $5::smallint = 1 AND purge_status = 'pending_delete'
           AND purge_after IS NOT NULL AND purge_after > NOW()
        THEN NULL
      ELSE purge_after
    END,
    updated_at = NOW(),
    updated_by = $6
WHERE id = $1 AND deleted_at IS NULL`,
			tenantID, in.Name, in.Remark, in.Slug, status, actorID(ctx))
		if err != nil {
			return wrapDuplicate(err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrNotFound
		}
		if in.PlanID != 0 {
			if _, err := replaceOpenSubscription(ctx, tx, tenantID, in.PlanID, in.ExpiresAt); err != nil {
				return err
			}
		}
		item, err = loadPlatformTenant(ctx, tx, tenantID)
		return err
	})
	return item, err
}

// UpdatePlatformTenantStatus sets status on a live tenant. Enabling the tenant
// clears a future pending purge so "turn back on" means "stop the deletion".
// A missing row is ErrNotFound. purgeCancelled is true when a pending purge was
// cleared by this enable.
func (r *TenantRepository) UpdatePlatformTenantStatus(ctx context.Context, tenantID uint64, status int16) (purgeCancelled bool, err error) {
	err = r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var pending bool
		if err := tx.QueryRowContext(ctx, `
SELECT purge_status = 'pending_delete'
FROM sys_tenant
WHERE id = $1 AND deleted_at IS NULL`, tenantID).Scan(&pending); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		// Enabling always cancels a scheduled purge, even when purge_after has
		// already passed but tenant.purge_due has not run yet. Otherwise the row
		// would be enabled and still be destroyed on the next purge tick.
		result, err := tx.ExecContext(ctx, `
UPDATE sys_tenant
SET status = $2::smallint,
    purge_status = CASE
      WHEN $2::smallint = 1 AND purge_status = 'pending_delete' THEN ''
      ELSE purge_status
    END,
    purge_after = CASE
      WHEN $2::smallint = 1 AND purge_status = 'pending_delete' THEN NULL
      ELSE purge_after
    END,
    updated_at = NOW(),
    updated_by = $3
WHERE id = $1 AND deleted_at IS NULL`, tenantID, status, actorID(ctx))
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
		purgeCancelled = pending && status == 1
		return nil
	})
	return purgeCancelled, err
}

// ListPlatformPlans returns every plan with its entitlement rows. keyword
// matches code or name; empty means no filter.
func (r *TenantRepository) ListPlatformPlans(ctx context.Context, keyword string) ([]PlatformPlan, error) {
	keyword = strings.TrimSpace(keyword)
	pattern := "%" + keyword + "%"
	var items []PlatformPlan
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := tx.QueryContext(ctx, `
SELECT p.id, p.code, p.name, p.remark, p.status, p.sort, p.created_at,
       COALESCE(e.entitlement_key, ''), COALESCE(e.entitlement_value, '')
FROM sys_plan p
LEFT JOIN sys_plan_entitlement e ON e.plan_id = p.id
WHERE $1 = '' OR p.code ILIKE $2 OR p.name ILIKE $2
ORDER BY p.sort, p.id, e.entitlement_key`, keyword, pattern)
		if err != nil {
			return err
		}
		defer rows.Close()
		items = []PlatformPlan{}
		index := map[uint64]int{}
		for rows.Next() {
			var (
				id        uint64
				code      string
				name      string
				remark    string
				status    int16
				sort      int
				createdAt time.Time
				key       string
				value     string
			)
			if err := rows.Scan(&id, &code, &name, &remark, &status, &sort, &createdAt, &key, &value); err != nil {
				return err
			}
			at, ok := index[id]
			if !ok {
				items = append(items, PlatformPlan{
					ID: id, Code: code, Name: name, Remark: remark,
					Status: status, Sort: sort, CreatedAt: createdAt,
					Entitlements: []PlanEntitlement{},
				})
				at = len(items) - 1
				index[id] = at
			}
			if key != "" {
				items[at].Entitlements = append(items[at].Entitlements, PlanEntitlement{Key: key, Value: value})
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		menuRows, err := tx.QueryContext(ctx, `
SELECT plan_id, menu_id FROM sys_plan_menu ORDER BY plan_id, menu_id`)
		if err != nil {
			return err
		}
		defer menuRows.Close()
		for menuRows.Next() {
			var planID, menuID uint64
			if err := menuRows.Scan(&planID, &menuID); err != nil {
				return err
			}
			if at, ok := index[planID]; ok {
				items[at].Menus = append(items[at].Menus, menuID)
			}
		}
		if err := menuRows.Err(); err != nil {
			return err
		}
		for i := range items {
			fillPlanDerived(&items[i])
		}
		return nil
	})
	return items, err
}

// PlanWrite is a create or update of one sys_plan row.
// Nil Remark, Status, or Sort means "leave the stored value" on update.
// On create the caller should set them. ReplaceEntitlements rewrites the
// entitlement rows; nil Menus leaves the menu binding alone.
type PlanWrite struct {
	Code                string
	Name                string
	Remark              *string
	Status              *int16
	Sort                *int
	Entitlements        []PlanEntitlement
	ReplaceEntitlements bool
	Menus               *[]uint64
}

// CreatePlatformPlan inserts a plan and its entitlements.
// A live code collision is ErrDuplicateEntry.
func (r *TenantRepository) CreatePlatformPlan(ctx context.Context, in PlanWrite) (PlatformPlan, error) {
	remark := ""
	if in.Remark != nil {
		remark = *in.Remark
	}
	status := int16(1)
	if in.Status != nil {
		status = *in.Status
	}
	sort := 0
	if in.Sort != nil {
		sort = *in.Sort
	}
	var item PlatformPlan
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var id uint64
		err := tx.QueryRowContext(ctx, `
INSERT INTO sys_plan (code, name, remark, status, sort, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING id`, in.Code, in.Name, remark, status, sort, actorID(ctx)).Scan(&id)
		if err != nil {
			return wrapDuplicate(err)
		}
		if err := replacePlanEntitlements(ctx, tx, id, in.Entitlements); err != nil {
			return err
		}
		if in.Menus != nil {
			menus := *in.Menus
			if err := validatePlanMenus(ctx, tx, menus, nil); err != nil {
				return err
			}
			if err := replacePlanMenus(ctx, tx, id, menus); err != nil {
				return err
			}
		}
		item, err = loadPlatformPlan(ctx, tx, id)
		return err
	})
	return item, err
}

// UpdatePlatformPlan rewrites the plan fields that were provided.
// A missing plan is ErrNotFound. A code collision is ErrDuplicateEntry.
// Entitlements are replaced only when ReplaceEntitlements is set.
func (r *TenantRepository) UpdatePlatformPlan(ctx context.Context, planID uint64, in PlanWrite) (PlatformPlan, error) {
	var remark sql.NullString
	if in.Remark != nil {
		remark = sql.NullString{String: *in.Remark, Valid: true}
	}
	var status sql.NullInt16
	if in.Status != nil {
		status = sql.NullInt16{Int16: *in.Status, Valid: true}
	}
	var sort sql.NullInt32
	if in.Sort != nil {
		sort = sql.NullInt32{Int32: int32(*in.Sort), Valid: true}
	}
	var item PlatformPlan
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE sys_plan
SET code = $2,
    name = $3,
    remark = COALESCE($4::varchar, remark),
    status = COALESCE($5::smallint, status),
    sort = COALESCE($6::int, sort),
    updated_at = NOW(),
    updated_by = $7
WHERE id = $1`, planID, in.Code, in.Name, remark, status, sort, actorID(ctx))
		if err != nil {
			return wrapDuplicate(err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrNotFound
		}
		if in.ReplaceEntitlements {
			if err := replacePlanEntitlements(ctx, tx, planID, in.Entitlements); err != nil {
				return err
			}
		}
		if in.Menus != nil {
			menus := *in.Menus
			preserved, err := listPlanMenuIDs(ctx, tx, planID)
			if err != nil {
				return err
			}
			if err := validatePlanMenus(ctx, tx, menus, preserved); err != nil {
				return err
			}
			if err := replacePlanMenus(ctx, tx, planID, menus); err != nil {
				return err
			}
		}
		if in.ReplaceEntitlements || in.Menus != nil {
			// The version row is an audit trail only: a plan edit is meant to
			// reach every tenant already on the plan, so nothing is pinned to
			// the old snapshot.
			if err := bumpPlanVersion(ctx, tx, planID); err != nil {
				return err
			}
			if err := propagatePlan(ctx, tx, planID); err != nil {
				return err
			}
		}
		item, err = loadPlatformPlan(ctx, tx, planID)
		return err
	})
	return item, err
}

// propagatePlan applies a saved plan to every tenant currently on it.
//
// Quotas: limits are rewritten from the catalogue and a quota key the plan no
// longer carries is removed. used_value is never touched — it belongs to the
// tenant, not the plan.
// Menus: grants outside the new bound are deleted for every role of those
// tenants (tenant-created roles included), then the tenant_admin role is given
// the pages the plan now has. The bound is resolved after the binding rewrite,
// so these statements see the new catalogue.
func propagatePlan(ctx context.Context, tx *Tx, planID uint64) error {
	if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_tenant_quota (tenant_id, quota_key, limit_value, used_value)
SELECT s.tenant_id, substring(e.entitlement_key FROM 7), e.entitlement_value::bigint, 0
FROM sys_tenant_subscription s
INNER JOIN sys_plan_entitlement e ON e.plan_id = s.plan_id
WHERE s.plan_id = $1
  AND s.status IN ('trial', 'active', 'overdue')
  AND e.entitlement_key LIKE 'quota.%'
  AND e.entitlement_value ~ '^[0-9]+$'
  AND substring(e.entitlement_key FROM 7) <> ''
ON CONFLICT (tenant_id, quota_key) DO UPDATE
SET limit_value = EXCLUDED.limit_value, updated_at = NOW()`, planID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_tenant_quota q
USING sys_tenant_subscription s
WHERE s.plan_id = $1
  AND s.status IN ('trial', 'active', 'overdue')
  AND q.tenant_id = s.tenant_id
  AND q.quota_key <> ALL (
    SELECT substring(e.entitlement_key FROM 7)
    FROM sys_plan_entitlement e
    WHERE e.plan_id = $1
      AND e.entitlement_key LIKE 'quota.%'
      AND e.entitlement_value ~ '^[0-9]+$'
      AND substring(e.entitlement_key FROM 7) <> ''
  )`, planID); err != nil {
		return err
	}

	bound, err := resolveMenuBound(ctx, tx, planID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_role_menu rm
USING sys_role r
WHERE r.id = rm.role_id
  AND r.deleted_at IS NULL
  AND r.code <> 'super_admin'
  AND r.tenant_id IN (
    SELECT s.tenant_id FROM sys_tenant_subscription s
    WHERE s.plan_id = $1 AND s.status IN ('trial', 'active', 'overdue')
  )
  AND NOT (rm.menu_id = ANY($2::bigint[]))`, planID, pq.Array(bound)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT r.tenant_id, r.id, a.id
FROM sys_role r
CROSS JOIN unnest($2::bigint[]) AS a(id)
WHERE r.code = 'tenant_admin'
  AND r.deleted_at IS NULL
  AND r.tenant_id IN (
    SELECT s.tenant_id FROM sys_tenant_subscription s
    WHERE s.plan_id = $1 AND s.status IN ('trial', 'active', 'overdue')
  )
ON CONFLICT (role_id, menu_id) DO NOTHING`, planID, pq.Array(bound)); err != nil {
		return err
	}
	return nil
}

// bumpPlanVersion increments sys_plan.version and records the new catalog in
// sys_plan_version. It runs inside the caller's transaction so a failed plan
// update cannot leave a version behind.
func bumpPlanVersion(ctx context.Context, tx *Tx, planID uint64) error {
	var (
		version int
		code    string
		name    string
	)
	if err := tx.QueryRowContext(ctx, `
UPDATE sys_plan SET version = version + 1, updated_at = NOW(), updated_by = $2
WHERE id = $1
RETURNING version, code, name`, planID, actorID(ctx)).Scan(&version, &code, &name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	snapshot, err := buildPlanSnapshot(ctx, tx, planID, code, name, version)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO sys_plan_version (plan_id, version, snapshot, created_by)
VALUES ($1, $2, $3::jsonb, $4)
ON CONFLICT (plan_id, version) DO NOTHING`, planID, version, string(snapshot), actorID(ctx))
	return err
}

// UpdatePlatformPlanStatus sets status on one plan. A missing plan is ErrNotFound.
func (r *TenantRepository) UpdatePlatformPlanStatus(ctx context.Context, planID uint64, status int16) error {
	var affected int64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE sys_plan SET status = $2, updated_at = NOW(), updated_by = $3
WHERE id = $1`, planID, status, actorID(ctx))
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

// replacePlanEntitlements deletes the plan's entitlement rows and inserts the
// given set. Duplicate keys in items keep the last value. The unique index
// (plan_id, entitlement_key) makes a repeated insert update in place.
// replacePlanEntitlements rewrites the quota lines of a plan. Only quota.* rows
// are cleared: the plan form edits limits, and a future non-quota entitlement
// (a feature flag, say) must survive a save that never showed it.
func replacePlanEntitlements(ctx context.Context, tx *Tx, planID uint64, items []PlanEntitlement) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sys_plan_entitlement WHERE plan_id = $1 AND entitlement_key LIKE 'quota.%'`,
		planID); err != nil {
		return err
	}
	for _, item := range items {
		if item.Key == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value, created_by, updated_by)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (plan_id, entitlement_key) DO UPDATE
SET entitlement_value = EXCLUDED.entitlement_value, updated_at = NOW(),
  updated_by = EXCLUDED.updated_by`,
			planID, item.Key, item.Value, actorID(ctx)); err != nil {
			return err
		}
	}
	return nil
}

func loadPlatformPlan(ctx context.Context, tx *Tx, planID uint64) (PlatformPlan, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT p.id, p.code, p.name, p.remark, p.status, p.sort, p.created_at,
       COALESCE(e.entitlement_key, ''), COALESCE(e.entitlement_value, '')
FROM sys_plan p
LEFT JOIN sys_plan_entitlement e ON e.plan_id = p.id
WHERE p.id = $1
ORDER BY e.entitlement_key`, planID)
	if err != nil {
		return PlatformPlan{}, err
	}
	defer rows.Close()
	var (
		item  PlatformPlan
		found bool
	)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.Remark, &item.Status, &item.Sort, &item.CreatedAt, &key, &value); err != nil {
			return PlatformPlan{}, err
		}
		if !found {
			item.Entitlements = []PlanEntitlement{}
			found = true
		}
		if key != "" {
			item.Entitlements = append(item.Entitlements, PlanEntitlement{Key: key, Value: value})
		}
	}
	if err := rows.Err(); err != nil {
		return PlatformPlan{}, err
	}
	if !found {
		return PlatformPlan{}, ErrNotFound
	}
	if err := rows.Close(); err != nil {
		return PlatformPlan{}, err
	}
	menuRows, err := tx.QueryContext(ctx, `
SELECT menu_id FROM sys_plan_menu WHERE plan_id = $1 ORDER BY menu_id`, planID)
	if err != nil {
		return PlatformPlan{}, err
	}
	defer menuRows.Close()
	item.Menus = []uint64{}
	for menuRows.Next() {
		var menuID uint64
		if err := menuRows.Scan(&menuID); err != nil {
			return PlatformPlan{}, err
		}
		item.Menus = append(item.Menus, menuID)
	}
	if err := menuRows.Err(); err != nil {
		return PlatformPlan{}, err
	}
	fillPlanDerived(&item)
	return item, nil
}

func scanPlatformTenant(scanner interface{ Scan(...any) error }) (PlatformTenant, error) {
	var (
		item       PlatformTenant
		purgeAfter sql.NullTime
		expiresAt  sql.NullTime
		trialEnds  sql.NullTime
	)
	err := scanner.Scan(
		&item.ID, &item.Code, &item.Name, &item.Status, &item.Remark, &item.CreatedAt,
		&purgeAfter, &item.PurgeStatus, &item.Slug,
		&item.PlanID, &item.PlanName, &item.SubscriptionStatus, &expiresAt, &trialEnds,
		&item.SeatsUsed, &item.SeatsLimit,
	)
	if err != nil {
		return PlatformTenant{}, err
	}
	item.PurgeAfter = nullTimePtr(purgeAfter)
	item.ExpiresAt = nullTimePtr(expiresAt)
	item.TrialEndsAt = nullTimePtr(trialEnds)
	return item, nil
}

// replaceOpenSubscription points the tenant at planID with an active term that
// ends at expiresAt. An open row is updated in place; otherwise a new active
// row is inserted. Quotas are re-applied from the live plan catalogue.
// requireEnabledPlan refuses a disabled plan for a new subscription. Keeping
// an existing subscription on a plan that was disabled later is allowed, so
// callers that may hit that case use requirePlanAssignable instead.
func requireEnabledPlan(ctx context.Context, tx *Tx, planID uint64) error {
	var enabled bool
	if err := tx.QueryRowContext(ctx, `SELECT status = 1 FROM sys_plan WHERE id = $1`, planID).Scan(&enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !enabled {
		return ErrNotFound
	}
	return nil
}

// requirePlanAssignable allows a tenant to stay on its current plan even if
// that plan has since been disabled, but refuses to select a disabled plan
// when the subscription is new or the plan actually changes.
func requirePlanAssignable(ctx context.Context, tx *Tx, tenantID, planID uint64) error {
	open, err := loadOpenSubscription(ctx, tx, tenantID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && open.PlanID == planID {
		return nil
	}
	return requireEnabledPlan(ctx, tx, planID)
}

func replaceOpenSubscription(ctx context.Context, tx *Tx, tenantID, planID uint64, expiresAt time.Time) (uint64, error) {
	if err := requireTenantAndPlan(ctx, tx, tenantID, planID); err != nil {
		return 0, err
	}
	if err := requirePlanAssignable(ctx, tx, tenantID, planID); err != nil {
		return 0, err
	}
	versionID, snapshot, err := planSnapshotFor(ctx, tx, planID)
	if err != nil {
		return 0, err
	}
	var ended sql.NullTime
	if !expiresAt.IsZero() {
		ended = sql.NullTime{Time: expiresAt.UTC(), Valid: true}
	}
	open, err := loadOpenSubscription(ctx, tx, tenantID)
	if errors.Is(err, sql.ErrNoRows) {
		var id uint64
		if err := tx.QueryRowContext(ctx, `
INSERT INTO sys_tenant_subscription (
  tenant_id, plan_id, status, ended_at, plan_version_id, plan_snapshot, created_by, updated_by
) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $7)
RETURNING id`, tenantID, planID, SubscriptionActive, ended, versionID, string(snapshot), actorID(ctx)).Scan(&id); err != nil {
			return 0, err
		}
		if err := applyPlanQuotas(ctx, sqlcstore.New(tx), tenantID, planID); err != nil {
			return 0, err
		}
		return id, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_subscription
SET plan_id = $2, status = $3, ended_at = $4, trial_ends_at = NULL, grace_ends_at = NULL,
    plan_version_id = $5, plan_snapshot = $6::jsonb, updated_at = NOW(), updated_by = $7
WHERE id = $1`, open.ID, planID, SubscriptionActive, ended, versionID, string(snapshot), actorID(ctx)); err != nil {
		return 0, err
	}
	if err := applyPlanQuotas(ctx, sqlcstore.New(tx), tenantID, planID); err != nil {
		return 0, err
	}
	return open.ID, nil
}

// fillPlanDerived projects quota.* entitlements onto the typed fields the plan
// form edits, and clears the derived values when the entitlement is absent.
func fillPlanDerived(plan *PlatformPlan) {
	plan.Seats = 0
	plan.StorageBytes = 0
	for _, item := range plan.Entitlements {
		switch item.Key {
		case "quota.seats":
			if n, ok := parseQuotaLimit(item.Value); ok {
				plan.Seats = n
			}
		case "quota.storage_bytes":
			if n, ok := parseQuotaLimit(item.Value); ok {
				plan.StorageBytes = n
			}
		}
	}
	if plan.Menus == nil {
		plan.Menus = []uint64{}
	}
}

// SyncQuotasFromPlan copies plan entitlements named quota.<key> into
// sys_tenant_quota. The quota key is the part after "quota." (quota.seats
// becomes seats). A value that is not a non-negative integer is skipped.
// An existing quota row is left unchanged.
func (r *TenantRepository) SyncQuotasFromPlan(ctx context.Context, tenantID, planID uint64) error {
	if tenantID == 0 || planID == 0 {
		return nil
	}
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		return applyPlanQuotas(ctx, sqlcstore.New(tx), tenantID, planID)
	})
}

func applyPlanQuotas(ctx context.Context, q *sqlcstore.Queries, tenantID, planID uint64) error {
	if tenantID == 0 || planID == 0 || q == nil {
		return nil
	}
	rows, err := q.ListPlanQuotaEntitlements(ctx, planID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		key, ok := strings.CutPrefix(row.EntitlementKey, "quota.")
		if !ok || key == "" {
			continue
		}
		limit, ok := parseQuotaLimit(row.EntitlementValue)
		if !ok {
			continue
		}
		if err := q.EnsureTenantQuota(ctx, sqlcstore.EnsureTenantQuotaParams{
			TenantID: tenantID, QuotaKey: key, LimitValue: limit,
		}); err != nil {
			return err
		}
	}
	return nil
}

func parseQuotaLimit(value string) (uint64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return uint64(n), true
}

// InsertImpersonation records that actorUserID is acting inside tenantID.
// The target user is the actor: the token is issued for the operator, scoped
// to that tenant. expiresAt is when the grant ends.
func (r *TenantRepository) InsertImpersonation(ctx context.Context, tenantID, actorUserID uint64, reason string, expiresAt time.Time) (uint64, error) {
	var id uint64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL)`, tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return tx.QueryRowContext(ctx, `
INSERT INTO sys_tenant_impersonation
  (tenant_id, actor_user_id, target_user_id, reason, expires_at, created_by)
VALUES ($1, $2, $2, $3, $4, $2)
RETURNING id`, tenantID, actorUserID, reason, expiresAt).Scan(&id)
	})
	return id, err
}
