# 二次开发问题

本篇面向基于 dragz 做业务定制与插件扩展的开发者，覆盖代码生成、sqlc、路由权限同步、OpenAPI 漂移、前端组件映射与 CI 门禁常见报错。

## 1. `gen-module` 代码生成器相关问题

生成命令（在仓库根目录或 `backend/` 视 `-root` 而定，`-root` 默认 `.` 指向 `backend/` 目录结构）：

```bash
go run ./cmd/gen-module -spec ./specs/cms-article.json -root ./backend -dry-run   # 先预览
go run ./cmd/gen-module -spec ./specs/cms-article.json -root ./backend
```

### 常见报错与原因

| 报错/现象 | 原因与正确写法 |
| --- | --- |
| `permission` 校验失败 | `permission` 正则要求**严格两段** `^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$`，例如写 `cms:article`，**不能写三段 `cms:article:list`**（三段权限码是生成器在 `:<action>` 上拼出来的） |
| `type` 不支持 | `type` 只能是 `string`、`text`、`int`、`bool`、`time`、`decimal`、`json` 之一。映射关系：`decimal` → `NUMERIC(18,2)` → Go `float64`；`int` → Go `int64`；没有 `uint64`/`float32` 选项 |
| 字段名冲突 | `id`、`tenant_id`、`created_at`、`updated_at`、`deleted_at` 是生成器固定模板保留列，不能在 `fields` 里重复声明 |
| `nullable && required` 被拒 | 同一字段不能既必填又允许空 |
| `maxLength` 超限 | 默认 255，最大允许 4000 |
| 目标文件已存在，拒绝写入 | 生成器**拒绝覆盖**已有文件，避免抹掉手写业务逻辑。想重新生成先移走或改名旧文件，或手动把增量合并进去 |

### 为什么生成完页面 404 / 接口 404 / 没有菜单？

`gen-module` **只生成 3 个文件**，绝不多改其它文件：

1. `migrations/NNN_<table>.sql`（版本号取 `migrations/` 现有最大前缀 + 1）
2. `internal/store/<module>.go`（**原生 SQL 仓储**，用 `DBTX(ctx, r.db)` 和 `tenant_id = app_current_tenant_id()`，**不是** sqlc 生成文件）
3. `internal/httpapi/<module>.go`（`<Type>Routes()` 5 条路由，详情 GET 也用 `:query` 权限，带显式 `MenuCode`）

生成后必须**手动完成 5 步接线**：

1. 把 `<Type>Routes()` 注册进路由表（`routes.go` 或对应插件 `Routes()` 返回列表）。
2. 在 `Meta.Menus` 或 SQL 迁移里补齐 `MenuCode` 对应的页面菜单行与按钮权限行，并授权给你的角色。
3. 在 `Meta.AuditModules`（或 SQL 迁移插入 `sys_audit_catalog`，列名为 `label_zh, label_en`）登记自动推导出的 `AuditModule`（权限码前两段点号连接，如 `cms.article`），否则启动审计契约检查失败。
4. 前端写页面并在 `src/router/page-map.tsx` 添加 `'/你的/component': named(() => import('@/pages/...'), 'ExportName'),` 映射。
5. 执行 `go run ./cmd/gen-api` 重新生成 `api/openapi/openapi.json`。

详细全流程示范见 [手写 CRUD 实战](/backend/crud-tutorial) 与 [代码生成器 gen-module](/backend/codegen)。

## 2. sqlc 与数据访问层问题

### 改了 SQL 或表结构，`sqlc` 生成的类型和数据库对不上

- `sqlc.yaml`（仓库根目录）配置：`schema: schema`（相对 `backend/` 为 `backend/schema`）、`queries: "queries/*.sql"`、`out: internal/store/sqlc`（包名 `sqlcstore`）。
- `backend/schema/tables.sql` 是 sqlc 的 schema 快照，**它不一定与运行时 `plugin.sql` 的最终结果同步**（比如 `sys_menu.scope` 在运行期已被 `plugin.sql` DROP，但快照里还在）。改表后务必同步更新 `schema/tables.sql` 再重跑 `sqlc generate`。
- **列类型 override 陷阱**：sqlc 默认把 `int8`（`BIGINT`）映射成 `uint64`、可空 `int8` 映射成 `sql.NullInt64`、`numeric` 映射成 `string`。但 `sqlc.yaml` 对 `member` 表的积分/成长值列（`points`、`growth`、`min_growth`、`*_delta`、`points_after`、`growth_after`）单独 override 成了 **`int64`**，对 `sys_notice_read.read_at` override 成了 `sql.NullTime`。写查询前先查 `sqlc.yaml` 的 `overrides`，不要想当然以为所有 `BIGINT` 都是 `uint64`。

