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

// Entry is one catalogue row: the stored code plus its two built-in labels,
// served from this package (no database table involved).
type Entry struct {
	Code string
	ZH   string
	EN   string
}

// Module codes. Keep them lowercase and dot-separated; never store menu ids or
// tenant ids here.
const (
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
	ModuleMailTemplate   Module = "system.mail_template"
	ModuleSMSTemplate    Module = "system.sms_template"
	ModulePlatformTenant Module = "platform.tenant"
	ModulePlatformPlan   Module = "platform.plan"
)

// Action codes. One canonical verb per concept: create (not add/insert),
// delete (not remove), update (not edit).
const (
	ActionCreate              Action = "create"
	ActionUpdate              Action = "update"
	ActionDelete              Action = "delete"
	ActionBatchDelete         Action = "batch_delete"
	ActionBatchUpdate         Action = "batch_update"
	ActionPublish             Action = "publish"
	ActionRevoke              Action = "revoke"
	ActionGrant               Action = "grant"
	ActionInvite              Action = "invite"
	ActionUpload              Action = "upload"
	ActionImport              Action = "import"
	ActionExport              Action = "export"
	ActionLogin               Action = "login"
	ActionLogout              Action = "logout"
	ActionRefresh             Action = "refresh"
	ActionReset               Action = "reset"
	ActionResetPassword       Action = "reset_password"
	ActionChangePassword      Action = "change_password"
	ActionChangeEmail         Action = "change_email"
	ActionChangeMobile        Action = "change_mobile"
	ActionChangeContact       Action = "change_contact"
	ActionForceLogout         Action = "force_logout"
	ActionImpersonate         Action = "impersonate"
	ActionRevokeImpersonation Action = "revoke_impersonation"
	ActionUnbindOAuth         Action = "unbind_oauth"
	ActionSwitchTenant        Action = "switch_tenant"
	ActionExecute             Action = "execute"
)

var moduleCatalog = []Entry{
	{string(ModuleAuthSession), "登录会话", "Authentication"},
	{string(ModuleAuthProfile), "个人资料", "Profile"},
	{string(ModuleAuthPassword), "登录密码", "Password"},
	{string(ModuleAuthContact), "联系方式", "Contact Info"},
	{string(ModuleAuthRegister), "账号注册", "Registration"},
	{string(ModuleUser), "平台用户", "Platform Users"},
	{string(ModuleDepartment), "部门管理", "Departments"},
	{string(ModulePosition), "岗位管理", "Positions"},
	{string(ModuleRole), "角色管理", "Roles"},
	{string(ModuleMenu), "菜单管理", "Menus"},
	{string(ModuleDict), "字典管理", "Dictionaries"},
	{string(ModuleConfig), "系统配置", "System Settings"},
	{string(ModuleTranslation), "翻译管理", "Translations"},
	{string(ModuleNotice), "通知公告", "Notices"},
	{string(ModuleFile), "文件管理", "Files"},
	{string(ModuleMember), "租户用户", "Tenant Users"},
	{string(ModuleSession), "在线用户", "Sessions"},
	{string(ModuleJob), "定时任务", "Scheduled Jobs"},
	{string(ModulePlugin), "插件管理", "Plugins"},
	{string(ModuleTenantConfig), "租户设置", "Tenant Settings"},
	{string(ModuleMailTemplate), "邮件模板", "Mail Templates"},
	{string(ModuleSMSTemplate), "短信模板", "SMS Templates"},
	{string(ModulePlatformTenant), "租户管理", "Tenants"},
	{string(ModulePlatformPlan), "套餐管理", "Plans"},
}

var actionCatalog = []Entry{
	{string(ActionCreate), "新增记录", "Create Record"},
	{string(ActionUpdate), "修改记录", "Update Record"},
	{string(ActionDelete), "删除记录", "Delete Record"},
	{string(ActionBatchDelete), "批量删除", "Bulk Delete"},
	{string(ActionBatchUpdate), "批量修改", "Bulk Update"},
	{string(ActionPublish), "发布公告", "Publish Notice"},
	{string(ActionRevoke), "撤回公告", "Revoke Notice"},
	{string(ActionGrant), "授予权限", "Grant Permission"},
	{string(ActionInvite), "邀请成员", "Invite Member"},
	{string(ActionUpload), "上传文件", "Upload File"},
	{string(ActionImport), "导入数据", "Import Data"},
	{string(ActionExport), "导出数据", "Export Data"},
	{string(ActionLogin), "账号登录", "Account Sign In"},
	{string(ActionLogout), "退出登录", "Sign Out"},
	{string(ActionRefresh), "刷新令牌", "Refresh Token"},
	{string(ActionReset), "恢复默认", "Restore Defaults"},
	{string(ActionResetPassword), "重置密码", "Reset Password"},
	{string(ActionChangePassword), "修改密码", "Change Password"},
	{string(ActionChangeEmail), "修改邮箱", "Change Email"},
	{string(ActionChangeMobile), "修改手机", "Change Mobile"},
	{string(ActionChangeContact), "修改联系方式", "Change Contact Info"},
	{string(ActionForceLogout), "强制下线", "Force Sign Out"},
	{string(ActionImpersonate), "模拟登录", "Impersonate"},
	{string(ActionRevokeImpersonation), "撤销模拟登录", "Revoke Impersonation"},
	{string(ActionUnbindOAuth), "解绑社交账号", "Unbind Social Account"},
	{string(ActionSwitchTenant), "切换租户", "Switch Tenant"},
	{string(ActionExecute), "执行请求", "Execute Request"},
}

