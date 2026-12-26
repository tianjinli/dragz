# 邮件管理

邮件模块负责平台 SMTP 发信账号、内置邮件模板的覆盖与启停、以及发送结果留痕。它与「邮件邀请」「换绑邮箱验证码」「找回密码」等场景联动。

- **配置入口**：平台管理 → 配置管理 → 「邮件配置」标签页（`?tab=mail`）与「邮件模板」标签页（`?tab=mail-template`）
- **邮件日志页面**：运维审计 → 邮件日志（code `system_mail_log`，`route_path = /operations/mail-logs`，组件 `/system/mail-log/index`）
- **底层包**：`platform/mailer`、`backend/internal/mailtemplate`、`internal/httpapi/settings.go` 与 `mail_template.go`

## 1. SMTP 账号配置（`sys_mail_config`）

邮件配置是**实体化账号表**，不是简单的几个 KV：

| 特点 | 说明 |
| --- | --- |
| 多账号并存 | 可配置多个 SMTP 账号（不同发件人、服务商），字段包括主机、端口、发件地址、用户名、密码（加密存储）、是否 TLS/SSL 等 |
| 唯一默认 + 允许 0 默认 | 同一时间最多一个默认配置；**允许没有任何默认 SMTP 账号**（显式取消默认接口 `DELETE /api/system/mail-configs/:id/default` 不会提拔其它账号，直接回到 0 默认状态） |
| 启用与默认独立 | 默认账号若被停用或删除，邮件功能进入不可用状态，由前端 `mail-status` 接口感知并禁用相关操作 |
| 权限全部 Platform | 所有 `/api/system/mail-configs` 管理接口都要求超管身份 |

### 接口清单

| 操作 | 方法 | 路径 | 权限码（均含 `Platform`） | 备注 |
| --- | --- | --- | --- | --- |
| SMTP 列表 | GET | `/api/system/mail-configs` | `system:config:mail` | 挂在 `system_config_mail` 菜单下 |
| 新增 SMTP | POST | `/api/system/mail-configs` | `system:config:mail:create` | |
| 修改 SMTP | PUT | `/api/system/mail-configs/:id` | `system:config:mail:update` | |
| 启停 SMTP | PUT | `/api/system/mail-configs/:id/enabled` | `system:config:mail:status` | |
| 设为默认 | PUT | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | |
| 取消默认 | DELETE | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | 允许 0 默认，不自动替换 |
| 删除 SMTP | DELETE | `/api/system/mail-configs/:id` | `system:config:mail:delete` | |

## 2. 内置邮件模板与覆盖

邮件模板采用**「代码定义目录 + 数据库内容覆盖」**模式（`internal/mailtemplate`），不是把整套模板硬塞进 `sys_mail_config`。这样版本升级给默认模板带来的改进可以随时通过「重置」恢复，同时运营人员又能按语言和业务风格定制文案。

### 2.1 四个内置模板编码

| 模板编码常量 | Code 值 | 触发场景 |
| --- | --- | --- |
| `CodeUserRegister` | `user_register_code` | 注册验证码邮件 |
| `CodePasswordReset` | `password_reset_code` | 密码重置验证码邮件 |
| `CodeEmailChange` | `email_change_code` | 个人中心换绑/验证邮箱验证码邮件 |
| `CodeTenantInvite` | `tenant_member_invite` | 租户成员邀请邮件 |

模板按语言维度存储与渲染（`mailtemplate.NormalizeLang(lang)` 归一化语言标签），支持模板启用/停用开关、变量预览、测试发送和重置为代码默认内容。

### 2.2 模板接口清单（均含 `Platform: true`，挂载于 `system_config_mail_template`）

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 模板列表 | GET | `/api/system/mail-templates` | `system:mail-template:query` |
| 读取模板内容 | GET | `/api/system/mail-templates/:code/content` | `system:mail-template:content` |
| 保存模板覆盖 | PUT | `/api/system/mail-templates/:code/content` | `system:mail-template:update`（审计模块 `system.mail_template`） |
| 启用/停用模板 | PUT | `/api/system/mail-templates/:code/enabled` | `system:mail-template:status` |
| 恢复代码默认 | POST | `/api/system/mail-templates/:code/reset` | `system:mail-template:reset`（动作 `reset`） |
| 在线预览渲染 | POST | `/api/system/mail-templates/:code/preview` | `system:mail-template:preview`（动作 `execute`） |
| 发送测试邮件 | POST | `/api/system/mail-templates/:code/test` | `system:mail-template:test`（独立限流 `5 次/分钟`） |

模板修改、启停、重置、预览、测试都会写入专门的审计动作，便于追踪营销/系统邮件文案的变更。

## 3. 邮件日志与可用性守卫

### 3.1 邮件发送日志（`sys_mail_log`）

- 菜单：「运维审计 → 邮件日志」（`/operations/mail-logs`）。
- 接口：`GET /api/system/mail-logs`，权限码 `system:mail-log:query`（挂载于 `system_mail_log` 页面，租户内可见）。
- 记录内容包括收件人、来源类型（关联字典 `mail_source`：`invite` 邀请邮件 / `verify` 验证码邮件）、模板编码与语言（`TemplateCode` / `TemplateLang`）、发送时间与结果状态。可用于排查「为什么邀请邮件没收到」。

### 3.2 可用性预检（`GET /api/system/mail-status`）

这是前端「禁用态规范」的典型落地：

- 该接口**登录即可访问**（不要求 `system:config:mail` 权限），返回当前是否存在一个「已启用且被设为默认」的可用 SMTP 账号。
- 前端在以下地方提前调用并禁用按钮、显示引导提示（如「未配置邮件服务，请联系管理员」）：
  - 个人中心「换绑邮箱 → 发送验证码」按钮；
  - 「成员管理」中的邮件邀请操作；
  - 邮件模板测试发送按钮。
- 后端对应 Handler 也有服务端守卫（`mail_guard_test.go` 覆盖）：即便绕过前端直接请求，未配置默认邮件网关时同样返回明确错误，不会 panic 或静默丢弃。

## 4. 二次开发：发送一封业务邮件

如果需要在自己的模块里发送邮件，不要自己 `net/smtp.Dial`，而是复用平台邮件能力：

1. 在 `internal/mailtemplate/registry.go` 风格下注册新的模板定义（Code、默认多语言标题与正文、变量占位说明）——或在独立插件中按相同模式封装模板定义与 `loadMailTemplate` 逻辑。
2. 使用 `platform/mailer` 提供的客户端/发送接口，传入当前解析出的默认 SMTP 配置与渲染后的正文。
3. 调用方应处理「无默认邮件账号」错误，将错误映射为业务可读的 4xx 响应（参考 `contact.go` 中的换绑邮箱发码流程：`SentAt`、`TemplateCode`、`TemplateLang` 写入日志）。
