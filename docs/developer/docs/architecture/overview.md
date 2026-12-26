# 总体架构

dragz 采用**前后端分离 + 双后端进程 + 编译期插件内核**的架构。所有 HTTP 能力跑在 `admin-api` 进程中，耗时与周期性的后台维护任务交给独立的 `jobs-runner` 进程执行，两者通过 PostgreSQL 和 Redis（Asynq）协作。

![总体架构图](/diagrams/overview-arch.svg)

## 1. 进程拓扑与职责划分

| 组件 | 职责 | 不负责什么 |
| --- | --- | --- |
| `admin-web`（Nginx） | 托管前端构建产物 `dist/`、SPA 路由回退、反向代理 `/api` 和 `/api/ws`、下发完整 CSP / `frame-ancestors` 安全头 | 不处理业务逻辑、不直连数据库 |
| `admin-api`（Go） | 核心与插件数据库迁移、种子与菜单/权限同步、HTTP API、JWT 认证与 RBAC、RLS 事务开启、WebSocket Hub、Asynq 任务入队 | **不执行定时任务**（`internal/jobs/service.go` 注释明确：API 进程只入队和查询状态） |
| `jobs-runner`（Go） | Cron 定时调度、Redis Leader 选举防止多副本重复触发、Asynq 消费、任务执行日志记录、暴露探针与任务指标 | **不做表结构迁移**，必须在 `admin-api` 初始化完成后启动 |
| PostgreSQL 16 | 唯一持久化存储、RLS 行级隔离、触发器维护 `tenant_id` 与 `updated_at`、Advisory Lock（迁移与 Leader 协调） | — |
| Redis 7.4 | 限流固定窗口、权限缓存与策略 epoch、OAuth state 备份、验证码答案、WebSocket 跨副本 Pub/Sub、Asynq 队列 | 不作为业务数据的唯一持久层 |

### 为什么 API 与任务执行要拆成两个进程

1. **发布与扩缩容解耦**：API 副本可按并发请求量水平扩容；任务执行器按队列积压扩容，且通过 Leader 选举保证同一时刻只有一个调度器触发 Cron。
2. **故障隔离与优雅停机**：`jobs-runner` 配置了 `ShutdownTimeoutSeconds`（默认 60s），K8s 滚动更新时可以给在途清理任务留足收尾时间，而不会拖住用户 HTTP 请求。
3. **安全边界**：业务 HTTP Handler 只在 `admin-api` 内运行，后台清理任务所需的 `BYPASSRLS` 跨租户事务和对象存储凭证解密只发生在任务进程内部（`internal/jobs/handlers.go` 的 `runPlatformScope`）。

## 2. 代码分层与依赖铁律

代码层面遵循严格的单向依赖：

```text
plugins/  ──▶  platform/  ──▶  internal/kernel/
   │                                ▲
   └──────────  internal/app 等基础契约  ──┘
```

更具体地，从 `scripts/check-imports.sh` 与 `internal/kernel` 的代码可以提炼出三条铁律：

### 铁律一：三层单向依赖，插件互不引用

- `plugins/<id>` 不能 import 另一个 `plugins/<other>`。唯一例外是 `plugins/all`（它是唯一的装配点）以及插件 import 自身子包。
- `plugins/<id>`（除 `system` 过渡例外）不能 import `internal/httpapi`。插件 Handler 需要响应包络时统一用 `platform/httpx`。
- `platform/*` 和 `internal/kernel/*` 不允许 import `plugins/*` —— 内核不知道任何具体插件的存在。
- 跨插件协作走 `app.Context.Bus`（`platform/eventbus`）或平台接口。

### 铁律二：权限码就是菜单按钮

- 路由声明里的 `Permission: "system:user:create"` 在启动时同步成 `sys_menu` 中 `type = 'button'`、`code = 'system:user:create'` 的一行。
- 角色授权只维护 `sys_role_menu`（勾选了哪些菜单/按钮 ID）与 `sys_role_department`（自定义数据权限部门）。
- Casbin 内存策略从「角色 → 菜单按钮 code」的关联推导，按 `(roleID, tenantID, code, "access")` 四元组进行判断。

### 铁律三：插件停用即 404

- 内核路由闸门（Gate）放在 **认证中间件外层**。
- 当请求命中一个已停用插件的路由时，在 JWT 校验之前就返回 404。
- `cmd/admin-api/main.go` 通过 `rest.WithNotFoundHandler(api.NotFoundHandler(appContext))` 保证：**未注册路径**与**插件停用**返回相同的 JSON 404 包络。匿名攻击者无法通过对比 401 和 404 探测出系统里隐藏了哪些业务模块。
- 前端菜单在 SQL 查询 `/api/auth/menus` 时按 `plugin_id` 裁剪，停用插件的页面和按钮同步消失；前端的 `plugin-sync` 逻辑在收到非公开接口 404 时也会主动刷新插件启用状态。

