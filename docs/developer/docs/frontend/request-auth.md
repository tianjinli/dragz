# 请求层与会话同步

前端网络请求统一走 `src/api/request.ts`。它封装了统一响应信封解包、静默刷新令牌（单飞 + 跨标签页协同）、强制改密拦截、并发 GET 去重、错误提示去重以及 404 插件状态自动收敛。

## 1. 两个 Axios 实例

`request.ts` 导出两个独立的 Axios 实例（不会混用拦截器）：

```ts
const baseURL = import.meta.env.VITE_GLOB_API_URL || '/api';

export const rawClient = axios.create({ baseURL, timeout: 30_000, withCredentials: true });
export const requestClient = axios.create({ baseURL, timeout: 30_000, withCredentials: true });
```

| 实例 | 特点 | 典型用途 |
| --- | --- | --- |
| `rawClient` | **不带业务响应解包与重试拦截器**，返回原始 Axios Response | 刷新令牌接口（`/auth/refresh`）本身——如果刷新接口也走 `requestClient`，一旦返回 401 会递归触发刷新导致死循环 |
| `requestClient` | 带完整的请求头注入、响应解包、401/40320 静默重试、404 钩子、错误 toast 逻辑 | 所有业务 API（通过下文的 `apiGet`/`apiPost` 等调用） |

所有请求默认 `timeout: 30_000`（30 秒）且 `withCredentials: true`（自动携带 `ua_refresh_token` HttpOnly Cookie）。

## 2. 便捷请求方法与返回类型

业务代码请使用这四个包装函数而不是直接 `requestClient.get`：

| 函数 | 签名 | 返回值 |
| --- | --- | --- |
| `apiGet<T>` | `apiGet<T>(url, config?)` | 直接 resolve **已解包的业务 `data`**（类型 `T`），并自带**并发 GET 去重** |
| `apiPost<T>` | `apiPost<T>(url, data?, config?)` | 直接 resolve 业务 `data`（`Promise<T>`） |
| `apiPut<T>` | `apiPut<T>(url, data?, config?)` | 直接 resolve 业务 `data` |
| `apiDelete<T>` | `apiDelete<T>(url, config?)` | 直接 resolve 业务 `data` |

因为拦截器里执行了 `return envelope.data as never`，所以调用方拿到的 `response` 已经是后端信封里的 `data` 本体（例如分页列表直接是 `{ items, total, page, pageSize }`），不要再写 `res.data.items`。

特殊情形：`config?.responseType === 'blob'`（文件下载等）时，`apiGet` 返回原始 `requestClient.get(...)` Promise（响应拦截器对 `blob` 原样放行，不解析 JSON 信封）。

## 3. 请求拦截器注入什么头

`requestClient` 请求拦截器对每个请求执行：

- 若 `useAccessStore.getState().accessToken` 存在：设置 `Authorization: Bearer <token>`。
- 设置 `Accept-Language: <useLocaleStore.getState().locale>`（值为 `'zh-CN'` 或 `'en-US'`，后端 `go-i18n` 解析归一化为 `zh` 或 `en`）。

## 4. 响应拦截器：成功与业务失败分支

### 4.1 成功分支（HTTP 2xx）

读取 `response.data` 为 `ApiEnvelope`（`{ code, message, data }`）：

- `envelope.code === 0`（`isSuccess`）：直接 `return envelope.data`。
- `envelope.code !== 0`（HTTP 200 但业务失败）：取出 `message` 调 `showErrorOnce(text)` 弹一次错误 toast（除非 `config.silent` 为 true），然后 `Promise.reject(new Error(text))`。

### 4.2 静默刷新重试（HTTP 错误分支）

核心触发条件 `shouldRefreshSession`（**全部满足才重试**）：

1. `original` 请求配置存在，且 **`!original._retried`**（只重试一次，防止无限循环）；
2. URL **不是**公开认证端点（`isPublicAuthEndpoint(original.url)` 为 false——登录、刷新、OAuth 登录等接口的 401 如密码错误 `40101` 绝不能去刷新）；
3. 偏好设置 **`preferences.app.enableRefreshToken`** 为 `true`（默认开启）；
4. 满足以下任一条件：
   - HTTP 状态码为 **`401`**（如 `40110` Access Token 过期）；
   - 或响应业务码为 **`40320`**（`CODE_TENANT_FORBIDDEN`，例如会话期间被移出某租户或租户身份变动）。

重试的执行步骤：

