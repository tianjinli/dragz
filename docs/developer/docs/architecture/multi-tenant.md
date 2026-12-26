# 多租户与 SaaS 架构

dragz 的多租户采用 **共享数据库 + 共享数据表 + `tenant_id` 行级隔离** 模式。与很多只在应用层拼接 `tenant_id` 的后台不同，dragz 把最后一道防线下沉到 **PostgreSQL 行级安全（Row Level Security, RLS）**。

![多租户 RLS 隔离](/diagrams/tenant-rls.svg)

## 1. 为什么是数据库 RLS 而不是只写 WHERE

应用层 `WHERE tenant_id = ?` 有一个经典风险：只要开发者在某条新 SQL、某个关联子查询或某次重构里漏写一次条件，就会发生跨租户数据泄露。

RLS 把这种风险变成了数据库内核层的确定性行为：

1. 每张租户业务表执行：

```sql
ALTER TABLE <table> ENABLE ROW LEVEL SECURITY;
ALTER TABLE <table> FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON <table>
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
```

2. **`FORCE` 关键字至关重要**：它让**表的所有者（Owner）也受 RLS 约束**。没有 `FORCE` 时，`dragz_migrate` 作为表 Owner 即使不 `BYPASSRLS` 也能绕过策略。
3. 应用运行时使用的角色 `dragz_app` 是 `NOSUPERUSER NOBYPASSRLS`——PostgreSQL 的超级用户天生绕过 RLS，所以生产启动时专门检查 `DataSource` 连接角色不能是 superuser 或 `BYPASSRLS`。
4. 会话变量通过 `set_config('app.tenant_id', ..., true)` 在**事务局部**设置（`SET LOCAL` 语义），事务提交后自动失效，杜绝连接池串号。

## 2. RLS 依赖的数据库函数与触发器

定义在 `migrations/001_system_init.sql`：

### `app_current_tenant_id()`

读取 `current_setting('app.tenant_id', true)`。为空串或 NULL 时返回 `NULL`；否则转成 `BIGINT`。RLS 策略中 `tenant_id = NULL` 的结果为 `UNKNOWN`（即不匹配），所以在未设置租户的事务里，非 bypass 查询**查不到任何租户行**。

### `app_rls_bypass()`

读取 `current_setting('app.rls_bypass', true)`，仅当值为 `'on'`、`'true'`、`'1'`（忽略大小写）时返回 `true`。

:::warning `app.rls_bypass` 不等于角色 BYPASSRLS
`app.rls_bypass` 是 SQL 策略里的一个自定义条件分支，由应用在开启事务时根据 context（`ctxkey.RLSBypassFrom(ctx)`）写入。只有受信任的服务端代码（平台仓储、后台任务）才应设置它。应用角色本身依然没有数据库级的 `BYPASSRLS` 权限，但策略允许 `app_rls_bypass() = true` 时通过，因此**设置这个 context 的代码必须受到严格审查**。
:::

### `app_fill_tenant_id()`（BEFORE INSERT 触发器）

业务代码 INSERT 租户表时通常**不需要手动传 `tenant_id`**：

- 若 `NEW.tenant_id IS NULL OR NEW.tenant_id = 0`：从 `app_current_tenant_id()` 取当前会话租户填入 `NEW.tenant_id`；
- 如果会话里也没有有效租户，抛出异常 `app.tenant_id is not set; refusing to guess a tenant for <table>`（SQLSTATE `23502`，对应 not-null violation），**拒绝猜一个默认租户**（代码注释指出早期默认 tenant=1 的做法已废弃）；
- 若显式传了非零 `tenant_id`，触发器保留该值，由 RLS 的 `WITH CHECK` 策略去拦截「写入不属于当前会话租户的 `tenant_id`」。

此外基线 SQL 中还有如 `app_guard_deleted_user_membership`（禁止把成员关系挂到已软删的全局账号上）、部门父级必须同租户的触发器校验，以及 `app_touch_updated_at` 自动刷新 `updated_at` 的触发器。

## 3. 三条数据库身份（Connection Identity）

`app.Context` 同时持有三个 `*store.DB`：

| Context 字段 | 数据库角色（默认命名） | 角色属性 | 用途 | 谁能用 |
| --- | --- | --- | --- | --- |
| `ctx.DB` | `dragz_app` | `LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE` | 所有 HTTP 业务请求、受保护接口的事务执行 | 所有业务 Handler 与仓储默认句柄 |
| `ctx.SchemaDB` | `dragz_migrate` | `NOBYPASSRLS` + public schema 与表的所有权（DDL 权限） | 核心/插件迁移、DDL 修复、初始种子、空库引导管理员 | 仅启动装配层与迁移代码，HTTP Handler 禁止直接用 |
| `ctx.PlatformDB` | `dragz_platform` | `NOSUPERUSER BYPASSRLS` | 平台超管控制台跨租户读写、登录前查询用户属于哪些租户、跨租户后台 relay | 平台仓储与后台服务 |

