# 配置中心

dragz 的配置分为四层，理解这四层的关系对运维和二次开发都很重要：

1. **进程静态配置（YAML 文件）**：`backend/etc/admin-api.yaml` 与 `jobs-runner.yaml`，通过 `conf.UseEnv()` 支持环境变量覆盖。控制监听端口、数据库 DSN、JWT 密钥、Asynq 时区等启动级参数（见 [配置文件全解](/guide/env-config)）。
2. **全局参数配置（`sys_config`）**：数据库中的业务参数，由超管在「配置管理」维护，部分键允许租户覆盖。
3. **租户参数覆盖（`sys_tenant_config`）**：租户管理员在「租户设置」里针对 `tenant_overridable = true` 的键设置本租户的值，删除覆盖即恢复全局值。
4. **集成配置实体表**：邮件 SMTP（`sys_mail_config`）、存储（`sys_storage_config`）、短信（`sys_sms_config`）、社交登录（`sys_social_provider`）各自有独立表与专用 CRUD 接口，不走通用 `sys_config` 键值。

## 1. 页面结构与菜单挂载

「配置管理」菜单（`system_config`）位于**平台管理**下（`route_path = /platform/config`，组件 `/system/config/index`）。页面内部通过 URL 查询参数 `?tab=...` 切换 7 个标签页，每个标签页对应一个 `visible = FALSE` 的隐藏页面菜单节点，用于挂载该标签页的按钮权限：

| 标签页 | `?tab=` 值 | 菜单 code（按钮父节点） | 对应权限前缀 |
| --- | --- | --- | --- |
| 网站配置 | `website` | `system_config_website` | `system:config:query` / `update` |
| 邮件配置 | `mail` | `system_config_mail` | `system:config:mail:*` |
| 邮件模板 | `mail-template` | `system_config_mail_template` | `system:mail-template:*` |
| 存储配置 | `storage` | `system_config_storage` | `system:config:storage:*` |
| 短信配置 | `sms` | `system_config_sms` | `system:config:sms:*` |
| 短信模板 | `sms-template` | `system_config_sms_template` | `system:sms-template:*` |
| 社交配置 | `oauth` | `system_config_oauth` | `system:config:auth-provider*` |

:::tip 为什么菜单路径带 `/platform/config?tab=website` 却不会冲突？
浏览器路径带 query 时，前端 `findMenu` 和 `componentFor` 会先 `split('?')[0]` 归一化路径查找组件，再按菜单树选中态展示；接口权限则由后端路由上的 `Platform: true` 与权限码决定，二者解耦。详见 [菜单管理](/features/menu)。
:::

## 2. 通用参数配置（`sys_config`）

### 2.1 字段含义

| 字段 | 说明 |
| --- | --- |
| `config_group` | 分组：`basic`（基础）、`security`（安全）、`internal`（内部迁移标记）、`notice`、`member` 等 |
| `config_key` | 唯一配置键 |
| `value_type` | 值类型：`string` / `number` / `boolean` / `json` |
| `config_value` | 当前全局值 |
| `default_value` | 默认值（重置或回退时使用） |
| `is_secret` | 敏感标记；公开读取接口（`listPublicConfigsHandler`）会自动掩码脱敏，防止泄露密钥 |
| `is_readonly` | 只读标记；内部标记如 `migration.039.admin_without_department` 不可通过普通配置接口修改 |
| `effect_mode` | 生效方式，种子数据为 `immediate`（立即生效） |
| `tenant_overridable` | **是否允许租户在「租户设置」覆盖此键**，核心开关 |
| `owner_plugin` | 所属插件 ID（插件贡献的 `TenantSettings` 会标记此项） |
| `plugin_meta` | JSONB，存放插件同步下来的分组标题、数值上下限（`Min`/`Max`）、多语言名称等元数据 |

### 2.2 内置配置键与租户可覆盖白名单

基线种子写入的核心配置键如下：

