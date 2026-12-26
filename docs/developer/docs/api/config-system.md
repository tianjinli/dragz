# 配置与集成接口

本篇整理参数配置、字典、存储与文件、邮件、短信、社交提供方配置相关接口。除字典取值/公开配置/状态查询外，大多数配置管理接口都带 **`Platform: true`** 和 **`MenuCode`** 指向配置页隐藏 Tab 子菜单（如 `system_config_website`）。

## 1. 参数配置

| 方法 | 路径 | 权限码 / 平台限制 | MenuCode | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/system/configs` | `system:config:query` / 平台 | `system_config_website` | 按 `?group=` 查询配置分组列表（如 `website`、`auth` 等）；敏感值脱敏返回 |
| PUT | `/api/system/configs/:key` | `system:config:update` / 平台 | `system_config_website` | 更新指定键的配置值；写 `sys_config_log` 记录前后 JSON；`is_secret` 字段传空/掩码表示不改动原密文 |
| GET | `/api/system/configs/public` | **登录即可** | — | 获取前端可用公开配置（网站名称、主题展示参数等公开项） |
| GET | `/api/system/tenant-configs` | `system:tenantConfig:query`（无平台限制） | `system_tenant_config` | 查询当前租户已覆盖的配置项 |
| PUT | `/api/system/tenant-configs/:key` | `system:tenantConfig:update` | `system_tenant_config` | 写入/更新当前租户的覆盖值（仅允许 `tenant_overridable = true` 的配置） |
| DELETE | `/api/system/tenant-configs/:key` | `system:tenantConfig:reset` | `system_tenant_config` | 删除当前租户的覆盖记录，恢复平台默认值 |

:::note 注意权限码大小写
`system:tenantConfig:query`、`system:tenantConfig:update`、`system:tenantConfig:reset` 中间一段是驼峰 **`tenantConfig`**（不是 `tenant-config`），自定义角色授权时以源码字符串为准。
:::

## 2. 字典管理

字典类型与字典项写操作都要求 `Platform: true`，写接口额外提供 `AnyOf` 兼容历史 `manage` 权限码：

| 方法 | 路径 | 权限要求（含 AnyOf 替代项） | 平台 | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/system/dictionaries` | `system:dict:query` | 是 | 字典类型列表（支持 `keyword`、`enabled` 过滤） |
| POST | `/api/system/dictionaries` | `system:dict:create` 或 `system:dict:manage` | 是 | 新建字典类型 |
| PUT | `/api/system/dictionaries/:id` | `system:dict:update` 或 `system:dict:manage` | 是 | 修改字典类型（`name`、`displayType`、`enabled` 等） |
| DELETE | `/api/system/dictionaries/:id` | `system:dict:delete` 或 `system:dict:manage` | 是 | 删除字典类型（系统内置 `is_system` 或业务占用时受限） |
| GET | `/api/system/dictionaries/:id/items` | `system:dict:item:query` | 是 | 查询指定类型的字典项列表 |
| POST | `/api/system/dictionaries/:id/items` | `system:dict:item:create` 或 `system:dict:manage` | 是 | 新增字典项（`label`、`value`、`color`、`sort`、`isDefault`） |
| PUT | `/api/system/dictionary-items/:id` | `system:dict:item:update` 或 `system:dict:manage` | 是 | 修改字典项（注意路径不带 `/dictionaries`） |
| DELETE | `/api/system/dictionary-items/:id` | `system:dict:item:delete` 或 `system:dict:manage` | 是 | 删除字典项（同上，路径为 `/api/system/dictionary-items/:id`） |
| GET | `/api/system/dictionary-values/:code` | **登录即可** | 否 | 按字典类型 `code`（如 `user_sex`）获取启用字典项，业务表单下拉通用接口 |

## 3. 存储配置与文件

### 3.1 存储配置（全部 `Platform: true`）

