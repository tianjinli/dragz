// Package menuperm turns declared route permissions into the button nodes of
// the menu tree (sys_menu rows with type='button').
//
// It is stdlib-only on purpose. store imports it to persist the buttons, and
// store is reachable from app, which plugin imports; anything heavier here
// would close the loop store -> menuperm -> ... -> app -> store.
package menuperm

import (
	"fmt"
	"strings"
)

// Route is the neutral projection of one declared route. It exists so this
// package does not import internal/plugin or internal/kernel.
type Route struct {
	// PluginID owns the button. It decides plugin gating and the sidebar
	// pruning rules the menu queries already implement.
	PluginID string
	// Codes are every permission code the route requires (Permission plus
	// AnyOf). Duplicates across routes are expected and harmless.
	Codes []string
	// MenuCode is the page the buttons hang under. Empty = derive it.
	MenuCode string
	// MenuName overrides the generated label. Empty = derive it.
	MenuName string
	Method   string
	Path     string
	// Builtin decides how an unresolvable parent is handled: a core route
	// without a page is a bug, a plugin route may simply be awaiting its
	// migration.
	Builtin bool
}

// Button is one sys_menu row to upsert.
type Button struct {
	Code      string
	Name      string
	Method    string
	Path      string
	PluginID  string
	ParentID  uint64
	ParentKey string
	Sort      int
	// GrantFrom names the permission code this button was split out of. The
	// first time the button row is created, the startup sync copies the source
	// code's role and plan grants onto it so existing roles keep the access
	// the shared code used to imply. Empty for codes that were never shared.
	GrantFrom string
}

// Unresolved reports a permission code whose owning page could not be found.
type Unresolved struct {
	Code     string
	PluginID string
	Builtin  bool
}

// Build maps every declared permission code to one button node.
//
// menuIDs maps sys_menu.code to id for non-button, non-deleted menus. A code
// that appears on several routes yields a single button: method and path come
// from the first declaration, which keeps the result deterministic
// (declaration order is stable, and plugins are already topologically sorted).
func Build(routes []Route, menuIDs map[string]uint64) (buttons []Button, unresolved []Unresolved) {
	seen := make(map[string]bool)
	perParent := make(map[uint64]int)
	for _, route := range routes {
		for _, code := range route.Codes {
			if code == "" || seen[code] {
				continue
			}
			seen[code] = true
			parentKey := parentOf(route, code, menuIDs)
			parentID, ok := menuIDs[parentKey]
			if !ok {
				unresolved = append(unresolved, Unresolved{
					Code:     code,
					PluginID: route.PluginID,
					Builtin:  route.Builtin,
				})
				continue
			}
			perParent[parentID]++
			buttons = append(buttons, Button{
				Code:      code,
				Name:      Name(route, code),
				Method:    route.Method,
				Path:      route.Path,
				PluginID:  route.PluginID,
				ParentID:  parentID,
				ParentKey: parentKey,
				Sort:      perParent[parentID] * 10,
				GrantFrom: splitGrantSources[code],
			})
		}
	}
	return buttons, unresolved
}

