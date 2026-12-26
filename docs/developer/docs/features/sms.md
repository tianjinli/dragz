# 短信管理

短信模块提供多网关短信通道配置与短信场景模板管理，用于手机验证码、换绑手机号等场景。

- **配置入口**：平台管理 → 配置管理 → 「短信配置」标签页（`/platform/config?tab=sms`）与「短信模板」标签页（`?tab=sms-template`）
- **数据表**：`sys_sms_config`、`sys_sms_template` 及模板内容覆盖表
- **底层包**：`backend/internal/sms`（Provider 适配器）与 `backend/internal/smstemplate`（模板目录）

## 1. 短信网关配置（`sys_sms_config`）

### 1.1 三种 Provider 类型

代码 `settings.go` 校验 `req.Provider` 只能是以下三者之一：

| Provider | 说明 | 特有必填字段/配置 |
| --- | --- | --- |
| `aliyun` | 阿里云短信 | AccessKeyId、AccessKeySecret、SignName（签名）、地域等；通过签名 `sms/aliyun.go` 调用阿里云 API |
| `tencent` | 腾讯云短信 | 除常规密钥与签名外，`AppID`（`SmsSdkAppId`）**必填**（`strings.TrimSpace(req.AppID) == ""` 拒绝保存），适配器在缺 AppID 时报 `missing SmsSdkAppId (app_id)` |
| `custom` | 自定义 HTTP 网关 | 自定义网关请求地址、签名/鉴权参数等 |

### 1.2 默认与启用规则

与邮件模块一致：

- 支持多网关配置，同一时间最多一个默认网关（`is_default`，数据库有唯一部分索引 `uk_sms_config_default`）。
- **允许 0 默认**：支持显式取消默认网关（`DELETE /api/system/sms-configs/:id/default`），不会强制提拔一个替代项。
- 所有配置管理接口都带 `Platform: true`，密码/SecretKey 等敏感字段加密存储。

### 1.3 配置接口清单

| 操作 | 方法 | 路径 | 权限码（均含 `Platform`） | 挂载菜单 |
| --- | --- | --- | --- | --- |
| 短信网关列表 | GET | `/api/system/sms-configs` | `system:config:sms` | `system_config_sms` |
| 新增网关 | POST | `/api/system/sms-configs` | `system:config:sms:create` | `system_config_sms` |
| 修改网关 | PUT | `/api/system/sms-configs/:id` | `system:config:sms:update` | `system_config_sms` |
| 启停网关 | PUT | `/api/system/sms-configs/:id/enabled` | `system:config:sms:status` | `system_config_sms` |
| 设为默认 | PUT | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | `system_config_sms` |
| 取消默认 | DELETE | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | `system_config_sms` |
| 删除网关 | DELETE | `/api/system/sms-configs/:id` | `system:config:sms:delete` | `system_config_sms` |

## 2. 短信场景模板（代码目录 + 数据库覆盖）

`smstemplate` 包内置 **4 个**业务场景模板编码：

| 常量名 | 模板 Code | 用途 |
| --- | --- | --- |
| `CodeUserRegister` | `user_register_code` | 手机号注册/登录验证码 |
| `CodePasswordReset` | `password_reset_code` | 密码重置验证码 |
| `CodeEmailChange` | `email_change_code` | 验证场景验证码 |
| `CodeMobileChange` | `mobile_change_code` | 换绑手机号专用验证码 |

模板与邮件模板一样支持：查看定义列表、按编码读取当前内容、保存覆盖内容（自动去首尾空格、校验模板编码与变量）、启用/停用、重置回代码默认、预览与测试发送。

注意：阿里/腾讯适配器在模板缺少对应云厂商的第三方模板 ID 时会返回错误 `no provider template id configured`——即在平台上编辑的中文文案并不会自动在阿里云/腾讯云后台创建模板，**必须先在云厂商控制台申请好模板并把模板 ID 填到配置/模板内容中**。

### 模板接口清单（均含 `Platform: true`，挂载于 `system_config_sms_template`）

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 模板列表 | GET | `/api/system/sms-templates` | `system:sms-template:query` |
| 读取模板内容 | GET | `/api/system/sms-templates/:code/content` | `system:sms-template:content` |
| 保存覆盖内容 | PUT | `/api/system/sms-templates/:code/content` | `system:sms-template:update`（审计模块 `system.sms_template`） |
| 启用/停用 | PUT | `/api/system/sms-templates/:code/enabled` | `system:sms-template:status` |
| 重置默认 | POST | `/api/system/sms-templates/:code/reset` | `system:sms-template:reset` |
| 预览 | POST | `/api/system/sms-templates/:code/preview` | `system:sms-template:preview` |
| 测试发送 | POST | `/api/system/sms-templates/:code/test` | `system:sms-template:test`（独立限流 `5 次/分钟`） |

## 3. 与前端禁用态联动的接口

- `GET /api/system/sms-status`：**登录即可访问**，返回是否存在可用的默认短信网关。
- 个人中心「换绑手机号」在页面加载时会检查 `sms-status`：没有默认网关时直接禁用手机号修改和发码按钮，给用户明确的未配置提示；服务端 Handler 同样执行强制校验（`sms_contact_test.go`、`contact_guard_test.go` 覆盖）。

## 4. 常见排错清单

| 现象 | 排查方向 |
| --- | --- |
| 发送提示找不到默认网关 | 「短信配置」里是否有 `enabled = true` 且 `is_default = true` 的记录？调 `GET /api/system/sms-status` 验证 |
| 腾讯云报 `missing SmsSdkAppId` | 腾讯云网关的 `AppID` 字段漏填 |
| 阿里云报 `no provider template id configured` | 模板内容里对应 `aliyun` 的云模板 Code 为空，需到阿里云短信控制台申请模板并填入 |
| 模板测试按钮被禁用 | 检查是否有可用默认网关，或检查当前账号是否有 `system:sms-template:test` 按钮权限 |
