# 权限与租户表结构

本篇列出账号、RBAC、菜单、部门岗位、租户成员、套餐订阅相关表的**运行时最终列结构**（已按 `plugin.sql` 启动引导的最终增删结果校正）。

通用时间戳列除特别说明外均为 `TIMESTAMPTZ`，`created_at` 默认 `NOW()`；软删除字段 `deleted_at` 可空，业务查询必须过滤 `deleted_at IS NULL`。

## 1. 用户与组织

### `sys_user`（26 列，全局表，无 `tenant_id`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL` | 主键 |
| `username` | `VARCHAR(64)` | 登录名，全局唯一（软删除表使用部分唯一索引） |
| `password_hash` | `VARCHAR(255)` | bcrypt 密码哈希 |
| `password_usable` | `BOOLEAN` | 是否拥有可用密码（纯社交绑定账号可为 false） |
| `nickname` | `VARCHAR(128)` | 昵称 |
| `email` / `mobile` | `VARCHAR(255)` / `VARCHAR(32)` | 邮箱与手机号 |
| `avatar_file_id` | `BIGINT` | 头像文件 ID（关联 `sys_file.id`） |
| `gender` | `SMALLINT` | 性别数值：`0` 保密/未知、`1` 男、`2` 女 |
| `birthday` | `DATE` | 生日 |
| `bio` | `VARCHAR(500)` | 个人简介 |
| `enabled` | `BOOLEAN` | 是否启用 |
| `is_super_admin` | `BOOLEAN` | 超级管理员标记（应用层全权限） |
| `must_change_password` | `BOOLEAN` | 下次登录强制改密 |
| `password_changed_at` | `TIMESTAMPTZ` | 上次改密时间 |
| `last_login_at` / `last_login_ip` | `TIMESTAMPTZ` / `VARCHAR(64)` | 最近登录时间与 IP |
| `failed_login_count` | `INT` | 连续登录失败次数 |
| `locked_until` | `TIMESTAMPTZ` | 账号锁定截止时间 |
| `token_version` | `BIGINT` | 令牌版本号，改密/踢出时递增使旧 JWT 失效 |
| `remark` | `VARCHAR(500)` | 备注 |
| `created_at` / `created_by` / `updated_at` / `updated_by` / `deleted_at` | — | 通用审计与软删除列 |

### `sys_department`（15 列）

`id`、`tenant_id`、`parent_id`、`ancestors VARCHAR(1000)`（逗号分隔祖先 ID 链，用于子树匹配）、`code VARCHAR(64)`、`name VARCHAR(128)`、`remark VARCHAR(500)`、`leader_user_id BIGINT`、`sort INT`、`enabled BOOLEAN`、`created_at`、`created_by`、`updated_at`、`updated_by`、`deleted_at`。启用 RLS。

### `sys_position`（12 列）

`id`、`tenant_id`、`code VARCHAR(64)`、`name VARCHAR(128)`、`sort INT`、`enabled BOOLEAN`、`remark VARCHAR(500)`、四个审计列、`deleted_at`。启用 RLS。

## 2. RBAC 与菜单

### `sys_role`（14 列）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` / `tenant_id` | `BIGSERIAL` / `BIGINT` | 主键与所属租户（角色是租户内对象） |
| `code` / `name` | `VARCHAR(64)` / `VARCHAR(128)` | 角色编码与名称 |
| `data_scope` | `SMALLINT` | 数据范围（全部、本部门及子部门、本部门、仅本人、自定义部门） |
| `sort` / `enabled` / `is_system` | `INT` / `BOOLEAN` / `BOOLEAN` | 排序、启停、内置保护（内置角色限制删除/改编码） |
| `remark` | `VARCHAR(500)` | 备注 |
| 审计列 + `deleted_at` | — | `created_at, created_by, updated_at, updated_by, deleted_at` |

### 关联表

