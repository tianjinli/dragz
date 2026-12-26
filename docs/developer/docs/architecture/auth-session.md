# 认证与会话安全

dragz 的登录态由 **JWT Access Token（放在前端内存 + Authorization 头）** 和 **HttpOnly Refresh Token Cookie（数据库存哈希账本）** 组成。它兼顾了无状态 JWT 的轻量校验和「随时踢下线、改密即失效」的服务端可控性。

## 1. 登录流程总览

`POST /api/auth/login`（公开接口，每分钟每 IP 限流 10 次）的核心步骤：

1. 解析用户名/密码、图形验证码参数；检查请求 Host 对应的租户上下文（若从租户子域名登录）。
2. 判断是否需要图形验证码：由系统参数 `security.captcha.type` 决定（`0` = 关闭，强制每次校验；`1` = 滑块 slide；`2` = 点选 click；`3` = 旋转 rotate；开关是绝对开关——开启后每次登录都要求验证码）。
3. 检查账号是否处于锁定状态：读取 `sys_user.failed_login_count` 与 `locked_until`。当失败次数达到 `security.login.maxAttempts`（默认 `5`）时，锁定 `security.login.lockMinutes`（默认 `30`）分钟，返回锁定截止时间供前端倒计时显示。
4. 校验图形验证码（若启用）：从 Redis 读取 `login:captcha:<captchaId>`（TTL 300 秒），校验后**立即删除一次性消费**，通过则清除账号失败计数 `login:fail-count:<name>`。
5. 校验用户存在、未软删、`enabled = true`、`password_usable`、BCrypt 密码哈希匹配。密码错误时递增 Redis 失败计数与数据库失败次数，返回业务码 `40101`（`CodeInvalidLogin`，与「会话过期」区分开，前端据此保留输入框并显示剩余可尝试次数/倒计时）。
6. 登录成功：清零失败计数，更新 `last_login_at` / `last_login_ip`，写入 `sys_login_log`（含 IP、归属地、User-Agent、解析出的设备类型/操作系统/浏览器），随后签发 Token 对。

### 图形验证码实现细节

- 由 `github.com/wenlng/go-captcha/v2` 生成真实图片（内置字体与图库资源），后端 `internal/captcha` 对外暴露统一的 `Kind`：`slide`（滑块距离，容差 10px）、`click`（4 字点选坐标顺序）、`rotate`（旋转角度）。
- 接口 `GET /api/auth/captcha` 返回 `captchaId`、`captchaType` 以及对应的图片 Base64 数据，`ExpiresIn: 300`。
- Redis 不可用会导致验证码发放返回 500（`errors.captcha_unavailable`），因为验证码答案必须集中存储以支持多副本校验。

## 2. Token 设计

### Access Token（JWT）

由 `internal/security/token.go` 的 `TokenManager` 使用 `Auth.AccessSecret` 签发，默认有效期 `AccessExpire = 900` 秒（15 分钟）。

核心自定义 Claims（`AccessClaims`）：

| JSON 字段 | Go 字段 | 含义 |
| --- | --- | --- |
| `uid` / 标准 subject | UserID | 全局用户 ID（`sys_user.id`） |
| `username` | Username | 登录用户名快照（鉴权仍以数据库实时 `user` 行为准） |
| `tv` | TokenVersion | 令牌版本号：必须与 `sys_user.token_version` 相等，否则立即拒绝 |
| `tid` | TenantID | 当前令牌作用的目标租户 ID（`0` 表示平台域/未选定租户） |
| `imp`（可选，非零才出现） | ImpersonationID | 超管模拟登录授权记录 `sys_tenant_impersonation.id` |

每次受保护请求到达 `Authenticate` 时，除了验 JWT 签名和过期时间，还会查库确认：

1. `user` 存在且未软删除；
2. `user.Enabled == true`；
3. `user.TokenVersion == claims.TokenVersion`。

因此**改密码、重置密码、管理员强制下线**只需要增加 `sys_user.token_version`，所有尚未过期的旧 JWT 会立刻失效，无需维护复杂的 JWT 黑名单。

### Refresh Token（Cookie + 数据库账本）

| 机制 | 说明 |
| --- | --- |
| 存储位置 | 浏览器 HttpOnly Cookie（默认名 `ua_refresh_token`），前端 JS 读取不到；请求自动携带（`withCredentials: true`） |
| 数据库账本 | 表 `sys_refresh_token` **只存令牌 SHA-256 哈希**（`token_hash`），不存明文 |
| 令牌族（`family_id`） | 同一次登录及其后续轮换共享一个 `family_id`。每次调用 `/api/auth/refresh` 都会**严格轮换**：旧记录标记 `revoked_at` 并签发新 Cookie。若旧令牌被重放（reuse），按令牌族机制可撤销整条会话链，防止盗刷 |
| 绑定租户 | 记录中保存 `tenant_id`：在该租户下签发的 refresh 会话续期后仍绑定该租户，切换租户（`POST /api/auth/switch-tenant`）会**轮换当前 refresh 会话**而不是无限堆积有效令牌 |
| Cookie 安全属性 | 由 `CookieSecure`（生产 HTTPS 设为 `true`）与 `CookieDomain` 控制；支持多标签页共享同一个 Cookie |

