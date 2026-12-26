# 后端开发规范

本章总结在 dragz 后端编写代码必须遵守的分层边界、目录职责、编码规范与强制检查项。这些规则不是口头约定，大多由 `scripts/check-*.sh`、`kernel.Build` 和 CI 流水线强制拦截。

## 1. 三层依赖铁律

依赖方向严格单向：**`plugins/` → `platform/` → `kernel/`**（此外业务代码可以使用 `internal/` 下的共享基础包，但须遵守下述例外约束）。

由 `backend/scripts/check-imports.sh`（基于 `go list -f '{{.ImportPath}}|{{join .Imports " "}}'`）强制检查的规则：

| 规则 | 说明 | 唯一例外 |
| --- | --- | --- |
| 插件之间互不 import | `plugins/foo` 不能 import `plugins/bar` | **`plugins/all`** 是全局唯一组装点，允许 import 所有插件 |
| 插件不碰 `internal/httpapi` | 非 `system` 插件禁止 import 核心 HTTP 内部包 | **`plugins/system`** 在 P0 过渡期允许 re-export `httpapi.Routes()` |
| 平台与内核不认识插件 | `platform/...` 与 `internal/kernel/...` 禁止 import `plugins/...` | 无 |
| 测试隔离 | 脚本检查 `.Imports` 而非 `.TestImports` | 测试文件（`_test.go`）允许 import `plugins` 做金样比对 |

**跨插件协作请走 `platform/eventbus`（事件总线）或通过 `app.Context` 暴露的共享基础设施**，不要图省事直接 import 另一个插件的内部函数。详见 [跨插件通信](/plugin/communication)。

### 目录职责速查

| 目录 | 角色 | 能放什么 |
| --- | --- | --- |
| `internal/kernel` | 路由与插件组装内核 | 拓扑排序、路由冲突/权限冲突/审计契约校验、两条中间件链组装 |
| `internal/plugin` | 插件契约定义 | `Plugin`、`Meta`、`Route`、`Migrator`、`Runner` 等纯声明接口与结构体，不含框架调用逻辑 |
| `platform/` | 插件无关的可复用平台能力 | `httpx`（响应包与错误映射）、`migrate`（迁移引擎）、`plugincenter`（生命周期服务）、`eventbus`、`mailer` |
| `plugins/<id>` | 独立业务插件 | `plugin.go`（Meta/Routes/Migrations/Start）、`handlers.go`、`service.go`、`repo.go`、`migrations/`、`manifest.json` |
| `internal/httpapi` | 核心 HTTP 处理器（P0 遗留归属） | 登录鉴权、RBAC、配置、文件、平台租户等核心 Handler；新独立业务**优先写插件**，不要继续往这里堆新业务 |
| `internal/store` | 数据访问层 | Repository、sqlc 生成代码 `sqlc/`、原生 SQL 仓库、事务封装 `Tx` |
| `internal/app` | 运行时上下文 | `app.Context`（DB、SchemaDB、PlatformDB、Redis、Auth、Plugins、WS、Defer 等共享句柄） |
| `cmd/` | 进程与工具入口 | `admin-api`、`jobs-runner`、`gen-api`、`gen-module`、`new-plugin`、`pack-plugin`、`assemble-plugin` |

## 2. go-zero 使用边界

项目使用 go-zero `v1.10.3`，但**只用了很薄的一层**：

| 用了什么 | 没用 / 不用什么 |
| --- | --- |
| `rest` 路由与 HTTP Server（`rest.WithNotFoundHandler`） | **不使用 `goctl`** 生成 API 脚手架 |
| `conf` 加载 YAML，并开启 `conf.UseEnv()` 环境变量覆盖 | 不使用 go-zero 内置 `rest.RestConf` 的鉴权/超时拦截全家桶（自定义中间件链在 `kernel/router.go`） |
| `logx` 结构化日志 | 不使用 go-zero `sqlx`（统一用 `database/sql` + pgx 驱动 + sqlc） |
| `core/stores/redis` 作为 Redis 配置与客户端抽象 | |

