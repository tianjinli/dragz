# 设计规范与总表清单

dragz 的数据库只支持 **PostgreSQL**（本地与 K3s 镜像统一使用 `postgres:16-alpine`）。整套 Schema 由两部分组成：

1. **核心基线迁移**：`backend/migrations/*.sql`（当前合并为 `001_system_init.sql`），由 `admin-api` 启动时的 `Bootstrap()` 按 `schema_migration` 台账增量执行。
2. **启动引导语句（Bootstrap Statements）**：`backend/internal/store/sql/plugin.sql` 中 `-- name:` 标记的命名 SQL，编译进二进制后**每次启动幂等重放**，负责建插件/租户/操作员表、补齐菜单、迁移历史权限表、修正序列值和检查外键。真正的列增删以这里的最终执行结果为准。

此外，每个非内置插件通过 `plugin.Migrator` 声明自己的迁移文件，记录在 `sys_plugin_migration` 中；`member` 插件的 4 张表就来自它自己的 `migrations/001_init.sql`。

## 1. 命名与字段规范

| 规范项 | 约定 | 示例 |
| --- | --- | --- |
| 表名 | `sys_` 前缀为核心系统表；插件业务表使用 `<plugin>_` 前缀 | `sys_user`、`sys_config`、`member_ledger` |
| 主键 | 业务表统一 `id BIGSERIAL PRIMARY KEY`；纯关联表常用联合主键；插件台账用复合主键 | `sys_plugin` 主键 `plugin_id`；`sys_plugin_migration` 主键 `(plugin_id, version)` |
| 多租户字段 | 租户隔离表必须有 `tenant_id BIGINT NOT NULL`；全局表**不要**加 `tenant_id` | `sys_user`、`sys_menu`、`sys_config` 无 `tenant_id` |
| 软删除 | 业务主表使用 `deleted_at TIMESTAMPTZ NULL`，查询必须带 `deleted_at IS NULL` | `sys_role`、`sys_file`、`member_level` |
| 审计列 | 通用四列 `created_at`、`created_by`、`updated_at`、`updated_by`；关联表可只有 `created_at`/`created_by` | 关联表 `sys_role_menu` 只有 `tenant_id, role_id, menu_id`（及 `created_at`） |
| 布尔命名 | `is_xxx` 或形容词（`enabled`、`visible`、`managed`、`is_default`、`is_secret`） | `is_super_admin`、`is_system` |
| 密文字段 | 加密存储的凭据统一以 `_encrypted` 结尾，格式为 `enc:v1:...` | `client_secret_encrypted`、`password_encrypted` |
| 唯一约束与软删除 | 软删除表不能用裸列唯一约束（否则删后无法重建同 code），应使用带 `WHERE deleted_at IS NULL` 的部分唯一索引 | `member_level` 的 `(tenant_id, code)` 部分唯一索引 |

:::caution `schema/tables.sql` 是 sqlc 快照，不是运行时唯一事实
仓库根目录的 `sqlc.yaml` 把 `backend/schema` 作为 sqlc 生成用的 schema 目录。它包含 `sys_menu.scope` 等历史列，而运行期 `Bootstrap()` 的 `NewPluginRepositoryAlterSysMenu14` 会执行 `ALTER TABLE sys_menu DROP COLUMN IF EXISTS scope`。因此**运行时真实列结构 = `001_system_init.sql` + `plugin.sql` 最终执行结果 + 已启用插件迁移**。
:::

## 2. 多租户与行级安全（RLS）规范

核心规则：

- 开启了 RLS 的表同时执行 `ALTER TABLE ... FORCE ROW LEVEL SECURITY`，**表所有者（`dragz_migrate`）也不能天然绕过策略**。
- 策略统一形如 `USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())`，写入侧 `WITH CHECK` 相同。
- 业务连接池使用 `dragz_app`（`NOSUPERUSER NOBYPASSRLS`）。每次请求或事务从连接池取连接时设置 `app.current_tenant_id`（或走 `app_rls_bypass`），事务结束归还连接时清理会话变量。
- `DataSource` 若配置了超级用户或带 `BYPASSRLS` 的角色，`internal/app/context.go` 在启动阶段**直接报错拒绝启动**，防止 RLS 形同虚设。若平台角色未开启 BYPASSRLS 或引导连接有绕过，启动日志会打印 `WARNING: database role ...` 提醒。

### 三种数据库身份

由 `deploy/postgres-init.sql` 创建并授权（`999_roles.sql` 在空数据目录首次初始化时最后执行）：

