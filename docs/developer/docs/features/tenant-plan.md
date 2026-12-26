# 租户与套餐运营

平台超管在「平台管理」下完成 SaaS 运营闭环：维护套餐（Plan）→ 创建租户（Tenant）并绑定订阅套餐 → 分配域名/子域名入口 → 必要时模拟登录租户视角排查问题。

本章所有页面与接口都属于 `Platform: true` 平台控制台，普通租户管理员无法访问。

## 1. 套餐管理

- **菜单**：平台管理 → 套餐管理（code：`platform_plans`，`route_path = /platform/plans`，组件 `/platform/plans/index`）
- **核心表**：`sys_plan`、`sys_plan_menu`、`sys_plan_entitlement`、`sys_plan_version`

### 1.1 套餐的核心能力

| 能力 | 实现方式 |
| --- | --- |
| 菜单边界 | 通过 `sys_plan_menu` 勾选该套餐包含的菜单/按钮节点；`platform` 子树被强制禁止加入套餐 |
| 配额权益 | 通过 `sys_plan_entitlement` 配置资源配额，核心使用键为 `quota.seats`（席位数）与 `storage_bytes`（存储空间字节数） |
| 版本与快照 | 套餐修改会递增版本并落一条 `sys_plan_version` 快照记录；租户订阅表 `sys_tenant_subscription` 记录 `plan_version_id` 与 `plan_snapshot` JSON 快照 |
| 启停 | `is_default` / `enabled` 控制可用性；系统启动种子自带 `free` 套餐（`id = 1, code = 'free'`，默认 `quota.seats = 100`） |

:::tip 为什么订阅要存 `plan_snapshot`
租户开通或变更订阅时会把当时的套餐权益快照存入 `sys_tenant_subscription.plan_snapshot`。这样后续平台调整套餐模板时，不会无声无息地改变存量租户已购权益的语义；查看历史套餐定义可直接查 `GET /api/platform/plans/:id/versions`（复用 `platform:plan:query` 权限码，不新增按钮）。
:::

### 1.2 接口清单

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 套餐列表 | GET | `/api/platform/plans` | `platform:plan:query` |
| 新增套餐 | POST | `/api/platform/plans` | `platform:plan:create` |
| 修改套餐 | PUT | `/api/platform/plans/:id` | `platform:plan:update` |
| 启停套餐 | PUT | `/api/platform/plans/:id/enabled` | `platform:plan:status` |
| 套餐历史版本 | GET | `/api/platform/plans/:id/versions` | `platform:plan:query`（复用） |

## 2. 租户管理

- **菜单**：平台管理 → 租户管理（code：`platform_tenants`，`route_path = /platform/tenants`，组件 `/platform/tenants/index`）
- **核心表**：`sys_tenant`、`sys_tenant_subscription`、`sys_tenant_domain`、`sys_tenant_impersonation`

### 2.1 创建与运营规则

新建租户请求（`createPlatformTenantRequest`）的必填字段包括：

| 字段 | 说明 |
| --- | --- |
| `code` | 租户业务编码 |
| `name` | 租户名称 |
| `planId` | 订阅套餐 ID |
| `expiresAt` | 订阅到期时间 |
| `adminEmail` | 初始管理员邮箱（用于邀请初始管理员或绑定初始管理员账号） |

运营操作说明：

- **启停租户**：`enabled` 关闭后该租户成员无法以该租户上下文正常开展业务。
- **订阅变更**：更换套餐或调整到期时间会更新 `sys_tenant_subscription` 及快照，菜单边界随之变化。
- **租户基础资料**：超管可改名称与备注（`PUT /api/platform/tenants/:id`）；`code` 和 `slug` 有独立端点保护，其中 `slug` 用于子域名入口。
- **初始管理员邀请**：创建租户后通过邮件邀请初始管理员，邮件功能依赖已配置的默认 SMTP 网关。

### 2.2 域名与子域名（`slug`）

租户有三种被访问的方式（由 `HostTenant` 中间件在请求最前端解析）：

1. 主域名 + 路径/登录后选择工作区（默认方式）。
2. 平台分配的 `slug` 子域名：`PUT /api/platform/tenants/:id/slug` 设置（受 `TenantHost` 配置控制）。
3. 自定义域名：绑定到 `sys_tenant_domain`，支持列表查询、添加、验证所有权（`verify`）、移除。

公开接口 `GET /api/auth/tenant-context` 允许未登录的登录页读取当前 Host 对应的租户上下文（租户名称、Logo 等展示信息）。若浏览器当前会话所属租户与 Host 解析出的租户不一致且规则不允许，会返回 HTTP `409` + 业务码 `40920`（`TenantHostMismatch`），前端据此协调切换租户或提示。详见 [多租户与 SaaS 架构](/architecture/multi-tenant)。

### 2.3 模拟登录（Impersonation）与即时撤销

超管需要以某租户管理员视角排障时，调用 `POST /api/platform/tenants/:id/impersonate`：

- 签发带 `imp`（ImpersonationID）声明的 JWT Access Token，并在数据库 `sys_tenant_impersonation` 中记录这次模拟登录。
- **每次请求都回查 `sys_tenant_impersonation` 是否仍有效**：超管调用 `POST /api/platform/impersonations/:id/revoke` 撤销后，模拟会话**立刻失效**，无需等 token 过期。
- 审计日志对模拟登录和撤销分别记录动作 `impersonate` 与 `revoke_impersonation`。

### 2.4 接口汇总

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 租户列表 | GET | `/api/platform/tenants` | `platform:tenant:query` |
| 创建租户 | POST | `/api/platform/tenants` | `platform:tenant:create` |
| 修改名称/备注 | PUT | `/api/platform/tenants/:id` | `platform:tenant:info` |
| 启停租户 | PUT | `/api/platform/tenants/:id/enabled` | `platform:tenant:update` |
| 调整订阅 | PUT | `/api/platform/tenants/:id/subscription` | `platform:tenant:subscription` |
| 设置 slug | PUT | `/api/platform/tenants/:id/slug` | `platform:tenant:slug` |
| 域名列表 | GET | `/api/platform/tenants/:id/domains` | `platform:tenant:domains` |
| 添加域名 | POST | `/api/platform/tenants/:id/domains` | `platform:tenant:add-domain` |
| 验证域名 | POST | `/api/platform/tenants/:id/domains/:domainId/verify` | `platform:tenant:verify-domain` |
| 删除域名 | DELETE | `/api/platform/tenants/:id/domains/:domainId` | `platform:tenant:remove-domain` |
| 模拟登录 | POST | `/api/platform/tenants/:id/impersonate` | `platform:tenant:manage` |
| 撤销模拟登录 | POST | `/api/platform/impersonations/:id/revoke` | `platform:tenant:revoke-impersonation` |

## 3. 与套餐/配额相关的错误码

| HTTP | 业务码 | 场景 |
| --- | --- | --- |
| 403 | `40320` | `TenantForbidden`：当前会话无权访问目标租户；前端会尝试刷新令牌/切换租户 |
| 409 | `40920` | `TenantHostMismatch`：访问 Host 与会话租户冲突 |
| 409 | `40900` | `quota_exceeded`：席位或存储配额耗尽（注意与其它通用冲突码数值同用 40900，需结合 message 区分） |
