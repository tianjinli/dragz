// Package auditlog owns the stable machine codes written to sys_operation_log
// and the operation.module.* / operation.action.* translation catalogue.
//
// module identifies the business resource (domain.resource) and action the
// verb. Both are stored as English codes; a request's permission code is only
// used to derive them when the route did not declare them explicitly.
package auditlog

import "strings"

// Module is a stable business-resource code, e.g. "system.user".
type Module string

// Action is a stable operation verb, e.g. "batch_delete".
type Action string

// Entry is one translatable catalogue row: the stored code plus its two
// built-in labels. The labels are also seeded into sys_translation so they can
// be edited from the translation page without a rebuild.
type Entry struct {
	Code string
	ZH   string
	EN   string
}

// Module codes. Keep them lowercase and dot-separated; never store menu ids or
// tenant ids here.
const (
	ModuleSystem         Module = "system"
	ModuleAuthSession    Module = "auth.session"
	ModuleAuthProfile    Module = "auth.profile"
	ModuleAuthPassword   Module = "auth.password"
	ModuleAuthContact    Module = "auth.contact"
	ModuleAuthRegister   Module = "auth.register"
	ModuleUser           Module = "system.user"
	ModuleDepartment     Module = "system.department"
	ModulePosition       Module = "system.position"
	ModuleRole           Module = "system.role"
	ModuleMenu           Module = "system.menu"
	ModuleDict           Module = "system.dict"
	ModuleConfig         Module = "system.config"
	ModuleTranslation    Module = "system.translation"
	ModuleNotice         Module = "system.notice"
	ModuleFile           Module = "system.file"
	ModuleMember         Module = "system.member"
	ModuleSession        Module = "system.session"
	ModuleJob            Module = "system.job"
	ModulePlugin         Module = "system.plugin"
	ModuleTenantConfig   Module = "system.tenantconfig"
	ModulePlatformTenant Module = "platform.tenant"
	ModulePlatformPlan   Module = "platform.plan"
)

// Action codes. One canonical verb per concept: create (not add/insert),
// delete (not remove), update (not edit).
const (
	ActionCreate         Action = "create"
	ActionUpdate         Action = "update"
	ActionDelete         Action = "delete"
	ActionBatchDelete    Action = "batch_delete"
	ActionBatchUpdate    Action = "batch_update"
	ActionPublish        Action = "publish"
	ActionRevoke         Action = "revoke"
	ActionGrant          Action = "grant"
	ActionInvite         Action = "invite"
	ActionUpload         Action = "upload"
	ActionImport         Action = "import"
	ActionExport         Action = "export"
	ActionLogin          Action = "login"
	ActionLogout         Action = "logout"
	ActionRefresh        Action = "refresh"
	ActionResetPassword  Action = "reset_password"
	ActionChangePassword Action = "change_password"
	ActionChangeEmail    Action = "change_email"
	ActionChangeMobile   Action = "change_mobile"
	ActionChangeContact  Action = "change_contact"
	ActionForceLogout    Action = "force_logout"
	ActionImpersonate    Action = "impersonate"
	ActionSchedulePurge  Action = "schedule_purge"
	ActionCancelPurge    Action = "cancel_purge"
	ActionSwitchTenant   Action = "switch_tenant"
	ActionExecute        Action = "execute"
)

var moduleCatalog = []Entry{
	{string(ModuleSystem), "系统", "System"},
	{string(ModuleAuthSession), "登录会话", "Authentication"},
	{string(ModuleAuthProfile), "个人资料", "Profile"},
	{string(ModuleAuthPassword), "登录密码", "Password"},
	{string(ModuleAuthContact), "联系方式", "Contact Info"},
	{string(ModuleAuthRegister), "账号注册", "Registration"},
	{string(ModuleUser), "用户管理", "User Management"},
	{string(ModuleDepartment), "部门管理", "Departments"},
	{string(ModulePosition), "岗位管理", "Positions"},
	{string(ModuleRole), "角色管理", "Roles"},
	{string(ModuleMenu), "菜单管理", "Menus"},
	{string(ModuleDict), "字典管理", "Dictionaries"},
	{string(ModuleConfig), "系统配置", "System Settings"},
	{string(ModuleTranslation), "翻译管理", "Translations"},
	{string(ModuleNotice), "通知公告", "Notices"},
	{string(ModuleFile), "文件管理", "Files"},
	{string(ModuleMember), "成员管理", "Members"},
	{string(ModuleSession), "在线用户", "Sessions"},
	{string(ModuleJob), "定时任务", "Scheduled Jobs"},
	{string(ModulePlugin), "插件管理", "Plugins"},
	{string(ModuleTenantConfig), "租户设置", "Tenant Settings"},
	{string(ModulePlatformTenant), "租户管理", "Tenants"},
	{string(ModulePlatformPlan), "套餐管理", "Plans"},
}