| 方法 | 路径 | 权限码 | MenuCode |
| --- | --- | --- | --- |
| GET | `/api/system/storage-configs` | `system:config:storage` | `system_config_storage` |
| POST | `/api/system/storage-configs` | `system:config:storage:create` | `system_config_storage` |
| PUT | `/api/system/storage-configs/:id` | `system:config:storage:update` | `system_config_storage` |
| PUT | `/api/system/storage-configs/:id/enabled` | `system:config:storage:status` | `system_config_storage` |
| PUT | `/api/system/storage-configs/:id/default` | `system:config:storage:default` | `system_config_storage` |
| DELETE | `/api/system/storage-configs/:id` | `system:config:storage:delete` | `system_config_storage` |
| POST | `/api/system/storage-configs/:id/test` | `system:config:storage:test` | `system_config_storage` |

`POST .../:id/test` 会在存储桶/目录下写入测试对象验证连通性与权限，对应后台清理任务 `cleanup.storage_test_files` 定期清理 `_storage-test/` 前缀测试文件。

### 3.2 文件与引用

| 方法 | 路径 | 权限/守卫 | 权限码 | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/system/files` | 租户内权限 | `system:file:query` | 文件分页列表（支持状态如回收站过滤；`inline` 参数影响响应内联处理） |
| GET | `/api/system/files/:id` | 租户内权限 | `system:file:detail` | 文件元数据详情 |
| GET | `/api/system/files/:id/content` | **公开** | — | 公开文件内容读取（`access_type` 为公开时可直接访问；私有文件走 download） |
| GET | `/api/system/files/:id/download` | 租户内权限 | `system:file:download` | 下载文件（校验租户与访问权限，记录文件流或重定向） |
| POST | `/api/system/files/upload` | 租户内权限 | `system:file:upload` |  multipart 上传（表单字段含文件与可选 `accessType`），受存储限额与扩展名白名单约束 |
| POST | `/api/system/files/upload-url` | 租户内权限 | `system:file:upload-url` | 获取预签名/直传上传地址（对象存储直传场景） |
| PUT | `/api/system/files/:id/name` | 租户内权限 | `system:file:rename` | 修改显示文件名（不改 `object_key`） |
| DELETE | `/api/system/files/:id` | 租户内权限 | `system:file:delete` | 删除/移入回收站（检查 `sys_file_reference` 业务引用） |
| POST | `/api/system/files/:id/references` | 租户内权限 | `system:file:reference` | 为文件登记业务引用（`businessType`、`businessId`、`fieldName`） |
| DELETE | `/api/system/file-references/:id` | 租户内权限 | `system:file:delete-reference` | 移除文件引用记录 |
| GET | `/api/system/upload-limit` | **登录即可** | — | 查询当前生效的最大上传字节数与允许扩展名，供前端上传组件预校验 |

## 4. 邮件配置、模板与日志

### 4.1 邮件渠道（全部 `Platform: true`）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/mail-configs` | `system:config:mail` | SMTP 配置列表（`password_encrypted` 不返回明文） |
| POST | `/api/system/mail-configs` | `system:config:mail:create` | 新增 SMTP 配置 |
| PUT | `/api/system/mail-configs/:id` | `system:config:mail:update` | 修改 SMTP 配置 |
| PUT | `/api/system/mail-configs/:id/enabled` | `system:config:mail:status` | 启用/停用 |
| PUT | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | 设为默认发信渠道 |
| DELETE | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | 取消默认发信配置标记 |
| DELETE | `/api/system/mail-configs/:id` | `system:config:mail:delete` | 删除配置（被默认模板/业务绑定时受限） |

以上邮件渠道接口的 `MenuCode` 均为 `system_config_mail`。