| 角色 | 属性 | 用途 | 对应 YAML 字段 |
| --- | --- | --- | --- |
| `dragz_app` | `NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE` | 业务请求与队列消费，所有查询受 RLS 约束 | `Database.DataSource` |
| `dragz_migrate` | `NOSUPERUSER NOBYPASSRLS`（拥有 public 表/视图/函数所有权） | `Bootstrap()` 核心迁移、`plugin.sql` 引导语句、插件迁移、种子修复 | `Database.MigrateDataSource`（留空回退 `DataSource`） |
| `dragz_platform` | `BYPASSRLS` | 平台超管控制台跨租户读、登录前按租户 slug 查成员、跨租户后台任务 | `Database.PlatformDataSource` |

`postgres-init.sql` 是幂等脚本，可对已有库手动执行 `psql "$DSN" -f deploy/postgres-init.sql` 修复角色与授权；生产环境必须随后执行 `ALTER ROLE ... WITH PASSWORD` 改掉脚本里的开发默认密码（`dragz_app`/`dragz_migrate`/`dragz_platform`）。

### 强制外键自检

`Bootstrap()` 每次启动会调用 `assertSchemaConstraints`，要求以下 11 个跨租户/引用完整性外键**必须存在**，缺失即启动失败（防止历史基线化重建库时漏掉外键）：

`fk_user_role_role_tenant`、`fk_user_position_position_tenant`、`fk_role_department_department_tenant`、`fk_dict_item_type`、`fk_file_reference_file_tenant`、`fk_notice_read_notice_tenant`、`fk_job_log_job`、`fk_subscription_tenant`、`fk_subscription_plan`、`fk_plan_menu_plan`、`fk_plan_menu_menu`。

## 3. 全量表清单（57 张运行时表）

当前运行时共 **57 张表**：52 张 `sys_*` 表、1 张 `schema_migration` 台账、4 张 `member_*` 插件表（其中 `member_user` 为全局会员账号表，另外 3 张带 `tenant_id`）。

### 3.1 组织、账号与权限（13 张）

| 表名 | 说明 | 租户字段 / RLS |
| --- | --- | --- |
| `sys_user` | 全局登录账号（跨租户共享同一自然人账号），`username` 全局唯一 | 无 `tenant_id` |
| `sys_department` | 部门树，`ancestors` 存祖级路径，`code` 部门编码 | `tenant_id` |
| `sys_position` | 岗位，`code` + `name` | `tenant_id` |
| `sys_user_position` | 用户-岗位关联，外键含租户复合约束 | `tenant_id` |
| `sys_user_role` | 用户-角色关联，外键含租户复合约束 | `tenant_id` |
| `sys_role` | 角色，`data_scope` 数据范围（`SMALLINT`），`is_system` 内置保护 | `tenant_id` |
| `sys_role_department` | 自定义数据范围时的角色-部门集合 | `tenant_id` |
| `sys_menu` | 菜单/目录/按钮统一表（`type` 区分），含 `plugin_id`、`method`、`path`、`managed` | 无 `tenant_id` |
| `sys_role_menu` | 角色-菜单授权 | `tenant_id` |
| `sys_platform_operator` | 平台操作员白名单（`user_id` 主键），从 `is_super_admin` 等迁移而来 | 无 `tenant_id` |
| `sys_tenant` | 租户主体（`code`、`slug` 子域名前缀），自身也启用 RLS | 以自身 `id` 隔离 |
| `sys_tenant_member` | 用户在某个租户的成员身份、部门、`is_tenant_admin`、`enabled` | `tenant_id` |
| `sys_tenant_invite` | 租户邀请（邮箱、`role_ids BIGINT[]`、`position_ids BIGINT[]`、token 哈希、状态） | `tenant_id` |

### 3.2 字典、配置与集成（18 张）