func indexLabels(entries []Entry, pick func(Entry) string) map[string]string {
	index := make(map[string]string, len(entries))
	for _, entry := range entries {
		index[entry.Code] = pick(entry)
	}
	return index
}

// Modules returns a copy of the active module catalogue (core + plugin
// contributions) for seeding/UI filters.
func Modules() []Entry { return Default().Modules() }

// ModuleCodes returns the active catalogue module codes. It is passed to SQL
// so the displayed module and the module filter share the Go catalogue as one
// source of truth.
func ModuleCodes() []string { return Default().ModuleCodes() }

// Actions returns a copy of the active action catalogue (core + plugin
// contributions) for seeding/UI filters.
func Actions() []Entry { return Default().Actions() }

// ActionCodes returns the active catalogue action codes; the operation-log
// query passes them to SQL so filter normalization and NormalizeStored share
// one source of truth.
func ActionCodes() []string { return Default().ActionCodes() }

// ModuleLabel returns the active label for a module code, falling back to the
// code itself so an unknown value is still readable.
func ModuleLabel(module, lang string) string { return Default().ModuleLabel(module, lang) }

// ActionLabel returns the active label for an action code.
func ActionLabel(action, lang string) string { return Default().ActionLabel(action, lang) }

// ValidModule reports whether a code belongs to the active module catalogue.
func ValidModule(module string) bool { return Default().ValidModule(module) }

// ValidAction reports whether a code belongs to the active action catalogue.
func ValidAction(action string) bool { return Default().ValidAction(action) }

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
// then the permission code, then path-based hints for login-only routes.
// It returns "" when no business resource can be determined; callers must
// reject or skip unclassified rows instead of inventing a generic module.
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
	case strings.Contains(path, "/api/tenant/"):
		return ModuleMember
	default:
		return ""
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

// actionAliases maps retired action codes from older releases onto their
// canonical catalogue verb. Keep queries/audit.sql in sync.
var actionAliases = map[string]Action{
	"unbind":        ActionUnbindOAuth,
	"social_unbind": ActionUnbindOAuth,
}

// NormalizeStored turns a historical row into readable codes at read time
// without rewriting the audit table. Legacy coarse modules are re-derived from
// the recorded permission; retired action codes and create_or_execute are
// replaced by their canonical verb. Rows without an attributable module keep
// their stored value instead of being silently relabelled as a generic module.
// queries/audit.sql implements the same rules in SQL for the operation-log
// list and its filters.
func NormalizeStored(module, action, permission string) (Module, Action) {
	current := Module(strings.TrimSpace(module))
	if isLegacyModule(string(current)) {
		if derived := ModuleFromPermission(permission); derived != "" {
			current = derived
		}
	}

	verb := Action(normalizeCode(action))
	if canonical, ok := actionAliases[string(verb)]; ok {
		verb = canonical
	}
	if verb == "" || !ValidAction(string(verb)) {
		if derived := ActionFromPermission(permission); derived != "" {
			verb = derived
		} else if verb == "" || verb == "create_or_execute" {
			verb = ActionExecute
		}
	}
	return current, verb
}

// ResolveStored resolves a historical row into codes that belong to the closed
// catalogue. ok is false when the module or the action cannot be mapped into
// the catalogue; a backfill must leave such a row untouched and report it for
// manual classification rather than inventing a generic code.
func ResolveStored(module, action, permission string) (Module, Action, bool) {
	resolvedModule, resolvedAction := NormalizeStored(module, action, permission)
	normalizedModule := Module(normalizeCode(string(resolvedModule)))
	if !ValidModule(string(normalizedModule)) {
		// Historical modules outside the catalogue include path segments
		// ("members", "tenants", "notices") and verbs ("switch-tenant").
		// Re-derive from the recorded permission before giving up.
		if derived := ModuleFromPermission(permission); derived != "" {
			normalizedModule = Module(normalizeCode(string(derived)))
		}
	}
	if !ValidModule(string(normalizedModule)) || !ValidAction(string(resolvedAction)) {
		return resolvedModule, resolvedAction, false
	}
	return normalizedModule, resolvedAction, true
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