| 表名 | 列 | 说明 |
| --- | --- | --- |
| `sys_user_role` | `tenant_id`, `user_id`, `role_id`, `created_at`, `created_by` | 用户角色关联；有复合租户外键 `fk_user_role_role_tenant` |
| `sys_user_position` | `tenant_id`, `user_id`, `position_id`, `created_at`, `created_by` | 用户岗位关联；`fk_user_position_position_tenant` |
| `sys_role_department` | `tenant_id`, `role_id`, `department_id` | `data_scope` 为自定义部门时的部门集合；`fk_role_department_department_tenant` |
| `sys_role_menu` | `tenant_id`, `role_id`, `menu_id` | 角色菜单授权（按钮权限也由 `type='button'` 的菜单行承载） |

### `sys_menu`（运行时最终列）

`plugin.sql` 在 `001_system_init.sql` 基础上增加了 `method`、`path`，并**删除了**历史列 `is_sensitive`、`external_url`、`affix_tab`、`keep_alive`、`permission`、`scope`。运行时最终列如下：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL` | 主键 |
| `parent_id` | `BIGINT` | 父菜单 ID，根节点为 `0` |
| `type` | `VARCHAR(16)` | 类型：`directory`（目录）、`page`（页面菜单）、`button`（按钮/接口权限点） |
| `name` | `VARCHAR(128)` | 显示名称 |
| `code` | `VARCHAR(128)` | 唯一编码（插件路由 `MenuCode` 关联此列；按钮权限码对应行 `code`） |
| `route_path` | `VARCHAR(255)` | 前端路由路径，可带 query（如 `/platform/config?tab=website`） |
| `component` | `VARCHAR(255)` | 前端组件标识（对应 `page-map.tsx` 的键，如 `/system/user/index`） |
| `redirect` | `VARCHAR(255)` | 目录重定向地址 |
| `icon` | `VARCHAR(128)` | 图标（如 `lucide:users`） |
| `sort` | `INT` | 排序值 |
| `enabled` | `BOOLEAN` | 是否启用（停用后不可访问且不参与授权） |
| `visible` | `BOOLEAN` | 是否在侧边栏显示（`FALSE` 时可通过直达 URL 或页内 Tab 访问） |
| `plugin_id` | `VARCHAR(16)` | 所属插件 ID（核心内置行多为 `'system'` 或空） |
| `method` / `path` | `VARCHAR(16)` / `VARCHAR(255)` | API 权限行使用的 HTTP 方法与接口路径（历史遗留/接口绑定字段） |
| `managed` | `BOOLEAN` | 是否由插件托管（插件卸载/菜单同步时可自动清理） |
| `created_at` / `created_by` / `updated_at` / `updated_by` / `deleted_at` | — | 审计与软删除列 |

`sys_menu` 本身**没有 `tenant_id`**：它定义全局菜单与按钮字典。某个租户能看到什么由「套餐菜单边界（`sys_plan_menu`）∩ 租户角色授权（`sys_role_menu`）」共同决定，且租户侧授予的菜单不能超过套餐边界。

## 3. 平台操作员与租户成员

### `sys_platform_operator`

平台操作员白名单（`plugin.sql` 的 `NewPluginRepositoryCreateSysPlatformOperator` 创建）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `user_id` | `BIGINT` | 主键，关联 `sys_user.id` |
| `granted_by` | `BIGINT` | 授权人用户 ID（默认 0） |
| `note` | `VARCHAR(255)` | 来源备注（如 `migrated from sys_user.is_super_admin`） |
| `created_at` | `TIMESTAMPTZ` | 授予时间 |

该表在引导时自动把 `sys_user.is_super_admin = true` 的存量账号以及旧的 `sys_tenant_member.is_platform_operator` 记录迁移进来，保证老库升级后平台控制台权限不丢。

### `sys_tenant`（11 列）

`id`、`code VARCHAR(64)`、`name VARCHAR(128)`、`slug VARCHAR(64)`（用于 `{slug}.BaseDomain` 子域名识别）、`enabled BOOLEAN`、`remark VARCHAR(500)`、`created_at`、`created_by`、`updated_at`、`updated_by`、`deleted_at`。

### `sys_tenant_member`（10 列）

| 字段 | 说明 |
| --- | --- |
| `tenant_id` / `user_id` | 联合标识一个租户内成员身份（同一 `user_id` 可加入多个租户） |
| `department_id` | 成员在该租户内的主部门（可空） |
| `is_tenant_admin` | 是否租户管理员（租户内最高权限，不等同平台超管） |
| `enabled` | 成员在该租户内是否启用（禁用只影响当前租户） |
| `last_used_at` | 最近一次切换到该租户的时间 |
| `created_at` / `created_by` / `updated_at` / `updated_by` | 审计列 |

### `sys_tenant_invite`（19 列）

| 字段 | 类型/说明 |
| --- | --- |
| `id` / `tenant_id` | 主键与目标租户 |
| `email` / `invited_user_id` | 受邀邮箱与关联用户 ID |
| `role_ids` / `position_ids` | `BIGINT[]` 数组，接受邀请时批量写入角色/岗位 |
| `department_id` | 目标部门 |
| `is_tenant_admin` | 邀请为租户管理员 |
| `token_hash` | 邀请令牌 SHA-256 哈希（明文 token 只在创建/重发邮件时出现） |
| `status` | 邀请状态（待处理、已接受、已撤销、已过期等） |
| `invited_by` / `accepted_by` / `expires_at` / `accepted_at` / `revoked_at` | 邀请人、接受人及关键时间点 |
| `created_at` / `created_by` / `updated_at` / `updated_by` | 审计列 |

邀请过期由后台任务/扫描逻辑把超期未处理记录置为过期；接受邀请时会在事务里写入 `sys_tenant_member`、`sys_user_role`、岗位关联并把状态推进为已接受。

## 4. 域名与代入审计

- **`sys_tenant_domain`（9 列）**：`id`、`tenant_id`、`host`、`verified_at`、`is_primary`、`created_at`、`created_by`、`updated_at`、`updated_by`。`Host` 解析只认 `verified_at IS NOT NULL` 的域名；`localhost`、纯 IP 与 `TenantHost.PlatformHosts` 中的域名始终按平台 Host 处理。
- **`sys_tenant_impersonation`（10 列）**：`id`、`tenant_id`、`actor_user_id`（发起代入的平台超管）、`target_user_id`（目标成员）、`reason`、`started_at`、`expires_at`、`ended_at`、`created_at`、`created_by`。平台超管代入租户时写入此表，撤销代入或到期后 `ended_at` 落值。

## 5. 套餐与订阅

| 表名 | 核心列 | 说明 |
| --- | --- | --- |
| `sys_plan` | `id, code, name, remark, enabled, sort, version` + 审计列 | 套餐定义，`version` 每次修改递增 |
| `sys_plan_version` | `id, plan_id, version, snapshot JSONB, created_by, created_at` | 套餐历史版本快照 |
| `sys_plan_entitlement` | `id, plan_id, entitlement_key, entitlement_value` + 审计列 | 功能/额度权益键值（如用户数上限、功能开关） |
| `sys_plan_menu` | `plan_id, menu_id, created_at, created_by` | 套餐可使用的菜单 ID 集合（控制租户菜单上限） |
| `sys_tenant_subscription` | `id, tenant_id, plan_id, status, started_at, ended_at, trial_ends_at, grace_ends_at, plan_version_id, plan_snapshot JSONB` + 审计列 | 租户订阅实例，冗余保存订阅时的 `plan_snapshot`，套餐后续修改不影响存量订阅解释 |
| `sys_tenant_quota` | `tenant_id, quota_key, limit_value, used_value, updated_at, updated_by` | 长期额度（如席位数 `seats`）；引导语句会把 `seats` 的 `used_value` 校正为实际成员数 |
| `sys_usage_counter` | `tenant_id, quota_key, period_key, used_value, updated_at, updated_by` | 按账期/自然周期计数（如月度短信量） |

## 6. 租户切换时的会话关联

登录后调用 `POST /api/auth/switch-tenant` 切换租户，会基于当前用户在 `sys_tenant_member` 中的有效成员身份重新签发带 `tenant_id` 的令牌；`sys_refresh_token` 里同时记录 `tenant_id` 与 `family_id`（令牌族），刷新令牌重放或注销时会按族撤销整串刷新令牌。

表结构相关的多租户隔离原理见 [多租户与 SaaS 架构](/architecture/multi-tenant)，RBAC 鉴权细节见 [RBAC 与数据权限](/architecture/rbac-datascope)。
