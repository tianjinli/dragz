# 插件开发快速上手

本章使用官方脚手架工具 `cmd/new-plugin` 生成一个名为 `demo`（演示插件，ID 长度 4 位符合正则）的插件骨架，带一张租户隔离表和前端页面，然后启用它并验证接口与菜单。

## 1. 用 `new-plugin` 生成骨架

`backend/cmd/new-plugin` 会一次性生成目录、`plugin.go`、`manifest.json`、可选迁移文件和可选前端页面，并自动把插件注册进 `backend/plugins/all/all.go`。

### 参数说明

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-id` | （必填） | 插件 ID，必须匹配 `^[a-z][a-z0-9]{2,15}$`（3–16 位小写字母数字，字母开头，无下划线） |
| `-name` | 由 id 派生的首字母大写名 | 插件中文/英文显示名（例如 `-name "演示插件"`） |
| `-with-frontend` | `false` | 同时生成前端页面、`page-map.tsx` 映射项和 i18n 占位 key |
| `-with-migration` | `false` | 生成 `migrations/001_init.sql`（带完整 RLS 策略），并在 `plugin.go` 中实现 `Migrator` 与 `Meta.DropTables` |

### 执行命令

在仓库任意位置运行（内部 `findBackendRoot` 会向上查找 `plugins/all/all.go` 自动定位 backend 根目录）：

```bash
cd backend

go run ./cmd/new-plugin -id demo -name "演示插件" -with-frontend -with-migration
```

执行成功后会打印：

```text
new-plugin: created plugins/demo (registered in plugins/all/all.go)
new-plugin: wrote manifest.json (engine 1.0.0)
new-plugin: frontend page + page-map + i18n placeholders for /demo/index
new-plugin: next — go build ./... && enable the plugin in 插件管理
new-plugin: deliver independently — go run ./cmd/pack-plugin -id demo
```

:::warning 不传 `-with-frontend` 的注意事项
`new-plugin` 无论是否传 `-with-frontend`，都会在 `Meta.Menus` 中生成一个默认页面菜单：`Code = "<id>_page"`、`RoutePath = "/<id>"`、`Component = "/<id>/index"`。
如果只加 `-with-migration` 而不加 `-with-frontend`，脚手架会打印警告：
`warning: Meta.Menus Component "/<id>/index" needs a page-map entry`。
此时 `plugins/all` 包测试 `TestPluginMenuComponentsMapped` 会失败（因为声明了菜单却在前端 `pageMap` 中找不到 key）！**所以只要保留默认 `Menus` 声明，就必须加 `-with-frontend` 或手动补 `page-map.tsx` 条目**（若只想写纯后端 API 插件，可以把生成的 `Meta.Menus` 清空为 `nil`）。
:::

## 2. 脚手架生成了什么

执行后目录结构如下：

```text
backend/plugins/demo/
├── plugin.go              # Plugin 实现 Meta/Routes/Migrations，含 pingHandler
├── manifest.json          # 独立分发元数据（id: demo, version: 0.1.0, engineRange: ">=1.0.0 <2.0.0", ...）
└── migrations/
    └── 001_init.sql       # demo_item 表：id, tenant_id, name, created_at + RLS + 触发器

frontend/admin/src/pages/demo/
└── index.tsx              # 默认占位页面（具名导出 DemoPage 或类似名字，以生成文件为准）
```

同时自动修改的文件：

- `backend/plugins/all/all.go`：在 `import` 块加入 `"dragz-admin/backend/plugins/demo"`，在切片里 `// scaffold:insert` 前插入 `demo.Plugin{},`。
- `frontend/admin/src/router/page-map.tsx` 及 `page-map.test.tsx`：加入 `'/demo/index'` 的懒加载映射与测试清单项（由脚手架的 `scaffoldFrontend` 写入）。
- `frontend/admin/src/locales/zh.json` 与 `en.json`：写入 `pages.demo` 占位词条。

`all.go` 中的 **`// scaffold:insert`（两个制表符缩进 `\t\t// scaffold:insert`）** 是自动注册锚点，**不要删**。手改 `all.go` 后跑 `gofmt -w plugins/all/all.go` 保证格式规整（`PatchAllGo` 依赖 `import (\n ... \n)` 块结构匹配）。

## 3. 看懂生成的 `plugin.go` 与迁移 SQL

### 3.1 `Meta` 声明

生成的 `Meta` 默认值为：

