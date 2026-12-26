# 基础设施与插件表结构

本篇列出字典、参数配置、文件存储、邮件短信、社交登录、公告通知、日志审计、定时任务、插件内核以及 `member` 插件的表结构。

## 1. 字典与参数配置

### `sys_dict_type`（12 列）与 `sys_dict_item`（15 列）

| 表 | 字段 | 说明 |
| --- | --- | --- |
| `sys_dict_type` | `id`, `code VARCHAR(128)`, `name`, `display_type VARCHAR(32)`, `enabled`, `is_system`, `remark`, `created_at, created_by, updated_at, updated_by, deleted_at` | `code` 是业务引用键（如 `user_sex`）；`display_type` 告诉前端默认用 `select`、`segmented` 等哪种控件 |
| `sys_dict_item` | `id`, `dict_type_id`, `label`, `value`, `color`, `css_class`, `sort`, `enabled`, `is_default`, `remark` + 审计软删列 | 外键 `fk_dict_item_type` 指向类型；同一字典下 `value` 在有效数据中保持唯一（引导 SQL 会合并历史重复类型并清理重复值） |

字典类型和字典项都是**全局表**（无 `tenant_id`）。前端通过 `GET /api/system/dictionary-values/:code` 按类型 code 拉取下拉项。

### `sys_config`（18 列）与 `sys_tenant_config`（7 列）

`sys_config` 字段：

- `id`、`config_group VARCHAR(64)`、`config_key VARCHAR(128)`、`name`：分组与键；`:key` 接口参数实际按「分组.键」或存储键约定传递，修改时以后端 `config` Handler 解析为准。
- `value_type VARCHAR(32)`：值类型（字符串、数字、布尔、JSON 等），前端据此渲染输入框/开关。
- `config_value TEXT` / `default_value TEXT`：当前值与默认值。
- `is_secret BOOLEAN`：敏感配置，接口返回脱敏值，更新时空值/掩码表示不修改原密文。
- `is_readonly BOOLEAN`：只读配置（通常与系统初始化或部署绑定）。
- `tenant_overridable BOOLEAN`：是否允许租户在 `sys_tenant_config` 中覆盖。插件路由中声明 `TenantSetting` 的参数会按此规则开放。
- `owner_plugin VARCHAR(32)` / `plugin_meta JSONB`：配置归属插件与插件自定义元数据。
- `effect_mode VARCHAR(32)`：生效方式（即时生效或需重启/刷新生效提示）。
- `remark` + 四个审计列。无 `deleted_at`，删除走 DELETE 或引导 SQL 清理。

`sys_tenant_config`：`id, tenant_id, config_group, config_key, config_value TEXT, updated_at, updated_by`，启用 RLS，承载租户级覆盖值；`DELETE /api/system/tenant-configs/:key` 删除覆盖行即恢复平台默认值。

`sys_config_log`（9 列）记录每次配置变更：`id, tenant_id, config_type, config_key, operator_id, before_json JSONB, after_json JSONB, created_at, created_by`。

## 2. 存储与文件

### `sys_storage_config`（22 列）

`id`、`name`、`storage_type VARCHAR(32)`、`endpoint`、`bucket`、`region`、`access_key_encrypted TEXT`、`secret_key_encrypted TEXT`、`base_path`、`public_base_url`、`use_https`、`private_access`、`max_file_size BIGINT`、`allowed_extensions TEXT`（逗号分隔扩展名白名单）、`is_default`、`path_style BOOLEAN`（S3 路径风格 vs 虚拟主机风格）、`enabled` + 四个审计列与 `deleted_at`。

### `sys_file`（22 列）

| 字段 | 说明 |
| --- | --- |
| `id` / `tenant_id` | 主键与租户（启用 RLS） |
| `storage_id` | 上传时使用的存储配置 ID |
| `original_name` / `object_key` / `extension` / `mime_type` | 原始文件名、存储对象键、扩展名、MIME |
| `size` / `sha256 CHAR(64)` | 字节大小与内容摘要 |
| `access_type VARCHAR(16)` | 访问级别（公开/私有），公开文件允许经 `/api/system/files/:id/content` 读取 |
| `status VARCHAR(32)` | 生命周期状态（正常、回收站等） |
| `quota_consumed BOOLEAN` | 是否已计入租户存储额度（防止重复扣减） |
| `uploader_id` / `uploaded_at` | 上传人与上传时间 |
| `recycle_at` / `purge_after` / `purge_error` | 进入回收站时间、允许彻底清理时间与上次清理错误信息 |
| 审计列 + `deleted_at` | 软删除 |

### `sys_file_reference`（8 列）

