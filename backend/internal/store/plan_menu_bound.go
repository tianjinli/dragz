package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

// menuBoundSQL resolves the menu set a plan allows.
//
// $1 is the plan id (0 means "no plan"). $2 is the built-in fallback: when the
// plan has no sys_plan_menu rows at all the roots come from these codes, so a
// tenant whose plan was never configured keeps the historical tenant_admin
// pages instead of losing every menu.
//
// Roots are the plan's own bindings — every live row, buttons included.
// The binding is explicit: bound rows stay as submitted (no descendant
// expansion), while ancestors make the tree renderable and pull in the page
// that owns a bound button. Only the built-in fallback (a plan with no rows at
// all) expands descendants so its page codes keep their buttons.
//
// The `platform` subtree is excluded from every branch. Those pages are the
// platform console (menus, dictionaries, translations, configs, plugins, jobs),
// they write tables without tenant_id, and their routes are Platform-gated. A
// plan that names them is a misconfiguration, not an entitlement: excluding the
// subtree here means the binding grants nothing, and the boot-time
// tenant_admin sync also revokes a grant that predates this rule.
var menuBoundSQL = sqlQuery("StmtWithSysMenu")

// rowQuerier is the read surface shared by *DB and *Tx, so the bound can be
// resolved inside a provisioning transaction or from a pooled handle.
type rowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// resolveMenuBound returns the allowed menu ids for a plan. planID 0, or a plan
// with no binding rows, falls back to tenantAdminPageCodes (and still includes
// every required page via required_roots).
func resolveMenuBound(ctx context.Context, q rowQuerier, planID uint64) ([]uint64, error) {
	rows, err := q.QueryContext(ctx, menuBoundSQL, planID, pq.Array(tenantAdminPageCodes()))
	if err != nil {
		return nil, fmt.Errorf("resolve plan %d menu bound: %w", planID, err)
	}
	defer rows.Close()
	ids := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// openPlanID returns the plan of the tenant's open subscription, or 0 when the
// tenant has none. Only an open subscription counts: a cancelled tenant keeps
// the built-in fallback rather than a plan it no longer pays for.
func openPlanID(ctx context.Context, db *DB, tenantID uint64) (uint64, error) {
	var planID uint64
	err := db.QueryRowContext(ctx, sqlQuery("openPlanIDSelectSysTenantSubscription"), tenantID).Scan(&planID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return planID, nil
}

// menuBoundForTenant resolves the upper bound for one tenant. It reads the
// subscription, which is row-level secured, so callers pass a bypass handle and
// the tenant id is the filter.
func menuBoundForTenant(ctx context.Context, db *DB, tenantID uint64) (map[uint64]struct{}, error) {
	planID, err := openPlanID(ctx, db, tenantID)
	if err != nil {
		return nil, err
	}
	ids, err := resolveMenuBound(ctx, db, planID)
	if err != nil {
		return nil, err
	}
	bound := make(map[uint64]struct{}, len(ids))
	for _, id := range ids {
		bound[id] = struct{}{}
	}
	return bound, nil
}

// PlanMenuBound exposes the tenant's menu upper bound to callers outside the
// store (the platform console shows it, the RBAC logic validates against it).
func (r *TenantRepository) PlanMenuBound(ctx context.Context, tenantID uint64) (map[uint64]struct{}, error) {
	if tenantID == 0 {
		return nil, nil
	}
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	return menuBoundForTenant(ctx, db, tenantID)
}

// requestMenuBound is the request-tenant form. A request without a tenant (the
// platform console acting outside one) has no bound, which callers read as
// "no restriction".
func (r *AuthRepository) requestMenuBound(ctx context.Context) (map[uint64]struct{}, error) {
	tenantID := requestTenantID(ctx)
	if tenantID == 0 {
		return nil, nil
	}
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	return menuBoundForTenant(ctx, db, tenantID)
}

// boundPermissionCodes returns the button codes inside the bound. Permission
// checks read button rows, so a menu outside the bound must not contribute a
// code even when an old grant still points at it.
func boundPermissionCodes(ctx context.Context, q rowQuerier, bound map[uint64]struct{}) (map[string]struct{}, error) {
	if q == nil || len(bound) == 0 {
		return map[string]struct{}{}, nil
	}
	ids := make([]int64, 0, len(bound))
	for id := range bound {
		ids = append(ids, int64(id))
	}
	rows, err := q.QueryContext(ctx, sqlQuery("boundPermissionCodesSelectSysMenu"), pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	codes := make(map[string]struct{}, len(ids))
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes[code] = struct{}{}
	}
	return codes, rows.Err()
}

// replacePlanMenus rewrites a plan's binding. Ids are validated by the caller;
// duplicates and unknown rows collapse onto the primary key.
func replacePlanMenus(ctx context.Context, tx *Tx, planID uint64, menuIDs []uint64) error {
	if _, err := tx.ExecContext(ctx, sqlQuery("replacePlanMenusDeleteSysPlanMenu"), planID); err != nil {
		return err
	}
	if len(menuIDs) == 0 {
		if err := pruneGrantsOutsideBound(ctx, tx, planID); err != nil {
			return err
		}
		return nil
	}
	_, err := tx.ExecContext(ctx, sqlQuery("replacePlanMenusInsertSysPlanMenu"), planID, pq.Array(menuIDs))
	if err := wrapPlanMenuConstraint(err); err != nil {
		return err
	}
	return pruneGrantsOutsideBound(ctx, tx, planID)
}

// pruneGrantsOutsideBound revokes role grants the plan no longer covers, for
// every tenant whose open subscription points at this plan.
//
// The plan is documented as an upper bound, but the enforcer loads policies
// straight from sys_role_menu and never consults sys_plan_menu. A grant that
// predates a plan edit therefore keeps passing AllowAny after the menu was
// removed from the plan: the page disappears from the sidebar and from
// /api/auth/codes, yet the API stays reachable. Pruning here makes the bound
// real at the data layer, once per plan edit instead of once per request. The
// caller must reload the policies afterwards.
func pruneGrantsOutsideBound(ctx context.Context, tx *Tx, planID uint64) error {
	boundIDs, err := resolveMenuBound(ctx, tx, planID)
	if err != nil {
		return err
	}
	if len(boundIDs) == 0 {
		// An empty bound would delete every grant. resolveMenuBound falls back
		// to the built-in page set, so this only guards against a future change
		// that removes the fallback.
		return nil
	}
	kept := make([]int64, 0, len(boundIDs))
	for _, id := range boundIDs {
		kept = append(kept, int64(id))
	}
	_, err = tx.ExecContext(ctx, sqlQuery("pruneGrantsOutsideBoundDeleteSysRoleMenu"), pq.Array(kept), planID)
	return err
}

func wrapPlanMenuConstraint(err error) error {
	if err == nil {
		return nil
	}
	// The menu scope mechanism (and its plan-selectable CHECK) was dropped when
	// menu scopes were retired, so the only binding error left is a foreign key
	// miss, which validatePlanMenus already reports as ErrPlanMenuInvalid.
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23514" {
		return fmt.Errorf("%w: %s", ErrPlanMenuInvalid, pqErr.Message)
	}
	return err
}

// pruneTenantGrantsOutsideBound is the single-tenant form of
// pruneGrantsOutsideBound, used when a subscription moves to another plan. A
// downgrade that only hides menus leaves the old API grants in place, so the
// tenant would keep using a plan it no longer pays for.
func pruneTenantGrantsOutsideBound(ctx context.Context, tx *Tx, tenantID, planID uint64) error {
	boundIDs, err := resolveMenuBound(ctx, tx, planID)
	if err != nil {
		return err
	}
	if len(boundIDs) == 0 {
		return nil
	}
	kept := make([]int64, 0, len(boundIDs))
	for _, id := range boundIDs {
		kept = append(kept, int64(id))
	}
	_, err = tx.ExecContext(ctx, sqlQuery("pruneTenantGrantsOutsideBoundDeleteSysRoleMenu"), pq.Array(kept), tenantID)
	return err
}

// listPlanMenuIDs returns the menu ids currently bound to a plan.
func listPlanMenuIDs(ctx context.Context, tx *Tx, planID uint64) ([]uint64, error) {
	rows, err := tx.QueryContext(ctx, sqlQuery("listPlanMenuIDsSelectSysPlanMenu"), planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]uint64, 0)
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// pruneStalePlanMenus deletes plan bindings whose menu row is missing or was
// soft deleted. Retired menus keep their role grants for revival, but a plan
// may only bind live rows: a stale id would be rejected the next time the plan
// is saved and would appear in version snapshots as a phantom menu.
func pruneStalePlanMenus(ctx context.Context, tx *Tx) error {
	if _, err := tx.ExecContext(ctx, sqlQuery("pruneStalePlanMenusDeleteSysPlanMenu")); err != nil {
		return fmt.Errorf("prune stale plan menus: %w", err)
	}
	return nil
}

// validatePlanMenus refuses a binding that names an unknown or deleted menu.
// Every live tenant-facing row is bindable, buttons included: the plan is an
// upper bound, so an operator may grant a single button without the rest of its
// page. Ancestors are added when the bound is resolved, not here.
//
// preserved holds ids the plan already binds. Those are grandfathered when the
// menu or its plugin was disabled later — same convention as role grants —
// while newly added ids must still be assignable (status=1, plugin enabled).
// A preserved id that has since been soft deleted is dropped from the returned
// binding instead of failing: menu retirement is not an operator error, and
// the stale row may still be on its way out from a client that read the plan
// before the sync pruned it.
//
// The platform console subtree is refused outright. Its pages write global
// tables and its routes are Platform-gated, so binding them either grants
// nothing (the bound resolver drops them) or, before that rule existed, handed
// a tenant the whole platform. Refusing here makes the mistake visible instead
// of silently ineffective.
func validatePlanMenus(ctx context.Context, tx *Tx, menuIDs, preserved []uint64) ([]uint64, error) {
	if len(menuIDs) == 0 {
		return menuIDs, nil
	}
	rows, err := tx.QueryContext(ctx, sqlQuery("validatePlanMenusSelectSysMenu"), pq.Array(menuIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := make(map[uint64]struct{}, len(menuIDs))
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		found[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	preservedSet := make(map[uint64]struct{}, len(preserved))
	for _, id := range preserved {
		preservedSet[id] = struct{}{}
	}
	live := make([]uint64, 0, len(menuIDs))
	for _, id := range menuIDs {
		if _, ok := found[id]; ok {
			live = append(live, id)
			continue
		}
		if _, ok := preservedSet[id]; ok {
			continue
		}
		return nil, fmt.Errorf("%w: menu %d does not exist", ErrPlanMenuInvalid, id)
	}

	platform, err := platformMenuIDs(ctx, tx, live)
	if err != nil {
		return nil, err
	}
	if len(platform) > 0 {
		return nil, fmt.Errorf("%w: menu %d is part of the platform console", ErrPlanMenuPlatform, platform[0])
	}

	added := addedIDs(live, preserved)
	if len(added) == 0 {
		return live, nil
	}
	assignableRows, err := tx.QueryContext(ctx, sqlQuery("validatePlanMenusSelectSysMenu2"), pq.Array(added))
	if err != nil {
		return nil, err
	}
	defer assignableRows.Close()
	assignable := make(map[uint64]struct{}, len(added))
	for assignableRows.Next() {
		var id uint64
		if err := assignableRows.Scan(&id); err != nil {
			return nil, err
		}
		assignable[id] = struct{}{}
	}
	if err := assignableRows.Err(); err != nil {
		return nil, err
	}
	for _, id := range added {
		if _, ok := assignable[id]; !ok {
			return nil, fmt.Errorf("%w: menu %d is not assignable", ErrPlanMenuInvalid, id)
		}
	}
	return live, nil
}

// platformMenuIDs returns which of menuIDs belong to the `platform` directory
// subtree. One recursive walk, used by both the plan binding validator and the
// bound resolver's exclusion.
func platformMenuIDs(ctx context.Context, tx *Tx, menuIDs []uint64) ([]uint64, error) {
	if len(menuIDs) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, sqlQuery("platformMenuIDsWithSysMenu"), pq.Array(menuIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