### 多标签页同步（前端视角）

- Access Token **只保存在内存**（Zustand `access` store 的 `persist` 配置通过 `partialize` 仅持久化 `accessCodes`，不持久化 token），避免同源 XSS 直接从 `localStorage` 偷走令牌。
- 同一浏览器的多个标签页通过 `BroadcastChannel`（`src/utils/auth-sync.ts`）互相同步新 token 与登出事件。
- 刷新时通过 `acquireAccessToken` 在标签页间协调，避免多个标签页同时拿同一个旧 Refresh Cookie 去 `/auth/refresh` 触发**严格轮换的重用撤销**。这是真实踩坑后写进源码注释的重要设计（`request.ts` 注释：*"concurrent calls log users out"*）。

## 3. 租户切换与模拟登录

### 主动切换租户 `POST /api/auth/switch-tenant`

- 要求已登录且是目标租户的成员（或超管可进入条件）；
- 重新签发包含新 `tid` 的 Access Token，并**轮换当前 Refresh Token** 更新其 `tenant_id` 绑定；
- 前端收到新 token 后重新拉取 profile、权限码、菜单树并刷新页面状态。

### 超管模拟登录（Impersonation）

平台超管在租户管理中可「模拟进入」某租户（或携带 `imp` 声明的令牌）：

- JWT 中携带 `imp`（`sys_tenant_impersonation` 行 ID）；
- `Tenant` 中间件在每次请求时调用 `platformMayEnterTenant` **重新检查该授权行是否仍然有效**（未被撤销 `ended_at`、未过期）——即使 JWT 本身还有 15 分钟寿命，只要管理员撤销了模拟授权，下一次请求立刻返回 `40320`；
- 审计日志会将这种跨身份操作单独记录为 `impersonate` / `revoke_impersonation` 动作。

## 4. 首次登录强制改密

`requirePasswordChanged` 位于受保护路由 Guard 的最外层。`must_change_password` 标志**每次请求都从数据库用户行实时读取**（而不是只信 JWT），所以管理员在后台重置某用户密码并勾选强制改密后，该用户下一次请求就会被立刻拦截。

被拦截时返回 HTTP 403，业务码 **`40302`**（`CodePasswordChangeRequired`）。

豁免接口白名单（见 `routes.go` 的 `passwordChangeExempt`）：

| 方法 | 路径 | 原因 |
| --- | --- | --- |
| POST | `/api/auth/change-password` | 执行改密本身 |
| GET | `/api/auth/profile` | 前端启动引导时并行拉取基础资料 |
| GET | `/api/auth/codes` | 同上，拉权限码 |
| GET | `/api/auth/menus` | 同上，拉菜单壳 |
| GET | `/api/auth/plugins` | 同上，拉启用插件列表 |

前端 Axios 响应拦截器捕获到 `code === 40302` 时，会把 `userInfo.mustChangePassword` 设为 `true`，自动弹出全局强制改密窗口（`ForcePasswordChangeModal`），且不在全局 toast 中重复报错。改密成功后标志立即清除，无需重新登录换发 token。

## 5. 登出与踢下线机制

| 场景 | 后端行为 | 实时连接处理 |
| --- | --- | --- |
| 用户主动登出 `/api/auth/logout` | 撤销当前 Refresh Token 行（记录 `revoked_at` 与原因）、清除 HttpOnly Cookie | 关闭当前会话关联的实时连接或停止续期 |
| 在线用户管理撤销单个会话 | 将指定 `sys_refresh_token` 标记撤销（`revokeSessionHandler`） | 阻止后续 refresh；配合 token 校验使访问快速失效 |
| 强制某用户下线 / 重置密码 | 撤销该用户 Refresh Token 并递增 `sys_user.token_version` | 调用 WS Hub `KickUser` / `KickUserEverywhere` 立即断开 WebSocket（通过 Redis Pub/Sub 广播到所有持有该用户连接的副本） |
| 租户停用 / 整租户清理 | 撤销租户相关会话 | 调用 `KickTenant` 广播断开该租户全部 WS 连接 |

## 6. 联系方式换绑与密码安全策略

- **修改密码**：`POST /api/auth/change-password` 需验证旧密码并满足 `security.password.minLength`（默认 8）等复杂度要求；改密后 `must_change_password` 清零并更新 `password_changed_at`。
- **验证密码**：`POST /api/auth/verify-password` 用于敏感操作前的二次身份确认（如换绑安全校验）。
- **换绑邮箱/手机号**：`POST /api/auth/contact/send-code` 发送验证码（受邮件/短信网关可用性守卫），再调 `PUT /api/auth/email` 或 `PUT /api/auth/mobile`。未配置默认邮件/短信网关时，前端按钮直接显示禁用态并给出配置引导，后端同样拒绝发送（`ErrUnconfigured`）。
- **联系方式脱敏**：普通用户资料接口或特定场景下手机号、邮箱会做掩码处理（有专门的 `contact_mask_test.go` 保证脱敏口径）。

更多接口路径见 [接口文档：认证与权限](/api/auth-rbac)。