`id, tenant_id, file_id, business_type VARCHAR(64), business_id VARCHAR(128), field_name VARCHAR(64), created_by, created_at`。当文件被富文本、公告或业务表单引用时写入引用行；删除文件前检查引用计数（`fk_file_reference_file_tenant` 复合外键保证引用与文件同租户），避免业务里的图片被误删。

## 3. 邮件与短信

| 表 | 关键列与说明 |
| --- | --- |
| `sys_mail_config`（16 列） | `smtp_host, smtp_port INT, encryption VARCHAR(16)`（如 `ssl`/`tls`/`none`）、`username, password_encrypted TEXT`、`sender_name, sender_email`、`is_default, enabled` + 审计软删列 |
| `sys_mail_template`（7 列） | `id, code VARCHAR(100), category VARCHAR(32), enabled` + `created_at, updated_at, updated_by` |
| `sys_mail_template_content`（8 列） | `id, template_id, lang VARCHAR(16), subject, content, text_content` + `updated_at, updated_by`（HTML 与纯文本双正文） |
| `sys_mail_log`（14 列） | `tenant_id, mail_config_id, mail_config_name, source VARCHAR(32), recipient, subject, content, status VARCHAR(16), error, sent_at, template_code, template_lang, created_at`（启用 RLS） |
| `sys_sms_config`（17 列） | `provider VARCHAR(32), access_key_encrypted, secret_key_encrypted, sign_name, template_id, app_id, region, endpoint, is_default, enabled` + 审计软删列 |
| `sys_sms_template`（8 列） / `sys_sms_template_content`（6 列） | 模板主表含 `provider_template_id VARCHAR(128)` 映射云厂商模板编号；内容表按 `lang` 存 `content` |

未配置可用邮件/短信渠道时，相关发送接口返回 HTTP 503、业务码 `50300`（`errors.mail_unconfigured` / `errors.sms_unconfigured`）。

## 4. 社交登录与绑定

### `sys_social_provider`（20 列）

`id, provider_type VARCHAR(32), name, remark, client_id, client_secret_encrypted, authorization_url, token_url, user_info_url, agent_id VARCHAR(64), callback_url, scopes VARCHAR(1000), enabled, sort, user_type VARCHAR(16)` + 审计软删列。

:::tip 单启用约束的历史变更
仓库用户当前未提交改动把 `002_social_provider_one_enabled.sql` 合并进了 `001_system_init.sql`。由于 `001` 已经在老库的 `schema_migration` 里记了 SHA-256 校验和，**修改 `001` 会导致老库启动报 checksum 不匹配**；同时每个 `provider_type` 只能有一个启用配置的约束在全新库与已升级库之间要靠新增编号迁移保证。详见 [数据库迁移机制](/database/migration)。
:::

### `sys_social_user`（12 列）与 `sys_social_bind_log`（18 列）

- `sys_social_user`：`id, user_id, provider_id, external_user_id, external_username, external_email, profile_json JSONB, bound_at, last_login_at, user_type, union_id, avatar_url`。它是全局绑定关系（`user_id` 指向全局 `sys_user`），没有 `tenant_id`。
- `sys_social_bind_log`：记录 `event`（登录/绑定/解绑等）、提供方快照（`provider_id/type/name`）、`user_id/username`、`external_user_id`、`success`、`failure_reason`、IP 属地与设备、`user_type`。

## 5. 公告、站内信与仪表盘

- **`sys_notice`（20 列）**：`title VARCHAR(255)`、`notice_type VARCHAR(32)`（`announcement` 公告 / `notification` 定向通知）、`priority`、`content TEXT`（富文本上限 1 MiB）、`target_type`（`all`/`user`/`department`/`role`）、`target_ids JSONB`、`status`（草稿/定时待发布/已发布/已撤回）、`is_pinned`、`publish_at`（定时发布时间）、`notified_at`（WebSocket 广播完成时间，防重复推送）、`published_by`、`revoked_at`、`revoked_by` + 审计软删列。
- **`sys_notice_read`（4 列）**：`tenant_id, notice_id, user_id, read_at`，复合唯一约束防重复已读。
- **`sys_notification`（11 列）**：`id, tenant_id, user_id, channel VARCHAR(32), title, content, biz_type, biz_id, read_at, created_at, created_by`（个人消息中心，按 `user_id` 过滤未读/已读）。
- **`sys_page_view`（7 列）**：`id, tenant_id, user_id, path, ip, user_agent, created_at`。前端页面进入时调用 `POST /api/analytics/page-view`（显式 `Audit: false`，不写操作日志）写入，工作台聚合 PV/UV。

## 6. 审计日志与审计目录

### `sys_audit_catalog`（5 列，复合主键）

```sql
PRIMARY KEY (kind, code)
```

