package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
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
	Enabled   bool      `json:"enabled"`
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
	Enabled       bool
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
	Enabled   bool      `json:"enabled"`
	Visible   bool      `json:"visible"`
	CreatedAt time.Time `json:"createdAt"`
}

// SaveMenuInput is the payload shared by create and update.
type SaveMenuInput struct {
	ParentID  uint64
	Type      string
	Name      string
	Code      string
	RoutePath string
	Component string
	Redirect  string
	Icon      string
	Method    string
	Path      string
	Sort      int
	Enabled   bool
	// Visible is nil when the caller does not care (defaults to true). A
	// pointer keeps the zero value from hiding a menu created by an older
	// caller that predates the sidebar visibility flag.
	Visible *bool
}

// menuVisible resolves the wire-level visibility with a visible-by-default
// fallback, so callers that omit the field keep the old behaviour.
func menuVisible(input SaveMenuInput) bool {
	return input.Visible == nil || *input.Visible
}

// ListRoles returns every role filtered by keyword and status. A nil status means "any status".
func (r *AuthRepository) ListRoles(ctx context.Context, keyword string, enabled *bool) ([]Role, error) {
	rows, err := r.queries.ListRolesFiltered(ctx, sqlcstore.ListRolesFilteredParams{
		KeywordPattern: optionalPattern(keyword), Enabled: optionalBool(enabled),
	})
	if err != nil {
		return nil, err
	}
	items := make([]Role, 0, len(rows))
	for _, row := range rows {
		items = append(items, Role{
			ID: uint64(row.ID), Code: row.Code, Name: row.Name, DataScope: row.DataScope,
			Sort: int(row.Sort), Enabled: row.Enabled, IsSystem: row.IsSystem,
			Remark: row.Remark, UserCount: row.UserCount, CreatedAt: row.CreatedAt,
		})
	}
	return items, nil
}

func (r *AuthRepository) replaceRoleDepartments(
	ctx context.Context,
	tx *Tx,
	roleID uint64,
	dataScope int16,
	departmentIDs []uint64,
) error {
	q := r.qtx(tx)
	// Grandfather departments the role already holds: disabling a department
	// must not force every custom-scope role that names it to be rewritten.
	// Only ADDED ids must be enabled.
	preserved, err := q.ListRoleDepartmentIDs(ctx, roleID)
	if err != nil {
		return err
	}
	if dataScope == DataScopeCustom {
		if err := assertDepartmentsEnabledDiff(ctx, tx, departmentIDs, preserved); err != nil {
			return err
		}
	}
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
		Sort: int32(input.Sort), Enabled: input.Enabled, Remark: input.Remark,
		CreatedBy: actorID(ctx),
	})
	if err != nil {
		return 0, wrapDuplicate(err)
	}
	roleID := uint64(id)
	if err := r.replaceRoleDepartments(ctx, tx, roleID, input.DataScope, input.DepartmentIDs); err != nil {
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
		Sort: int32(input.Sort), Enabled: input.Enabled, Remark: input.Remark, ID: int64(roleID),
		UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrRoleProtected
	}
	if err := r.replaceRoleDepartments(ctx, tx, roleID, input.DataScope, input.DepartmentIDs); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateRoleStatus enables or disables a role.