因此新增一个接口**不需要写 `.api` 文件**，而是声明一条 `plugin.Route`（见 [手写 CRUD 实战](/backend/crud-tutorial)）。

## 3. 路由声明规范

所有路由都是 `plugin.Route` 结构体字面量：

```go
{
    Method:     http.MethodPut,
    Path:       "/api/demo/orders/:id/status",
    Permission: "demo:order:status", // 或 AnyOf: []string{...}
    Handler:    updateOrderStatusHandler,
}
```

必须遵守的硬规则（违反任意一条都会导致启动失败或 CI 失败）：

1. **路径格式**：带 `/api` 前缀；参数用 go-zero 风格 `:id`（在 Handler 里通过 `pathvar.Vars(r)[key]` 或 `internal/httpapi` 的 `pathvarValue(r, "id")` 读取，不要写 `:param` 之外的通配写法）。`kernel.Build` 拒绝两条相同 `Method + Path` 的路由（即使分属不同插件）。
2. **权限码命名**：格式 `<模块>:<资源>:<动作>`，例如 `demo:order:create`。跨插件权限码不允许重复声明（`Permission` 与 `AnyOf` 统一查重）。资源部分用**连字符 `-`**，而菜单 code 用**下划线 `_`**（如权限 `system:login-log:query` 对应菜单 `system_login_log`）。
3. **公开与受保护边界**：`Public: true` 只用于确实不需要登录态的接口（登录、回调、健康检查、公开文件内容）。公开路由**仍然过 Gate 和 RateLimit**，`Audit` 默认行为受 `kernel.Build` 审计契约约束。
4. **非公开写接口必须有合法审计分类**：非 `Public`、非 `GET/HEAD/OPTIONS` 的路由如果 `Audit` 不为 `false`，必须能解析出合法的 `AuditModule` 与 `AuditAction`，且二者必须存在于 `sys_audit_catalog`（或插件 `Meta.AuditModules` / `Meta.AuditActions` 声明中）。推导演示：
   - `AuditModule` 为空 → 取权限码前两段（`demo:order:create` → `demo.order`）；因此 `demo.order` 必须在审计目录中声明！
   - `AuditAction` 为空 → 取权限码最后一段（`create` → 种子动作 `create` 已在目录中；若自定义如 `adjust` 则必须声明）。
   - 若是批量/重命名/查询导出等不符合通用动作的词，显式设置 `AuditAction` 或 `MenuName`。
5. **`MenuCode` 必须指向真实存在的页面菜单**：`Permission`/`AnyOf` 生成的按钮要挂到某个非 button 菜单节点下。优先显式写 `MenuCode`（例如插件页面菜单 code 与权限前缀不一致时）。核心插件（Builtin）若解析不到归属菜单，`plugincenter` 会**直接报错拒绝启动**；普通插件则跳过未安装菜单的按钮并在启用插件时重跑同步。
6. **`Platform: true` 与 `Permission` 可同时声明**：Platform 管「超管身份」（不生成按钮），Permission 管「权限码按钮」（生成按钮供菜单树勾选）。对于仅超管可用、无需按钮授权的接口（如 `member` 平台账号接口），只写 `Platform: true` 即可，不生成多余按钮。
7. **共享下拉接口用 `AnyOf` 且放在末尾**：多页面共用的 options 接口用 `AnyOf` 列出所有调用方页面的按钮权限码，并追加在 `Routes()` 切片**末尾**，保证已有按钮的 `method`/`path` 取第一条声明不被挪动。`internal/kernel/testdata/routes.golden` 有 append-only 金样测试守护路由注册表。

## 4. OpenAPI 文档同步（零漂移强制）

仓库维护着一份手工/脚本同步的 OpenAPI 规范文件 `backend/api/openapi/openapi.json`。CI 中有一道硬门禁：

```bash
cd backend
go run ./cmd/gen-api
git diff --exit-code -- api/openapi/openapi.json
```

