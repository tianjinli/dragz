package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"

	"github.com/lib/pq"
)

// PlatformTenant is one sys_tenant row as the operator console lists it.
type PlatformTenant struct {
	ID      uint64 `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Remark  string `json:"remark"`
	Slug    string `json:"slug"`
	// Domains is every custom host bound to the tenant, oldest first. slug is
	// the primary label and stays in its own field; the console merges both.
	Domains   []string  `json:"domains"`
	CreatedAt time.Time `json:"createdAt"`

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
	Enabled      bool              `json:"enabled"`
	Sort         int               `json:"sort"`
	Version      int               `json:"version"`
	CreatedAt    time.Time         `json:"createdAt"`
	Entitlements []PlanEntitlement `json:"entitlements"`
	Menus        []uint64          `json:"menus"`
	Seats        uint64            `json:"seats"`
	StorageBytes uint64            `json:"storageBytes"`
}

// PlanVersion is one historical snapshot of a plan, as shown in the version
// history drawer. Seats and StorageBytes are derived from Entitlements the
// same way PlatformPlan derives them; old snapshots without menus decode with
// an empty menu list.
type PlanVersion struct {
	ID           uint64            `json:"id"`
	Version      int               `json:"version"`
	Code         string            `json:"code"`
	Name         string            `json:"name"`
	Entitlements []PlanEntitlement `json:"entitlements"`
	Menus        []uint64          `json:"menus"`
	Seats        uint64            `json:"seats"`
	StorageBytes uint64            `json:"storageBytes"`
	CreatedAt    time.Time         `json:"createdAt"`
	Operator     string            `json:"operator"`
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
		err := tx.QueryRowContext(ctx, sqlQuery("ExistsSelectSysTenant"), tenantID).Scan(&found)
		return err
	})
	return found, err
}

// platformTenantSelect is the console row shape: the tenant, its open
// subscription and the seat quota. LATERAL keeps it to one row per tenant even
// though history holds many subscriptions.
var platformTenantSelect = sqlQuery("ExistsSelectSysTenant2")

// ListPlatformTenants returns one page of live tenants, oldest id first.
// keyword matches code or name; empty means no filter. enabledFilter nil means
// any enabled state; true/false filters sys_tenant.enabled.
func (r *TenantRepository) ListPlatformTenants(ctx context.Context, keyword string, enabledFilter *bool, page, pageSize int) (PlatformTenantPage, error) {
	page, pageSize = normalizePage(page, pageSize)
	keyword = strings.TrimSpace(keyword)
	pattern := "%" + keyword + "%"
	out := PlatformTenantPage{Items: []PlatformTenant{}, Page: page, PageSize: pageSize}
	var enabledValue bool
	var enabledSet bool
	if enabledFilter != nil {
		enabledValue = *enabledFilter
		enabledSet = true
	}
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		if err := tx.QueryRowContext(ctx, sqlQuery("ListPlatformTenantsSelectSysTenant"),
			keyword, pattern, enabledSet, enabledValue).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, platformTenantSelect+`
WHERE t.deleted_at IS NULL
  AND ($1 = '' OR t.code ILIKE $2 OR t.name ILIKE $2)
  AND (NOT $3::boolean OR t.enabled = $4)
ORDER BY t.id
LIMIT $5 OFFSET $6`,
			keyword, pattern, enabledSet, enabledValue, pageSize, (page-1)*pageSize)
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
	rows, err := tx.QueryContext(ctx, sqlQuery("fillTenantDomainsSelectSysTenantDomain"), pq.Array(ids))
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
	Enabled    bool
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
	Enabled   bool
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
	enabled := in.Enabled
	var out CreatePlatformTenantResult
	invitedBy := in.InvitedBy
	if invitedBy == 0 {
		invitedBy = actorID(ctx)
	}
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var id uint64
		err := tx.QueryRowContext(ctx, sqlQuery("CreatePlatformTenantInsertSysTenant"), in.Code, in.Name, enabled, in.Slug, in.Remark, actorID(ctx)).Scan(&id)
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
// subscription on the chosen plan with the given expiry. A missing row is
// ErrNotFound; a missing or disabled plan is ErrNotFound.
func (r *TenantRepository) UpdatePlatformTenant(ctx context.Context, tenantID uint64, in UpdatePlatformTenantInput) (PlatformTenant, error) {
	enabled := in.Enabled
	var item PlatformTenant
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, sqlQuery("UpdatePlatformTenantUpdateSysTenant"),
			tenantID, in.Name, in.Remark, in.Slug, enabled, actorID(ctx))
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

// UpdatePlatformTenantStatus sets enabled on a live tenant. A missing row is
// ErrNotFound.
func (r *TenantRepository) UpdatePlatformTenantStatus(ctx context.Context, tenantID uint64, enabled bool) error {
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, sqlQuery("UpdatePlatformTenantStatusUpdateSysTenant"), tenantID, enabled, actorID(ctx))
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
	})
}

// ListPlatformPlans returns every plan with its entitlement rows. keyword
// matches code or name; empty means no filter.
func (r *TenantRepository) ListPlatformPlans(ctx context.Context, keyword string) ([]PlatformPlan, error) {
	keyword = strings.TrimSpace(keyword)
	pattern := "%" + keyword + "%"
	var items []PlatformPlan
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := tx.QueryContext(ctx, sqlQuery("ListPlatformPlansSelectSysPlan"), keyword, pattern)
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
				enabled   bool
				sort      int
				version   int
				createdAt time.Time
				key       string
				value     string
			)
			if err := rows.Scan(&id, &code, &name, &remark, &enabled, &sort, &version, &createdAt, &key, &value); err != nil {
				return err
			}
			at, ok := index[id]
			if !ok {
				items = append(items, PlatformPlan{
					ID: id, Code: code, Name: name, Remark: remark,
					Enabled: enabled, Sort: sort, Version: version, CreatedAt: createdAt,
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
		menuRows, err := tx.QueryContext(ctx, sqlQuery("ListPlatformPlansSelectSysPlanMenu"))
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

// ListPlanVersions returns the snapshot history of one plan, newest first.
// A missing plan is ErrNotFound. Old snapshots written before menus joined the
// snapshot decode with an empty menu list. A legacy plan that never had a
// catalogue edit may predate the v1 seed: when the history comes back empty,
// one snapshot is backfilled from the current catalogue (creator 0, since no
// operator authored it) so the drawer is never blank.
func (r *TenantRepository) ListPlanVersions(ctx context.Context, planID uint64) ([]PlanVersion, error) {
	items := []PlanVersion{}
	err := r.readPlatform(ctx, func(ctx context.Context, tx *Tx) error {
		var exists int
		err := tx.QueryRowContext(ctx, sqlQuery("ListPlanVersionsSelectSysPlanExists"), planID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		scan := func() error {
			rows, err := tx.QueryContext(ctx, sqlQuery("ListPlanVersionsSelectSysPlanVersion"), planID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var (
					item     PlanVersion
					snapshot []byte
				)
				if err := rows.Scan(&item.ID, &item.Version, &snapshot, &item.CreatedAt, &item.Operator); err != nil {
					return err
				}
				var parsed planSnapshot
				if err := json.Unmarshal(snapshot, &parsed); err != nil {
					// A corrupt snapshot should not hide the rest of the history.
					parsed = planSnapshot{}
				}
				item.Code = parsed.Code
				item.Name = parsed.Name
				keys := make([]string, 0, len(parsed.Entitlements))
				for key := range parsed.Entitlements {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				item.Entitlements = make([]PlanEntitlement, 0, len(keys))
				for _, key := range keys {
					item.Entitlements = append(item.Entitlements, PlanEntitlement{Key: key, Value: parsed.Entitlements[key]})
				}
				menus := parsed.Menus
				if menus == nil {
					menus = []uint64{}
				}
				item.Menus = menus
				derived := PlatformPlan{Entitlements: item.Entitlements, Menus: item.Menus}
				fillPlanDerived(&derived)
				item.Seats = derived.Seats
				item.StorageBytes = derived.StorageBytes
				items = append(items, item)
			}
			return rows.Err()
		}
		if err := scan(); err != nil {
			return err
		}
		if len(items) > 0 {
			return nil
		}
		if _, _, err := planSnapshotForWithActor(ctx, tx, planID, 0); err != nil {
			return err
		}
		items = []PlanVersion{}
		return scan()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// PlanWrite is a create or update of one sys_plan row.
// Nil Remark, Status, or Sort means "leave the stored value" on update.
// On create the caller should set them. ReplaceEntitlements rewrites the
// entitlement rows; nil Menus leaves the menu binding alone.
type PlanWrite struct {
	Code                string
	Name                string
	Remark              *string
	Enabled             *bool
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
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	sort := 0
	if in.Sort != nil {
		sort = *in.Sort
	}
	var item PlatformPlan
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var id uint64
		err := tx.QueryRowContext(ctx, sqlQuery("CreatePlatformPlanInsertSysPlan"), in.Code, in.Name, remark, enabled, sort, actorID(ctx)).Scan(&id)
		if err != nil {
			return wrapDuplicate(err)
		}
		if err := replacePlanEntitlements(ctx, tx, id, in.Entitlements); err != nil {
			return err
		}
		if in.Menus != nil {
			menus, err := validatePlanMenus(ctx, tx, *in.Menus, nil)
			if err != nil {
				return err
			}
			if err := replacePlanMenus(ctx, tx, id, menus); err != nil {
				return err
			}
		}
		// Seed the v1 snapshot once the entitlements and menu binding are in
		// place, so a brand-new plan has a complete history from the start.
		// planSnapshotFor is idempotent (ON CONFLICT DO NOTHING).
		if _, _, err := planSnapshotFor(ctx, tx, id); err != nil {
			return err
		}
		item, err = loadPlatformPlan(ctx, tx, id)
		return err
	})
	return item, err
}

// UpdatePlatformPlan rewrites the plan fields that were provided.
// A missing plan is ErrNotFound. A code collision is ErrDuplicateEntry.
// Entitlements are replaced only when ReplaceEntitlements is set.
//
// The console submits every field on save, so the version is only bumped when
// the catalogue actually changes (code, name, entitlements or menu binding).
// A no-op edit leaves the version history and tenant propagation untouched.
// The returned bool reports whether any field changed, so callers can tell a
// no-op save from a real update.
func (r *TenantRepository) UpdatePlatformPlan(ctx context.Context, planID uint64, in PlanWrite) (PlatformPlan, bool, error) {
	var remark sql.NullString
	if in.Remark != nil {
		remark = sql.NullString{String: *in.Remark, Valid: true}
	}
	var enabled sql.NullBool
	if in.Enabled != nil {
		enabled = sql.NullBool{Bool: *in.Enabled, Valid: true}
	}
	var sort sql.NullInt32
	if in.Sort != nil {
		sort = sql.NullInt32{Int32: int32(*in.Sort), Valid: true}
	}
	var (
		item    PlatformPlan
		changed bool
	)
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		cur, err := loadPlatformPlan(ctx, tx, planID)
		if err != nil {
			return err
		}
		// Validate before comparing: validatePlanMenus drops retired ids from
		// the submitted set, so only its result is the effective binding.
		var nextMenus []uint64
		menusChanged := false
		if in.Menus != nil {
			preserved, err := listPlanMenuIDs(ctx, tx, planID)
			if err != nil {
				return err
			}
			nextMenus, err = validatePlanMenus(ctx, tx, *in.Menus, preserved)
			if err != nil {
				return err
			}
			menusChanged = !sameUint64Set(cur.Menus, nextMenus)
		}
		entitlementsChanged := in.ReplaceEntitlements &&
			!samePlanEntitlements(cur.Entitlements, in.Entitlements)
		identityChanged := in.Code != cur.Code || in.Name != cur.Name
		catalogChanged := identityChanged || entitlementsChanged || menusChanged
		changed = catalogChanged ||
			(in.Remark != nil && *in.Remark != cur.Remark) ||
			(in.Enabled != nil && *in.Enabled != cur.Enabled) ||
			(in.Sort != nil && *in.Sort != cur.Sort)
		if !changed {
			item = cur
			return nil
		}
		result, err := tx.ExecContext(ctx, sqlQuery("UpdatePlatformPlanUpdateSysPlan"), planID, in.Code, in.Name, remark, enabled, sort, actorID(ctx))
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
		if entitlementsChanged {
			if err := replacePlanEntitlements(ctx, tx, planID, in.Entitlements); err != nil {
				return err
			}
		}
		if menusChanged {
			if err := replacePlanMenus(ctx, tx, planID, nextMenus); err != nil {
				return err
			}
		}
		if catalogChanged {
			// The version row is an audit trail: a plan edit is meant to reach
			// every tenant already on the plan, so nothing is pinned to the old
			// snapshot. A rename is part of the catalogue too — without this
			// bump the history would keep showing the old name with no trace
			// of who changed it.
			if err := bumpPlanVersion(ctx, tx, planID); err != nil {
				return err
			}
			if entitlementsChanged || menusChanged {
				if err := propagatePlan(ctx, tx, planID); err != nil {
					return err
				}
			}
		}
		item, err = loadPlatformPlan(ctx, tx, planID)
		return err
	})
	return item, changed, err
}

// samePlanEntitlements reports whether replacing the quota.* rows with items
// leaves the entitlement set unchanged. Duplicate keys in items keep the last
// value, matching replacePlanEntitlements' upsert.
func samePlanEntitlements(current, items []PlanEntitlement) bool {
	effective := make(map[string]string, len(current)+len(items))
	for _, item := range current {
		if !strings.HasPrefix(item.Key, "quota.") {
			effective[item.Key] = item.Value
		}
	}
	for _, item := range items {
		if item.Key != "" {
			effective[item.Key] = item.Value
		}
	}
	if len(effective) != len(current) {
		return false
	}
	for _, item := range current {
		if value, ok := effective[item.Key]; !ok || value != item.Value {
			return false
		}
	}
	return true
}

func sameUint64Set(current, next []uint64) bool {
	present := make(map[uint64]struct{}, len(current))
	for _, id := range current {
		present[id] = struct{}{}
	}
	seen := make(map[uint64]struct{}, len(next))
	for _, id := range next {
		if _, ok := present[id]; !ok {
			return false
		}
		seen[id] = struct{}{}
	}
	return len(seen) == len(present)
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
	if _, err := tx.ExecContext(ctx, sqlQuery("propagatePlanInsertSysTenantQuota"), planID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("propagatePlanDeleteSysTenantQuota"), planID); err != nil {
		return err
	}

	bound, err := resolveMenuBound(ctx, tx, planID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("propagatePlanDeleteSysRoleMenu"), planID, pq.Array(bound)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("propagatePlanInsertSysRoleMenu"), planID, pq.Array(bound)); err != nil {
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
	if err := tx.QueryRowContext(ctx, sqlQuery("bumpPlanVersionUpdateSysPlan"), planID, actorID(ctx)).Scan(&version, &code, &name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	snapshot, err := buildPlanSnapshot(ctx, tx, planID, code, name, version)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, sqlQuery("bumpPlanVersionInsertSysPlanVersion"), planID, version, string(snapshot), actorID(ctx))
	return err
}

// UpdatePlatformPlanStatus sets status on one plan. A missing plan is ErrNotFound.
func (r *TenantRepository) UpdatePlatformPlanStatus(ctx context.Context, planID uint64, enabled bool) error {
	var affected int64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, sqlQuery("UpdatePlatformPlanStatusUpdateSysPlan"), planID, enabled, actorID(ctx))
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
		sqlQuery("replacePlanEntitlementsDeleteSysPlanEntitlement"),
		planID); err != nil {
		return err
	}
	for _, item := range items {
		if item.Key == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, sqlQuery("replacePlanEntitlementsInsertSysPlanEntitlement"),
			planID, item.Key, item.Value, actorID(ctx)); err != nil {
			return err
		}
	}
	return nil
}

func loadPlatformPlan(ctx context.Context, tx *Tx, planID uint64) (PlatformPlan, error) {
	rows, err := tx.QueryContext(ctx, sqlQuery("loadPlatformPlanSelectSysPlan"), planID)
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
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.Remark, &item.Enabled, &item.Sort, &item.Version, &item.CreatedAt, &key, &value); err != nil {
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
	menuRows, err := tx.QueryContext(ctx, sqlQuery("loadPlatformPlanSelectSysPlanMenu"), planID)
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
		item      PlatformTenant
		expiresAt sql.NullTime
		trialEnds sql.NullTime
	)
	err := scanner.Scan(
		&item.ID, &item.Code, &item.Name, &item.Enabled, &item.Remark, &item.CreatedAt,
		&item.Slug,
		&item.PlanID, &item.PlanName, &item.SubscriptionStatus, &expiresAt, &trialEnds,
		&item.SeatsUsed, &item.SeatsLimit,
	)
	if err != nil {
		return PlatformTenant{}, err
	}
	item.ExpiresAt = nullTimePtr(expiresAt)
	item.TrialEndsAt = nullTimePtr(trialEnds)
	return item, nil
}

func loadPlatformTenant(ctx context.Context, tx *Tx, tenantID uint64) (PlatformTenant, error) {
	row := tx.QueryRowContext(ctx, platformTenantSelect+`
WHERE t.deleted_at IS NULL AND t.id = $1`, tenantID)
	item, err := scanPlatformTenant(row)
	if err == sql.ErrNoRows {
		return PlatformTenant{}, ErrNotFound
	}
	return item, err
}

// replaceOpenSubscription points the tenant at planID with an active term that
// ends at expiresAt. An open row is updated in place; otherwise a new active
// row is inserted. Quotas are re-applied from the live plan catalogue.
// requireEnabledPlan refuses a disabled plan for a new subscription. Keeping
// an existing subscription on a plan that was disabled later is allowed, so
// callers that may hit that case use requirePlanAssignable instead.
func requireEnabledPlan(ctx context.Context, tx *Tx, planID uint64) error {
	var enabled bool
	if err := tx.QueryRowContext(ctx, sqlQuery("requireEnabledPlanSelectSysPlan"), planID).Scan(&enabled); err != nil {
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
		if err := tx.QueryRowContext(ctx, sqlQuery("replaceOpenSubscriptionInsertSysTenantSubscription"), tenantID, planID, SubscriptionActive, ended, versionID, string(snapshot), actorID(ctx)).Scan(&id); err != nil {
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
	if _, err := tx.ExecContext(ctx, sqlQuery("replaceOpenSubscriptionUpdateSysTenantSubscription"), open.ID, planID, SubscriptionActive, ended, versionID, string(snapshot), actorID(ctx)); err != nil {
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
		if err := tx.QueryRowContext(ctx, sqlQuery("InsertImpersonationSelectSysTenant"), tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return tx.QueryRowContext(ctx, sqlQuery("InsertImpersonationInsertSysTenantImpersonation"), tenantID, actorUserID, reason, expiresAt).Scan(&id)
	})
	return id, err
}