配置 DSN 对应关系：

- `Database.DataSource` → `ctx.DB`（也可作为另外两者的回退默认值，仅限本地开发简化）；
- `Database.MigrateDataSource` → `ctx.SchemaDB`；
- `Database.PlatformDataSource` → `ctx.PlatformDB`。

### `deploy/postgres-init.sql` 做了什么

为了让自定义镜像（`Dockerfile.postgres`）建出的库天然具备三角色：

1. 用 `DO $$ ... $$` 幂等创建缺失的三个角色（若已存在则不覆盖密码，方便改密持久化）；
2. 用 `ALTER ROLE` **强制重新断言角色属性**（比如防止有人手动给 `dragz_app` 加了 `BYPASSRLS` 留后门）；
3. 把 public schema 下所有表、视图、物化视图的所有权移交给 `dragz_migrate`，函数所有权也一并转移；
   - 刻意**不使用 `REASSIGN OWNED`**：因为如果集群初始化超级用户不是 `postgres`，`REASSIGN OWNED` 会尝试搬移它拥有的 `pg_catalog` 系统对象而报错，所以只针对 `pg_class` / `pg_proc` 中 `public` 命名空间的对象操作；
4. 把序列随表转移后，授予 `dragz_app` 和 `dragz_platform` 所有表的 `SELECT, INSERT, UPDATE, DELETE` 与序列的 `USAGE, SELECT`；
5. 设置 `ALTER DEFAULT PRIVILEGES FOR ROLE dragz_migrate`：保证以后由 `dragz_migrate` 新建的表和序列**自动**授权给两个运行角色，无需每张新表再手动 GRANT。

## 4. Host → 租户解析与租户上下文一致性

### 解析规则（`TenantHost` 中间件 + `internal/httpapi/tenant_host.go`）

一个 HTTP 请求的 `Host` 如何决定当前租户：

1. 如果 Host 是 `localhost`、`127.0.0.1`、配置里的 `TenantHost.PlatformHosts`、或任何**纯 IP 地址**：属于「平台 Host」，不强制绑定租户（用户登录后可切换自己所属的多个租户）。
2. 如果配置了 `TenantHost.BaseDomain`（例如 `localhost` 或 `example.com`），形如 `acme.example.com` 的子域名中的 `acme` 会被当作 `sys_tenant.slug` 去匹配启用且未删除的租户。
3. 已验证的自定义域名（`sys_tenant_domain` 表中 `verified_at` 非空的精确 host）也可以解析到对应租户。
4. 解析结果放在 context 的 `HostTenantID` 中。登录页可以通过公开接口 `GET /api/auth/tenant-context` 获取当前 Host 对应的租户名称与外观，实现「租户专属登录页」。

### Host 与 Token 一致性守卫

如果请求既带了租户域名（`HostTenantID != 0`）又带了某租户的 Access Token（`tenantID != 0`），而两者不相等，`Tenant` 中间件直接返回：

- HTTP 409，业务码 **`40920`**（`CodeTenantHostMismatch`）。

这样防止用户在 `acme.example.com` 域名下拿着 `beta` 租户签发的 Token 调用接口造成上下文错乱。

## 5. 全局账号与租户成员分离

| 概念 | 表 | 说明 |
| --- | --- | --- |
| 全局账号 | `sys_user` | 一个人只需要一个登录账号（username 全局唯一）、一套密码和全局个人资料，可以加入多个租户 |
| 租户成员关系 | `sys_tenant_member` | 同一个 `user_id` 在不同 `tenant_id` 下可以有不同部门、不同角色集合、`is_tenant_admin` 标记和启停状态；`last_used_at` 记录最近进入的租户 |
| 租户管理员 | `sys_tenant_member.is_tenant_admin`（配合租户管理员角色初始化） | 负责租户内的成员、角色、设置；但不能进入平台管理控制台（平台接口要求 `IsSuperAdmin`） |

用户登录后如果只有一个可用成员关系，通常自动进入该租户；如果有多个可切换的工作区，前端提供租户切换入口调用 `/api/auth/switch-tenant`。如果没有任何成员关系，会跳到 `/auth/no-workspace` 提示页。

## 6. 套餐、订阅、配额与计量

### 套餐与版本快照（防「秋后算账」）