## 3. go-zero 的使用边界

项目虽然基于 go-zero，但和典型的 `goctl api go -api ...` 项目不同：

| go-zero 能力 | 是否使用 | 说明 |
| --- | --- | --- |
| `rest.RestConf` / `rest.MustNewServer` | 是 | 提供 HTTP Server 与优雅停机生命周期 |
| `server.AddRoutes([]rest.Route{...})` | 是 | 内核直接把插件 `plugin.Route` 映射成 `rest.Route` 注册，路径参数语法为 go-zero 的 `:id` |
| `core/conf` + `conf.UseEnv()` | 是 | YAML 配置解析与环境变量覆盖 |
| `core/logx` | 是 | 结构化日志，路由处理链通过 `logx.ContextWithFields` 注入 `plugin` 字段 |
| `core/stores/redis` | 是 | 统一的 Redis 客户端（限流、缓存、验证码等） |
| goctl `.api` 文件与代码生成 | **否** | 路由契约由 `internal/plugin.Route` 声明，`openapi.json` 由 `cmd/gen-api` 从注册表生成 |

这种用法让路由元数据（`Permission`、`Audit`、`RateLimit`、`Platform`）和 Handler 放在同一个 Go 结构体声明里，避免了 `.api` 文件与手写权限注解不同步的问题。

## 4. 请求与后台任务两条主链路

### HTTP 请求链路（简化）

```text
浏览器 Axios (baseURL = /api)
   → Nginx 反代（或 Vite dev proxy）
   → go-zero rest.Server
   → Metrics + securityHeaders（所有响应统一加 nosniff / SAMEORIGIN 等头）
   → Localize → HostTenant → Gate
   → [公开路由] RateLimit → Handler
   → [受保护路由] Authenticate → Tenant(开事务+RLS) → RateLimit → Audit → Guard → Handler
   → Handler 内 logic / store → DBTX(ctx) 复用当前请求事务
   → Tenant 中间件决定 Commit 或 Rollback → AfterCommit 钩子（权限缓存重载等）
```

详细中间件顺序见 [请求处理链与事务](/architecture/request-pipeline)。

### 后台任务链路

```text
「手动执行」/ Cron 到点
   → admin-api 写 Asynq 任务入队（手动）或 jobs-runner Leader 注册 PeriodicTask（定时）
   → Redis Asynq platform 队列
   → jobs-runner Asynq Server 消费
   → HandlerAllowed(handler) 白名单校验（禁止任意函数名执行）
   → Executor.ExecuteOnce：写入 sys_scheduled_job_log（开始时间）
   → 在超时时间 context 与 BYPASSRLS 平台事务下执行 SQL
   → 更新 finished_at / success / output（截断 64KiB）/ error_message（截断 4000 字符）
```

详见 [定时任务全解](/backend/jobs)。

## 5. 启动顺序全景

`admin-api` 启动不是简单地监听端口，顺序非常关键（`api/register.go`）：

1. `config.Config.Validate()` 校验驱动和密钥。
2. `app.NewContext` 打开三条数据库连接（按 DSN 配置合并或独立）、连接 Redis、初始化 SecretBox / TokenManager / 邮件 / 短信 / 任务入队客户端 / 翻译器 / 内存 Casbin / WS Hub；如果 `sys_user` 为空则创建引导管理员。
3. `kernel.Build(all.All())` 构建注册表：校验插件 ID、依赖拓扑排序、路由去重、权限归属去重、审计目录合并与审计契约校验（任何失败直接 panic 退出）。
4. `plugincenter.New` 与 `RunStartup`：获得 PostgreSQL Advisory Lock 后执行核心迁移、引导 SQL、种子、审计目录同步、插件目录同步、已启用插件的迁移、菜单同步、权限按钮同步，最后刷新插件启用状态内存快照。
5. 依次调用实现了 `plugin.Runner` 接口的插件 `Start(ctx)`（如 notice 的到期投递器），把返回的停止函数注册到 `ctx.Defer`。
6. 启动后台协程：5 秒插件快照 Watch、5 秒权限 epoch Watch。
7. `ctx.ReloadAuthorization(startupCtx)` 从数据库加载全量 Casbin 策略（此时尚未开始接收流量）。
8. `kernel.Register` 把所有路由和 Hooks 挂到 go-zero Server 上，`server.Start()` 开始对外服务。

理解这个顺序后，很多现象就很好解释了：**为什么新编译的插件没跑迁移？** 因为数据库里它默认是停用状态，启动只给已启用插件跑迁移；**为什么 `jobs-runner` 先启动可能报表不存在？** 因为建表在 `admin-api` 的 `RunStartup` 里。
