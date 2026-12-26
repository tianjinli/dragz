# 错误码与国际化

后端所有接口（包括公开接口）统一返回一个 JSON 信封结构，错误信息通过 `go-i18n` 按请求语言实时翻译；写入数据库或日志的错误文本则采用「可二次本地化的存储格式」，保证换个语言的用户读取历史记录时也能看到对应语言的文案。

## 1. 统一响应信封

定义位置：`platform/httpx/httpx.go`（核心 `internal/httpapi/response.go` 只是它的薄别名包装，保证核心接口与插件接口输出**永远一致**）。

```go
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}
```

- **成功**：`httpx.OK(w, r, data)`（核心内 `ok(w, r, data)`）→ HTTP 200，`{"code":0,"message":"...","data":...}`。当 `data == nil` 时 `data` 字段被 `omitempty` 省略。
- **失败**：`httpx.Fail(w, r, httpStatus, bizCode, messageID, templateData...)`（核心内 `fail`）。
  - HTTP 状态码与业务码（`code` 字段）分开设置：例如 HTTP 400 对应业务码 40001，HTTP 409 对应业务码 40902 等。
  - `message` 字段传的是**消息 ID（如 `"errors.notice_fields_invalid"`）**，`Fail` 内部调用 `Localized(r, message, ...)` 通过请求上下文里的 `Translator` 翻译成目标语言字符串。
  - `templateData`（可选 `map[string]any`）传给 go-i18n 模板变量（例如 `{{.Remaining}}` 或 `{{.subject}}`）。
- **携带附加数据的失败**：`httpx.FailData` / `failData` 允许在 `data` 字段附带结构化信息（例如剩余尝试次数、冲突字段名）。
- **领域错误映射**：`httpx.FailHTTP` / `failHTTP` 接受一个 `apierrors.HTTPError{Status, Code, Message}`（由 `internal/pkg/errors/mapper.go` 的 `MapRBAC`、`MapUserSave` 等函数从底层哨兵错误转换而来）。
- **解码请求体**：`httpx.Decode(w, r, &req)`（核心内 `decode`）返回 `bool`，为 `false` 时已经写好错误响应，直接 `return`。
- **路径参数**：go-zero 的路由参数通过 `pathvar.Vars(r)[key]` 读取（`internal/httpapi/response.go` 封装了 `pathvarValue(r, "id")`）。

## 2. 业务错误码总表

定义集中在 `backend/internal/pkg/errors/codes.go`，另有少量业务专用码（如 `40105`、`50300` 复用、`member` 插件私有码）在 Handler 中直接出现。