| `config_key` | 分组 | 默认值 | `tenant_overridable` | 作用 |
| --- | --- | --- | --- | --- |
| `system.dateTimeFormat` | basic | `YYYY-MM-DD HH:mm:ss` | ✅ 是 | 日期时间格式 |
| `system.companyName` | basic | `''` | ✅ 是 | 公司名称/平台品牌名 |
| `system.companySiteLink` | basic | `''` | ✅ 是 | 公司站点链接 |
| `system.copyright` | basic | `''` | ✅ 是 | 版权文案 |
| `system.icp` | basic | `''` | ✅ 是 | ICP 备案号 |
| `system.icpLink` | basic | `''` | ✅ 是 | 备案跳转链接 |
| `security.login.maxAttempts` | security | `5` | ❌ 否 | 登录失败锁定阈值（平台安全策略） |
| `security.login.lockMinutes` | security | `30` | ❌ 否 | 锁定时长（分钟） |
| `security.password.minLength` | security | `8` | ❌ 否 | 密码最小长度 |
| `security.captcha.type` | security | `0` | ❌ 否 | 验证码类型：`0` 关闭、`1` 滑块、`2` 点选、`3` 旋转 |
| `security.inviteTtlHours` | security | `72` | ❌ 否（强制关闭） | 邀请链接有效期（小时） |

插件启用时也会通过 `Meta.TenantSettings` 贡献可覆盖键，例如：

- `notice.revokeWindowMinutes`（`notice` 插件声明，默认 `5` 分钟，范围 `0`–`525600`，`0` 表示不限撤销时限）
- `member.pointsPerYuan` 与 `member.growthPerYuan`（`member` 插件声明，默认 `"1"`，`Min: 0`）

启动引导 SQL 会显式清理 `security.inviteTtlHours` 和 `mail.invite.baseUrl` 的租户覆盖权限及已有覆盖行——安全与全局邮件域名策略不允许租户私自改动。

## 3. 接口清单

### 3.1 平台参数接口（需 `Platform: true`）

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 查询参数配置 | GET | `/api/system/configs` | `system:config:query` |
| 修改单个参数 | PUT | `/api/system/configs/:key` | `system:config:update` |

### 3.2 登录即可读取的接口（不挂权限码）

| 接口 | 用途 |
| --- | --- |
| `GET /api/system/configs/public` | 前端 UI 配置 store 启动时拉取日期格式、版权等公开参数；敏感值（`is_secret`）由后端 store 掩码，供所有登录页面渲染使用 |
| `GET /api/system/upload-limit` | 读取默认存储配置中的上传大小上限（单位 MiB），上传弹窗用来提示并做前端预检 |

### 3.3 租户覆盖接口（`租户设置` 页面，路径 `/settings/tenant-config`）

菜单 code 为 `system_tenant_config`，组件 `/system/tenant-config/index`。页面自动按 `Group` 分组展示所有「`tenant_overridable = true` 的全局键 + 当前已启用插件贡献的键」。

| 操作 | 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- | --- |
| 查询可覆盖配置 | GET | `/api/system/tenant-configs` | `system:tenantConfig:query` | 返回全局值、当前租户覆盖值与有效值 |
| 设置覆盖值 | PUT | `/api/system/tenant-configs/:key` | `system:tenantConfig:update` | 若键的 `tenant_overridable` 为 false 或数值超 Min/Max 会拒绝 |
| 恢复默认（删除覆盖） | DELETE | `/api/system/tenant-configs/:key` | `system:tenantConfig:reset` | 删除 `sys_tenant_config` 行，回落到全局 `config_value` |

## 4. 插件配置的同步与生命周期

对于插件 `Meta.TenantSettings` 声明的键（见 `TenantSetting` 结构）：

- **命名空间**：`Key` 必须以 `<pluginID>.` 为前缀（例如 `demo.maxInvoices`），防止与核心或其它插件撞键。核心已有键也可被其所属插件认领，保留存量租户覆盖值。
- **同步时机**：启动流程（`SyncTenantSettings`，仅对**已启用**插件执行）、安装、启用插件时都会同步。
- **显示与隐藏**：插件启用时显示在「租户设置」对应分组下；插件被**停用**后该组配置自动隐藏，但数据库里已有的 `sys_tenant_config` 覆盖值保留，重新启用后恢复显示。
- **卸载**：卸载插件时会连同这些 `owner_plugin` 配置行和租户覆盖记录一起清理。
- **读写与审计**：读取和写入都校验 `ValueType` 以及 `Min`/`Max` 数值边界（前后端双重校验）。