1. 标记 `original._retried = true`。
2. 若当前已有另一个请求正在刷新（`isRefreshing === true`）：把当前请求挂入 `refreshTokenQueue` 等待刷新结果，拿到新 token 后：
   - 若原业务码是 `40320`：直接执行 `window.location.reload()`（因为租户上下文已变，需整页重拉菜单和权限）；
   - 否则替换 `Authorization: Bearer <newToken>` 头，重新调用 `requestClient.request(original)` 重发原请求。
3. 若是当前第一个发现需要刷新的请求：
   - 置 `isRefreshing = true`，调用 `refreshAccessToken()`，结束后 `isRefreshing = false` 并 `flushRefreshQueue(token)` 唤醒所有排队请求。
   - 如果刷新失败（返回 `null`）：提示一次错误并 reject 原错误（此时 `refreshAccessToken` 内部已触发登录失效逻辑）。
   - 如果刷新成功：同样区分 `40320`（`window.location.reload()`）和普通 401（换头重发）。

### 4.3 `refreshAccessToken()` 内部做了什么

1. 调用 `acquireAccessToken(fetcher)`（来自 `utils/auth-sync.ts`）执行跨标签页协同刷新——**避免多个标签页同时调 `/auth/refresh`**（后端 Refresh Token 严格轮换，同一 `family_id` 被复用会触发全家吊销把用户登出）。如果本标签页是跟随者，拿到的是其它标签页广播来的 token（`acquired.fromPeer` 为 true，调 `adoptAccessToken` 写入内存且不再次广播）；否则自己调 `rawClient.post('/auth/refresh')` 并用 `setAccessToken` 写入并广播。
2. 若刷新接口也失败（例如 Refresh Cookie 过期或被撤销）：
   - 读取 `preferences.app.loginExpiredMode`：
     - `'modal'`：**保留当前会话与页面状态不清空**，由界面弹出内联重新登录弹窗（`LoginExpiredModal`）让用户在当前页重新登录成功即可；
     - `'page'`（默认）：立即调用 `useAccessStore.getState().clear()` 清空会话。
   - 派发登录失效事件（见第 7 节），返回 `null`。

## 5. 其它错误处理（非重试分支）

当请求失败且没有进入上面的刷新重试时：

- **404 自动收敛插件状态**：若 `status === 404` 且 URL 非公开认证接口，调用 `notFoundHandler?.(original.url)`。这个钩子由 `src/utils/plugin-sync.ts` 的 `registerPluginSync` 注册：它会带 **2 秒节流（`SYNC_THROTTLE_MS = 2_000`）** 去请求 `GET /auth/plugins` 拉取最新已启用插件列表；**只有当启用插件 ID 列表真的变了**才调用注入的 `accessLoader` 重载整套权限/菜单数据。这样管理员在另一个窗口启用了插件后，当前打开的旧页面点一下菜单拿到 404 就能自动刷新出菜单，而不需要手动 F5。如果插件列表没变（普通业务 404），不会重复拉菜单。
- **`40302` 强制改密码**：若业务码 `code === CODE_PASSWORD_CHANGE_REQUIRED`，把 `access.userInfo.mustChangePassword` 置为 `true`（若还不是 true 则调 `setUserInfo` 更新 store），从而弹出全局改密窗口；**故意不弹错误 toast**（改密说明文案放在弹窗内，不打断用户）。即使管理员在后台刚给用户重置了密码（本标签页是旧 profile），用户下一次操作接口也会立刻被拉回改密流程。
- **普通错误提示**：调用 `showErrorOnce(text)`。它内部有一个 `recentErrorKeys` 缓存（同一段文本短时间内只弹一次，`message.error` 使用固定 key `req-err:${text}` 去重），避免一个页面并发 5 个请求同时失败时屏幕弹出 5 条一模一样的红框。可通过在请求配置上传 `{ silent: true }`（类型 `ApiRequestConfig`）关闭单次请求的错误 toast，交由页面自行处理。公开认证接口的特定 401 也有静默豁免（`shouldSilentPublicAuthError`，避免登录失败被通用 toast 和表单提示重复报错）。

## 6. 并发 GET 请求去重（`pendingGetRequests`）

`apiGet` 在发起前计算一个请求键：

```ts
// getRequestKey: 对 params 做 key 排序后的稳定序列化
`${url}?${stableStringify(config?.params)}`
```

如果 Map `pendingGetRequests` 里已经有**完全相同 URL + params** 的在途请求 Promise，直接返回同一个 Promise 复用结果（不重复发 HTTP 请求）。请求 `finally` 结束后从 Map 删除。

