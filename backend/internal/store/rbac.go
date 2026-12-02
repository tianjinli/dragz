package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// Data scope values of sys_role.data_scope. The numbers are the single wire and
// database encoding; keep them stable.
const (
	DataScopeAll             int16 = 0 // 全部数据
	DataScopeSelf            int16 = 1 // 仅本人数据
	DataScopeDept            int16 = 2 // 本部门数据
	DataScopeDeptAndChildren int16 = 3 // 本部门及以下数据
	DataScopeCustom          int16 = 4 // 自定义部门数据
)

// Role is one sys_role row together with its user count.
type Role struct {
	ID        uint64    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	DataScope int16     `json:"dataScope"`
	Sort      int       `json:"sort"`
	Status    int8      `json:"status"`
	IsSystem  bool      `json:"isSystem"`
	Remark    string    `json:"remark"`
	UserCount int64     `json:"userCount"`
	CreatedAt time.Time `json:"createdAt"`
}

// SaveRoleInput is the payload shared by create and update.
type SaveRoleInput struct {
	Code          string
	Name          string
	DataScope     int16
	Sort          int
	Status        int8
	Remark        string
	DepartmentIDs []uint64
}

// RoleGrants is the single grant tree: menu nodes and permission buttons are
// both rows of sys_menu, so there is no separate permission id list.
type RoleGrants struct {
	RoleID        uint64   `json:"roleId"`
	DataScope     int16    `json:"dataScope"`
	MenuIDs       []uint64 `json:"menuIds"`
	DepartmentIDs []uint64 `json:"departmentIds"`
}

