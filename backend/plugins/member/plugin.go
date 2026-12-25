// Package member is the C-end membership plugin.
//
// member_user is a global platform-level identity; tenant-scoped levels,
// membership relationships and points/growth ledgers live in member_* tables
// with explicit RLS + triggers. Third-party login configuration and bindings
// reuse the core sys_social_provider / sys_social_user tables with
// user_type='member'; core admin paths always filter user_type='admin'.
package member

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/plugin"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Plugin implements plugin.Plugin, plugin.Migrator and plugin.Runner.
type Plugin struct{}

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "member",
		Name:        "会员中心",
		Version:     "0.1.0",
		Description: "C 端会员：平台会员、租户会员、等级、积分 / 成长值流水与第三方身份",
		DependsOn:   []string{"system"},
		Order:       200,
		Builtin:     false,
		NoUninstall: true,
		Menus: []plugin.Menu{
			{
				// Tenant-scoped member console, nested under the core settings
				// directory (租户中心). ParentCode points at a core menu, which
				// the store resolves; keeping it out of platform keeps it in
				// tenant plans and sidebars.
				Code: "member", ParentCode: "settings", Type: "directory",
				Name: "会员中心", RoutePath: "/settings/member",
				Icon: "lucide:users", Sort: 30,
			},
			{
				Code: "member_list", ParentCode: "member", Type: "page",
				Name: "租户会员", RoutePath: "/member/list",
				Component: "/member/list", Icon: "lucide:contact", Sort: 10,
			},
			{
				Code: "member_level", ParentCode: "member", Type: "page",
				Name: "会员等级", RoutePath: "/member/level",
				Component: "/member/level", Icon: "lucide:layers", Sort: 20,
			},
			{
				// Platform console: global member accounts (member_user), the
				// counterpart of 平台管理 → 平台用户. Hanging it under the core
				// platform directory keeps it out of tenant plans (the plan
				// validator refuses the platform subtree) and out of tenant
				// sidebars; only super administrators see it.
				Code: "member_account", ParentCode: "platform", Type: "page",
				Name: "平台会员", RoutePath: "/platform/members",
				Component: "/member/accounts", Icon: "lucide:contact", Sort: 76,
			},
		},
		DropTables: []string{"member_ledger", "member_tenant_member", "member_level", "member_user"},
		AuditModules: []plugin.AuditEntry{
			{Code: "member.user", ZH: "租户会员", EN: "Tenant Members"},
			{Code: "member.account", ZH: "平台会员", EN: "Platform Members"},
			{Code: "member.level", ZH: "会员等级", EN: "Member levels"},
		},
		AuditActions: []plugin.AuditEntry{
			{Code: "adjust", ZH: "调整积分", EN: "Adjust points"},
		},
		TenantSettings: []plugin.TenantSetting{
			{
				Key: "member.pointsPerYuan", Group: "member",
				GroupZH: "会员设置", GroupEN: "Members",
				NameZH: "每元积分", NameEN: "Points per yuan",
				RemarkZH:  "每消费 1 元获得的积分，再乘等级倍率",
				RemarkEN:  "Points earned per yuan spent, before the level multiplier",
				ValueType: "number", DefaultValue: "1", Min: float64Ptr(0),
			},
			{
				Key: "member.growthPerYuan", Group: "member",
				GroupZH: "会员设置", GroupEN: "Members",
				NameZH: "每元成长值", NameEN: "Growth per yuan",
				RemarkZH:  "每消费 1 元获得的成长值",
				RemarkEN:  "Growth earned per yuan spent",
				ValueType: "number", DefaultValue: "1", Min: float64Ptr(0),
			},
		},
	}
}

func float64Ptr(v float64) *float64 { return &v }

