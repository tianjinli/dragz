# 运维与平台接口

本篇覆盖探针与指标、在线会话、审计日志、定时任务、插件管理、工作台统计与平台租户/套餐运营接口。

## 1. 健康检查与 Prometheus 指标（公开）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 存活探针（liveness）：进程活着即返回 `{"code":0,"data":{"status":"ok"}}`，不检查外部依赖 |
| GET | `/api/ready` | 就绪探针（readiness）：额外 Ping PostgreSQL（`ctx.DB`）和 Redis（`ctx.Cache`，若非 nil）；任一失败返回 **HTTP 503 + 业务码 `50300`**；成功返回 `{"status":"ready"}` |
| GET | `/api/metrics` | Prometheus 文本格式指标；**仅当配置 `Metrics.Enabled: true` 时提供，否则返回 404** |

详细指标清单和告警建议见 [监控告警与上线安全](/deploy/monitor)。

## 2. 在线会话管理

会话管理接口的 `MenuCode` 均为 `system_online`（无 `Platform: true`，受权限码与数据范围约束）：

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/sessions` | `system:session:manage` | 在线会话/刷新令牌族列表（设备、IP、最近使用时间、过期时间） |
| POST | `/api/system/sessions/revoke-batch` | `system:session:revoke-batch` | 批量踢出指定会话 ID 集合 |
| POST | `/api/system/sessions/by-user/:id/revoke` | `system:session:revoke-user` | 踢出指定用户的全部在线会话 |
| POST | `/api/system/sessions/:id/revoke` | `system:session:revoke` | 踢出单个会话（标记对应 `sys_refresh_token.revoked_at` 与 `revoke_reason`） |

## 3. 审计日志查询

| 方法 | 路径 | 权限码 | MenuCode | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/system/logs/login` | `system:login-log:query` | — | 登录日志（IP、地点、设备类型、OS、浏览器、可疑标记、失败原因等过滤） |
| GET | `/api/system/logs/operation` | `system:operation-log:query` | — | 操作日志分页列表（按模块、动作、操作人、时间范围、成败过滤） |
| GET | `/api/system/logs/operation/options` | `system:operation-log:options` | — | 操作日志筛选项下拉数据（来自 `sys_audit_catalog` 中 `module` 和 `action` 目录的中英文标签） |
| GET | `/api/system/logs/oauth` | `system:oauth-audit:query` | `system_oauth_audit` | 社交绑定/解绑/社交登录审计日志（数据源 `sys_social_bind_log`） |

:::caution 全新数据库启动与 `system_oauth_audit` 菜单行
当前版本 `routes.go` 声明了 `GET /api/system/logs/oauth` 的 `MenuCode: "system_oauth_audit"`，但 SQL 种子没有插入该 `code` 的页面菜单行。全新库启动时 `syncPermissionMenus` 会因内置路由找不到归属菜单报错：`permission "system:oauth-audit:query" of built-in plugin "system" has no owning menu`。修复 SQL 与说明见 [常见问题：启动与数据库](/faq/startup)。
:::

## 4. 定时任务与执行日志

全部带 `Platform: true`（平台级任务，不按普通租户隔离）：

| 方法 | 路径 | 权限码 | MenuCode | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/system/jobs` | `system:job:manage` | — | 定时任务列表（`sys_scheduled_job`） |
| GET | `/api/system/jobs/status` | `system:job:runtime` | — | 调度器运行态（队列、leader 状态等运行时信息） |
| POST | `/api/system/jobs` | `system:job:create` | — | 新建任务（`handler` 必须在 7 个 `AllowedHandlers` 白名单内，Cron 为五段式） |
| PUT | `/api/system/jobs/:id` | `system:job:update` | — | 修改 Cron、payload、超时/重试或启停 |
| DELETE | `/api/system/jobs/:id` | `system:job:delete` | — | 软删除任务 |
| POST | `/api/system/jobs/:id/run` | `system:job:run` | — | 立即手动触发一次任务入队（`trigger_type` 记为手动触发） |
| GET | `/api/system/jobs/:id/logs` | `system:job-log:query` | `system_job_log` | 指定任务的执行日志分页（`/platform/job-logs` 页面读取） |

## 5. 插件管理

全部带 `Platform: true`，`MenuCode` 关联 `system_plugin`（「插件管理」菜单，路径 `/platform/plugins`）：

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/plugins` | `system:plugin:query` | 插件列表：返回 `Meta` 摘要、当前 `enabled` 状态、`isBuiltin`、`lastError`、版本与**待执行迁移数量**等 |
| PUT | `/api/system/plugins/:id/enabled` | `system:plugin:manage` | 启用或停用插件（启用时跑迁移、同步菜单与按钮、注册路由守卫，最后启动 `Start` 生命周期） |
| POST | `/api/system/plugins/:id/install` | `system:plugin:install` | 安装/登记插件（用于源码已编译装配的插件初始化登记或重新安装） |
| DELETE | `/api/system/plugins/:id` | `system:plugin:uninstall` | 卸载插件（`NoUninstall: true` 的插件如 `member` 拒绝卸载；清理托管菜单与权限） |