// MenuResource is one sys_menu row as the menu manager shows it, buttons included.
type MenuResource struct {
	ID        uint64 `json:"id"`
	ParentID  uint64 `json:"parentId"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	RouteName string `json:"routeName"`
	RoutePath string `json:"routePath"`
	Component string `json:"component"`
	Redirect  string `json:"redirect"`
	Icon      string `json:"icon"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	// Managed marks a row the route-table sync owns (a declared permission
	// code). The admin UI uses it to lock the fields the sync overwrites.
	Managed   bool      `json:"managed"`
	Sort      int       `json:"sort"`
	Status    int8      `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	// Scope is "tenant" when a plan may bind this menu, "platform" otherwise.
	Scope string `json:"scope"`
}

// SaveMenuInput is the payload shared by create and update.
type SaveMenuInput struct {
	ParentID  uint64
	Type      string
	Scope     string
	Name      string
	Code      string
	RouteName string
	RoutePath string
	Component string
	Redirect  string
	Icon      string
	Method    string
	Path      string
	Sort      int
	Status    int8
}

// ListRoles returns every role filtered by keyword and status. A nil status means "any status".
func (r *AuthRepository) ListRoles(ctx context.Context, keyword string, status *int8) ([]Role, error) {
	rows, err := r.queries.ListRolesFiltered(ctx, sqlcstore.ListRolesFilteredParams{
		KeywordPattern: optionalPattern(keyword), Status: optionalInt16(status),
	})
	if err != nil {
		return nil, err
	}
	items := make([]Role, 0, len(rows))
	for _, row := range rows {
		items = append(items, Role{
			ID: uint64(row.ID), Code: row.Code, Name: row.Name, DataScope: row.DataScope,
			Sort: int(row.Sort), Status: int8(row.Status), IsSystem: row.IsSystem,
			Remark: row.Remark, UserCount: row.UserCount, CreatedAt: row.CreatedAt,
		})
	}
	return items, nil
}

func (r *AuthRepository) replaceRoleDepartments(
	ctx context.Context,
	q *sqlcstore.Queries,
	roleID uint64,
	dataScope int16,
	departmentIDs []uint64,
) error {
	if err := q.DeleteRoleDepartments(ctx, roleID); err != nil {
		return err
	}
	if dataScope != DataScopeCustom {
		return nil
	}
	for _, departmentID := range distinctIDs(departmentIDs) {
		if err := q.InsertRoleDepartment(ctx, sqlcstore.InsertRoleDepartmentParams{
			RoleID: roleID, DepartmentID: departmentID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// CreateRole inserts a role and reports a code clash as ErrDuplicateEntry.
func (r *AuthRepository) CreateRole(ctx context.Context, input SaveRoleInput) (uint64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	id, err := q.CreateRole(ctx, sqlcstore.CreateRoleParams{
		Code: input.Code, Name: input.Name, DataScope: input.DataScope,
		Sort: int32(input.Sort), Status: int16(input.Status), Remark: input.Remark,
		CreatedBy: actorID(ctx),
	})
	if err != nil {
		return 0, wrapDuplicate(err)
	}
	roleID := uint64(id)
	if err := r.replaceRoleDepartments(ctx, q, roleID, input.DataScope, input.DepartmentIDs); err != nil {
		return 0, err
	}
	return roleID, tx.Commit()
}

// UpdateRole rewrites a role. The built-in super administrator is refused by the query's WHERE clause and surfaces as ErrRoleProtected.
func (r *AuthRepository) UpdateRole(ctx context.Context, roleID uint64, input SaveRoleInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.UpdateRole(ctx, sqlcstore.UpdateRoleParams{
		Code: input.Code, Name: input.Name, DataScope: input.DataScope,
		Sort: int32(input.Sort), Status: int16(input.Status), Remark: input.Remark, ID: int64(roleID),
		UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrRoleProtected
	}
	if err := r.replaceRoleDepartments(ctx, q, roleID, input.DataScope, input.DepartmentIDs); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateRoleStatus enables or disables a role.
func (r *AuthRepository) UpdateRoleStatus(ctx context.Context, roleID uint64, status int8) error {
	affected, err := r.queries.UpdateRoleStatus(ctx, sqlcstore.UpdateRoleStatusParams{
		Status: int16(status), ID: int64(roleID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrRoleProtected
	}
	return nil
}

// DeleteRole soft deletes a role. System roles and roles still assigned to a user are refused with ErrProtected.
func (r *AuthRepository) DeleteRole(ctx context.Context, roleID uint64) error {
	checks, err := r.queries.GetRoleDeleteChecks(ctx, int64(roleID))
	if err != nil {
		return err
	}
	if checks.IsSystem || checks.UserCount > 0 {
		return ErrProtected
	}
	affected, err := r.queries.SoftDeleteRole(ctx, sqlcstore.SoftDeleteRoleParams{
		ID: int64(roleID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// GetRoleGrants loads the single grant tree of a role: menu ids (pages and buttons alike), the data scope and the custom departments.
func (r *AuthRepository) GetRoleGrants(ctx context.Context, roleID uint64) (RoleGrants, error) {
	grants := RoleGrants{RoleID: roleID}
	var err error
	grants.DataScope, err = r.queries.GetRoleDataScope(ctx, int64(roleID))
	if err != nil {
		return RoleGrants{}, err
	}
	grants.MenuIDs, err = r.queries.ListRoleMenuIDs(ctx, roleID)
	if err != nil {
		return RoleGrants{}, err
	}
	grants.DepartmentIDs, err = r.queries.ListRoleDepartmentIDs(ctx, roleID)
	return grants, err
}

// resolveGrantMenuIDs filters the submitted menu ids down to live rows and
// completes every ancestor chain. The admin UI already cascades its checks, so
// this guards the API boundary: a granted button whose parent page is missing
// would carry a working permission code (the enforcer reads button rows only)
// while the sidebar query — which aggregates parents from granted non-button
// rows — would never show the page. Unknown or deleted ids are dropped
// silently; a dirty parent_id cycle is cut by the granted set.
func resolveGrantMenuIDs(menus []sqlcstore.ListMenuResourcesRow, requested []uint64) []uint64 {
	parentByID := make(map[uint64]uint64, len(menus))
	for _, menu := range menus {
		parentByID[uint64(menu.ID)] = menu.ParentID
	}
	granted := make(map[uint64]struct{}, len(requested))
	for _, id := range distinctIDs(requested) {
		if _, live := parentByID[id]; !live {
			continue
		}
		for cur := id; cur != 0; {
			if _, seen := granted[cur]; seen {
				// Already collected by an earlier walk — which also ends a
				// dirty parent_id cycle before it can spin forever.
				break
			}
			granted[cur] = struct{}{}
			parent, live := parentByID[cur]
			if !live || parent == 0 {
				break // dangling parent pointer: keep what was collected
			}
			if _, parentLive := parentByID[parent]; !parentLive {
				break // the parent is itself deleted or unknown: never grant it
			}
			cur = parent
		}
	}
	ids := make([]uint64, 0, len(granted))
	for id := range granted {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// SaveRoleGrants replaces the whole grant set in one transaction. The built-in super administrator is refused with ErrProtected.
func (r *AuthRepository) SaveRoleGrants(ctx context.Context, grants RoleGrants) error {
	isSystem, err := r.queries.GetRoleIsSystem(ctx, int64(grants.RoleID))
	if err != nil {
		return err
	}
	if isSystem {
		return ErrProtected
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := q.UpdateRoleDataScope(ctx, sqlcstore.UpdateRoleDataScopeParams{
		DataScope: grants.DataScope, ID: int64(grants.RoleID), UpdatedBy: actorID(ctx),
	}); err != nil {
		return err
	}
	if err := q.DeleteRoleMenus(ctx, grants.RoleID); err != nil {
		return err
	}
	menus, err := q.ListMenuResources(ctx)
	if err != nil {
		return err
	}
	granted := resolveGrantMenuIDs(menus, grants.MenuIDs)
	// The plan bound is the tenant's ceiling. Refuse rather than trim: a
	// silently smaller grant set makes the caller believe it saved more than
	// it did, and the next screen shows a different answer.
	bound, err := r.requestMenuBound(ctx)
	if err != nil {
		return err
	}
	if bound != nil {
		for _, menuID := range granted {
			if _, ok := bound[menuID]; !ok {
				return fmt.Errorf("%w: menu %d", ErrMenuOutOfPlanBound, menuID)
			}
		}
	}
	for _, menuID := range granted {
		if err := q.InsertRoleMenu(ctx, sqlcstore.InsertRoleMenuParams{RoleID: grants.RoleID, MenuID: menuID}); err != nil {
			return err
		}
	}
	if err := q.DeleteRoleDepartments(ctx, grants.RoleID); err != nil {
		return err
	}
	for _, departmentID := range distinctIDs(grants.DepartmentIDs) {
		if err := q.InsertRoleDepartment(ctx, sqlcstore.InsertRoleDepartmentParams{RoleID: grants.RoleID, DepartmentID: departmentID}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListMenuResources returns the flat menu table, which the admin UI turns into a tree.
//
// A tenant caller sees only what its plan allows: the role editor must not
// offer a page the save would refuse. A super administrator gets the full
// table, because the menu manager has to be able to edit platform pages.
func (r *AuthRepository) ListMenuResources(ctx context.Context, superAdmin bool) ([]MenuResource, error) {
	rows, err := r.queries.ListMenuResources(ctx)
	if err != nil {
		return nil, err
	}
	var bound map[uint64]struct{}
	if !superAdmin {
		bound, err = r.requestMenuBound(ctx)
		if err != nil {
			return nil, err
		}
	}
	items := make([]MenuResource, 0, len(rows))
	for _, row := range rows {
		if bound != nil {
			if _, ok := bound[uint64(row.ID)]; !ok {
				continue
			}
		}
		items = append(items, MenuResource{
			ID: uint64(row.ID), ParentID: row.ParentID, Type: row.Type, Name: row.Name, Code: row.Code,
			RouteName: row.RouteName, RoutePath: row.RoutePath, Component: row.Component, Redirect: row.Redirect,
			Icon: row.Icon, Sort: int(row.Sort), Status: int8(row.Status),
			Method: row.Method, Path: row.Path,
			Managed: smallIntBool(row.Managed), CreatedAt: row.CreatedAt,
			Scope: row.Scope,
		})
	}
	return items, nil
}

// lockManagedMenuFields overwrites every field the route-table sync owns when
// the target row is a sync-owned permission button. Only name and sort survive,
// which is what the admin UI is allowed to change.
//
// A button created by hand (managed = 0) is a normal row: the administrator may
// edit it, disable it and delete it. The only thing pinned is the type, so a
// button can never turn into a page that shadows a route path.
func (r *AuthRepository) lockManagedMenuFields(ctx context.Context, menuID uint64, input SaveMenuInput) (SaveMenuInput, error) {
	menuType, err := r.queries.GetMenuType(ctx, int64(menuID))
	if errors.Is(err, sql.ErrNoRows) {
		return input, ErrNotFound
	}
	if err != nil {
		return input, err
	}
	if menuType != "button" {
		return input, nil
	}
	owned, err := r.queries.GetMenuManagedFields(ctx, int64(menuID))
	if err != nil {
		return input, err
	}
	if !smallIntBool(owned.Managed) {
		input.Type = owned.Type
		return input, nil
	}
	return SaveMenuInput{
		ParentID: uint64(owned.ParentID),
		Type:     owned.Type,
		Scope:    input.Scope,
		Name:     input.Name,
		Code:     owned.Code,
		Method:   owned.Method,
		Path:     owned.Path,
		Sort:     input.Sort,
		Status:   input.Status,
	}, nil
}

// validateButtonParent keeps a permission button under a real directory or
// page. A button may never own another button, and a root-level or dangling
// parent is refused too — the admin UI only offers valid parents, so this
// catches API callers.
func (r *AuthRepository) validateButtonParent(ctx context.Context, input SaveMenuInput) error {
	if input.Type != "button" {
		return nil
	}
	if input.ParentID == 0 {
		return ErrMenuParentInvalid
	}
	parentType, err := r.queries.GetMenuType(ctx, int64(input.ParentID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMenuParentInvalid
	}
	if err != nil {
		return err
	}
	if parentType == "button" {
		return ErrMenuParentInvalid
	}
	return nil
}

// dropNonPageComponent enforces the invariant that only a page carries a
// component path. buildRouteTree passes component through verbatim, so a
// directory or button holding one would be mounted as a component route; the
// admin form hides the field for those types, and this keeps API callers
// honest too.
func dropNonPageComponent(input SaveMenuInput) SaveMenuInput {
	if input.Type != "page" {
		input.Component = ""
	}
	return input
}

// resolveMenuScope turns the wire-level scope into the concrete value stored in
// sys_menu. "inherit" follows the parent chain and falls back to platform at
// the root, so a new menu can never become tenant-visible by accident. A
// directory has no plan meaning of its own and always inherits.
func resolveMenuScope(ctx context.Context, tx *Tx, input SaveMenuInput) (string, error) {
	scope := strings.ToLower(strings.TrimSpace(input.Scope))
	switch scope {
	case "":
		scope = "inherit"
	case "platform", "tenant", "inherit":
	default:
		return "", ErrMenuScopeInvalid
	}
	if input.Type == "directory" {
		scope = "inherit"
	}
	if scope != "inherit" {
		return scope, nil
	}
	var resolved string
	err := tx.QueryRowContext(ctx, `
WITH RECURSIVE chain(id, parent_id, scope, depth) AS (
  SELECT id, parent_id, scope, 0 FROM sys_menu WHERE id = $1 AND deleted_at IS NULL
  UNION ALL
  SELECT m.id, m.parent_id, m.scope, c.depth + 1
  FROM sys_menu m JOIN chain c ON m.id = c.parent_id
  WHERE c.parent_id <> 0 AND m.deleted_at IS NULL
)
SELECT COALESCE(
  (SELECT scope FROM chain WHERE scope IN ('platform', 'tenant') ORDER BY depth LIMIT 1),
  'platform'
)`, input.ParentID).Scan(&resolved)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

// CreateMenu inserts a menu row. A hand-made row always gets managed = 0, so the route-table sync never claims it.
func (r *AuthRepository) CreateMenu(ctx context.Context, input SaveMenuInput) (uint64, error) {
	input = dropNonPageComponent(input)
	if err := r.validateButtonParent(ctx, input); err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	scope, err := resolveMenuScope(ctx, tx, input)
	if err != nil {
		return 0, err
	}
	menuID, err := q.CreateMenu(ctx, sqlcstore.CreateMenuParams{
		ParentID: input.ParentID, Type: input.Type, Scope: scope,
		Name: input.Name, Code: input.Code,
		RouteName: input.RouteName, RoutePath: input.RoutePath, Component: input.Component,
		Redirect: input.Redirect, Icon: input.Icon,
		Method: input.Method, Path: input.Path,
		Sort: int32(input.Sort), Status: int16(input.Status),
		CreatedBy: actorID(ctx),
	})
	if err != nil {
		return 0, wrapDuplicate(err)
	}
	return uint64(menuID), tx.Commit()
}

// UpdateMenu rewrites a menu row after pinning the fields the sync owns and rejecting a move below itself.
func (r *AuthRepository) UpdateMenu(ctx context.Context, menuID uint64, input SaveMenuInput) error {
	input, err := r.lockManagedMenuFields(ctx, menuID, input)
	if err != nil {
		return err
	}
	input = dropNonPageComponent(input)
	if err := r.validateButtonParent(ctx, input); err != nil {
		return err
	}
	if menuID == input.ParentID {
		return ErrMenuCycle
	}
	isDescendant, err := r.queries.MenuParentIsDescendant(ctx, sqlcstore.MenuParentIsDescendantParams{
		MenuID: menuID, ParentID: input.ParentID,
	})
	if err != nil {
		return err
	}
	if isDescendant {
		return ErrMenuDescendant
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	scope, err := resolveMenuScope(ctx, tx, input)
	if err != nil {
		return err
	}
	affected, err := q.UpdateMenu(ctx, sqlcstore.UpdateMenuParams{
		ParentID: input.ParentID, Type: input.Type, Scope: scope,
		Name: input.Name, Code: input.Code,
		RouteName: input.RouteName, RoutePath: input.RoutePath, Component: input.Component,
		Redirect: input.Redirect, Icon: input.Icon,
		Method: input.Method, Path: input.Path,
		Sort: int32(input.Sort), Status: int16(input.Status),
		ID: int64(menuID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// menuOwnedBySync reports whether the row's fields belong to the route-table
// sync. Only deletion is refused for those rows; a button the administrator
// created is theirs to manage.
func (r *AuthRepository) menuOwnedBySync(ctx context.Context, menuID uint64) (bool, error) {
	owned, err := r.queries.GetMenuManagedFields(ctx, int64(menuID))
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return smallIntBool(owned.Managed), nil
}

// UpdateMenuStatus enables or disables a menu. status is a display flag: it
// hides a node from the sidebar tree and never revokes a permission, so every
// live row may be toggled — a sync-owned button included. Revocation is
// expressed through role grants, not here.
func (r *AuthRepository) UpdateMenuStatus(ctx context.Context, menuID uint64, status int8) error {
	affected, err := r.queries.UpdateMenuStatus(ctx, sqlcstore.UpdateMenuStatusParams{
		Status: int16(status), ID: int64(menuID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// DeleteMenu soft deletes a menu and drops its role grants in one transaction. A sync-owned button is refused with ErrMenuButtonManaged.
func (r *AuthRepository) DeleteMenu(ctx context.Context, menuID uint64) error {
	owned, err := r.menuOwnedBySync(ctx, menuID)
	if err != nil {
		return err
	}
	if owned {
		return ErrMenuButtonManaged
	}
	childCount, err := r.queries.CountMenuChildren(ctx, menuID)
	if err != nil {
		return err
	}
	if childCount > 0 {
		return ErrMenuHasChildren
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.SoftDeleteMenu(ctx, sqlcstore.SoftDeleteMenuParams{
		ID: int64(menuID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	if err := q.DeleteRoleMenusByMenu(ctx, menuID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListCasbinPolicies returns the (role, code) pairs the enforcer has to load, read from the button rows of granted menus.
func (r *AuthRepository) ListCasbinPolicies(ctx context.Context) ([]RolePermissionPolicy, error) {
	var policies []RolePermissionPolicy
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	policyCtx := ctxkey.WithRLSBypass(ctx, true)
	tx, err := db.BeginTx(policyCtx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := sqlcstore.New(tx).ListCasbinPolicies(policyCtx)
	if err != nil {
		return nil, err
	}
	policies = make([]RolePermissionPolicy, 0, len(rows))
	for _, row := range rows {
		policies = append(policies, RolePermissionPolicy{RoleID: row.RoleID, TenantID: row.TenantID, PermissionCode: row.Code})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if policies == nil {
		policies = []RolePermissionPolicy{}
	}
	return policies, nil
}
