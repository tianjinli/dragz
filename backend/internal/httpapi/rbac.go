package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/httpapi/logic"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
)

type saveRoleRequest struct {
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	DataScope     *int16   `json:"dataScope"`
	Sort          int      `json:"sort"`
	Enabled       bool     `json:"enabled"`
	Remark        string   `json:"remark"`
	DepartmentIDs []uint64 `json:"departmentIds"`
}

type saveRoleGrantsRequest struct {
	DataScope     *int16   `json:"dataScope"`
	MenuIDs       []uint64 `json:"menuIds"`
	DepartmentIDs []uint64 `json:"departmentIds"`
}

type saveMenuRequest struct {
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
	Sort      int    `json:"sort"`
	Enabled   bool   `json:"enabled"`
	Visible   *bool  `json:"visible"`
}

func listRolesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		enabled, valid := optionalEnabled(r.URL.Query().Get("enabled"))
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_status_invalid")
			return
		}
		items, err := logic.NewRBACLogic(logicContext(ctx)).ListRoles(r.Context(), r.URL.Query().Get("keyword"), enabled)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.role_list_failed")
			return
		}
		items = localizePreset(r, ctx.Auth, items,
			func(role store.Role) []string {
				return []string{"role." + role.Code, "role." + role.Code + ".remark"}
			},
			func(role *store.Role, v map[string]string) {
				if s, ok := v["role."+role.Code]; ok {
					role.Name = s
				}
				if s, ok := v["role."+role.Code+".remark"]; ok {
					role.Remark = s
				}
			})
		ok(w, r, items)
	}
}

func createRoleHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveRoleRequest
		if !decode(w, r, &req) || !validateRole(w, r, req) {
			return
		}
		input := roleInput(req)
		save, err := preparePresetSave(ctx.Auth, r, rolePresetEdit(0, input))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		id, err := logic.NewRBACLogic(logicContext(ctx)).CreateRole(r.Context(), input)
		if err != nil {
			writeRBACError(w, r, err, "subjects.role")
			return
		}
		if err := save.Apply(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		annotateAuditChange(r, "create", "role", strconv.FormatUint(id, 10), input.Name,
			nil, roleAuditFromInput(input))
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateRoleHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_id_invalid")
			return
		}
		var req saveRoleRequest
		if !decode(w, r, &req) || !validateRole(w, r, req) {
			return
		}
		input := roleInput(req)
		save, err := preparePresetSave(ctx.Auth, r, rolePresetEdit(id, input))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		// A save made in another language rewrites the translation, not the
		// Chinese columns.
		input.Name, input.Remark = save.SourceName(), save.SourceRemark()
		if current, ok := findRoleByID(ctx, r, id); ok {
			annotateAuditChange(r, "update", "role", strconv.FormatUint(id, 10), current.Name,
				roleAuditFromRole(current), roleAuditFromInput(input))
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).UpdateRole(r.Context(), id, input); err != nil {
			writeRBACError(w, r, err, "subjects.role")
			return
		}
		if err := save.Apply(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// rolePresetEdit describes a role save's translatable texts: name and remark,
// both keyed by the role code.
func rolePresetEdit(id uint64, input store.SaveRoleInput) presetTextEdit {
	return presetTextEdit{
		Namespace: "role", Prefix: "role", ID: id,
		Code: input.Code, Name: input.Name, Remark: input.Remark, HasRemark: true,
	}
}

func deleteRoleHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_id_invalid")
			return
		}
		if current, ok := findRoleByID(ctx, r, id); ok {
			annotateAuditChange(r, "delete", "role", strconv.FormatUint(id, 10), current.Name,
				roleAuditFromRole(current), nil)
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).DeleteRole(r.Context(), id); err != nil {
			writeRBACError(w, r, err, "subjects.role")
			return
		}
		// The role row is soft deleted, but its policies are still in the
		// enforcer and the affected users still have their role list cached.
		// Without a reload the grants keep passing AllowAny until the cache
		// expires, so deleting a role would not revoke anything immediately.
		if err := logic.NewRBACLogic(logicContext(ctx)).AfterRoleGrantsChanged(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateRoleStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_status_enum")
			return
		}
		if current, ok := findRoleByID(ctx, r, id); ok {
			annotateAuditChange(r, "update", "role", strconv.FormatUint(id, 10), current.Name,
				map[string]any{"enabled": current.Enabled},
				map[string]any{"enabled": req.Enabled},
			)
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).UpdateRoleStatus(r.Context(), id, req.Enabled); err != nil {
			writeRBACError(w, r, err, "subjects.role")
			return
		}
		// Enabling a role also has to drop the per-user cache: a request made
		// while the role was disabled cached an empty role set, which would keep
		// every holder denied until the TTL expires.
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		reloadAuthorizationAfterCommit(ctx, r, func() {
			ctx.InvalidateTenantPermissionCache(tenantID)
		})
		ok(w, r, map[string]bool{"success": true})
	}
}

func getRoleGrantsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_id_invalid")
			return
		}
		grants, err := logic.NewRBACLogic(logicContext(ctx)).GetRoleGrants(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.role_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.role_perms_load_failed")
			return
		}
		ok(w, r, grants)
	}
}

func saveRoleGrantsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.role_id_invalid")
			return
		}
		var req saveRoleGrantsRequest
		if !decode(w, r, &req) {
			return
		}
		if req.DataScope == nil || !validDataScope(*req.DataScope) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.data_scope_invalid")
			return
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).SaveRoleGrants(r.Context(), store.RoleGrants{
			RoleID: id, DataScope: *req.DataScope, MenuIDs: req.MenuIDs,
			DepartmentIDs: req.DepartmentIDs,
		}); err != nil {
			writeRBACError(w, r, err, "subjects.role")
			return
		}
		// Grant rows are written in the request transaction too; reloading here
		// would load the previous grants and leave the change inactive.
		reloadAuthorizationAfterCommit(ctx, r, nil)
		ok(w, r, map[string]bool{"success": true})
	}
}

// reloadAuthorizationAfterCommit reloads Casbin policies once the tenant hook
// commits the request. A reload reads committed rows, so running it inside the
// handler sees the pre-mutation state and silently keeps stale permissions.
// Callers without a managed transaction (tests, public paths) reload at once.
func reloadAuthorizationAfterCommit(ctx *app.Context, r *http.Request, before func()) {
	run := func() {
		if before != nil {
			before()
		}
		if err := ctx.AfterRoleGrantsChanged(context.Background()); err != nil {
			logx.Errorf("reload authorization after request commit: %v", err)
		}
	}
	if hooks := ctxkey.AfterCommitFrom(r.Context()); hooks != nil {
		hooks.Do(run)
		return
	}
	run()
}

func listMenuResourcesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// The menu manager must keep seeing platform pages, while a tenant
		// role editor only gets what its plan allows.
		superAdmin := false
		if userID, valid := currentUserID(r.Context()); valid {
			if user, err := ctx.Auth.FindUserByID(r.Context(), userID); err == nil {
				superAdmin = user.IsSuperAdmin
			}
		}
		// Pickers pass assignable=true so they never offer a disabled row or
		// a menu owned by a disabled plugin. The menu manager keeps the full
		// table so it can still re-enable what it hid.
		svc := logic.NewRBACLogic(logicContext(ctx))
		var items []store.MenuResource
		var err error
		if r.URL.Query().Get("assignable") == "true" {
			items, err = svc.ListAssignableMenuResources(r.Context(), superAdmin)
		} else {
			items, err = svc.ListMenuResources(r.Context(), superAdmin)
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.menu_list_failed")
			return
		}
		items = localizePreset(r, ctx.Auth, items,
			func(m store.MenuResource) []string {
				if m.Type == "button" {
					return []string{"perm." + m.Code}
				}
				return []string{"menu." + m.Code}
			},
			func(m *store.MenuResource, v map[string]string) {
				if m.Type == "button" {
					if s, ok := v["perm."+m.Code]; ok {
						m.Name = s
					}
					return
				}
				if s, ok := v["menu."+m.Code]; ok {
					m.Name = s
				}
			})
		ok(w, r, items)
	}
}

func createMenuHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveMenuRequest
		if !decode(w, r, &req) || !validateMenu(w, r, req) {
			return
		}
		input := menuInput(req)
		save, err := preparePresetSave(ctx.Auth, r, menuPresetEdit(0, input))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		id, err := logic.NewRBACLogic(logicContext(ctx)).CreateMenu(r.Context(), input)
		if err != nil {
			writeRBACError(w, r, err, "subjects.menu")
			return
		}
		if err := save.Apply(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateMenuHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_id_invalid")
			return
		}
		var req saveMenuRequest
		if !decode(w, r, &req) || !validateMenu(w, r, req) {
			return
		}
		input := menuInput(req)
		input, err := ctx.Auth.PinDirectoryPageMenuCode(r.Context(), id, input)
		if err != nil {
			writeRBACError(w, r, err, "subjects.menu")
			return
		}
		save, err := preparePresetSave(ctx.Auth, r, menuPresetEdit(id, input))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		input.Name = save.SourceName()
		if err := logic.NewRBACLogic(logicContext(ctx)).UpdateMenu(r.Context(), id, input); err != nil {
			writeRBACError(w, r, err, "subjects.menu")
			return
		}
		// A hand-made button may change code, and code is the policy subject:
		// without a reload the enforcer keeps the old code (still granted) and
		// never learns the new one.
		if err := logic.NewRBACLogic(logicContext(ctx)).AfterRoleGrantsChanged(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		if err := save.Apply(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// menuPresetEdit describes a menu save. Permission buttons are sys_menu rows
// like pages are, but they are translated under perm.<code>.
func menuPresetEdit(id uint64, input store.SaveMenuInput) presetTextEdit {
	prefix := "menu"
	if input.Type == "button" {
		prefix = "perm"
	}
	return presetTextEdit{
		Namespace: "menu", Prefix: prefix, ID: id, Code: input.Code, Name: input.Name,
	}
}

func deleteMenuHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_id_invalid")
			return
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).DeleteMenu(r.Context(), id); err != nil {
			writeRBACError(w, r, err, "subjects.menu")
			return
		}
		// DeleteMenu drops the menu's role grants. The enforcer is in memory,
		// so without this the code keeps passing AllowAny until the next reload
		// — the same gap that made deleting a role a no-op.
		if err := logic.NewRBACLogic(logicContext(ctx)).AfterRoleGrantsChanged(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateMenuStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_status_invalid")
			return
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).UpdateMenuStatus(r.Context(), id, req.Enabled); err != nil {
			writeRBACError(w, r, err, "subjects.menu")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateMenuVisibleHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_id_invalid")
			return
		}
		var req updateVisibleRequest
		if !decode(w, r, &req) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_status_invalid")
			return
		}
		if err := logic.NewRBACLogic(logicContext(ctx)).UpdateMenuVisible(r.Context(), id, req.Visible); err != nil {
			writeRBACError(w, r, err, "subjects.menu")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func validateRole(w http.ResponseWriter, r *http.Request, req saveRoleRequest) bool {
	if strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.Name) == "" ||
		req.DataScope == nil || !validDataScope(*req.DataScope) {
		fail(w, r, http.StatusBadRequest, 40001, "errors.role_fields_invalid")
		return false
	}
	if *req.DataScope == store.DataScopeCustom && len(req.DepartmentIDs) == 0 {
		fail(w, r, http.StatusBadRequest, 40001, "errors.role_fields_invalid")
		return false
	}
	return true
}

func validDataScope(value int16) bool {
	return value >= store.DataScopeAll && value <= store.DataScopeCustom
}

func roleInput(req saveRoleRequest) store.SaveRoleInput {
	return store.SaveRoleInput{
		Code: strings.TrimSpace(req.Code), Name: strings.TrimSpace(req.Name), DataScope: *req.DataScope,
		Sort: req.Sort, Enabled: req.Enabled, Remark: strings.TrimSpace(req.Remark),
		DepartmentIDs: req.DepartmentIDs,
	}
}

