# 接口通用规范

dragz 后端所有 HTTP 接口由 `admin-api` 进程提供，默认监听 **5280** 端口，业务接口统一以 `/api` 为前缀（K3s 中 Traefik 按 `/api/*` 转发到 `admin-api:5280`，其余路径转发到前端 Nginx）。

## 1. 响应信封

后端响应统一由 `platform/httpx` 的 `OK` / `Fail` / `FailData` 输出，结构体定义（`Envelope`）为：

```json
{
  "code": 0,
  "message": "success",
  "data": {}
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `code` | 整数 | **`0` 表示成功**；非 0 为业务错误码（如 `40101`、`40320`），前端 Axios 拦截器据此判定成败 |
| `message` | 字符串 | 经 `go-i18n` 按请求语言本地化的可读消息；失败时前端默认直接 toast 展示 |
| `data` | 任意类型 | 成功载荷；**字段带 `omitempty`，无数据的成功响应里 `data` 字段会被省略**（反序列化后按 `undefined` 处理） |

分页查询成功时的 `data` 固定为四字段结构：

```json
{
  "items": [],
  "total": 0,
  "page": 1,
  "pageSize": 20
}
```

请求参数使用 `page`（默认 `1`）与 `pageSize`（默认 `20`）。布尔过滤参数（如 `enabled`、`socialBound`）接收 `true`/`false` 字符串，非法值会返回 `40001` 类参数错误而不是忽略。

### HTTP 状态码与业务码的关系

- 成功通常返回 **HTTP 200** + `code: 0`。
- 失败时 HTTP 状态码与业务码**同时非成功**：参数/业务错误常用 `400`/`409`，未认证返回 `401`，无权限/强制改密返回 `403`，未就绪或邮件/短信未配置返回 `503`。
- 前端 `request.ts` 对两类信号做无感刷新重试：HTTP `401` 或业务码 **`40320`**（详见 [请求层与会话同步](/frontend/request-auth)）。因此第三方脚本不能只凭 HTTP 200 判断成功，必须检查 `code === 0`。
- 个别失败场景使用 HTTP 200 + 非 0 `code` 或 HTTP 4xx/5xx + 非 0 `code`，以各接口实现为准；统一以 `code` 字段为准。

## 2. 请求头、Cookie 与通用参数

| 项 | 说明 |
| --- | --- |
| `Authorization` | `Bearer <accessToken>`。Access Token 默认有效期 900 秒（`Auth.AccessExpire`） |
| `ua_refresh_token` Cookie | Refresh Token 存于 HttpOnly Cookie（名称由 `Auth.RefreshCookieName` 配置，默认 `ua_refresh_token`），默认 7 天有效；`POST /api/auth/refresh` 与 `logout` 从 Cookie 读取，也兼容请求体里的 `refreshToken` |
| `Accept-Language` | 后端 `i18n.Localizer` 解析此头选择语言（支持 `zh`、`en` 等 BCP-47 标签），无匹配时回退中文 `zh`（`SourceLanguage = "zh"`）。例如 `Accept-Language: en-US,en;q=0.9` |
| `X-Request-ID` | 客户端可传可打印 ASCII 字符串，服务端做长度清洗（最长 64 字符，对应 `sys_operation_log.request_id VARCHAR(64)`）并在响应头回写同名头；不传则服务端生成 |
| `Content-Type` | JSON 接口为 `application/json`；文件上传 `POST /api/system/files/upload` 与头像上传为 `multipart/form-data`（文件表单字段名见对应 Handler，文件上传支持 `accessType` 表单值） |

### 请求体大小限制

- go-zero REST 顶层 `MaxBytes` 默认 **8 MiB**（`8388608`），超限被框架直接拒绝。
- 文件上传还叠加存储配置的 `max_file_size` 与 `allowed_extensions` 校验，实际可用上限可通过 `GET /api/system/upload-limit` 查询。

## 3. 接口鉴权与守卫维度

`plugin.Route` 声明决定了接口经过哪些守卫（完整执行链见 [请求处理链与事务](/architecture/request-pipeline)）：

| 声明字段 | 效果 |
| --- | --- |
| `Public: true` | 不要求登录（如 `/api/auth/login`、`/api/health`）。即使未登录也可调用；但「登录即可」的接口**不会**声明 `Public` 也不声明 `Permission` |
| 既无 `Public` 也无 `Permission`/`AnyOf` | **登录即可访问**（如个人资料 `GET /api/auth/profile`、我的公告 `/api/system/my-notices`、`GET /api/system/dictionary-values/:code`） |
| `Permission: "xxx:yyy:zzz"` | 需要登录且拥有指定权限码（按钮权限码存在于 `sys_menu` 并授权给角色；超管绕过权限码检查） |
| `AnyOf: []string{...}` | 满足列表中**任意一个**权限码即可（用于下拉选项、菜单列表等被多个场景共用的接口） |
| `Platform: true` | 平台身份守卫：要求平台超管/平台操作员身份，普通租户成员即使有同名权限码也会被拒绝 |

### 强制改密与租户态

- 当用户 `must_change_password = true` 时，除白名单（改密、登出、获取基本信息等）外，其他接口返回 **HTTP 403、业务码 `40302`**。前端收到 `40302` 会把用户信息置为 `mustChangePassword: true` 并抑制普通错误弹窗，引导去强制改密页。
- 已登录但需要选择/切换租户的场景：无 `tenant_id` 或租户成员被禁用会返回对应权限错误；前端通过 `POST /api/auth/switch-tenant` 换发带目标 `tenant_id` 的 Token。

## 4. 限流与重试响应头

限流中间件基于 Redis 计数（`internal/httpapi/ratelimit.go`），超限时返回：

- 业务码 **`42900`**，消息 ID 为 `errors.rate_limited`；
- 响应头 **`Retry-After`**（秒数，指示多久后可重试）。

内置命名限流额度：

| 限流器 | 窗口额度 | 用在哪些接口 |
| --- | --- | --- |
| `loginRateLimit` | 10（次/窗口） | 登录、验证码、OAuth start/callback/exchange/bind 等认证入口 |
| `sensitiveRateLimit` | 20 | 邀请查询/注册/接受邀请等敏感链接操作 |
| 字面量 `RateLimit: 60` | 60 | 刷新令牌 `/api/auth/refresh` |
| 字面量 `RateLimit: 5` | 5 | 自助注册 `/api/auth/register`、邮件模板测试与短信模板测试 |

## 5. WebSocket 实时推送

`GET /api/ws` 声明为 `Public: true`，因为浏览器原生 WebSocket 无法自定义 `Authorization` 头，客户端通过 **query 参数 `?token=<accessToken>`** 传递令牌（`ws.go` 读取 `r.URL.Query().Get("token")`）。握手阶段校验 Token 有效性后建立连接，用于公告发布、通知测试等实时推送。

## 6. OpenAPI 契约与零漂移约束

- 机器可读 OpenAPI 文件位于仓库 **`api/openapi/openapi.json`**，由命令生成：
  ```bash
  cd backend
  go run ./cmd/gen-api
  ```
- CI（`.github/workflows/ci.yml`）执行 `gen-api` 后运行 `git diff --exit-code -- api/openapi/openapi.json`，**只要改了 `Routes()`（路径、方法、权限、MenuCode 等）却忘了重新生成 `openapi.json`，流水线立即失败**。提交前务必重新生成并一起提交。
- 各业务插件（如 `notice`、`member`）的 `Routes()` 同样并入系统 OpenAPI 生成，无需另写 Swagger 注解。

## 7. 常见业务错误码速查

完整错误码表与国际化机制见 [错误码与国际化](/backend/error-i18n)，这里列出联调最常用的：

| 业务码 | HTTP | 含义与前端行为 |
| --- | --- | --- |
| `0` | 200 | 成功 |
| `40001` | 400 | 通用参数校验/非法枚举值错误 |
| `40101` | 401 | 用户名或密码错误（`CodeInvalidLogin`） |
| `40105` | 401/403 | 账号不可用（禁用、锁定或租户成员被停用，`errors.account_unavailable`） |
| `40110` | 401 | Access Token 过期（`CodeAccessExpired`）→ 前端静默刷新后重试 |
| `40111` | 401 | 需要重新登录（`CodeNeedRelogin`）→ 弹出登录过期 Modal 或跳转登录页 |
| `40302` | 403 | 强制修改密码状态拦截 |
| `40320` | 403 | 会话/租户权限失效类信号 → 前端尝试刷新后 `window.location.reload()` |
| `42900` | 429 | 触发接口限流，查看 `Retry-After` 头 |
| `50300` | 503 | 服务未就绪（`/api/ready` 失败）或邮件/短信未配置（`errors.mail_unconfigured` 等） |

接口分篇索引：[认证与权限接口](/api/auth-rbac)、[配置与集成接口](/api/config-system)、[运维与平台接口](/api/ops-platform)、[业务插件接口](/api/plugins)。
