# 社交登录与绑定

社交登录支持用户使用第三方平台身份登录管理后台，并把外部身份绑定到已有账号上。安全设计包含 OAuth2 PKCE、`nonce`、`state` 双通道校验（加密 Cookie + Redis 备份）和一次性登录交换码。

![OAuth 流程](/diagrams/oauth-flow.svg)

## 1. 厂商类型与账号类型隔离

### 1.1 管理后台支持的 8 家 Provider

后台社交配置（`sys_social_provider` 表）支持的 8 种 `provider_type`：

- `github`、`google`、`gitlab`（标准 OAuth2 / OIDC）
- `wechat`（微信开放平台网站应用）、`dingtalk`（钉钉）、`feishu`（飞书）、`wecom`（企业微信）
- `apple`（Apple Sign In，OIDC；采用 `response_mode=form_post`，所以回调同时支持 POST）

### 1.2 账号类型 `user_type`

`sys_social_provider` 和 `sys_social_user` 都带 `user_type` 字段，用来隔离「后台用户社交登录」与「C 端会员社交登录」。

- **管理后台**：使用上述 8 个类型。
- **会员配置白名单（`memberProviderTypes`）**：代码里为 C 端会员预留的第三方平台类型白名单是 **`wechat_mini`（微信小程序）、`wechat_mp`（微信公众号）、`douyin`（抖音）**。

:::warning 会员端 OAuth 登录尚未开放路由
`plugins/member/plugin.go` 的 `Routes()` 中**只包含会员 CRUD、等级 CRUD 和平台会员账号 CRUD**，并没有 C 端会员 OAuth 登录接口（代码注释标注适配器与登录端点为后续阶段规划）。`memberProviderTypes` 白名单目前作用于会员第三方绑定配置相关逻辑，不要误以为会员端已经可以直接调 `/api/member/auth/...` 登录。
:::

### 1.3 每类型单启用约束

数据库部分唯一索引 `uk_social_provider_one_enabled`：

```sql
CREATE UNIQUE INDEX uk_social_provider_one_enabled
ON public.sys_social_provider (user_type, provider_type)
WHERE (enabled AND (deleted_at IS NULL));
```

含义：同一 `user_type` 下同一种厂商**最多只能启用一条**配置记录；未启用的草稿配置可以保存多条备用。新建/修改或启用配置时若撞此约束，后端会返回冲突错误，提示同类型已有启用项（与你在 `migrations/001_system_init.sql` 中合并的 `002_social_provider_one_enabled` 索引一致）。

## 2. 配置管理（社交配置 Tab）

- **页面入口**：平台管理 → 配置管理 → 社交配置（`/platform/config?tab=oauth`，组件 `/system/config/index`）
- **按钮挂载菜单**：`system_config_oauth`（隐藏子菜单节点）
- **权限前缀**：`system:config:auth-provider*`，全部要求 `Platform: true`

| 操作 | 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- | --- |
| 配置列表 | GET | `/api/system/auth-providers` | `system:config:auth-provider` | |
| 新增配置 | POST | `/api/system/auth-providers` | `system:config:auth-provider:create` | |
| 修改配置 | PUT | `/api/system/auth-providers/:id` | `system:config:auth-provider:update` | Client Secret 等敏感字段加密存储 |
| 启停配置 | PUT | `/api/system/auth-providers/:id/enabled` | `system:config:auth-provider:status` | 受单启用唯一索引约束 |
| 删除配置 | DELETE | `/api/system/auth-providers/:id` | `system:config:auth-provider:delete` | |
| 连通性测试 | POST | `/api/system/auth-providers/:id/test` | `system:config:auth-provider:update`（复用修改权限，不新建按钮） | 检查 discovery 端点、可达性、凭证形态，审计动作 `execute` |

登录页读取公开可用厂商列表：`GET /api/auth/providers`（Public），登录页组件 `LoginFormPanel` 以纯图标按钮形式渲染启用的社交登录入口（`SocialProviderIcon`）。

## 3. 登录流程详解（PKCE + 交换码）

OAuth 登录分「回调 → 重定向结果码 → 前端用码换 Token」三段，避免把 JWT 直接暴露在浏览器 URL 查询参数中：

1. **发起**：浏览器访问公开接口 `GET /api/auth/oauth/:id/start`（限速 10/分钟）。
   - 服务端生成 PKCE `code_verifier` 与 `S256` challenge、`state`（UUID）和 `nonce`。
   - 将 PKCE verifier、nonce、state 加密后存入 **HttpOnly Cookie**，同时写入 **Redis 备份键**（TTL `600` 秒）——双写是为了兼容 Apple `form_post` 跨站 POST 回调时部分浏览器 SameSite Cookie 策略导致 Cookie 丢失的场景。
   - 302 重定向到厂商授权页。