### 4.2 邮件模板（全部 `Platform: true`，MenuCode `system_config_mail_template`）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/mail-templates` | `system:mail-template:query` | 模板列表 |
| GET | `/api/system/mail-templates/:code/content` | `system:mail-template:content` | 获取模板内容（支持 `?lang=` 指定语言） |
| PUT | `/api/system/mail-templates/:code/content` | `system:mail-template:update` | 更新指定语言内容（`subject`、`content`、`textContent`） |
| PUT | `/api/system/mail-templates/:code/enabled` | `system:mail-template:status` | 启停模板 |
| POST | `/api/system/mail-templates/:code/reset` | `system:mail-template:reset` | 恢复内置默认模板内容 |
| POST | `/api/system/mail-templates/:code/preview` | `system:mail-template:preview` | 用样例变量渲染预览 HTML/文本 |
| POST | `/api/system/mail-templates/:code/test` | `system:mail-template:test` | 发送测试邮件到指定收件人；**限流 `RateLimit: 5`** |

### 4.3 邮件日志与可用状态

| 方法 | 路径 | 权限要求 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/mail-logs` | `system:mail-log:query`（`MenuCode: system_mail_log`） | 分页查询邮件发送日志（平台调用者可查全部租户） |
| GET | `/api/system/mail-status` | **登录即可** | 查询当前是否已配置可用邮件渠道（邀请等页面据此提示先配 SMTP） |

## 5. 短信配置与模板

### 5.1 短信渠道（全部 `Platform: true`，MenuCode `system_config_sms`）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/sms-configs` | `system:config:sms` | 短信渠道列表（AK/SK 加密不回传） |
| POST | `/api/system/sms-configs` | `system:config:sms:create` | 新增短信配置 |
| PUT | `/api/system/sms-configs/:id` | `system:config:sms:update` | 修改短信配置 |
| PUT | `/api/system/sms-configs/:id/enabled` | `system:config:sms:status` | 启用/停用 |
| PUT | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | 设为默认渠道 |
| DELETE | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | 取消默认渠道 |
| DELETE | `/api/system/sms-configs/:id` | `system:config:sms:delete` | 删除渠道 |

### 5.2 短信模板（全部 `Platform: true`，MenuCode `system_config_sms_template`）

| 方法 | 路径 | 权限码 |
| --- | --- | --- |
| GET | `/api/system/sms-templates` | `system:sms-template:query` |
| GET | `/api/system/sms-templates/:code/content` | `system:sms-template:content` |
| PUT | `/api/system/sms-templates/:code/content` | `system:sms-template:update` |
| PUT | `/api/system/sms-templates/:code/enabled` | `system:sms-template:status` |
| POST | `/api/system/sms-templates/:code/reset` | `system:sms-template:reset` |
| POST | `/api/system/sms-templates/:code/preview` | `system:sms-template:preview` |
| POST | `/api/system/sms-templates/:code/test` | `system:sms-template:test`（限流 `RateLimit: 5`） |

`GET /api/system/sms-status` 为**登录即可**接口，返回短信渠道是否已配置可用，用于短信登录或手机验证码相关界面前置检查。

## 6. 社交登录提供方管理

管理端 `auth-providers` 全部 `Platform: true`，`MenuCode` 统一为 `system_config_oauth`：

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/auth-providers` | `system:config:auth-provider` | 社交/OAuth 提供方列表 |
| POST | `/api/system/auth-providers` | `system:config:auth-provider:create` | 新增提供方（`client_secret` 加密入库） |
| PUT | `/api/system/auth-providers/:id` | `system:config:auth-provider:update` | 修改提供方端点、`clientId`、`scopes`、`userType` 等 |
| PUT | `/api/system/auth-providers/:id/enabled` | `system:config:auth-provider:status` | 启用/停用提供方 |
| DELETE | `/api/system/auth-providers/:id` | `system:config:auth-provider:delete` | 删除提供方（存量绑定处理见对应业务规则） |
| POST | `/api/system/auth-providers/:id/test` | `system:config:auth-provider:update` | 探测端点连通性/配置有效性（支持 `?check=` 指定检查步骤；非开发模式拒绝私网/HTTP 不安全探测） |

另有 `GET /api/auth/social-providers` 为**登录即可**接口（用于个人中心「我的社交绑定」展示可绑定的提供方列表），而 `GET /api/auth/providers` 为**公开**接口（登录页按钮列表）。业务与回调流程细节见 [社交登录与绑定](/features/social-login)。
