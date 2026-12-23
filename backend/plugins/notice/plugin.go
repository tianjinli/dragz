// Package notice is the announcement / in-app notification plugin.
//
// The module used to be compiled into the core HTTP layer. It now owns its
// routes, permission buttons, sidebar menu, background due-notice dispatcher
// and admin page, so it can be disabled (routes 404, menu and permission codes
// disappear) or shipped as an independent package (pack-plugin / assemble-plugin).
//
// Persistence boundary: the tables (sys_notice, sys_notice_read, sys_notification)
// and the store methods in internal/store were seeded by the core baseline
// migration and are consumed by this plugin through app.Context.Auth. Core paths
// (dashboard, invitation flow, member removal, scheduled publish) now reach
// them only through dragz_* guards from migrations/011_plugin_table_guards.sql,
// so they degrade to no-ops if the tables are dropped. Meta.DropTables stays
// empty deliberately: the plugin migrations do not recreate these tables, so
// dropping them on uninstall would permanently destroy user inbox history.
package notice

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/plugin"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Plugin implements plugin.Plugin, plugin.Migrator and plugin.Runner.
type Plugin struct{}

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "notice",
		Name:        "通知公告",
		Version:     "0.1.0",
		Description: "站内通知与公告：发布、定时投放、实时推送与消息中心",
		DependsOn:   []string{"system"},
		Order:       100,
		Builtin:     false,
		Menus: []plugin.Menu{{
			Code:       "system_notice",
			ParentCode: "settings",
			Type:       "page",
			Name:       "通知公告",
			RoutePath:  "/settings/notices",
			Component:  "/system/notice/index",
			Icon:       "lucide:megaphone",
			Sort:       25,
		}},
		// Adopt the legacy core config key instead of seeding a new one, so
		// existing platform values and per-tenant overrides are preserved.
		TenantSettings: []plugin.TenantSetting{{
			Key:          "notice.revokeWindowMinutes",
			Group:        "notice",
			GroupZH:      "公告设置",
			GroupEN:      "Notices",
			NameZH:       "公告撤销时限",
			NameEN:       "Notice revoke window",
			RemarkZH:     "从发布时间起算；0 表示不限时",
			RemarkEN:     "Counted from its publish time; 0 means no limit",
			ValueType:    "number",
			DefaultValue: "5",
			Min:          float64Ptr(0),
			Max:          float64Ptr(525600),
		}},
	}
}

func float64Ptr(v float64) *float64 { return &v }

func (Plugin) Routes() []plugin.Route {
	return []plugin.Route{
		// ---- notices ----
		{Method: http.MethodGet, Path: "/api/system/notices", Permission: "system:notice:query", MenuCode: "system_notice", Handler: listNoticesHandler},
		// Audience picker: ids and labels only, under the notice permission so a
		// notice manager needs no user/department/role access.
		{Method: http.MethodGet, Path: "/api/system/notice-targets", Permission: "system:notice:targets", MenuCode: "system_notice", Handler: listNoticeTargetsHandler},
		{Method: http.MethodGet, Path: "/api/system/notices/:id", Permission: "system:notice:detail", MenuCode: "system_notice", Handler: getNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/notices", Permission: "system:notice:manage", MenuCode: "system_notice", Handler: createNoticeHandler},
		{Method: http.MethodPut, Path: "/api/system/notices/:id", Permission: "system:notice:update", MenuCode: "system_notice", Handler: updateNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/notices/:id/publish", Permission: "system:notice:publish", MenuCode: "system_notice", AuditAction: "publish", Handler: publishNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/notices/:id/revoke", Permission: "system:notice:revoke", MenuCode: "system_notice", AuditAction: "revoke", Handler: revokeNoticeHandler},
		{Method: http.MethodDelete, Path: "/api/system/notices/:id", Permission: "system:notice:delete", MenuCode: "system_notice", Handler: deleteNoticeHandler},
		{Method: http.MethodGet, Path: "/api/system/my-notices", Handler: listMyNoticesHandler},
		{Method: http.MethodGet, Path: "/api/system/my-notices/:id", Handler: getMyNoticeHandler},
		{Method: http.MethodPost, Path: "/api/system/my-notices/:id/read", AuditModule: "system.notice", AuditAction: "update", Handler: markNoticeReadHandler},

		// ---- inbox notifications ----
		{Method: http.MethodGet, Path: "/api/system/my-notifications", Handler: listMyNotificationsHandler},
		{Method: http.MethodPost, Path: "/api/system/my-notifications/read-all", AuditModule: "system.notice", AuditAction: "update", Handler: markAllNotificationsReadHandler},
		{Method: http.MethodPost, Path: "/api/system/my-notifications/:id/read", AuditModule: "system.notice", AuditAction: "update", Handler: markNotificationReadHandler},
		{Method: http.MethodPost, Path: "/api/system/notifications/test", Permission: "system:notification:test", MenuCode: "system_notice", MenuName: "发送测试通知", AuditModule: "system.notice", AuditAction: "execute", Handler: testNotificationHandler},
	}
}

func (Plugin) Migrations() []plugin.Migration {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		panic("notice: read embedded migrations: " + err.Error())
	}
	migrations := make([]plugin.Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), ".sql")
		version, migName, found := strings.Cut(base, "_")
		if !found || version == "" {
			panic("notice: migration " + entry.Name() + " must be named <version>_<name>.sql")
		}
		body, err := migrationFS.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			panic("notice: read migration " + entry.Name() + ": " + err.Error())
		}
		migrations = append(migrations, plugin.Migration{Version: version, Name: migName, SQL: string(body)})
	}
	return migrations
}

// Start runs two boot-time jobs once the plugin runtime is ready:
//
//  1. Adopt the legacy core menu row (system_notice) so the sidebar hides it
//     while the plugin is disabled and the menu sync owns it when enabled. The
//     core baseline migration is immutable and still seeds that row with an
//     empty plugin_id.
//  2. Start the due-notice dispatcher. It only delivers while the plugin is
//     enabled, so disabling the plugin stops background pushes without a
//     restart and re-enabling resumes them on the next tick.
func (Plugin) Start(ctx *app.Context) func() {
	adoptLegacyMenu(ctx)
	if ctx == nil || ctx.WS == nil {
		return nil
	}
	return startDispatcher(ctx, 30*time.Second)
}

// adoptLegacyMenu moves the seeded core row under this plugin's ownership
// without touching its id or grants. It is idempotent and safe to run on every
// boot: once the row belongs to the plugin the UPDATE matches nothing.
func adoptLegacyMenu(ctx *app.Context) {
	if ctx == nil {
		return
	}
	db := ctx.SchemaDB
	if db == nil {
		db = ctx.DB
	}
	if db == nil {
		return
	}
	bg := ctxkey.WithRLSBypass(context.Background(), true)
	tx, err := db.BeginTx(bg, nil)
	if err != nil {
		logx.Errorf("notice: adopt legacy menu: %v", err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(bg, adoptLegacyMenuSQL); err != nil {
		logx.Errorf("notice: adopt legacy menu: %v", err)
		return
	}
	if err := tx.Commit(); err != nil {
		logx.Errorf("notice: adopt legacy menu: %v", err)
	}
}

// adoptLegacyMenuSQL hands the core-seeded menu row to this plugin. The plugin
// id is a literal because migrations and boot repairs cannot use bind
// parameters.
const adoptLegacyMenuSQL = `UPDATE sys_menu
SET plugin_id = 'notice', updated_at = NOW()
WHERE code = 'system_notice' AND plugin_id = '' AND deleted_at IS NULL`