func findRoleByID(ctx *app.Context, r *http.Request, roleID uint64) (store.Role, bool) {
	roles, err := logic.NewRBACLogic(logicContext(ctx)).ListRoles(r.Context(), "", nil)
	if err != nil {
		return store.Role{}, false
	}
	for _, role := range roles {
		if role.ID == roleID {
			return role, true
		}
	}
	return store.Role{}, false
}

func roleAuditFromRole(role store.Role) map[string]any {
	return map[string]any{
		"code":      role.Code,
		"name":      role.Name,
		"dataScope": role.DataScope,
		"sort":      role.Sort,
		"enabled":   role.Enabled,
		"remark":    role.Remark,
	}
}

func roleAuditFromInput(input store.SaveRoleInput) map[string]any {
	return map[string]any{
		"code":      input.Code,
		"name":      input.Name,
		"dataScope": input.DataScope,
		"sort":      input.Sort,
		"enabled":   input.Enabled,
		"remark":    input.Remark,
	}
}

func validateMenu(w http.ResponseWriter, r *http.Request, req saveMenuRequest) bool {
	if strings.TrimSpace(req.Name) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.menu_fields_invalid")
		return false
	}
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	routePath := strings.TrimSpace(req.RoutePath)
	if req.Type != "button" {
		if routePath == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_route_path_required")
			return false
		}
		if !isValidMenuRoutePath(routePath) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_route_path_invalid")
			return false
		}
	}
	if code == "" {
		if req.Type == "button" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_fields_invalid")
			return false
		}
		code = store.MenuCodeFromRoutePath(routePath, name)
	}
	// Keep accepting "button": the startup sync owns those rows, but the admin
	// UI still reads and renames them.
	if !isAllowedMenuType(req.Type) {
		fail(w, r, http.StatusBadRequest, 40001, "errors.menu_type_invalid")
		return false
	}
	// A colon means "permission code", which only button rows may use. This is
	// what keeps a page code from colliding with a permission code, since
	// sys_menu.code is unique across both. The rule cuts both ways: a button
	// without a colon would sit in the page namespace and shadow a route.
	if req.Type == "button" {
		if !strings.Contains(code, ":") {
			fail(w, r, http.StatusBadRequest, 40001, "errors.menu_code_scope_missing")
			return false
		}
	} else if strings.Contains(code, ":") {
		fail(w, r, http.StatusBadRequest, 40001, "errors.menu_code_invalid")
		return false
	}
	return true
}

func isValidMenuRoutePath(routePath string) bool {
	routePath = strings.TrimSpace(routePath)
	if routePath == "" {
		return false
	}
	return strings.HasPrefix(routePath, "/") ||
		strings.HasPrefix(routePath, "http://") ||
		strings.HasPrefix(routePath, "https://")
}

func isAllowedMenuType(menuType string) bool {
	switch menuType {
	case "directory", "page", "button":
		return true
	default:
		return false
	}
}

func menuInput(req saveMenuRequest) store.SaveMenuInput {
	name := strings.TrimSpace(req.Name)
	routePath := strings.TrimSpace(req.RoutePath)
	code := strings.TrimSpace(req.Code)
	if code == "" && req.Type != "button" {
		code = store.MenuCodeFromRoutePath(routePath, name)
	}
	return store.SaveMenuInput{
		ParentID: req.ParentID, Type: req.Type,
		Name: name, Code: code,
		RoutePath: routePath,
		Component: strings.TrimSpace(req.Component), Redirect: strings.TrimSpace(req.Redirect),
		Icon:   strings.TrimSpace(req.Icon),
		Method: strings.ToUpper(strings.TrimSpace(req.Method)), Path: strings.TrimSpace(req.Path),
		Sort: req.Sort, Enabled: req.Enabled, Visible: req.Visible,
	}
}

func writeRBACError(w http.ResponseWriter, r *http.Request, err error, subject string) {
	failHTTP(w, r, apierrors.MapRBAC(err, subject))
}