var actionCatalog = []Entry{
	{string(ActionCreate), "新增", "Create"},
	{string(ActionUpdate), "修改", "Update"},
	{string(ActionDelete), "删除", "Delete"},
	{string(ActionBatchDelete), "批量删除", "Bulk Delete"},
	{string(ActionBatchUpdate), "批量修改", "Bulk Update"},
	{string(ActionPublish), "发布", "Publish"},
	{string(ActionRevoke), "撤回", "Revoke"},
	{string(ActionGrant), "授权", "Grant"},
	{string(ActionInvite), "邀请", "Invite"},
	{string(ActionUpload), "上传", "Upload"},
	{string(ActionImport), "导入", "Import"},
	{string(ActionExport), "导出", "Export"},
	{string(ActionLogin), "登录", "Sign In"},
	{string(ActionLogout), "登出", "Sign Out"},
	{string(ActionRefresh), "刷新令牌", "Refresh Token"},
	{string(ActionResetPassword), "重置密码", "Reset Password"},
	{string(ActionChangePassword), "修改密码", "Change Password"},
	{string(ActionChangeEmail), "修改邮箱", "Change Email"},
	{string(ActionChangeMobile), "修改手机", "Change Mobile"},
	{string(ActionChangeContact), "修改联系方式", "Change Contact Info"},
	{string(ActionForceLogout), "强制下线", "Force Sign Out"},
	{string(ActionImpersonate), "模拟登录", "Impersonate"},
	{string(ActionSchedulePurge), "计划清除", "Schedule Purge"},
	{string(ActionCancelPurge), "取消清除", "Cancel Purge"},
	{string(ActionSwitchTenant), "切换租户", "Switch Tenant"},
	{string(ActionExecute), "执行", "Execute"},
}

var (
	moduleZH = indexLabels(moduleCatalog, func(e Entry) string { return e.ZH })
	moduleEN = indexLabels(moduleCatalog, func(e Entry) string { return e.EN })
	actionZH = indexLabels(actionCatalog, func(e Entry) string { return e.ZH })
	actionEN = indexLabels(actionCatalog, func(e Entry) string { return e.EN })
)

func indexLabels(entries []Entry, pick func(Entry) string) map[string]string {
	index := make(map[string]string, len(entries))
	for _, entry := range entries {
		index[entry.Code] = pick(entry)
	}
	return index
}

// Modules returns a copy of the module catalogue for seeding/UI filters.
func Modules() []Entry { return append([]Entry(nil), moduleCatalog...) }

// Actions returns a copy of the action catalogue for seeding/UI filters.
func Actions() []Entry { return append([]Entry(nil), actionCatalog...) }

// ModuleKey is the sys_translation key that labels a module code.
func ModuleKey(module string) string { return "operation.module." + module }

// ActionKey is the sys_translation key that labels an action code.
func ActionKey(action string) string { return "operation.action." + action }

// ModuleLabel returns the built-in label for a module code, falling back to the
// code itself so an unknown value is still readable.
func ModuleLabel(module, lang string) string {
	if lang == "zh" {
		if label, ok := moduleZH[module]; ok {
			return label
		}
		return module
	}
	if label, ok := moduleEN[module]; ok {
		return label
	}
	return module
}

// ActionLabel returns the built-in label for an action code.
func ActionLabel(action, lang string) string {
	if lang == "zh" {
		if label, ok := actionZH[action]; ok {
			return label
		}
		return action
	}
	if label, ok := actionEN[action]; ok {
		return label
	}
	return action
}