2. **回调**：`GET` 或 `POST /api/auth/oauth/:id/callback`（Public，限速 10/分钟）。
   - 校验 `state`、PKCE verifier 和 `nonce`，使用 `crypto/subtle.ConstantTimeCompare` 做常量时间比较，防时序侧信道。
   - 使用 code 换取厂商 token 并获取用户信息，按 `(user_type, provider_type, external_user_id / openid / unionid)` 查找 `sys_social_user` 绑定。
   - **已绑定且本地账号正常**：生成一次性随机交换码 `exchangeCode`，把 `oauthExchangeResponse` 存入 Redis 键 `oauth:exchange:<code>`（短 TTL、**取一次即销毁**），302 跳回前端页面 `/auth/oauth-callback?code=...`。
   - **外部身份未绑定本地账号**：返回一次性「绑定凭证」（bind token）并跳转 `/auth/oauth-callback`，由前端引导用户输入已有账号密码完成绑定；若绑定身份已被占用、Provider 已被绑定等，记录失败原因键（如 `oauth_audit.reason.identity_taken`、`provider_bound`、`binding_required`、`not_bound`、`account_disabled`）。
3. **换取令牌**：前端调用 `POST /api/auth/oauth/exchange`（Public，限速 10/分钟，审计模块 `auth.session` / 动作 `login`）提交交换码。
   - 响应中直接包含标准登录令牌字段（Access Token、过期时间等），并额外带一个 `identity` 对象：`providerType`、`externalUsername`、`externalEmail`、`externalUserId`、`username`、`nickname`。
4. **结果确认页**：`/auth/oauth-callback`（静态路由，无需登录）由 `OAuthExchangeCard` 组件展示三种等高状态卡片（处理中 / 成功 / 失败），成功态用三行 `dl.auth-oauth-result-details` 展示「社交账号、本地账号、跳转去向」。随后通过 HttpOnly Cookie 中写入的 Refresh Token 正常进入后台或回跳来源页（例如个人中心 `/profile` 发起的绑定会跳回 `/profile`）。

## 4. 绑定与解绑

### 4.1 用已有账号密码绑定外部身份

- 接口：`POST /api/auth/oauth/bind`（**Public**，限速 10/分钟，审计 `auth.session` / `login`）。
- 请求携带回调返回的一次性 bind token + 本地账号用户名和密码；校验通过后建立 `sys_social_user` 绑定并直接返回完整登录会话。

### 4.2 个人中心查看/解绑自己的社交账号

- 数据表：`sys_social_user`（存 `user_id`、`provider_type`、`user_type`、外部用户标识、外部昵称等）。
- 在个人中心 `/profile`（组件 `/profile/index` → `ProfilePage`）的「社交绑定」区块：

| 操作 | 方法 | 路径 | 权限要求 |
| --- | --- | --- | --- |
| 列出我的已绑定身份 | GET | `/api/auth/identities` | 登录即可 |
| 列出所有配置过的社交厂商（含停用项） | GET | `/api/auth/social-providers` | 登录即可（停用项前端显示不可绑定/仅展示） |
| 解绑指定身份 | DELETE | `/api/auth/identities/:id` | 登录即可，审计模块 `auth.profile`、动作 `unbind_oauth` |

### 4.3 管理员解绑他人的社交账号

- 平台超管在「用户管理」中解绑指定账号的社交身份：`DELETE /api/system/users/:id/social-bindings/:bindingId`（`Platform: true`，权限码 `system:user:social-unbind`，审计动作 `unbind_oauth`）。
- 注意：早期版本的 `GET /api/system/social-users` 和 `DELETE /api/system/social-users/:id` **已经删除并并入用户管理**（见 `routes.golden` 变更注释），不要再按旧文档调用。

## 5. 数据表与审计

| 表 | 作用 |
| --- | --- |
| `sys_social_provider` | 社交登录厂商配置（`user_type`、`provider_type`、client_id、加密 secret、回调地址、`enabled`） |
| `sys_social_user` | 外部身份与本地账号/会员账号的绑定关系 |
| `sys_social_bind_log` | 社交绑定/解绑操作日志（bind、unbind 结果与原因） |

**绑定日志 vs 登录日志的职责划分**（来自 `routes.golden` 注释）：

- **登录日志**（`/api/system/logs/login`）：记录所有登录动作——密码登录成功/失败、OAuth 登录成功/失败都记在这里。
- **绑定日志**（`/api/system/logs/oauth`）：只记录 `bind` / `unbind` 绑定与解绑行为，权限码 `system:oauth-audit:query`（按钮名「查询绑定日志」）。

:::caution 已知问题：绑定日志页面菜单行缺失
`GET /api/system/logs/oauth` 声明了 `MenuCode: "system_oauth_audit"`，前端 `page-map.tsx` 也注册了 `/system/log/oauth` 对应 `OAuthAuditPage`，但 `001_system_init.sql` 和 `plugin.sql` 都没有插入 `code = 'system_oauth_audit'` 的页面菜单行。核心插件的权限按钮找不到父菜单会触发 `plugincenter` 的启动失败保护（报 `permission "system:oauth-audit:query" ... has no owning menu`）。修复用的手工补建菜单 SQL 见 [启动与数据库问题](/faq/startup)。
:::
