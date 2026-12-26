# 安全、加密与限流

本章汇总后端各安全机制的实现位置与参数细节：敏感配置加密（SecretBox）、生产密钥强校验、HTTP 安全响应头、接口限流、登录验证码与暴力破解锁定、密码策略和强制改密。会话与 JWT/Refresh Token 轮换机制另见 [认证与会话安全](/architecture/auth-session)。

## 1. 敏感配置加密：`SecretBox`

源码：`backend/internal/security/secretbox.go`。

第三方社交登录的 `client_secret`、存储配置的 `AccessKey/SecretKey`、邮件 SMTP 密码、短信网关密钥等**不能明文落库**，统一使用 `SecretBox` 加密。

### 1.1 算法与密钥要求

- **算法**：AES-256-GCM（带随机 96 位 nonce 的认证加密，`crypto/aes` + `cipher.NewGCM`）。
- **主密钥来源**：配置文件 `Security.ConfigMasterKey`（`config.go` 字段）。
- **格式要求**：必须是 **Base64 编码且解码后恰好 32 字节**的字符串。不满足时 `NewSecretBox` 返回错误（`config master key must decode to exactly 32 bytes`），进程启动失败。
- **生成新密钥命令**：
  ```bash
  openssl rand -base64 32
  ```

### 1.2 密文格式与兼容行为

- 加密输出格式：`"enc:v1:" + base64.RawStdEncoding(nonce + ciphertext)`。
  - `enc:v1:` 前缀用来标识密钥/算法版本，并区分历史未加密的明文行。
  - 空字符串加密后仍为空字符串 `""`（方便未填写的可选密钥字段处理）。
- `Decrypt` 严格拒绝不带 `enc:v1:` 前缀的密文（返回 `secret value has an unsupported format`），并检查解码后长度是否大于 nonce 长度（防截断）。

:::warning 更换 `ConfigMasterKey` 的后果
所有存量 `enc:v1:` 数据都用旧主密钥加密。直接换主密钥会导致读取第三方 Secret 时报错或解密失败。更换主密钥前必须先解密旧值、用新密钥重新加密写库（并同步轮换配置，不要让两个进程长时间共用不同主密钥写同一字段）。
:::

## 2. 生产环境配置强校验（`Config.Validate()`）

`internal/config/config.go` 中的 `Validate()` 在启动早期执行。当 `AllowDevSecrets: false`（生产部署必须设为 false）时强制检查：

| 检查项 | 拒绝条件 |
| --- | --- |
| 数据库驱动 | `Database.Driver` 不是 `postgres` 或 `postgresql` |
| JWT Access 密钥 | `Auth.AccessSecret` 为默认开发值、过短（要求 **>= 32 字符**）或为空 |
| 配置主密钥 | `Security.ConfigMasterKey` 为示例默认值（如示例里的 `MDEyMzQ1...`） |
| 初始管理员密码 | `Bootstrap.AdminPassword` 等于开发默认密码 `Admin12345!` |

另外，运行态数据库角色必须满足 RLS 约束：`dataSource` 对应的角色如果是超级用户或 `BYPASSRLS` 角色，在生产形态检查中会被拒绝（测试里用 `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user` 断言）。完整三层数据库角色划分见 [多租户与 SaaS 架构](/architecture/multi-tenant)。

## 3. HTTP 安全响应头与网关链路

### 3.1 安全响应头

最外层 `securityHeaders` 中间件（在 `Metrics.Middleware` 同一层级，先于路由匹配）为每个响应（包括 404/401）加上：

- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: SAMEORIGIN`
- `Referrer-Policy: strict-origin-when-cross-origin`

### 3.2 请求链安全顺序

受保护路由的安全执行顺序（`kernel/router.go`）：

```text
Localize → HostTenant → Gate → Authenticate → Tenant → RateLimit → Audit → Guard → Handler
```

安全语义要点：

1. `Gate` 在 `Authenticate` **之外**：插件未启用时直接返回 404（由 `api.NotFoundHandler` 输出），匿名访客和持过期 token 的用户看到的都是「接口不存在」，无法探测某插件是否编译/启用。
2. `RateLimit` 在 `Authenticate` 和 `Tenant` **之后、`Audit` 之前**：这样限流键能带上真实 `userID` 和 `tenantID`，同时**被限流的请求不会刷爆操作审计日志**。
3. `Guard` 内部嵌套顺序：`requirePasswordChanged`（最外）→ `requirePlatform`（若 `Platform: true`）→ 权限码检查（`Permission` 或 `AnyOf`）。

## 4. 接口限流（RateLimit）

源码：`backend/internal/httpapi/ratelimit.go`。

### 4.1 算法与降级策略

- **算法**：固定窗口（60 秒）。使用 Redis Lua 脚本原子执行 `INCR` + `PEXPIRE`（首次计数时设置窗口过期时间）。
- **Redis 故障降级**：Redis 不可用时回落到**进程内内存计数器**（保证宁可降级限流也不让全站因 Redis 抖动而不可用；多副本各自独立计数）。
- **限流标识键**：认证请求按 `METHOD path|u:<uid>|t:<tid>`，匿名请求按 `METHOD path|ip:<ip>` 维度计数——同一接口不同登录用户互不抢配额，而匿名撞库按 IP 拦截。
- **触发后的响应**：HTTP `429`，业务码 `42900`（`CodeRateLimited`），消息键 `"errors.rate_limited"`，并写入响应头 **`Retry-After`**（剩余窗口秒数，字符串整数）。

### 4.2 路由级预算（次/分钟）

| 路由类型 | 每分钟配额 |
| --- | --- |
| 默认匿名接口（未指定 `RateLimit`） | `120` 次 |
| 默认已登录接口（未指定 `RateLimit`） | `600` 次 |
| `loginRateLimit`（登录、图形验证码获取、OAuth start/callback/exchange/bind 等） | **`10` 次/分钟** |
| `sensitiveRateLimit`（邀请预览、邀请接受、邀请注册） | **`20` 次/分钟** |
| `POST /api/auth/refresh`（显式 `RateLimit: 60`） | `60` 次/分钟 |
| `POST /api/auth/register`（自助注册，显式 `RateLimit: 5`） | `5` 次/分钟 |
| 邮件模板测试发送、短信模板测试发送（显式 `RateLimit: 5`） | `5` 次/分钟 |

给 `plugin.Route` 设置 `RateLimit: N`（`N > 0`）即可覆盖该类接口的默认预算。

## 5. 图形验证码（Captcha）

源码：`internal/httpapi/captcha.go`，基于 `github.com/mojocn/go-captcha/v2`（`v2.0.5`）。

- 由数据库配置键 **`security.captcha.type`**（存于 `sys_config`）控制：
  - `0`：关闭验证码（默认种子值）
  - `1`：滑块拼图验证
  - `2`：文字点选验证
  - `3`：旋转图片角度验证
- 公开接口：
  - `GET /api/auth/captcha`：生成验证码题目（限速 `loginRateLimit = 10`）。
  - `GET /api/auth/login-challenge`：返回当前登录挑战参数（告知前端当前是否需要验证码及类型）。
- 验证通过后写入 Redis 键 **`login:captcha:<id>`**，TTL **300 秒**（5 分钟），**一次性消费**（登录校验后立即删除，不能拿同一个 captcha token 无限重试）。

## 6. 登录失败锁定（Login Lockout）

源码：`internal/httpapi/login_lockout.go`。

- 阈值参数来自 `sys_config`（可在「配置管理 → 网站配置」按权限修改）：
  - `security.login.maxAttempts`：连续失败多少次后锁定，种子默认 **`5`**
  - `security.login.lockMinutes`：锁定持续分钟数，种子默认 **`30`**
- 实现基于 Redis 计数器：`login:fail-count:` 键 TTL 为 **1800 秒**（30 分钟）。登录失败达到阈值后进入锁定状态，期间即使密码正确也拒绝登录并提示剩余锁定时间；登录成功后清零失败计数。
- 每次登录成功与失败都会写入 `sys_login_log`（含 IP、地理位置、UA、设备信息、失败原因），可疑行为打 `is_suspicious` 标记。

## 7. 密码安全与改密

- **存储**：密码使用 bcrypt 哈希（生成种子用户时同样用对应 `Dragz123` 哈希入库）。任何用户查询接口都不返回密码哈希字段。
- **最小长度**：`security.password.minLength`（默认 `8`，在 `sys_config` 配置）。
- **强制改密（`must_change_password`）**：后端 `Guard` 最外层 `requirePasswordChanged` 每次都检查从数据库读取的 `must_change_password` 标志（不依赖 JWT 里的旧声明，因此管理员后台改密要求用户改密码后**下一次请求立刻拦截**，无需重签 token）。
- **密码修改/验证审计**：修改密码记 `auth.password` / `change_password`；验证密码接口 `/api/auth/verify-password` 记 `auth.password` / `execute`（用于敏感操作前二次确认密码）。
- **联系方式换绑**：换绑邮箱/手机号需先通过 `/api/auth/contact/send-code` 发送验证码，再调 `PUT /api/auth/email` 或 `PUT /api/auth/mobile`，带防越权守卫（`contact_guard_test.go` 验证）。

## 8. OAuth 安全细节

社交登录接口全链路的防重放与防 CSRF 措施（详见 [社交登录与绑定](/features/social-login)）：

- PKCE `S256` Challenge + 原始 verifier 验证；
- OIDC `nonce` 校验防 id_token 重放；
- `state` 为 UUID，使用 `subtle.ConstantTimeCompare` 常量时间比对；
- 参数同时存于加密 HttpOnly Cookie 和 Redis（TTL 600s），兼顾普通 302 GET 回调与 Apple `form_post` POST 回调；
- 授权码/绑定凭证换 Token 使用 **Redis 一次性交换码**（读取即删），外部身份和 JWT 不经过前端 URL query 裸奔。