| 业务码 | 常量名 | HTTP 状态 | 触发场景与前端行为 |
| --- | --- | --- | --- |
| `0` | `CodeOK` | 200 | 成功 |
| `40000` | `CodeBadRequest` | 400 | 请求格式非法（非字段级校验错误，如 JSON 语法错误、ID 非数字） |
| `40001` | `CodeValidation` | 400 | 字段校验失败（必填为空、长度超限、枚举值不合法） |
| `40100` | `CodeUnauthorized` | 401 | 缺少凭证或凭证不可用（未登录调用受保护接口） |
| `40101` | `CodeInvalidLogin` | 401 | **用户名或密码错误**——与 40100/40110 刻意分开，让前端区分「密码输错」与「会话过期」 |
| `40105` | （内联常量） | 401 | `errors.account_unavailable`：登录或刷新时发现账号不可用（`auth.go` 多处返回） |
| `40110` | `CodeAccessExpired` | 401 | Access Token 过期或签名无效；前端 Axios 拦截器捕获后尝试静默刷新 |
| `40111` | `CodeNeedRelogin` | 401 | 会话无法恢复（Refresh Token 也失效或家族复用被吊销），必须重新登录 |
| `40300` | `CodeForbidden` | 403 | 缺少权限码（Casbin `Enforce` 不通过）或接口越权 |
| `40301` | `CodeAccountDisabled` | 403 | 账号被禁用或锁定（凭证正确但状态不可用） |
| `40302` | `CodePasswordChangeRequired` | 403 | `must_change_password = true` 强制改密拦截；前端置位 `userInfo.mustChangePassword` 弹出改密框且**不弹错误 toast** |
| `40320` | `CodeTenantForbidden` | 403 | 当前会话不是目标租户的成员；前端尝试刷新令牌/切换租户，刷新成功后 `window.location.reload()` |
| `40920` | `CodeTenantHostMismatch` | 409 | 请求 Host 解析出的租户与会话租户冲突（`TenantHost` 解析） |
| `40401` | `CodeNotFound` | 404 | 目标行不存在、已软删除或不属于当前租户（对外不区分「不存在」与「无权限看」） |
| `40900` | （配额/通用冲突） | 409 | 通用冲突态，**配额耗尽 `quota_exceeded` 也使用 40900**（HTTP 409），需结合 message 区分 |
| `40902` | `CodeConflict` | 409 | 状态冲突（如重复提交已发布的公告、状态机不允许的流转） |
| `40903` | `CodeDuplicate` | 409 | 唯一约束冲突（用户名、角色 code、菜单 code 已存在等） |
| `40904` | `CodeProtected` | 409 | 受保护记录不可修改/删除（内置角色、系统内置字典等） |
| `42301` | `CodeLocked` | 423 | 资源正被另一操作锁定（如分布式/互斥锁占用） |
| `42900` | `CodeRateLimited` | 429 | 触发限流，响应头带 **`Retry-After`**（秒），前端可据此提示稍后重试 |
| `50300` | （内联） | 503 | 未配置可用默认邮件网关（`errors.mail_unconfigured`）或短信网关（`errors.sms_unconfigured`） |
| `50300` | （readiness） | 503 | 就绪探针 `/api/ready` 数据库或 Redis ping 失败 |
| `50301` | `CodeFeatureDisabled` | 503 | 配置层面功能被关闭（`CodeFeatureDisabled`） |
| `50000` | `CodeInternal` | 500 | 未处理的服务端内部错误（注意 `Tenant` 事务看到状态 >=500 会回滚整个事务） |

`member` 插件内部还有一组 `40002`–`40004`、`40402`、`40901`–`40910` 的插件局部业务码，完整对照见 [会员中心](/features/member)。

## 3. 前端 Axios 拦截器如何消费这些码

（详细前端实现见 [请求层与会话同步](/frontend/request-auth)）

1. 只要 HTTP 状态是 `200` 且 `code === 0`，直接解包返回 `data`。
2. 以下情况进入**刷新令牌重试分支**（前提是偏好设置 `enableRefreshToken` 开启、接口不是公开接口、本次请求未重试过 `_retried`）：
   - HTTP 状态 `401`（如 `40110` Access Token 过期）；
   - 业务码 `40320`（租户无权，先刷新令牌尝试恢复目标租户上下文）。
   - 刷新成功后若原错误是 `40320`，执行整页刷新 `window.location.reload()`。
3. 业务码 `40302`：直接修改 auth store 中 `userInfo.mustChangePassword = true` 触发全局强制改密弹窗，**不弹错误提示**。如果用户未完成改密就继续调接口，每次请求都会被后端 `requirePasswordChanged` 挡回（仅 5 个白名单接口放行，见 [认证与会话安全](/architecture/auth-session)）。
4. 其它非 0 `code`：弹出 `message` 作为错误提示（使用后端已翻译好的文本），并按 `Promise.reject` 交给调用方处理。

## 4. 后端国际化机制（go-i18n）

### 4.1 语言包文件与加载

- 文件位置：`backend/internal/pkg/i18n/locale/zh.json` 和 `en.json`。
- 源语言（`SourceLanguage`）为 **`zh`**（中文）；消息目录目前只内置这两个语言包文件。
- 格式：go-i18n v2 的标准 JSON 格式（以 message ID 为 key，value 可为字符串或带 `other`/`translation` 的对象），支持 `{{.Var}}` 模板占位符。例如：
  ```json
  "errors.notice_targets_required": "请至少选择一个接收对象",
  "errors.login_locked_remaining": "账号已锁定，请 {{.Minutes}} 分钟后再试"
  ```