- `sys_plan` 保存套餐当前目录（名称、排序、`version` 版本号、启停状态）；
- 每次修改套餐权益或菜单边界，`version` 递增，并把当时的权益与菜单集合写入 `sys_plan_version.snapshot`（JSONB 快照）；
- 租户购买/分配套餐时写入 `sys_tenant_subscription`：记录 `plan_id`、`plan_version_id`、`plan_snapshot`（完整快照 JSON）、订阅状态（`trial` / `active` / `overdue` / `cancelled`）、`started_at`、`ended_at`、`trial_ends_at`、`grace_ends_at`；
- **权益与配额读取时读的是订阅上的 `plan_snapshot` / `plan_version_id`，而不是套餐当前实时配置**。这样运营后来修改或涨价某个套餐，已经售出的存量租户不会被动改变已购权益。版本历史可通过 `/api/platform/plans/:id/versions` 查询。

### 套餐菜单边界

`sys_plan_menu` 记录套餐允许的菜单 ID 集合：

- 角色编辑页的授权树、租户可见菜单在 SQL 层受套餐范围裁剪；
- `internal/store/sql/plan_menu_bound.sql` 专门处理这一约束；
- 编码为 `platform` 的目录子树**禁止加入套餐**（校验器拒绝），确保租户套餐里不会混入平台超管专属页面。

### 配额与计量

| 表 | 字段 | 作用 |
| --- | --- | --- |
| `sys_tenant_quota` | `quota_key`、`limit_value`、`used_value` | 实时资源配额：如 `seats`（成员席位数）、`storage_bytes`（存储字节数）。`limit_value` 为 0 通常表示未启用该限制或无限（由具体仓储逻辑判断） |
| `sys_usage_counter` | `quota_key`、`period_key`、`used_value` | 周期性用量计数（按周期键累计，适合 API 调用次数等按周期统计的指标） |
| `sys_plan_entitlement` | `entitlement_key`、`entitlement_value` | 套餐权益键值对：如 `quota.seats = 100` 或 `quota.storage_bytes = ...` |

实际执行点：

- **席位配额**：邀请成员或接受邀请时校验/占用 `seats` 配额，成员移除后释放；种子免费套餐默认 `quota.seats = 100`。
- **存储配额**：上传文件（表单上传或 URL 拉取上传）在写入对象存储前先调用 `ConsumeQuotaIfConfigured` 预占字节数；超限返回 HTTP 409 与 `errors.quota_exceeded`（码值 `40900`）。上传中途失败会 `ReleaseQuota` 归还预占量；文件记录用 `quota_consumed` 布尔列标记本次文件是否真的扣过配额，避免删除未扣费的历史文件时多退配额。
- 配额在事务内原子 `UPDATE ... WHERE` 扣减，配合 RLS 或显式 `tenant_id` 防止超卖。

## 7. 租户生命周期入口汇总

| 能力 | 入口 / 实现 | 当前默认状态 |
| --- | --- | --- |
| 超管后台建租户 | `POST /api/platform/tenants`：必须传 `code`、`name`、`planId`（必填，禁止随机挑套餐）、`expiresAt`（必填到期时间）、`adminEmail`（必填，用于向指定邮箱发送初始管理员邀请，防止账号被他人冒领） | 已开放给超管 |
| 自助注册开通 | `POST /api/auth/register`：在单个事务里创建租户、根部门、管理员角色、初始订阅与配额 | **硬编码关闭**（`lifecycle.go` 的 `const openRegistration = false`），需改代码发版开启；限流每分钟 5 次 |
| 域名绑定与验证 | 平台租户详情里配置 `slug`、添加自定义域名、触发验证（`verify`） | 已开放给超管 |
| 停用租户 | 平台租户状态启停；停用后成员无法正常进入工作区 | 已开放给超管 |
| 租户设置覆盖 | 只允许覆盖 `sys_config.tenant_overridable = true` 的键，加上启用插件 `Meta.TenantSettings` 贡献的键；优先级：租户覆盖值 > 平台配置值 > 默认值 | 已开放 |

## 8. 如何验证 RLS 真的生效

项目提供了一键验收脚本和专用集成测试：

```bash
# 在 Linux / WSL2 下执行：启动一次性 PG 容器 + 三角色 + 全量迁移，用普通应用角色跑隔离测试
bash deploy/scripts/verify-rls.sh
# 或在 backend 目录执行 make verify-rls

# 若手动对已有测试库跑集成测试，需显式设置 DSN（否则相关测试自动跳过）
cd backend
DRAGZ_VERIFY_DSN='postgres://dragz_app:...?sslmode=disable' \
DRAGZ_VERIFY_PLATFORM_DSN='postgres://dragz_platform:...?sslmode=disable' \
  go test ./internal/store -run 'TenantRLS'
```

单元测试里如果以超级用户连接数据库，RLS 会被静默绕过，因此 CI 用 `postgres:16-alpine` service 配合三角色测试来覆盖安全隔离。
