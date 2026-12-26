# 运维审计与会话

运维审计模块为管理员提供「谁登录过系统」「谁在什么时间改了什么数据」「当前有哪些人在线」「定时任务跑得怎么样」的可观测性视图。

菜单集中在左侧顶级目录 **运维审计**（`code = operations`，`route_path = /operations`，默认重定向 `/operations/online-users`）；定时任务则因「平台级调度」属性放在 **平台管理** 下（`/platform/jobs`）。

## 1. 在线会话管理（踢下线）

- **菜单**：运维审计 → 在线用户（code `system_online`，`route_path = /operations/online-users`，组件 `/system/security/online-user`）
- **数据来源**：`sys_refresh_token` 表中尚未过期/撤销的刷新会话聚合（不是直接数内存连接，因为后端 Access Token 是无状态 JWT，续期与撤销由 Refresh 会话驱动）。

### 1.1 聚合展示与批量操作

`GET /api/system/sessions` **按账号聚合返回一行**（默认视角看「有哪些人在线」），传入 `?userId=` 查询参数时可查看**指定账号名下的每一个令牌/会话明细**（设备、IP、登录时间、最近活跃时间等）。

| 操作 | 方法 | 路径 | 权限码 | 挂载菜单 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 在线会话列表 | GET | `/api/system/sessions` | `system:session:manage` | `system_online` | 按账号聚合；带 `?userId=` 返回该用户令牌列表 |
| 批量撤销会话 | POST | `/api/system/sessions/revoke-batch` | `system:session:revoke-batch` | `system_online` | 请求体传会话 ID 列表；审计动作 `batch_delete` |
| 撤销单个会话 | POST | `/api/system/sessions/:id/revoke` | `system:session:revoke` | `system_online` | 按钮名「撤销会话」，动作 `force_logout` |
| 强制用户下线 | POST | `/api/system/sessions/by-user/:id/revoke` | `system:session:revoke-user` | `system_online` | 按钮名「强制用户下线」，撤销该用户全部会话，动作 `force_logout` |

### 1.2 踢下线为什么能立即生效

会话撤销不仅作废了数据库 `sys_refresh_token` 行（使对方无法再通过 `/api/auth/refresh` 续期），同时结合 `token_version`（令牌版本号）机制使用户已有的 Access Token 在下次请求时校验失败。后端 `authentication` 中间件**每次请求都查库核对 `user.Enabled` 和 `token_version`**，因此踢出/封禁无需等待 Access Token 自然过期。

自我保护：会话接口对「踢出自己当前唯一会话导致后台异常」等场景有自守卫校验（见 `session_self_guard_test.go`）。

## 2. 登录日志

- **菜单**：运维审计 → 登录日志（code `system_login_log`，`route_path = /operations/login-logs`，组件 `/system/log/login`）
- **接口**：`GET /api/system/logs/login`，权限码 `system:login-log:query`
- **数据表**：`sys_login_log`（带 `tenant_id` 与 RLS）

记录字段（`sys_login_log` 表结构）：

| 字段 | 说明 |
| --- | --- |
| `user_id` / `username` | 用户 ID（登录失败时可能为空）与提交的登录名 |
| `login_method` | 登录方式，默认 `password`，OAuth 登录记录对应方式 |
| `success` / `failure_reason` | 是否成功、失败原因 |
| `ip` / `location` | 客户端 IP 与地理位置（`internal/ipgeo` 解析） |
| `user_agent` / `device_type` / `os` / `browser` | User-Agent 原文与解析出的设备、操作系统、浏览器信息 |
| `is_suspicious` | 是否可疑登录标记（结合失败频次等规则） |
| `tenant_id` / `created_at` | 登录发生的租户上下文与时间 |

职责边界：所有登录（密码登录 + OAuth 登录成败）都记入登录日志；社交账号的绑定/解绑操作记入独立的绑定日志（`sys_social_bind_log`，接口 `GET /api/system/logs/oauth`，权限码 `system:oauth-audit:query`）。

## 3. 操作日志

- **菜单**：运维审计 → 操作日志（code `system_operation_log`，`route_path = /operations/operation-logs`，组件 `/system/log/operation`）
- **数据表**：`sys_operation_log`

### 3.1 接口清单

| 接口 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 操作日志分页查询 | GET | `/api/system/logs/operation` | `system:operation-log:query` |
| 筛选下拉选项（模块、动作字典） | GET | `/api/system/logs/operation/options` | `system:operation-log:options` |

### 3.2 字段与审计目录（`sys_audit_catalog`）

`sys_operation_log` 主要列：`user_id`、`username`、`module`、`action`、`permission`、`method`、`path`、`target_type`、`target_id`、`target_name`、`request_id`、`ip`、`user_agent`、`success`、`status_code`、`duration_ms`、`before_json`、`after_json`（前后快照 JSONB）、`error_code`。