:::warning 为什么切换语言必须调 `dropPendingGetDedupes()`？
去重 key 里**没有包含 `Accept-Language`**（语言在 header 里）。如果切换语言的瞬间有一个列表 GET 请求还在途中，新语言发起的请求会复用那个旧语言的在途 Promise，导致页面拿到中文数据却挂在英文界面上。因此语言切换流程会调用导出的 `dropPendingGetDedupes()` 清空去重表，强制发起带新语言头的请求（已经在途的旧请求仍会完成并写入自己的回调，但新请求不会复用它）。
:::

## 7. 跨标签页会话同步（`utils/auth-sync.ts`）

因为 Access Token **不存 localStorage**（`access` store 的 `persist` 配置了 `partialize` 只存 `accessCodes`，且 `version: 2` 迁移丢弃老版本存过的 token），新开一个标签页时内存里是没有 token 的。如果每个新标签页都各自调 `/auth/refresh`，严格的 Refresh Token 轮换 + 家族复用检测会把另一个标签页的会话踢下线。

解决方案是使用浏览器原生 **BroadcastChannel**：

- **频道名称**：固定常量 `'dragz-admin:auth'`（`CHANNEL_NAME`），同源下的各个标签页自动互通。
- **消息类型**：
  - `{ type: 'token', token }`：某标签页 `setAccessToken`（登录、自己刷新成功）时向所有其它标签页广播新 token。其它标签页收到后写入自己的内存 `accessToken`（不会反复广播，避免死循环 ping-pong）。
  - `{ type: 'token-request', id }` / `{ type: 'token-reply', id, token }`：新打开的标签页发起询问，存活的老标签页回复自己内存里的 token。新标签页最多等 **`PEER_TOKEN_TIMEOUT_MS = 200` 毫秒**——200ms 内收到 token 直接采用（不调 `/auth/refresh`），超时没人回复才自己调 `/auth/refresh`。
  - `{ type: 'logout' }`：任一标签页调用 `useAccessStore.clear()`（退出登录或会话彻底失效）时广播退出消息，其它标签页收到后同步清空会话跳回登录。
  - `{ type: 'access-changed' }`：服务端权限码、菜单或插件启用状态发生变化时广播，通知其它标签页同步刷新权限缓存。

`acquireAccessToken` 保证了同一个时刻多个标签页**最多只有一个真正去请求 `/auth/refresh`**，从而彻底解决了多标签互踢问题。

## 8. 登录失效事件

当刷新失败需要通知全局 UI 时，`request.ts` 的 `dispatchLoginExpiredOnce()` 会：

1. 检查防抖标志 `loginExpiredDispatched`（若已触发过且在 **2000ms** 冷却窗口内，直接忽略，防止多个并发请求失败后叠弹 5 个失效弹窗）；
2. 置位标志并设置 2 秒后复位的 `setTimeout`；
3. 在 `window` 上派发：
   ```ts
   new CustomEvent('admin:login-expired', { detail: preferences.app.loginExpiredMode })
   ```
   监听该事件的组件（如 `LoginExpiredModal` / 路由守卫）根据 `detail`（`'modal'` 或 `'page'`）决定展示内联重登弹窗还是跳转登录页。

## 9. 常用 API 模块约定（`src/api/`）

- **`auth.ts`**：`loginApi`（或对应函数）、`logoutApi`（注意登出后端路由是 Public，方便过期 token 也能登出清 Cookie）、`getProfileApi`、`getCodesApi`、`getMenusApi`、`changePasswordApi`、OAuth 相关接口等。公开认证端点通过 `isPublicAuthEndpoint` 从 401 静默重试中排除。
- **`system.ts`**：标准资源 CRUD 约定：
  - `GET /path`（分页参数 `{ page, pageSize, ... }`）
  - `POST /path`
  - `PUT /path/:id`
  - `PUT /path/:id/enabled`（请求体 `{ enabled }`）
  - `PUT /path/:id/visible`（请求体 `{ visible }`）
  - `DELETE /path/:id`
  - 注：`updateResourceStatusApi` 是保留的兼容别名，新代码建议直接使用启用状态专用方法。文件内还定义了通用 `ResourceRecord` 类型供 CRUD 组件使用。

自定义后端接口路径一律以 `/` 开头（相对于 `baseURL` `/api`，所以例如访问 `/api/auth/menus` 传 `' /auth/menus'` 去掉空格即 `'/auth/menus'`，不要传完整带 `/api` 的路径导致变成 `/api/api/...`）。