启用失败时错误信息会写入 `sys_plugin.last_error`，并可通过响应的 `message` 看到具体失败原因（例如迁移失败、依赖插件未启用、权限码无归属菜单等）。

## 6. 工作台与访问埋点

| 方法 | 路径 | 权限/审计 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/dashboard` | **登录即可** | 工作台汇总数据（用户数/成员数、公告、PV/UV 趋势等卡片与图表数据） |
| POST | `/api/analytics/page-view` | **登录即可**，显式 `Audit: false` | SPA 页面进入埋点写入 `sys_page_view`；调用频繁，特意关闭操作审计日志 |

## 7. 平台租户、套餐与域名运营

平台运营接口全部 `Platform: true`，`MenuCode` 绑定 `platform_tenants`（租户管理）或 `platform_plans`（套餐管理）：

### 7.1 租户管理（MenuCode `platform_tenants`）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/platform/tenants` | `platform:tenant:query` | 分页/搜索租户列表（含订阅状态、成员数等摘要） |
| POST | `/api/platform/tenants` | `platform:tenant:create` | 平台侧代客开通新租户（分配套餐、创建初始成员/管理员） |
| PUT | `/api/platform/tenants/:id` | `platform:tenant:info` | 修改租户名称、备注等基础资料 |
| PUT | `/api/platform/tenants/:id/enabled` | `platform:tenant:update` | 启用/停用整个租户（停用后该租户成员无法以该租户身份访问） |
| PUT | `/api/platform/tenants/:id/slug` | `platform:tenant:slug` | 修改租户子域名前缀 `slug` |
| PUT | `/api/platform/tenants/:id/subscription` | `platform:tenant:subscription` | 调整租户套餐订阅（套餐、试用/到期时间、状态等），写订阅快照 |
| POST | `/api/platform/tenants/:id/impersonate` | `platform:tenant:manage` | 以指定租户成员身份代入登录（写 `sys_tenant_impersonation` 审计记录，有 `expires_at`） |
| POST | `/api/platform/impersonations/:id/revoke` | `platform:tenant:revoke-impersonation` | 提前结束一次代入会话 |
| GET | `/api/platform/tenants/:id/domains` | `platform:tenant:domains` | 租户自定义域名列表 |
| POST | `/api/platform/tenants/:id/domains` | `platform:tenant:add-domain` | 添加自定义域名 |
| POST | `/api/platform/tenants/:id/domains/:domainId/verify` | `platform:tenant:verify-domain` | 验证域名归属/DNS 解析并写入 `verified_at` |
| DELETE | `/api/platform/tenants/:id/domains/:domainId` | `platform:tenant:remove-domain` | 删除自定义域名 |

### 7.2 套餐管理（MenuCode `platform_plans`）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/platform/plans` | `platform:plan:query` | 套餐列表（支持 `keyword` 搜索，带菜单边界与权益摘要） |
| POST | `/api/platform/plans` | `platform:plan:create` | 新建套餐（编码、名称、菜单集合、权益键值） |
| PUT | `/api/platform/plans/:id` | `platform:plan:update` | 修改套餐并递增 `version`、生成 `sys_plan_version` 快照 |
| PUT | `/api/platform/plans/:id/enabled` | `platform:plan:status` | 启用/停用套餐（停用通常不影响已订阅租户的存量快照，但不再供新订阅选择） |
| GET | `/api/platform/plans/:id/versions` | `platform:plan:query` | 查询套餐历史版本快照列表 |

租户套餐如何约束角色可授菜单，见 [租户与套餐运营](/features/tenant-plan)。