| 表名 | 说明 | 范围 |
| --- | --- | --- |
| `sys_dict_type` | 字典类型（`code` 唯一、`display_type` 展示组件类型、`is_system`） | 全局 |
| `sys_dict_item` | 字典项（`dict_type_id`、`label`、`value`、`color`、`sort`、`is_default`） | 全局 |
| `sys_config` | 平台参数配置（`config_group` + `config_key`、`value_type`、`is_secret`、`tenant_overridable`、`effect_mode`） | 全局定义 |
| `sys_tenant_config` | 租户对 `tenant_overridable` 参数的覆盖值（`tenant_id` + `config_group` + `config_key`） | 租户级 |
| `sys_tenant_domain` | 租户自定义域名与 `verified_at`、`is_primary` | 租户级 |
| `sys_storage_config` | 对象存储/本地存储配置，AK/SK 加密（`*_encrypted`） | 平台配置 |
| `sys_file` | 文件元数据、对象键、`status`（正常/回收站/清理失败等）、`recycle_at`、`purge_after`、`quota_consumed` | 租户级 |
| `sys_file_reference` | 文件被业务字段引用的关系（防误删判定） | 租户级 |
| `sys_mail_config` | SMTP 配置，`password_encrypted` 加密，`is_default`/`enabled` | 平台配置 |
| `sys_mail_template` / `sys_mail_template_content` | 邮件模板主表与多语言内容（`subject`/`content`/`text_content`） | 平台配置 |
| `sys_mail_log` | 邮件发送记录（收件人、标题、正文、状态、错误、模板 code/lang） | 租户级（含 RLS） |
| `sys_sms_config` | 短信渠道配置，AK/SK 加密，签名与模板 ID | 平台配置 |
| `sys_sms_template` / `sys_sms_template_content` | 短信模板与多语言文案，支持映射服务商 `provider_template_id` | 平台配置 |
| `sys_social_provider` | 社交登录/OAuth 提供方配置（端点、`client_secret_encrypted`、`user_type`） | 平台配置 |
| `sys_social_user` | 社交外部身份与本地 `sys_user.id` 绑定关系（含 `union_id`、`profile_json`） | 无 `tenant_id` |

### 3.3 消息、审计、任务与插件（11 张）

| 表名 | 说明 | 归属模块 |
| --- | --- | --- |
| `sys_notice` | 通知公告与定向消息（`notice_type` 为 `announcement`/`notification`，`target_type`、`target_ids`） | notice 插件使用，核心建表 |
| `sys_notice_read` | 公告已读回执（复合主键/唯一关系 + `read_at`） | notice 插件使用 |
| `sys_notification` | 站内信通知中心消息（`channel`、`biz_type`、`read_at`） | 消息中心 |
| `sys_login_log` | 登录日志（方式、成败、IP 属地、设备、可疑标记） | 审计 |
| `sys_operation_log` | 操作日志（模块/动作/权限码/前后 JSON/耗时/请求 ID） | 审计 |
| `sys_audit_catalog` | 审计目录（`kind` ∈ `module`/`action`，`code`，`label_zh`/`label_en`，复合主键） | 审计契约 |
| `sys_social_bind_log` | 社交绑定/解绑/登录事件审计 | 审计 |
| `sys_config_log` | 配置变更前后快照日志 | 审计 |
| `sys_page_view` | 工作台页面浏览埋点（PV/UV） | 仪表盘 |
| `sys_scheduled_job` / `sys_scheduled_job_log` | 定时任务定义与执行日志 | 定时任务 |
| `sys_plugin` / `sys_plugin_migration` | 插件启停/版本/最近错误状态与插件迁移台账 | 插件内核 |
| `schema_migration` | 核心 SQL 迁移台账（`version` 主键、`checksum CHAR(64)`） | 核心迁移 |

### 3.4 套餐、订阅与额度（8 张）

`sys_plan`（套餐，带 `version`）、`sys_plan_version`（版本快照 `snapshot JSONB`）、`sys_plan_entitlement`（权益键值）、`sys_plan_menu`（套餐可见菜单边界）、`sys_tenant_subscription`（订阅状态、试用/宽限期、`plan_snapshot`）、`sys_usage_counter`（按周期 `period_key` 计数）、`sys_tenant_quota`（额度上限与已用量）、`sys_tenant_impersonation`（超管代入租户会话审计）。

### 3.5 会员插件表（4 张，`member`）

| 表名 | 说明 | 租户字段 |
| --- | --- | --- |
| `member_user` | 会员账号（昵称、手机、邮箱、性别、生日、启停、注册时间） | 无（全局账号） |
| `member_level` | 会员等级（`min_growth`、积分倍率 `points_rate`、折扣 `discount_rate`、权益 JSONB、默认等级） | `tenant_id` + RLS |
| `member_tenant_member` | 会员在某租户的成长值、积分、来源渠道与等级 | `tenant_id` + RLS |
| `member_ledger` | 积分/成长值变动流水（变动量、变动后余额、等级快照） | `tenant_id` + RLS |

详细字段字典见 [权限与租户表结构](/database/tables-core) 与 [基础设施与插件表结构](/database/tables-infra)；核心与插件迁移机制见 [数据库迁移机制](/database/migration)。
