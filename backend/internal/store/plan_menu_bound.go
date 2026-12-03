package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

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
// Descendants expand the children of a bound page; ancestors make the tree
// renderable and pull in the page that owns a bound button.
const menuBoundSQL = `
WITH RECURSIVE
plan_roots AS (
  SELECT m.id, m.parent_id
  FROM sys_plan_menu pm
  INNER JOIN sys_menu m ON m.id = pm.menu_id
  WHERE pm.plan_id = $1
    AND m.deleted_at IS NULL
),
fallback_roots AS (
  SELECT m.id, m.parent_id FROM sys_menu m
  WHERE m.deleted_at IS NULL AND m.code = ANY($2)
    AND NOT EXISTS (SELECT 1 FROM plan_roots)
),
roots AS (
  SELECT id, parent_id FROM plan_roots
  UNION
  SELECT id, parent_id FROM fallback_roots
),
descendants AS (
  SELECT id, parent_id FROM roots
  UNION
  SELECT m.id, m.parent_id FROM sys_menu m
  INNER JOIN descendants d ON m.parent_id = d.id
  WHERE m.deleted_at IS NULL
),
ancestors AS (
  SELECT id, parent_id FROM roots
  UNION
  SELECT m.id, m.parent_id FROM sys_menu m
  INNER JOIN ancestors a ON m.id = a.parent_id
  WHERE m.deleted_at IS NULL AND a.parent_id <> 0
)
SELECT id FROM descendants
UNION
SELECT id FROM ancestors`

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
	err := db.QueryRowContext(ctx, `
SELECT plan_id FROM sys_tenant_subscription
WHERE tenant_id = $1 AND status IN ('trial', 'active', 'overdue')
ORDER BY id DESC
LIMIT 1`, tenantID).Scan(&planID)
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
	rows, err := q.QueryContext(ctx, `
SELECT code FROM sys_menu
WHERE id = ANY($1::bigint[]) AND type = 'button' AND deleted_at IS NULL`, pq.Array(ids))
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
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_plan_menu WHERE plan_id = $1`, planID); err != nil {
		return err
	}
	if len(menuIDs) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT $1, unnest($2::bigint[])
ON CONFLICT (plan_id, menu_id) DO NOTHING`, planID, pq.Array(menuIDs))
	return wrapPlanMenuConstraint(err)
}

func wrapPlanMenuConstraint(err error) error {
	if err == nil {
		return nil
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) &&
		(pqErr.Code == "23514" || strings.Contains(pqErr.Message, "plan-selectable")) {
		return fmt.Errorf("%w: %s", ErrPlanMenuInvalid, pqErr.Message)
	}
	return err
}

// validatePlanMenus refuses a binding that names an unknown or deleted menu.
// Every live row is bindable, buttons included: the plan is an upper bound, so
// an operator may grant a single button without the rest of its page. Ancestors
// are added when the bound is resolved, not here.
func validatePlanMenus(ctx context.Context, tx *Tx, menuIDs []uint64) error {
	if len(menuIDs) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `
SELECT id FROM sys_menu
WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL`, pq.Array(menuIDs))
	if err != nil {
		return err
	}
	defer rows.Close()
	found := make(map[uint64]struct{}, len(menuIDs))
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		found[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range menuIDs {
		if _, ok := found[id]; !ok {
			return fmt.Errorf("%w: menu %d does not exist", ErrPlanMenuInvalid, id)
		}
	}
	return nil
}