func (r *AuthRepository) UpdateRoleStatus(ctx context.Context, roleID uint64, enabled bool) error {
	affected, err := r.queries.UpdateRoleStatus(ctx, sqlcstore.UpdateRoleStatusParams{
		Enabled: enabled, ID: int64(roleID), UpdatedBy: actorID(ctx),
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
// assignableGrantRows adapts the assignable query rows to the resolver input.
// Only id and parent_id drive the ancestor walk, but the generated row types
// differ, so the fields are copied explicitly.
func assignableGrantRows(rows []sqlcstore.ListAssignableMenuResourcesRow) []sqlcstore.ListMenuResourcesRow {
	out := make([]sqlcstore.ListMenuResourcesRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, sqlcstore.ListMenuResourcesRow{
			ID: row.ID, ParentID: row.ParentID, Type: row.Type, Name: row.Name, Code: row.Code,
			RoutePath: row.RoutePath, Component: row.Component, Redirect: row.Redirect,
			Icon: row.Icon, Method: row.Method, Path: row.Path, Managed: row.Managed,
			Sort: row.Sort, Enabled: row.Enabled, CreatedAt: row.CreatedAt, Visible: row.Visible,
		})
	}
	return out
}

// staleRoleMenuIDs returns grants that still point at a live menu but can no
// longer be picked: the menu was disabled, or its plugin was turned off. Status
// is a display flag, not a revocation, so an unrelated role save must keep
// these rows. Soft-deleted menus are excluded — DeleteMenu already removes
// their grants, and reviving a deleted page should not silently restore them.
func staleRoleMenuIDs(
	ctx context.Context,
	q *sqlcstore.Queries,
	existing []uint64,
	assignable []sqlcstore.ListAssignableMenuResourcesRow,
) ([]uint64, error) {
	liveRows, err := q.ListMenuResources(ctx)
	if err != nil {
		return nil, err
	}
	live := make(map[uint64]struct{}, len(liveRows))
	for _, row := range liveRows {
		live[uint64(row.ID)] = struct{}{}
	}
	selectable := make(map[uint64]struct{}, len(assignable))
	for _, row := range assignable {
		selectable[uint64(row.ID)] = struct{}{}
	}
	stale := make([]uint64, 0, len(existing))
	for _, id := range existing {
		if _, ok := live[id]; !ok {
			continue
		}
		if _, ok := selectable[id]; ok {
			continue
		}
		stale = append(stale, id)
	}
	return distinctIDs(stale), nil
}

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

// grantAuthority is the ceiling a role grant is measured against: the caller's
// own data scope and permission codes. A super administrator is unrestricted.
type grantAuthority struct {
	unrestricted bool
	scope        DataScope
	codes        map[string]struct{}
}

// resolveGrantAuthority reads what the acting user holds. Delegation must stop
// at that line: without it, anyone allowed to edit a role could grant the whole
// tenant's authority to a role they hold, which is the same escalation as
// editing the role's data scope.
func (r *AuthRepository) resolveGrantAuthority(ctx context.Context) (grantAuthority, error) {
	actor := actorID(ctx)
	if actor == 0 {
		// No acting user on the context (bootstrap / internal maintenance).
		// No request can reach this path, so there is nothing to compare to.
		return grantAuthority{unrestricted: true}, nil
	}
	user, err := r.queries.GetUserScopeBasics(ctx, sqlcstore.GetUserScopeBasicsParams{
		UserID: int64(actor), TenantID: tenantFilter(ctx),
	})
	if err != nil {
		return grantAuthority{}, err
	}
	if user.IsSuperAdmin {
		return grantAuthority{unrestricted: true}, nil
	}
	scope, err := r.ResolveUserDataScope(ctx, actor)
	if err != nil {
		return grantAuthority{}, err
	}
	codes, err := r.PermissionCodes(ctx, actor, false)
	if err != nil {
		return grantAuthority{}, err
	}
	set := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		set[code] = struct{}{}
	}
	return grantAuthority{scope: scope, codes: set}, nil
}

// checkDataScope refuses a scope wider than the caller's own.
//
// ALL needs the caller to already hold ALL. CUSTOM needs every named department
// to be inside the caller's scope. SELF / DEPT / DEPT_AND_CHILDREN resolve
// against the *holder* of the role, so they cannot reach past the caller's own
// boundary and are left alone.
func (authority grantAuthority) checkDataScope(grants RoleGrants) error {
	if authority.unrestricted {
		return nil
	}
	switch grants.DataScope {
	case DataScopeAll:
		// A tenant administrator holds the built-in ALL-scope role; refusing
		// ALL here would stop it from delegating the scope it already has.
		if authority.scope.All {
			return nil
		}
		return fmt.Errorf("%w: data scope ALL", ErrScopeEscalation)
	case DataScopeCustom:
		for _, departmentID := range distinctIDs(grants.DepartmentIDs) {
			if !authority.scope.AllowsDepartment(departmentID) {
				return fmt.Errorf("%w: department %d", ErrScopeEscalation, departmentID)
			}
		}
	}
	return nil
}

// AssertRolesAssignable refuses a role set that contains a role with the ALL
// data scope when the caller's own scope is narrower. Handing out such a role
// is how a narrow administrator would otherwise promote a colleague — or itself
// — past its own boundary.
//
// The caller passes the scope it already resolved for the request, so the check
// costs one lookup per role rather than a second scope resolution.
//
// `preserved` holds roles the target already had before the request. They are
// grandfathered: disabling a role or holding an ALL scope does not make an
// existing reference invalid, and an unrelated member edit must not silently
// drop it. New ids are still checked even when a preserved id looks similar.
func (r *AuthRepository) AssertRolesAssignable(
	ctx context.Context,
	scope DataScope,
	roleIDs []uint64,
	preserved ...[]uint64,
) error {
	keep := make(map[uint64]struct{})
	for _, group := range preserved {
		for _, id := range group {
			keep[id] = struct{}{}
		}
	}
	for _, roleID := range distinctIDs(roleIDs) {
		if _, ok := keep[roleID]; ok {
			continue
		}
		// A disabled role is never newly assignable, not even by a platform or
		// tenant administrator: the UI no longer offers it.
		enabled, err := r.queries.GetRoleStatus(ctx, int64(roleID))
		if errors.Is(err, sql.ErrNoRows) {
			continue // the write below reports the missing role
		}
		if err != nil {
			return err
		}
		if !enabled {
			return fmt.Errorf("%w: role %d", ErrRoleDisabled, roleID)
		}
		if scope.All {
			continue
		}
		dataScope, err := r.queries.GetRoleDataScope(ctx, int64(roleID))
		if errors.Is(err, sql.ErrNoRows) {
			// The role is gone or invisible: the write below reports it.
			continue
		}
		if err != nil {
			return err
		}
		if dataScope == DataScopeAll {
			return fmt.Errorf("%w: role %d has data scope ALL", ErrScopeEscalation, roleID)
		}
	}
	return nil
}

// AssertRolesInScope is the escalation half of AssertRolesAssignable only: it
// refuses ALL-scope roles a narrower caller does not hold, and leaves status
// checking to the write path — which diffs against the stored references, so a
// kept disabled role passes while a newly added one is refused.
func (r *AuthRepository) AssertRolesInScope(ctx context.Context, scope DataScope, roleIDs []uint64) error {
	if scope.All {
		return nil
	}
	for _, roleID := range distinctIDs(roleIDs) {
		dataScope, err := r.queries.GetRoleDataScope(ctx, int64(roleID))
		if errors.Is(err, sql.ErrNoRows) {
			continue // the write below reports the missing role
		}
		if err != nil {
			return err
		}
		if dataScope == DataScopeAll {
			return fmt.Errorf("%w: role %d has data scope ALL", ErrScopeEscalation, roleID)
		}
	}
	return nil
}

// AssertPositionsAssignable refuses a position set containing a disabled
// position, mirroring the disabled-role half of AssertRolesAssignable: the UI
// greys a disabled position out, so the API must refuse it too. Unknown ids
// are skipped here and reported by the write below, matching the role path.
func (r *AuthRepository) AssertPositionsAssignable(ctx context.Context, positionIDs []uint64) error {
	for _, positionID := range distinctIDs(positionIDs) {
		var enabled bool
		err := r.db.QueryRowContext(ctx, sqlQuery("AssertPositionsAssignableSelectSysPosition"), int64(positionID)).Scan(&enabled)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !enabled {
			return fmt.Errorf("%w: position %d", ErrPositionDisabled, positionID)
		}
	}
	return nil
}

// addedGrantMenuIDs returns the menu ids in selected that the role does not
// already hold. Only these count as a new grant when checking the caller's
// permission ceiling; re-saving an existing grant is not an escalation.
func addedGrantMenuIDs(selected, existing []uint64) map[uint64]struct{} {
	held := make(map[uint64]struct{}, len(existing))
	for _, id := range existing {
		held[id] = struct{}{}
	}
	added := make(map[uint64]struct{}, len(selected))
	for _, id := range selected {
		if _, ok := held[id]; !ok {
			added[id] = struct{}{}
		}
	}
	return added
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
	authority, err := r.resolveGrantAuthority(ctx)
	if err != nil {
		return err
	}
	if err := authority.checkDataScope(grants); err != nil {
		return err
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
	// Only live menus under enabled plugins can be newly granted. A stale id
	// in the request is dropped here instead of silently re-appearing as a
	// grant; stale rows already in the database are preserved below.
	assignable, err := q.ListAssignableMenuResources(ctx)
	if err != nil {
		return err
	}
	existing, err := q.ListRoleMenuIDs(ctx, grants.RoleID)
	if err != nil {
		return err
	}
	stale, err := staleRoleMenuIDs(ctx, q, existing, assignable)
	if err != nil {
		return err
	}
	if err := q.DeleteRoleMenus(ctx, grants.RoleID); err != nil {
		return err
	}
	selected := resolveGrantMenuIDs(assignableGrantRows(assignable), grants.MenuIDs)
	granted := distinctIDs(append(append([]uint64(nil), selected...), stale...))
	sort.Slice(granted, func(i, j int) bool { return granted[i] < granted[j] })
	// The plan bound is the tenant's ceiling. Refuse rather than trim: a
	// silently smaller grant set makes the caller believe it saved more than
	// it did, and the next screen shows a different answer. Preserved rows are
	// checked too — a plan change already reclaims anything outside the bound.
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
	// Same rule for the button codes: a newly granted set may not exceed what
	// the caller holds. Preserved rows are grandfathered — refusing to edit a
	// role because it already holds a code the caller lacks would be a dead
	// end, not an escalation. Only ids that were not already granted count as
	// new, so re-saving the existing set keeps working.
	if !authority.unrestricted {
		requested := addedGrantMenuIDs(selected, existing)
		codes, err := boundPermissionCodes(ctx, tx, requested)
		if err != nil {
			return err
		}
		for code := range codes {
			if _, ok := authority.codes[code]; !ok {
				return fmt.Errorf("%w: permission %s", ErrScopeEscalation, code)
			}
		}
	}
	for _, menuID := range granted {
		if err := q.InsertRoleMenu(ctx, sqlcstore.InsertRoleMenuParams{RoleID: grants.RoleID, MenuID: menuID}); err != nil {
			return err
		}
	}
	// Same status convention as replaceRoleDepartments: keep already-granted
	// disabled departments, refuse newly added disabled ones.
	if err := r.replaceRoleDepartments(ctx, tx, grants.RoleID, grants.DataScope, grants.DepartmentIDs); err != nil {
		return err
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
			RoutePath: row.RoutePath, Component: row.Component, Redirect: row.Redirect,
			Icon: row.Icon, Sort: int(row.Sort), Enabled: row.Enabled, Visible: row.Visible,
			Method: row.Method, Path: row.Path,
			Managed: row.Managed, CreatedAt: row.CreatedAt,
		})
	}
	return items, nil
}