func (Plugin) Routes() []plugin.Route {
	return []plugin.Route{
		{Method: http.MethodGet, Path: "/api/member/members", Permission: "member:user:query", MenuCode: "member_list", MenuName: "查询会员", Handler: listMembersHandler},
		{Method: http.MethodGet, Path: "/api/member/members/:id", Permission: "member:user:detail", MenuCode: "member_list", MenuName: "查看会员详情", Handler: getMemberHandler},
		{Method: http.MethodPost, Path: "/api/member/members", Permission: "member:user:create", MenuCode: "member_list", MenuName: "新增会员", Handler: createMemberHandler},
		{Method: http.MethodPut, Path: "/api/member/members/:id", Permission: "member:user:update", MenuCode: "member_list", MenuName: "修改会员", Handler: updateMemberHandler},
		{Method: http.MethodPut, Path: "/api/member/members/:id/enabled", Permission: "member:user:status", MenuCode: "member_list", MenuName: "修改会员状态", Handler: setMemberEnabledHandler},
		{Method: http.MethodDelete, Path: "/api/member/members/:id", Permission: "member:user:delete", MenuCode: "member_list", MenuName: "移出会员", Handler: deleteMemberHandler},
		{Method: http.MethodPost, Path: "/api/member/members/:id/adjust", Permission: "member:user:adjust", MenuCode: "member_list", MenuName: "调整会员积分", AuditAction: "adjust", Handler: adjustMemberHandler},
		{Method: http.MethodGet, Path: "/api/member/members/:id/ledger", Permission: "member:user:detail", MenuCode: "member_list", MenuName: "查看会员详情", Handler: listMemberLedgerHandler},

		{Method: http.MethodGet, Path: "/api/member/levels", Permission: "member:level:query", MenuCode: "member_level", MenuName: "查询会员等级", Handler: listLevelsHandler},
		{Method: http.MethodPost, Path: "/api/member/levels", Permission: "member:level:create", MenuCode: "member_level", MenuName: "新增会员等级", Handler: createLevelHandler},
		{Method: http.MethodPut, Path: "/api/member/levels/:id", Permission: "member:level:update", MenuCode: "member_level", MenuName: "修改会员等级", Handler: updateLevelHandler},
		{Method: http.MethodPut, Path: "/api/member/levels/:id/enabled", Permission: "member:level:status", MenuCode: "member_level", MenuName: "修改会员等级状态", Handler: setLevelEnabledHandler},
		{Method: http.MethodPut, Path: "/api/member/levels/:id/default", Permission: "member:level:default", MenuCode: "member_level", MenuName: "设置默认会员等级", Handler: setLevelDefaultHandler},
		{Method: http.MethodDelete, Path: "/api/member/levels/:id", Permission: "member:level:delete", MenuCode: "member_level", MenuName: "删除会员等级", Handler: deleteLevelHandler},

		// Platform console: global member account management (member_user).
		// Platform-gated routes write global data; they create no permission
		// buttons, so only the super administrator reaches them.
		{Method: http.MethodGet, Path: "/api/member/accounts", Platform: true, Handler: listAccountsHandler},
		{Method: http.MethodPost, Path: "/api/member/accounts", Platform: true, AuditModule: "member.account", AuditAction: "create", Handler: createAccountHandler},
		{Method: http.MethodGet, Path: "/api/member/accounts/:id", Platform: true, Handler: getAccountHandler},
		{Method: http.MethodPut, Path: "/api/member/accounts/:id", Platform: true, AuditModule: "member.account", AuditAction: "update", Handler: updateAccountHandler},
		{Method: http.MethodPut, Path: "/api/member/accounts/:id/mobile", Platform: true, AuditModule: "member.account", AuditAction: "update", Handler: updateAccountMobileHandler},
		{Method: http.MethodPut, Path: "/api/member/accounts/:id/enabled", Platform: true, AuditModule: "member.account", AuditAction: "update", Handler: setAccountEnabledHandler},
		{Method: http.MethodDelete, Path: "/api/member/accounts/:id", Platform: true, AuditModule: "member.account", AuditAction: "delete", Handler: deleteAccountHandler},
		{Method: http.MethodDelete, Path: "/api/member/accounts/:id/social-bindings/:bindingId", Platform: true, AuditModule: "member.account", AuditAction: "unbind_oauth", Handler: unbindAccountSocialHandler},
	}
}

func (Plugin) Migrations() []plugin.Migration {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		panic("member: read embedded migrations: " + err.Error())
	}
	migrations := make([]plugin.Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), ".sql")
		version, migName, found := strings.Cut(base, "_")
		if !found || version == "" {
			panic("member: migration " + entry.Name() + " must be named <version>_<name>.sql")
		}
		body, err := migrationFS.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			panic("member: read migration " + entry.Name() + ": " + err.Error())
		}
		migrations = append(migrations, plugin.Migration{Version: version, Name: migName, SQL: string(body)})
	}
	return migrations
}

// Start wires the mall order event subscribers once the runtime is ready.
func (Plugin) Start(ctx *app.Context) func() {
	if ctx == nil {
		return nil
	}
	NewService(ctx, ctx.DB).SubscribeEvents()
	return nil
}