- `ID: "demo"`, `Name: "演示插件"`, `Version: "0.1.0"`
- `DependsOn: []string{"system"}`（依赖核心系统插件，保证在 `system` 之后初始化）
- `Order: 100`（同级排序权重）
- `Builtin: false`（允许在界面上停用和卸载）
- `Menus`：一个页面菜单 `<id>_page`（如 `demo_page`），路由 `/<id>`（如 `/demo`），图标 `lucide:box`，`Sort: 900`。**注意默认 `ParentCode` 为空**——即这是一个挂在侧边栏最顶层的菜单！如果想放进「租户中心」下，给菜单加上 `ParentCode: "settings"` 即可。
- `DropTables: []string{"demo_item"}`（卸载时允许 DROP 的表名清单，纯表名不带 schema 和引号）。

### 3.2 默认路由与权限码（重要！）

脚手架默认生成一条测试路由：

```go
{
	Method:     http.MethodGet,
	Path:       "/api/demo/ping",
	Permission: "demo:ping",   // 注意只有两段！
	MenuCode:   "demo_page",
	MenuName:   "连通性检查",
	Handler:    pingHandler,
}
```

这里有两个值得注意的点（你自己改路由时请按规范调整）：

1. **`Permission: "demo:ping"` 只有两段**：对于 `GET` 请求它默认不写审计（非写方法不触发写审计检查），`parentOf` 因为显式传了 `MenuCode: "demo_page"` 会把按钮挂到 `demo_page` 菜单下。
2. **如果你新增 POST/PUT/DELETE 写路由**：权限码建议按三段命名 `demo:item:create` 等，且**自动推导的 `AuditModule`** 会取前两段拼点号得到 `demo.item`（或你显式指定 `AuditModule`）。若 `sys_audit_catalog` 里还没有这个模块 code，必须在 `Meta.AuditModules` 里声明（否则 `kernel.Build` 报审计契约错误）。动作若是 `create`/`update`/`delete` 等内置动作直接用；自定义动作如 `adjust` 要在 `Meta.AuditActions` 声明。

### 3.3 迁移 SQL 结构（`migrations/001_init.sql`）

脚手架生成的 SQL 已经带好了多租户标准配置：

```sql
CREATE TABLE IF NOT EXISTS demo_item (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE demo_item ENABLE ROW LEVEL SECURITY;
ALTER TABLE demo_item FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON demo_item;
CREATE POLICY tenant_isolation ON demo_item
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
DROP TRIGGER IF EXISTS trg_fill_tenant_id ON demo_item;
CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON demo_item
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();
```

同时记得给业务表加软删除 `deleted_at`、审计列和唯一索引（脚手架的初始 SQL 是最小可运行版，不含 `deleted_at` 和 `updated_at`——业务正式开发建议参照 [手写 CRUD 实战](/backend/crud-tutorial) 补全）。

## 4. 编译、启动并启用插件

### 第一步：编译验证

```bash
cd backend
gofmt -w plugins/demo plugin/all 2>/dev/null || gofmt -w ./plugins/demo ./plugins/all
go build ./...
cd ../frontend/admin && pnpm typecheck
```

### 第二步：启动后端与前端

正常启动 `admin-api` 与前端 Vite（见 [快速开始](/guide/quick-start)）。登录平台超管账号（默认 `admin`）。

### 第三步：在插件管理中安装并启用

进入左侧 **平台管理 → 插件管理**（`/platform/plugins`），在列表中找到 `演示插件`（`demo`）：

- 初始状态：**未启用**（首次同步到 `sys_plugin` 目录表时 `enabled = false`，所谓「出厂即暗」），如果 `-with-migration` 生成了迁移，还能看到「待执行迁移数」为 `1`。
- 点击 **安装（Install）** 或 **启用（Enable）**：
  - **安装**只执行迁移 SQL、写入 `installed_at` 时间戳，**不会启用插件**（菜单和路由此时仍关闭）；
  - **启用**会自动先补齐迁移（若未安装），检查 `dependsOn` 中的插件是否已启用（`system` 默认启用，所以满足），然后执行迁移、同步 `Meta.Menus` 菜单、把路由上的权限码按钮同步进 `sys_menu`、把 `TenantSettings` 同步进 `sys_config`，最后刷新内存插件快照置 `enabled = true`。