- `cmd/gen-api` 会根据编译期路由注册表重新生成 `api/openapi/openapi.json`。
- 如果你新增、删除或修改了路由的 Method/Path/权限描述，却忘了重新生成并提交 `openapi.json`，**CI 直接报错**（提示 `openapi.json 与路由注册表不一致`）。
- 因此每次改完路由，本地顺手执行 `go run ./cmd/gen-api` 并一起提交。接口通用规范见 [接口通用规范](/api/convention)。

## 5. 数据库访问与事务规范

1. **只用 PostgreSQL**：驱动为 pgx v5（通过 `database/sql` 接口），不支持 MySQL/SQLite。SQL 占位符统一用 `$1, $2...`。
2. **写 SQL 的第一原则是带 `tenant_id`**：租户业务表必须有 `tenant_id BIGINT NOT NULL`、启用并 `FORCE ROW LEVEL SECURITY`，列表/详情/更新/删除 SQL 显式或依赖 RLS 带上租户谓词。软删除表查询必须带 `deleted_at IS NULL`。
3. **Repository 不自己 `BeginTx` 开隐式事务**：统一用 `DBTX(ctx, fallback)` 或 `sqlcstore.New(...)` 配合 session DBTX（内部调 `ctxkey.TxFrom(ctx)` 查找 `Tenant` 中间件已开启的事务）。没有事务上下文时查询直接落到连接池，在 FORCE RLS 下会查不到数据而失败关闭（fail-closed），而不是绕过 RLS。
4. **跨租户/平台级后台操作显式申请旁路**：迁移、平台超管跨租户查询、全局清理任务必须显式使用 `ctxkey.WithRLSBypass(ctx, true)` + `ctx.SchemaDB` / `ctx.PlatformDB` 开启事务，不能图省事把请求默认切到 BYPASSRLS 角色。
5. **两种迁移体系不要混淆**：
   - 核心基线迁移：`backend/migrations/NNN_snake_name.sql`（严格三位数字前缀且唯一，`scripts/check-migrations.sh` 检查；文件名固定，内容 checksum 落 `schema_migration` 表，**已执行的迁移文件严禁修改 checksum 对应的已有历史文件**——新增字段请写新迁移文件或按当前仓库基线合并规范处理）。
   - 插件迁移：`plugins/<id>/migrations/<version>_<name>.sql`，通过 `go:embed` 嵌入并在 `Migrations()` 返回 `[]plugin.Migration`。版本号按字符串字典序比较，**严禁包含 `$1` 占位符**（引擎使用 pgx simple protocol 一次执行多条 SQL），已应用文件同样校验 checksum 不可篡改。详见 [插件数据库迁移](/plugin/migration)。

## 6. 命名与代码风格

- Go 代码遵循 `gofmt`（CI 和 pre-commit 对 `gofmt -l .` 非空直接失败）和 `go vet ./...` 零告警。
- 包名小写短单词，表名与列名用 `lower_snake_case`，Go 字段用 `CamelCase` 并显式写 `json:"lowerCamel"` tag（响应字段统一小驼峰 JSON）。
- 接口入参请求体用 `platform/httpx.Decode(w, r, &req)`（核心 `httpapi` 内部用 `decode` 薄包装）；响应统一 `httpx.OK` / `httpx.Fail`（核心内部 `ok`/`fail`），**禁止自己手写 `json.NewEncoder(w).Encode(...)` 输出非标准结构**。
- 错误消息一律使用 i18n 消息 ID（如 `"errors.notice_fields_invalid"`），且**必须同时存在于 `internal/pkg/i18n/locale/zh.json` 和 `en.json`**，`scripts/check_fail_i18n.sh` 会扫描比对。详见 [错误码与国际化](/backend/error-i18n)。

## 7. 提交前自检命令

```bash
cd backend
gofmt -w .
go vet ./...
go build ./...
go test ./...
bash scripts/check-imports.sh
bash scripts/check-migrations.sh
bash scripts/check_fail_i18n.sh
go run ./cmd/gen-api && git diff --exit-code -- api/openapi/openapi.json
```

完整本地提交钩子（`.githooks/pre-commit`）与 CI 矩阵说明见 [测试与质量门禁](/backend/quality)。