- `kind VARCHAR(8)`：只能是 `'module'` 或 `'action'`（CHECK 约束）。
- `code VARCHAR(64)`：模块编码（如 `system.user`、`auth.session`）或动作编码（如 `create`、`update`、`login`）。
- `label_zh` / `label_en`：中英文显示名（操作日志页下拉筛选项来自 `GET /api/system/logs/operation/options`）。
- `owner_plugin VARCHAR(16)`：声明它的插件 ID，核心为系统归属值。

`sys_operation_log` 插入时会校验 `module` 和 `action` 存在于该目录，因此新增自定义 `AuditModule`/`AuditAction` 前必须通过插件 `Meta.AuditModules`/`Meta.AuditActions` 或 SQL 迁移先登记目录。

### 三类日志表

| 表 | 关键列 |
| --- | --- |
| `sys_operation_log`（24 列） | `tenant_id, user_id, username, module, action, permission, method, path, target_type, target_id, target_name, request_id, ip, user_agent, success, status_code, duration_ms, before_json JSONB, after_json JSONB, error_code, error_message, created_at, created_by` |
| `sys_login_log`（16 列） | `tenant_id, user_id, username, login_method, success, failure_reason, ip, location, user_agent, device_type, os, browser, is_suspicious, created_at` |
| `sys_config_log`（9 列） | 见上文第 1 节 |

`sys_login_log`、`sys_operation_log` 均开启 RLS，跨租户查看日志需平台身份。

## 7. 定时任务与插件台账

### `sys_scheduled_job`（15 列）与 `sys_scheduled_job_log`（11 列）

`sys_scheduled_job`：`name`、`handler VARCHAR(128)`（必须在 `internal/jobs/handlers.go` 的 `AllowedHandlers` 7 项白名单内）、`cron_expression`（五段式 Cron，支持 `L` 月末扩展）、`payload JSONB`（传给 Handler 的参数，如 `retentionDays`）、`timeout_seconds INT`、`max_retries INT`、`enabled`、`last_run_at`、`next_run_at` + 审计软删列。**无 `tenant_id`**：所有内置任务都在 `platform` 队列、跨租户平台范围执行。任务清单 CRUD 接口要求 `Platform: true` 和 `system:job:*` 权限。

`sys_scheduled_job_log`：`id, job_id, trigger_type VARCHAR(32)`（手动/调度）、`started_at, finished_at, success, attempt, output TEXT, error_message TEXT, created_at, created_by`。外键 `fk_job_log_job` 关联任务。

### `sys_plugin` 与 `sys_plugin_migration`

| 表 | 列 | 说明 |
| --- | --- | --- |
| `sys_plugin` | `plugin_id VARCHAR(16) PK, name, version, description, is_builtin, enabled, last_error TEXT, enabled_at, installed_at, created_at, updated_at` | 插件运行时启停状态；`enabled` 是重启后是否自动启动插件的依据 |
| `sys_plugin_migration` | `plugin_id, version, name, checksum VARCHAR(64), applied_at`，主键 `(plugin_id, version)` | 记录插件迁移引擎已提交的版本与 SHA-256 校验和 |

### `schema_migration`

核心迁移台账：`version VARCHAR(128) PRIMARY KEY`（文件名去掉 `.sql`）、`checksum CHAR(64) NOT NULL`（文件 SHA-256 十六进制）、`applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`。

## 8. `member` 插件表（含 RLS）

- **`member_user`（16 列，全局账号）**：`id, nickname, avatar_file_id, mobile, email, gender SMALLINT, birthday DATE, enabled, registered_at, last_login_at, remark` + 审计软删列（无 `tenant_id`）。
- **`member_level`（16 列）**：`tenant_id, code VARCHAR(32), name, min_growth BIGINT, discount_rate NUMERIC(5,2), points_rate NUMERIC(5,2), benefits JSONB, is_default, enabled, remark` + 审计软删列。部分唯一索引保证每租户 `(tenant_id, code)` 不重复、`(tenant_id, min_growth)` 不重复，且每租户最多一个 `is_default = TRUE` 的有效等级。
- **`member_tenant_member`（16 列）**：`tenant_id` 与 `member_user_id` 联合标识某租户下的会员，`level_id`、`growth BIGINT`、`points BIGINT`、`source`、`source_channel`、`enabled`、`joined_at`、`last_active_at`、`remark` + 审计软删列。注意 sqlc 生成 Go 结构体时 `points`/`growth` 等列被列级 override 为 `int64`（见 [数据访问层与 sqlc](/backend/store-sqlc)）。
- **`member_ledger`（13 列）**：`id, tenant_id, member_user_id, biz_type VARCHAR(24), biz_no VARCHAR(64), points_delta, growth_delta, points_after, growth_after, level_id_after, remark, operator_id, created_at`（无 `updated_at`/`deleted_at`，流水只增不改）。