// parentOf prefers the explicit MenuCode and falls back to the longest
// candidate that actually exists. Deriving (instead of annotating all ~95 core
// routes) works because permission codes mirror the page they belong to:
// system:user:create -> system_user, system:dict:item:create -> system_dict.
func parentOf(route Route, code string, menuIDs map[string]uint64) string {
	if route.MenuCode != "" {
		return route.MenuCode
	}
	for _, candidate := range ParentCandidates(code) {
		if _, ok := menuIDs[candidate]; ok {
			return candidate
		}
	}
	// Nothing matched: return the longest candidate so the caller's error
	// message names something a human can act on.
	candidates := ParentCandidates(code)
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// ParentCandidates lists the plausible page codes for a permission code,
// longest first. The trailing segment is treated as the action and dropped,
// and hyphens become underscores because that is how menu codes are spelled:
//
//	system:dict:item:create -> [system_dict_item system_dict system]
//	system:login-log:query  -> [system_login_log system]
//
// The caller takes the first one that exists, which is what makes
// system:dict:item:create land on system_dict without a special case.
func ParentCandidates(code string) []string {
	segments := strings.Split(code, ":")
	if len(segments) < 2 {
		return nil
	}
	candidates := make([]string, 0, len(segments)-1)
	for end := len(segments) - 1; end >= 1; end-- {
		parts := make([]string, 0, end)
		for _, segment := range segments[:end] {
			// Menu codes use underscores, permission codes use hyphens for
			// the same concept: system:login-log:query -> system_login_log.
			parts = append(parts, strings.ReplaceAll(segment, "-", "_"))
		}
		candidates = append(candidates, strings.Join(parts, "_"))
	}
	return candidates
}

// Name builds a readable label such as 新增用户 or 令牌管理. The route's
// MenuName always wins; when the segments are not understood the raw code is
// returned so the UI never shows an empty row.
func Name(route Route, code string) string {
	if route.MenuName != "" {
		return route.MenuName
	}
	return nameFrom(code, actionTemplates, nounLabels)
}

// splitGrantSources maps every permission code that was split out of a shared
// code back to that source code. When the startup sync inserts one of these
// buttons for the first time, it copies the source button's sys_role_menu and
// sys_plan_menu grants onto the new row. That keeps the split invisible to
// existing roles and plans: whoever could call the shared route before can
// still call it now, and administrators can afterwards grant the new buttons
// individually. The copy only runs on first insert, so a later intentional
// revocation is never re-granted on the next boot.
var splitGrantSources = map[string]string{
	// users
	"system:user:detail":        "system:user:query",
	"system:user:tenants":       "system:user:query",
	"system:user:status":        "system:user:update",
	"system:user:social-unbind": "system:social-user:unbind",
	// organization
	"system:department:status": "system:department:update",
	"system:position:status":   "system:position:update",
	"system:role:status":       "system:role:update",
	"system:role:grants":       "system:role:query",
	// menus
	"system:menu:update":  "system:menu:manage",
	"system:menu:status":  "system:menu:manage",
	"system:menu:visible": "system:menu:manage",
	"system:menu:delete":  "system:menu:manage",
	// configs / providers / storage / mail
	"system:config:auth-provider:create": "system:config:auth-provider",
	"system:config:auth-provider:update": "system:config:auth-provider",
	"system:config:auth-provider:status": "system:config:auth-provider",
	"system:config:auth-provider:delete": "system:config:auth-provider",
	"system:config:storage:create":       "system:config:storage",
	"system:config:storage:update":       "system:config:storage",
	"system:config:storage:status":       "system:config:storage",
	"system:config:storage:default":      "system:config:storage",
	"system:config:storage:delete":       "system:config:storage",
	"system:config:storage:test":         "system:config:storage",
	"system:config:mail:create":          "system:config:mail",
	"system:config:mail:update":          "system:config:mail",
	"system:config:mail:status":          "system:config:mail",
	"system:config:mail:default":         "system:config:mail",
	"system:config:mail:delete":          "system:config:mail",
	"system:config:sms:create":           "system:config:sms",
	"system:config:sms:update":           "system:config:sms",
	"system:config:sms:status":           "system:config:sms",
	"system:config:sms:default":          "system:config:sms",
	"system:config:sms:delete":           "system:config:sms",
	// dictionaries
	"system:dict:item:query": "system:dict:query",
	// notices
	"system:notice:targets":    "system:notice:query",
	"system:notice:detail":     "system:notice:query",
	"system:notice:update":     "system:notice:manage",
	"system:notice:publish":    "system:notice:manage",
	"system:notice:revoke":     "system:notice:manage",
	"system:notice:delete":     "system:notice:manage",
	"system:notification:test": "system:notice:manage",
	// files
	"system:file:detail":           "system:file:query",
	"system:file:download":         "system:file:query",
	"system:file:upload-url":       "system:file:upload",
	"system:file:rename":           "system:file:upload",
	"system:file:reference":        "system:file:upload",
	"system:file:delete-reference": "system:file:delete",
	// sessions / logs
	"system:session:revoke-batch":  "system:session:manage",
	"system:session:revoke-user":   "system:session:manage",
	"system:session:revoke":        "system:session:manage",
	"system:operation-log:options": "system:operation-log:query",
	// jobs
	"system:job:runtime": "system:job:manage",
	"system:job:create":  "system:job:manage",
	"system:job:update":  "system:job:manage",
	"system:job:delete":  "system:job:manage",
	"system:job:run":     "system:job:manage",
	// 执行日志 (system_job_log) split out of the job page's logs button.
	"system:job-log:query": "system:job:logs",
	// plugins
	"system:plugin:uninstall": "system:plugin:manage",
	"system:plugin:install":   "system:plugin:manage",
	// platform tenants / plans
	"platform:tenant:subscription":         "platform:tenant:update",
	"platform:tenant:slug":                 "platform:tenant:update",
	"platform:tenant:add-domain":           "platform:tenant:update",
	"platform:tenant:verify-domain":        "platform:tenant:update",
	"platform:tenant:remove-domain":        "platform:tenant:update",
	"platform:tenant:info":                 "platform:tenant:update",
	"platform:tenant:domains":              "platform:tenant:query",
	"platform:tenant:revoke-impersonation": "platform:tenant:manage",
	"platform:plan:status":                 "platform:plan:update",
	// tenant membership / invites
	"system:member:invite:create": "system:member:invite",
	// 邀请记录 (system_invite) split out of 成员管理's invite buttons.
	"system:invite:query":  "system:member:invite:query",
	"system:invite:delete": "system:member:invite:delete",
	// tenant config / mail templates / sms templates
	"system:tenantConfig:reset":    "system:tenantConfig:update",
	"system:mail-template:content": "system:mail-template:query",
	"system:mail-template:preview": "system:mail-template:query",
	"system:mail-template:status":  "system:mail-template:update",
	"system:mail-template:reset":   "system:mail-template:update",
	"system:mail-template:test":    "system:mail-template:update",
	"system:sms-template:content":  "system:sms-template:query",
	"system:sms-template:preview":  "system:sms-template:query",
	"system:sms-template:status":   "system:sms-template:update",
	"system:sms-template:reset":    "system:sms-template:update",
	"system:sms-template:test":     "system:sms-template:update",
}

// actionTemplates maps the trailing code segment to a label template.
// These labels seed sys_menu.name (admin-editable data) at startup, so they
// stay in the seed language rather than going through i18n.
var actionTemplates = map[string]string{
	"query":                "查询%s",
	"create":               "新增%s",
	"update":               "修改%s",
	"delete":               "删除%s",
	"manage":               "%s管理",
	"grant":                "%s授权",
	"upload":               "上传%s",
	"reset-password":       "重置%s密码",
	"force-logout":         "%s强制下线",
	"invite":               "邀请%s",
	"detail":               "查看%s详情",
	"tenants":              "查看%s所属租户",
	"status":               "修改%s状态",
	"grants":               "查看%s授权",
	"visible":              "修改%s可见性",
	"targets":              "查询%s对象",
	"publish":              "发布%s",
	"revoke":               "撤回%s",
	"download":             "下载%s",
	"upload-url":           "获取%s上传地址",
	"rename":               "重命名%s",
	"reference":            "添加%s引用",
	"delete-reference":     "删除%s引用",
	"revoke-batch":         "批量撤销%s",
	"options":              "查询%s筛选项",
	"runtime":              "查询%s运行状态",
	"run":                  "立即执行%s",
	"logs":                 "查询%s日志",
	"install":              "安装%s",
	"uninstall":            "卸载%s",
	"subscription":         "修改%s订阅",
	"slug":                 "修改%s标识",
	"add-domain":           "添加%s域名",
	"verify-domain":        "验证%s域名",
	"remove-domain":        "删除%s域名",
	"revoke-impersonation": "撤销%s模拟登录",
	"info":                 "修改%s信息",
	"domains":              "查询%s域名",
	"reset":                "重置%s",
	"test":                 "测试%s",
	"preview":              "预览%s",
	"content":              "查询%s内容",
	"default":              "设置%s为默认",
}

// nounLabels maps the object part of a permission code to Chinese. Multi
// segment entries (dict:item, config:storage) win over their prefix because
// the lookup uses the full object string.
var nounLabels = map[string]string{
	"user":                 "用户",
	"department":           "部门",
	"position":             "岗位",
	"role":                 "角色",
	"menu":                 "菜单",
	"dict":                 "字典",
	"dict:item":            "字典项",
	"config":               "参数",
	"config:auth-provider": "社交配置",
	"config:storage":       "存储配置",
	"config:mail":          "邮件配置",
	"config:sms":           "短信配置",
	"notice":               "公告",
	"notification":         "通知",
	"file":                 "文件",
	"login-log":            "登录日志",
	"operation-log":        "操作日志",
	"mail-log":             "邮件日志",
	"session":              "会话",
	"job":                  "定时任务",
	"job-log":              "执行日志",
	"plugin":               "插件",
	"member":               "成员",
	"member:invite":        "成员邀请",
	"invite":               "邀请记录",
	"tenant":               "租户",
	"tenantConfig":         "租户设置",
	"plan":                 "套餐",
	"mail-template":        "邮件模板",
	"sms-template":         "短信模板",
}

// nameFrom builds a label with the given template/noun tables. Name calls it
// for the Chinese label stored in sys_menu.name; the route's MenuName override
// is applied by that caller.
func nameFrom(code string, actionTemplates, nounLabels map[string]string) string {
	segments := strings.Split(code, ":")
	if len(segments) < 2 {
		return code
	}
	noun := segments[1:]
	verb := ""
	if template, ok := actionTemplates[segments[len(segments)-1]]; ok {
		noun = segments[1 : len(segments)-1]
		verb = template
	}
	label := nounLabels[strings.Join(noun, ":")]
	if label == "" {
		return code
	}
	if verb == "" {
		return label
	}
	return fmt.Sprintf(verb, label)
}