// grantableByAuthority reports whether a menu row is inside the caller's own
// permission range. Permission checks only read button codes, so pages and
// directories are always grantable; a button needs its code among the codes
// the caller holds. Unrestricted callers (super administrators, internal
// maintenance without an actor) may grant everything.
func grantableByAuthority(menuType, code string, authority grantAuthority) bool {
	if authority.unrestricted || menuType != "button" {
		return true
	}
	_, ok := authority.codes[code]
	return ok
}

// ListAssignableMenuResources returns the menus an operator may bind to a role
// or a plan: live rows whose owning plugin is enabled. Disabled menus and menus
// left behind by a disabled plugin are never offered to a picker. Plan bounds
// still apply to tenant callers, exactly as in ListMenuResources.
func (r *AuthRepository) ListAssignableMenuResources(ctx context.Context, superAdmin bool) ([]MenuResource, error) {
	rows, err := r.queries.ListAssignableMenuResources(ctx)
	if err != nil {
		return nil, err
	}
	var bound map[uint64]struct{}
	authority := grantAuthority{unrestricted: true}
	if !superAdmin {
		bound, err = r.requestMenuBound(ctx)
		if err != nil {
			return nil, err
		}
		// Delegation stops at the caller's own permission codes: SaveRoleGrants
		// refuses a button the caller does not hold, so the picker must not
		// offer it either. Non-button rows carry no permission code.
		authority, err = r.resolveGrantAuthority(ctx)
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
		if !grantableByAuthority(row.Type, row.Code, authority) {
			continue
		}
		items = append(items, MenuResource{
			ID: uint64(row.ID), ParentID: row.ParentID, Type: row.Type, Name: row.Name, Code: row.Code,
			RoutePath: row.RoutePath, Component: row.Component, Redirect: row.Redirect,
			Icon: row.Icon, Sort: int(row.Sort), Enabled: row.Enabled, Visible: row.Visible,
			Method: row.Method, Path: row.Path,
			Managed: row.Managed, CreatedAt: row.CreatedAt,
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
	if !owned.Managed {
		input.Type = owned.Type
		return input, nil
	}
	return SaveMenuInput{
		ParentID: uint64(owned.ParentID),
		Type:     owned.Type,
		Name:     input.Name,
		Code:     owned.Code,
		Method:   owned.Method,
		Path:     owned.Path,
		Sort:     input.Sort,
		Enabled:  input.Enabled,
		Visible:  input.Visible,
	}, nil
}

// assertMenuParentAssignable refuses a NEW parent that is soft-deleted,
// disabled, or owned by a disabled plugin. An unchanged parent is grandfathered
// by the caller: status is a display flag, so disabling a page must not force
// every child to be re-parented before the child can be edited.
func (r *AuthRepository) assertMenuParentAssignable(ctx context.Context, parentID uint64) error {
	if parentID == 0 {
		return nil
	}
	var assignable bool
	err := r.db.QueryRowContext(ctx, sqlQuery("assertMenuParentAssignableSelectSysMenu"), int64(parentID)).Scan(&assignable)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMenuParentInvalid
	}
	if err != nil {
		return err
	}
	if !assignable {
		return ErrMenuParentInvalid
	}
	return nil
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

// CreateMenu inserts a menu row. A hand-made row always gets managed = 0, so the route-table sync never claims it.
func (r *AuthRepository) CreateMenu(ctx context.Context, input SaveMenuInput) (uint64, error) {
	input = dropNonPageComponent(input)
	if err := r.validateButtonParent(ctx, input); err != nil {
		return 0, err
	}
	if err := r.assertMenuParentAssignable(ctx, input.ParentID); err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	menuID, err := q.CreateMenu(ctx, sqlcstore.CreateMenuParams{
		ParentID: input.ParentID, Type: input.Type,
		Name: input.Name, Code: input.Code,
		RoutePath: input.RoutePath, Component: input.Component,
		Redirect: input.Redirect, Icon: input.Icon,
		Method: input.Method, Path: input.Path,
		Sort: int32(input.Sort), Enabled: input.Enabled,
		Visible:   menuVisible(input),
		CreatedBy: actorID(ctx),
	})
	if err != nil {
		return 0, wrapDuplicate(err)
	}
	return uint64(menuID), tx.Commit()
}

// UpdateMenu rewrites a menu row after pinning the fields the sync owns and rejecting a move below itself.
func (r *AuthRepository) UpdateMenu(ctx context.Context, menuID uint64, input SaveMenuInput) error {
	var currentParentID uint64
	if err := r.db.QueryRowContext(ctx, sqlQuery("UpdateMenuSelectSysMenu"), int64(menuID)).Scan(&currentParentID); err != nil {
		return err
	}
	input, err := r.lockManagedMenuFields(ctx, menuID, input)
	if err != nil {
		return err
	}
	input = dropNonPageComponent(input)
	if err := r.validateButtonParent(ctx, input); err != nil {
		return err
	}
	if currentParentID != input.ParentID {
		if err := r.assertMenuParentAssignable(ctx, input.ParentID); err != nil {
			return err
		}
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
	affected, err := q.UpdateMenu(ctx, sqlcstore.UpdateMenuParams{
		ParentID: input.ParentID, Type: input.Type,
		Name: input.Name, Code: input.Code,
		RoutePath: input.RoutePath, Component: input.Component,
		Redirect: input.Redirect, Icon: input.Icon,
		Method: input.Method, Path: input.Path,
		Sort: int32(input.Sort), Enabled: input.Enabled,
		Visible: menuVisible(input),
		ID:      int64(menuID), UpdatedBy: actorID(ctx),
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
	return owned.Managed, nil
}

// UpdateMenuStatus enables or disables a menu. enabled is a display flag: it
// hides a node from the sidebar tree and never revokes a permission, so every
// live row may be toggled — a sync-owned button included. Revocation is
// expressed through role grants, not here.
func (r *AuthRepository) UpdateMenuStatus(ctx context.Context, menuID uint64, enabled bool) error {
	affected, err := r.queries.UpdateMenuStatus(ctx, sqlcstore.UpdateMenuStatusParams{
		Enabled: enabled, ID: int64(menuID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// UpdateMenuVisible toggles whether a menu appears in the sidebar. Like
// enabled, this is display-only and never revokes a permission grant.
func (r *AuthRepository) UpdateMenuVisible(ctx context.Context, menuID uint64, visible bool) error {
	affected, err := r.queries.UpdateMenuVisible(ctx, sqlcstore.UpdateMenuVisibleParams{
		Visible: visible, ID: int64(menuID), UpdatedBy: actorID(ctx),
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
	// Plan bindings must only name live menus; a soft-deleted menu left in
	// sys_plan_menu makes the next plan edit fail validation.
	if _, err := tx.ExecContext(ctx, sqlQuery("pruneStalePlanMenusDeleteSysPlanMenu")); err != nil {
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