- 语言协商：`Localize` 中间件把 `*i18n.Translator` 放入 `ctxkey.Translator`；`Translator.Localizer(r)` 使用请求头 **`Accept-Language`** 匹配语言（`i18n.Lang(r)` 也会解析 `Accept-Language` 的权重 `q` 值，并用 `baseTag` 把 `zh-CN`、`zhCN`、`zhHans` 归一化为 `zh`，把 `en-US` 归一化为 `en`，不支持的标签回落到中文 `zh`）。
- 查找失败时的行为：`Translator.localize` 在翻译出错或返回空串时**原样返回 `messageID`**（不会 panic）。

### 4.2 预设数据（菜单、字典等）的多语言

`languages.go` 中 `targetLanguages = ["en"]` 定义了除中文源语言外的目标语言列表：

- 注释说明：预设数据（菜单、角色、部门等名称）以中文内联在业务表文本列中，其它语言通过前端语言包或预设翻译映射渲染，而不是另建一张多语言表。
- `baseTag` 还兼容了翻译管理页列名 `zhCN`（驼峰无连字符）到 `zh` 的归一化。新增目标语言时改 `targetLanguages` 这一处单一列表即可被 `Lang` 和 `Resolve` 识别。

### 4.3 落库错误信息的「延迟翻译」：`StoredMessage`

场景：登录失败原因、插件停用原因（`sys_plugin.last_error`）等文本要写进数据库，但**写库时的语言和之后读库管理员的浏览器语言可能不同**。

`internal/pkg/i18n/i18n.go` 提供了编码/解码函数：

- **写入**：`i18n.StoredMessage(messageID, templateData)` 把消息 ID 和模板参数编码成带前缀的字符串：
  ```text
  i18n:{"id":"errors.member.not_found","data":{...}}
  ```
  前缀常量为 `storedPrefix = "i18n:"`。
- **读取**：`t.LocalizeStored(r, raw)` 读取时检查 `i18n:` 前缀：
  - 解析其中的 JSON 还原 `id` 和 `data`，**如果 `data` 里某个字符串值本身也是一个已注册的消息 ID**（例如权限名词 `perm.noun.user`），先用当前读者语言翻译这个变量，再代入外层模板渲染。这样像「新增{{.noun}}」这类组合句也能按读者语言自然拼接。
  - 如果值不带前缀（历史纯文本或裸消息 ID），按普通 `messageID` 走 `t.T(r, raw)` 尝试翻译，找不到词条则原样返回。

## 5. i18n 防漏检查脚本（`check_fail_i18n.sh`）

CI 和手动检查都会运行 `backend/scripts/check_fail_i18n.sh`。它的目标是：**任何交给前端或落库的消息 key 都必须在中英文包里同时存在**，否则用户就会看到裸露的 `"errors.foo_bar"` 字符串。

脚本用 `grep`（刻意不用 `rg`，因为不是所有开发机都装了 ripgrep）扫描三类引用：

1. `internal/httpapi` 和 `internal/pkg/errors` 中传给 `fail()`/`failData()` 的 `"errors.*"` 字符串字面量；
2. 整个 `internal` 和 `platform` 中 `StoredMessage("...")` 的第一个参数消息 ID；
3. `internal` 中传给 `RecordLoginFailure` 的 `"login_log.*"` 原因键。

扫描出的 key 排序去重后，分别与 `zh.json`、`en.json` 中的 key 集合做差集比对：任何一个语言缺失都会列出来并使脚本以非零码退出；如果扫描结果为空（说明扫描逻辑失效）同样报错退出。

**给你的操作建议**：新增 `fail(w, r, ..., "errors.xxx")` 或 `i18n.StoredMessage("errors.xxx", ...)` 时，一定同步编辑 `locale/zh.json` 和 `locale/en.json` 两个文件，然后本地跑一次 `bash scripts/check_fail_i18n.sh`。