### 事务里执行 sqlc 查询却写不进去 / 报 RLS 或部分提交

- 直接拿 `*sqlcstore.Queries` 默认绑定的是全局连接池，不在你的事务里！应使用 `store.Queries(ctx, fallback)` 或 `store.DBTX(ctx, fallback)`（内部 `ctxDBTX` 从 `ctx` 的 `ctxkey.TxFrom(ctx)` 取当前事务），并且由你显式开启/提交事务（例如 `store` 提供的 `BeginTx` 事务封装）。
- 不要依赖 `ctxDBTX` 隐式开事务——它**不会**在发现没有事务时自动 `BeginTx`，这是为了防止 FORCE RLS 下跨语句 SET LOCAL 失效的刻意设计。

## 3. 路由、权限与黄金测试（Golden Tests）失败

新增/修改 `plugin.Route` 或 `Meta.Menus` 后，CI 常见挂在这几项测试：

| 测试 | 位置 | 失败原因 | 修复方法 |
| --- | --- | --- | --- |
| `routes.golden` 比对测试 | `backend/internal/kernel/testdata/routes.golden` | 新增/修改/删除了路由声明（路径、方法、权限等）导致内核路由快照变化 | 确认改动是有意的之后，运行包内带 `-update` 的更新命令（Go golden 惯例，如 `go test ./internal/kernel/... -update`）重新生成黄金文件并提交 |
| `TestGoldenButtons` | `backend/internal/menuperm/testdata/buttons.golden` | 路由的 `Permission`/`MenuCode` 变化引起按钮权限映射结果变化 | 同样确认后更新 buttons golden 并检查每个权限码都能解析到有效 `MenuCode`（不要留下 `unresolved`） |
| `TestPluginMenuComponentsMapped` | `backend/plugins/all/pages_test.go` | 插件 `Meta.Menus` 的 `Component` 在前端 `page-map.tsx` 中没有对应条目 | 在前端补页面与 `page-map.tsx` 条目，或调整插件 `Component` 指向已存在的映射键 |

:::tip 关于 `routes.go` 中的 `AnyOf` 与 `Audit: false`
给只读下拉接口加 `AnyOf` 多码放行很方便，但写接口务必明确单一 `Permission` 和 `MenuCode`。纯高频写埋点（如 `POST /api/analytics/page-view`）可显式 `Audit: boolPtr(false)` 避免刷爆 `sys_operation_log`，普通业务写操作不要乱关审计。
:::

## 4. OpenAPI 零漂移检查失败

CI 报错类似 `git diff --exit-code -- api/openapi/openapi.json` 非空：

```bash
cd backend
go run ./cmd/gen-api
git add ../api/openapi/openapi.json
```

每次改动任何插件或系统模块的 `Routes()`（包括改 `Permission`、`MenuName`、`MenuCode`、`Platform` 标记）后都要跑一次。本地可在提交前用 `git status` 确认 `openapi.json` 已包含最新变更。

## 5. 后端 i18n 检查脚本失败（`check_fail_i18n.sh`）

运行 `bash backend/scripts/check_fail_i18n.sh` 报错「missing key」时：

- 脚本扫描范围：`internal/httpapi` 和 `internal/pkg/errors` 里的 `"errors.*"` 字符串、`internal` 和 `platform` 里的 `StoredMessage("...")` 以及 `"login_log.*"` 字符串。
- 它同时检查 **`backend/internal/pkg/i18n/locale/zh.json` 和 `en.json`** 两份文件。
- 解决方法：在两个 JSON 文件里补齐同一个 key 的中英文文案。如果你用了 `StoredMessage("errors.xxx")` 传模板参数，编码格式由 `i18n.StoredMessage` 处理（存 `"i18n:" + JSON{id, data}`），不要在代码里手动拼 i18n 字符串。

## 6. 前端二次开发问题

### `page-map.tsx` 手工加条目没被识别，或 `assemble-plugin` 插入位置不对