// ValidModule reports whether a code belongs to the closed module catalogue.
func ValidModule(module string) bool {
	_, ok := moduleZH[module]
	return ok
}

// ValidAction reports whether a code belongs to the closed action catalogue.
func ValidAction(action string) bool {
	_, ok := actionZH[action]
	return ok
}

// ModuleFromPermission derives the business resource from a permission code:
// the first two colon-separated segments, e.g. system:user:create -> system.user.
func ModuleFromPermission(permission string) Module {
	parts := strings.Split(strings.TrimSpace(permission), ":")
	if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
		return Module(strings.ToLower(parts[0] + "." + parts[1]))
	}
	if len(parts) == 1 && parts[0] != "" {
		return Module(strings.ToLower(parts[0]))
	}
	return ""
}

// ModuleFromRoute applies the documented precedence: explicit route field,
// then the permission code, then a coarse path fallback.
func ModuleFromRoute(permission, explicit, path string) Module {
	if code := strings.TrimSpace(explicit); code != "" {
		return Module(strings.ToLower(code))
	}
	if derived := ModuleFromPermission(permission); derived != "" {
		return derived
	}
	switch {
	case strings.Contains(path, "/api/auth/"):
		return ModuleAuthSession
	case strings.Contains(path, "/api/platform/"):
		return Module("platform")
	case strings.Contains(path, "/api/tenant/"):
		return ModuleMember
	default:
		return ModuleSystem
	}
}

// genericPermissionVerbs must not become an action: they describe an access
// level, not the operation that actually ran.
var genericPermissionVerbs = map[string]struct{}{
	"manage": {},
	"query":  {},
}

// ActionFromPermission derives the action from the last permission segment when
// that segment is a concrete verb (create/update/delete/grant/upload/...).
func ActionFromPermission(permission string) Action {
	parts := strings.Split(strings.TrimSpace(permission), ":")
	if len(parts) == 0 {
		return ""
	}
	last := normalizeCode(parts[len(parts)-1])
	if last == "" {
		return ""
	}
	if _, generic := genericPermissionVerbs[last]; generic {
		return ""
	}
	if ValidAction(last) {
		return Action(last)
	}
	return ""
}

// ActionFromMethod is the final fallback when neither the route nor its
// permission code names the operation.
func ActionFromMethod(method string) Action {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "POST":
		return ActionCreate
	case "PUT", "PATCH":
		return ActionUpdate
	case "DELETE":
		return ActionDelete
	default:
		return ActionExecute
	}
}

// ActionFromRoute applies the documented precedence: explicit route field,
// then the permission code, then the HTTP method.
func ActionFromRoute(permission, explicit, method string) Action {
	if code := strings.TrimSpace(explicit); code != "" {
		return Action(normalizeCode(code))
	}
	if derived := ActionFromPermission(permission); derived != "" {
		return derived
	}
	return ActionFromMethod(method)
}

// NormalizeStored turns a historical row into readable codes at read time
// without rewriting the audit table. Legacy coarse modules are re-derived from
// the recorded permission; create_or_execute is replaced by its concrete verb.
func NormalizeStored(module, action, permission string) (Module, Action) {
	current := Module(strings.TrimSpace(module))
	if isLegacyModule(module) {
		if derived := ModuleFromPermission(permission); derived != "" {
			current = derived
		}
	}
	if current == "" {
		current = ModuleSystem
	}

	verb := Action(normalizeCode(action))
	if verb == "" || !ValidAction(string(verb)) {
		if derived := ActionFromPermission(permission); derived != "" {
			verb = derived
		} else if verb == "" || verb == "create_or_execute" {
			verb = ActionExecute
		}
	}
	return current, verb
}

// legacyModules are the coarse URL-derived values written before the code
// migration. They are kept in storage but widened at read time.
func isLegacyModule(module string) bool {
	switch strings.TrimSpace(module) {
	case "", "auth", "system", "tenant", "platform", "analytics":
		return true
	default:
		return false
	}
}

// normalizeCode lowercases a machine code and turns hyphens into underscores,
// so permission verbs (reset-password) and stored actions share one spelling.
func normalizeCode(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	raw = strings.ReplaceAll(raw, "-", "_")
	return raw
}