- 启用后刷新一下浏览器页面（前端重新拉 `/auth/menus`），侧边栏出现 `/demo` 菜单（默认在顶层），点击进入能看到脚手架占位页。
- 直接请求 `GET /api/demo/ping`（带上 Access Token）：`demo:ping` 权限按钮默认随启用同步——如果你用超管测试直接 200 返回 `{"pong":true,...}`；如果分配给普通角色测试，需要先到「角色管理」给角色勾上这个按钮权限（或者想让它登录即可访问就去掉 `Permission` 字段）。

## 5. 把它扩展成真正的 CRUD

要让插件真正能存数据，建议按以下结构组织代码（参照内置 `member` 插件的文件分工）：

```text
backend/plugins/demo/
├── plugin.go        # 只放 Meta、Routes、Migrations、Start 声明（路由表清单）
├── handlers.go      # 所有 http.HandlerFunc：参数解析、校验、调 service/repo、httpx.OK/Fail
├── service.go       # 业务规则、领域校验、事件发布
├── repo.go          # SQL 查询封装（用 DBTX(ctx, ctx.DB) 或 sqlc，绝不自己 BeginTx 隐式提交）
├── migrations/
│   ├── 001_init.sql
│   └── 002_add_status.sql
├── manifest.json
└── locales 或前端词条说明（见下）
```

业务代码示例片段（写路由处理函数）：

```go
func listItemsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 获取连接：请求在 Tenant 中间件事务内，ctx.DB 配合 r.Context() 走 DBTX 即可命中事务与 RLS
		rows, err := DBTX(r.Context(), ctx.DB).QueryContext(r.Context(),
			`SELECT id, name FROM demo_item WHERE deleted_at IS NULL ORDER BY id DESC LIMIT 50`)
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		defer rows.Close()
		// ...
		httpx.OK(w, r, items)
	}
}
```

:::note 插件写操作 RLS 小提醒
如果你的 SQL 插入语句依赖 `tenant_id` 默认值，记得迁移里建 `app_fill_tenant_id()` 触发器（脚手架已建）；查询显式带上 `tenant_id = app_current_tenant_id()` 可以防止管理员在特殊上下文下调试时混数据。

新增 SQL 迁移版本号要按字典序递增（例如已有 `001_init.sql`，下一个是 `002_xxx.sql`，**不要用 10 排在 2 前面的非定长数字**——建议统一补零成三位 `001`、`002`...）。
:::

## 6. 插件停用、卸载与权限同步验证

启用后建议自己验证一遍生命周期行为（这是面试和评审最常问的点）：

1. **停用插件**：回「插件管理」点击停用（`demo` 是非 `Builtin` 插件可以停）。
   - 请求 `GET /api/demo/ping` 应立即返回 **404**（和请求不存在的路由返回的字节完全一致，连未认证状态都是 404）；
   - 侧边栏 `/demo` 菜单在 5 秒内（或刷新页面立即）消失；
   - **数据库表 `demo_item` 和数据完好保留**。
2. **重新启用**：菜单、权限按钮恢复，数据还在。注意：`Meta.Menus` 同步保留管理员改过的 `name` 和 `sort`（首次插入用声明值）。
3. **卸载插件**：`demo` 的 `NoUninstall` 为 `false` 且 `Builtin` 为 `false`，**必须先停用**才能点击「卸载」。
   - 卸载会执行 `Meta.DropTables` 中的 `DROP TABLE`（`demo_item` 被真正删除！）；
   - 同时清理插件菜单、`sys_plugin_migration` 迁移记录、插件贡献的租户设置（`owner_plugin` 行与租户覆盖值）和 `sys_plugin` 目录记录。

## 7. 开发调试技巧

- **路由/权限改完立即重启生效**：改 `Routes()` 或 `Meta` 后需要重启 `admin-api`（内存中的路由树是启动时 `kernel.Build` 构建的，不支持运行期增删路由路径，只支持启用开关 Gate）。重启时 `RunStartup` 会自动同步菜单和权限按钮。
- **金样测试别忘了更新**：内置核心 `routes.golden` 只针对核心路由；但 `plugins/all` 的组件映射测试、前端 `page-map.test.tsx`、以及你改的权限按钮归属测试需要跑绿：
  ```bash
  cd backend && go test ./plugins/all/... ./internal/kernel/... ./internal/menuperm/...
  cd ../frontend/admin && pnpm test
  ```
- **想把插件独立交付到另一个 dragz 工程**：直接执行 `go run ./cmd/pack-plugin -id demo -o ../dist/demo.zip` 即可生成标准交付包，流程详见 [独立打包与交付](/plugin/package)。