- `page-map.tsx` 采用固定写法：`named(() => import('@/pages/...'), 'ExportName')`，**不要**自己改成默认导出 `lazy()` 或直接静态 import（页面懒加载依赖 `named` helper）。
- `page-map.test.tsx` 里还有 `backendComponents` 映射列表，若手工加新组件键，`page-map` 相关单测可能要求两处同步维护（`assemble-plugin` 工具会自动同时 patch `page-map.tsx` 和 `page-map.test.tsx`）。
- 组装插件时 `PatchPageMap` 依赖锚点行 `  '/profile/index':` 存在；`PatchAllGo` 依赖 `// scaffold:insert` 注释锚点；`PatchPluginUI` 在页面目录存在带默认导出的 `plugin-ui.tsx` 时自动合并进 `src/plugins/registry.tsx`（锚点 `// scaffold:imports` 与 `// scaffold:insert`）。**重构时不要随手删这些锚点行**，否则插件组装工具会找不到插入点。

### `ResourceCrudPage` 字段配置不生效

对照真实导出的 TS 类型检查属性名：

- `ColumnConfig`：**`dataIndex` 是必填**（不是只有 `key`），`key` 可选，渲染自定义内容用 `render`。
- `FieldConfig`：**字段键名是 `key` 不是 `name`**；表单控件类型字段 `type` 取值范围为 `'input' | 'textarea' | 'number' | 'select' | 'switch' | 'password' | 'datetime' | 'rich-text' | 'image' | 'icon' | 'tree-select' | 'segmented'`（以 `FieldType` 定义为准），编辑时禁用用 `disabledOnEdit`，列表外隐藏用 `listOnly`。
- 导出的组件是 `ResourceCrudPage`，配置项类型导出为 `ColumnConfig`、`FieldConfig`、`SearchFilterConfig`，而组件 props 的 `interface Props` 是包内私有的（未 export），需要自己组合传入对象类型。

### `import` 带 `:` 的权限码 key 被 i18next 当成命名空间截断

已在 `i18n.ts` 配置 `nsSeparator: false`、`initAsync: false`、`fallbackLng: 'zh-CN'`，资源键为 `'zh-CN'` 与 `'en-US'`（不是 `'zh'`/`'en'`，后端返回的 `en` 在前端会按映射落到 `en-US`）。新增 locale 文件不要单独 `i18n.use(...)` 另起实例，直接往现有 `resources` 对象和语言包 JSON 里合并。

## 7. 跨插件调用与事件总线 `eventbus` 注意事项

- `platform/eventbus` 是**进程内同步内存总线**：`bus.Publish` 在当前 goroutine 按注册顺序同步执行所有订阅者，单个返回 error 不会中断后续 handler，而是把所有错误用 `"; "` 拼接后统一返回；**没有退订接口**。
- 不同插件之间不要直接 import 对方的 `internal` 包（`AllowedImportPrefixes` 限制插件只 import `internal/plugin`、`internal/app`、`platform/eventbus` 与 `pluginapi`，CI 的 `scripts/check-imports.sh` 会做依赖方向检查）。跨插件协作优先走 `eventbus` 事件或 `pluginapi` 暴露的契约。
- 在事件回调里写数据库时要注意：**订阅者运行在发布者的 goroutine 里，不会自动继承你的租户事务**。像 `member` 插件的做法是：显式开启带 RLS bypass 的事务、从事件 payload 里显式传 `tenant_id` 并 `SET` 租户上下文、用 `recover()` 兜住 panic 避免订阅方异常拖垮上游主交易。

## 8. 提交前检查与 pre-commit 钩子

仓库提供 Git hooks 目录 `.githooks`：

```bash
git config core.hooksPath .githooks   # 首次克隆后启用 pre-commit
```

`.githooks/pre-commit` 会在每次 `git commit` 时自动执行：

1. 后端（改动涉及 Go 文件时）：`gofmt -l` 检查格式、`go vet ./...`、`go test ./...`（注意 pre-commit 不带 `-race`，CI 才带 `-race`）。脚本 `resolve()` 已兼容 Windows 下的 `go.exe`/`pnpm.exe`。
2. 前端（改动涉及前端文件时）：在 `frontend/admin` 跑 `pnpm typecheck && pnpm lint`，并对本次 staged 的前端文件跑 `vitest related`（只跑相关测试文件，加快速度）。

完整 CI 还额外跑：真实 PostgreSQL 隔离测试（`verify-rls.sh`，本地设置 `DRAGZ_VERIFY_DSN` 才会运行对应真库测试，不设置时自动 skip）、`check-imports.sh`、`check-migrations.sh`、`check_fail_i18n.sh`、OpenAPI 零漂移和前端 `pnpm check:i18n` / 完整 `vitest run` / `pnpm build`。上线前建议本地把 CI 这一套完整跑一遍（参考 [测试与质量门禁](/backend/quality)）。