`module` 和 `action` 下拉选项不是写死在前端，而是来自数据库表 **`sys_audit_catalog`**：

- 表内 `kind` 为 `'module'` 或 `'action'`，存 `code` 及中英文名称（如模块 `auth.session` 登录会话、`system.user` 用户管理、`platform.tenant` 租户管理；动作 `create` 新增、`update` 修改、`grant` 授予权限、`impersonate` 模拟登录等）。
- 插件通过 `Meta.AuditModules` 和 `Meta.AuditActions` 声明自己的审计字典（例如 `member` 声明了 `member.user`、`member.account`、`member.level` 模块和 `adjust` 动作），启动时 `SyncAuditCatalog` 同步进表。
- `sys_operation_log` 表上有 CHECK 约束保证写入的 module/action 在目录中存在。因此 **写操作路由声明了不在目录里的 `AuditModule`/`AuditAction` 会在 `kernel.Build` 阶段就报错，启动直接失败**——把脏数据挡在编译组装期。

### 3.3 哪些请求会写操作日志

- 默认规则：非 `Public` 且方法不是 `GET`/`HEAD`/`OPTIONS` 的路由**默认审计**；`Public: true` 的路由（如登录、登出、OAuth 回调）也能通过显式设置 `AuditModule` 记录会话审计日志。
- 显式跳过：路由声明 `Audit: boolPtr(false)`（例如高频埋点接口 `POST /api/analytics/page-view` 就不写操作日志）。
- 审计字段推导：`AuditModule` 未指定时取权限码前两段（如 `system:user:create` → `system.user`）；`AuditAction` 未指定时取权限码最后一段（`create`/`update`），特殊动作可在路由上用 `AuditAction` 覆盖（如重命名文件指定 `AuditAction: "update"`、解绑社交指定 `"unbind_oauth"`）。
- 事务一致性：操作日志是在业务事务**结束后根据真实提交结果**写入的（`AuditFinalizer` + `statusWriter` 跟踪），不会出现业务回滚了但操作日志写「成功」的假账，也不会因为审计写库导致业务事务污染。详见 [请求处理链与事务](/architecture/request-pipeline)。

## 4. 定时任务与执行日志

定时任务页面放在平台管理下（`Platform: true`），完整的任务机制、Cron 语法和 7 个内置清理处理器见 [定时任务全解](/backend/jobs)。

### 4.1 页面位置

- **定时任务**：平台管理 → 定时任务（code `system_job`，`route_path = /platform/jobs`，组件 `/system/job/index`）。
- **执行日志**：
  - 菜单表中存在隐藏菜单行 `system_job_log`（`/platform/job-logs`，`visible = FALSE`）。
  - 另外前端还注册了固定路由 `/operations/job-logs`，映射到同一组件 `/system/job/log/index`（历史路径），它检查权限码 `system:job-log:query`（同时兼容旧权限码 `system:job:logs`、`system:job:manage`）。

### 4.2 接口清单

| 操作 | 方法 | 路径 | 权限码（均含 `Platform`） | 说明 |
| --- | --- | --- | --- | --- |
| 任务列表 | GET | `/api/system/jobs` | `system:job:manage` | |
| 运行状态概览 | GET | `/api/system/jobs/status` | `system:job:runtime` | 查看调度器、队列积压与运行中状态 |
| 新建任务 | POST | `/api/system/jobs` | `system:job:create` | |
| 修改任务 | PUT | `/api/system/jobs/:id` | `system:job:update` | 支持启停、Cron 修改 |
| 删除任务 | DELETE | `/api/system/jobs/:id` | `system:job:delete` | |
| 立即执行一次 | POST | `/api/system/jobs/:id/run` | `system:job:run` | 手动触发入队，实际在 `jobs-runner` 中执行 |
| 任务执行日志 | GET | `/api/system/jobs/:id/logs` | `system:job-log:query` | 挂在 `system_job_log` 下；也可查全局任务日志 |

## 5. 日志保留与清理

操作日志、登录日志和令牌表都靠定时任务自动清理，避免无限膨胀（详见 [定时任务全解](/backend/jobs)）：

| 任务处理器 | 种子保留期 | 清理范围 |
| --- | --- | --- |
| `cleanup.refresh_tokens` | `retentionDays: 7` | 已过期/失效的 Refresh Token 记录 |
| `cleanup.audit_logs` | `retentionDays: 180` | 超过保留期的登录日志与操作日志 |

种子任务默认处于启用或按需配置状态，可在「平台管理 → 定时任务」调整保留天数（任务参数 JSON）和 Cron 周期。
