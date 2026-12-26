# 登录权限与插件问题

本篇整理登录失败、权限不生效、菜单不显示、租户隔离异常与插件启用/卸载报错。

## 1. 登录失败、401 与无限刷新循环

### 账号密码正确却返回 40101 / 40105

| 业务码 | 含义 | 排查与解决 |
| --- | --- | --- |
| `40101` | 用户名或密码错误 | 确认当前连的是哪个库：Docker Compose 默认库是 `dragz_admin`（种子 `admin / Dragz123`），而 `admin-api.local.yaml` 默认连 `dragz_clean_local`；若两套库混了，账号自然不存在 |
| `40105` | 账号不可用（`errors.account_unavailable`） | 检查 `sys_user.enabled` 是否为 false、`locked_until` 是否在未来（连续输错密码触发临时锁定，可等锁定期过或管理员在后台重置/解锁） |
| 登录响应里 `must_change_password: true` 后请求全 403 | 被管理员重置密码后标记了强制改密 | 只能先调 `POST /api/auth/change-password` 改密码；改完重新登录（此时业务码 `40302` 为正常拦截，前端已做特殊跳转） |

### Token 过期与自动刷新相关错误码

| 业务码 | 前端行为 | 什么时候会异常卡住 |
| --- | --- | --- |
| `40110`（Access Token 过期） | 前端自动调 `/api/auth/refresh` 刷新并重试原请求（请求对象标记 `_retried` 防死循环） | 如果浏览器禁用了第三方/同站 Cookie，或 HTTPS 站点配置 `CookieSecure: true` 却用 HTTP 访问导致 `ua_refresh_token` Cookie 根本没写进去 → 刷新失败跳登录。检查 Cookie 面板和 `Auth.CookieSecure` |
| `40111`（需要重新登录） | 触发登录过期事件（默认 `page` 模式跳登录页；可配 `'modal'` 弹窗），2 秒窗口内去重 | 多标签页下 BroadcastChannel `dragz-admin:auth` 会在 200ms 超时窗口内向同伴标签请求最新 token；若旧标签页会话被全局吊销（改密/封号）则必须重登 |
| `40320` | 刷新成功后前端执行 `window.location.reload()` 重新拉权限上下文 | 若刷新后仍持续返回 `40320`，检查当前账号在当前租户下是否已被停用成员资格或被移除角色 |

### 社交登录（OAuth）回调失败

- **提示私网地址或 HTTP 端点不被允许**：生产 `AllowDevSecrets: false` 时 OAuth 端点必须为公网 `https://`，且不允许指向私网 IP；本地调试 `AllowDevSecrets: true` 才放开。
- **回调后提示 `state` 无效或过期**：OAuth `state`（含 PKCE verifier）存于短期缓存/会话，长时间停在授权页再回调或跨浏览器窗口回调会失效，重新点登录按钮发起即可。
- **回调域名 `redirect_uri` 不匹配**：第三方平台后台登记的回调地址必须与 `sys_social_provider.callback_url` 完全一致（含 `https`、端口和路径 `/api/auth/oauth/:id/callback`）。
- **登录后没有权限**：社交登录只是认证方式之一，新社交身份首次登录若未绑定已有账号，其获得的账号权限仍取决于所在租户与角色分配。

## 2. 权限码与按钮不生效

### 菜单能看到，但按钮不见或接口报无权限

dragz 的按钮权限是**菜单表里的 `type='button'` 行**，不是前端硬编码隐藏就万事大吉：

1. 接口侧：路由声明了 `Permission: "xxx:yyy:zzz"`，后端每次请求都会校验当前用户权限码集合（超管除外），前端隐藏按钮**不能**绕过接口鉴权。
2. 前端按钮显隐使用 `hasAccessByCodes` 检查当前权限码数组（注意：它**不支持通配符 `'*'`**，超管也是后端直接把全量权限码或对应权限下发，前端别依赖 `'*'` 匹配）。
3. 刚给角色勾选了按钮权限但页面没反应：重新进入页面或刷新，确保 `GET /api/auth/codes` 返回了最新权限码；插件刚安装/卸载导致接口 404 时，前端有 2 秒节流的 `plugin-sync` 自动同步机制，但普通角色改授权通常需要重新拉取用户权限数据。

### 权限码命名含冒号导致前端翻译/显示异常

前端 i18next 配置了 `nsSeparator: false`（因为权限 key 如 `perm.system:user:create` 本身含 `:`）。自己新增权限 key 时遵循 `资源:对象:动作` 三段式，并在 `src/locales/zh.json` / `en.json` 的 `perm` 命名空间下补齐翻译，跑 `pnpm check:i18n` 校验。

### `AnyOf` 与 `Platform` 的区别

- 非 `Platform` 接口只查权限码：把菜单/按钮权限授给角色并保存 `sys_role_menu` 即可。
- 标了 **`Platform: true`** 的接口（如用户管理 `/api/system/users`、套餐管理 `/api/platform/plans`、会员平台账号 `/api/member/accounts`）即使租户管理员角色被手工塞了同名权限码，后端平台身份守卫仍会拒绝。**不要把平台菜单随便开放给普通租户角色**——实际上引导 SQL 已把平台管理类菜单（`system_user`、`system_menu`、`system_dict` 等）移到 `platform` 目录并移除了它们的套餐与非超管角色授权。

## 3. 菜单不显示、路由 404 或点菜单空白

### 菜单不显示：按检查清单逐项排查

侧边栏菜单必须**同时满足**以下所有条件（缺一不可）：

1. `sys_menu.enabled = TRUE` 且 `deleted_at IS NULL`（注意：`visible` 只控制显不显示，`enabled=FALSE` 直接不可用；`visible=FALSE` 是「隐藏菜单但可直达」，如 7 个配置页 Tab 子菜单和执行日志）。
2. 当前用户在 `sys_role_menu` 中拥有该菜单授权，或者具备超管/平台操作员身份。
3. 菜单类型不是 `button`（`type` 为 `directory` 或 `page`）。
4. **租户套餐边界（`sys_plan_menu`）允许**：非超管租户里的角色授权界面只显示套餐范围内的菜单，超管/套餐未包含的菜单即使授给角色也会被套餐边界过滤（详见 [RBAC 与数据权限](/architecture/rbac-datascope)）。
5. 目录节点（`directory`）下有可见子菜单：空目录文件夹不会出现在侧边栏。
6. 插件菜单所属插件在 `sys_plugin` 中为 `enabled = TRUE`，且插件已通过启动同步写入菜单。

### 侧边栏点进去白屏或 404，但后端菜单返回了

说明 `sys_menu.component` 在前端 `src/router/page-map.tsx` 的键映射表里找不到对应值！

- 前端动态路由把后端菜单的 `component` 字符串映射到真实 React 组件，**必须在 `page-map.tsx` 中预先静态声明**（例如 `'/system/user/index'`、`'/system/plugin/index'`、`'/system/menu/index'`）。它**不支持**任意运行时字符串动态 import。
- 检查后端返回的 `component` 字符串是否与 `page-map.tsx` 中的 key 一字不差（含前导斜杠）。
- 当前内置核心固定路由（`/analytics`、`/profile`、`/messages/mine`、`/operations/job-logs`）由 `CachedViews.tsx` 的固定应用路由机制处理（`menu-utils.tsx` 的 `isFixedAppRoute`），不走普通 `sys_menu` 表驱动；其中 `/operations/job-logs` 额外受 `system:job-log:query` 等权限码守卫。

## 4. 数据权限与多租户「数据不见了」

### 列表只能看到部分数据（行数比预期少）

1. **RLS 租户隔离**：业务查询自动附加 `tenant_id = app_current_tenant_id()`。确认你请求上下文里的 `tenant_id` 是你期望的那个租户（JWT 里的 `tenant_id` 决定上下文；调 `POST /api/auth/switch-tenant` 后再看请求是否带上了新签发的 Access Token）。
2. **角色数据范围 `data_scope`**：角色 `data_scope` 不是「全部数据」时，部门/成员/岗位查询会按用户所在部门或 `sys_role_department` 自定义部门集合过滤（部门还会带上 `ancestors` 子树逻辑）。检查该成员所属角色的「数据权限」设置。
3. **`enabled = false`**：成员在 `sys_tenant_member.enabled` 或 `sys_role.enabled` 被停用时，该租户身份/角色立即失效。

### 换租户后提示无权限或会话被踢

- `POST /api/auth/switch-tenant` 要求目标租户在 `sys_tenant_member` 中对你存在且 `enabled = true`，同时 `sys_tenant.enabled = true`。
- 目标租户若处于套餐到期后的特殊宽限/停用状态，订阅状态守卫可能限制部分写操作或登录访问，检查 `sys_tenant_subscription.status` 与 `grace_ends_at`。

## 5. 插件启用、停用与卸载问题

### 启用插件时报「权限没有归属菜单」或依赖错误

- **依赖未启用**：如 `member` 声明 `DependsOn: ["system"]`，依赖插件未启用时不能启用它（虽然 `system` 是内置插件，第三方插件间依赖同理）。先按依赖拓扑顺序启用上游插件。
- **依赖图成环**：`kernel.Build` / 插件中心会检测 `DependsOn` 循环依赖并拒绝。
- **路由权限找不到 `MenuCode` 菜单**：
  - 插件路由 `Permission` 对应的按钮需要挂在 `MenuCode` 指向的页面菜单下。请确保插件 `Meta.Menus` 声明了 `Code` 与该 `MenuCode` 一致的 `page` 菜单，并且路由 `MenuCode` 不要写错。
  - 如果是插件迁移后手工删了 `sys_menu` 里的页面行（软删除 `deleted_at` 也算找不到！因为索引查询过滤 `deleted_at IS NULL`），重新启用插件让菜单同步重建，或把误删行 `deleted_at` 恢复为 NULL。
- **菜单组件映射测试失败**：`TestPluginMenuComponentsMapped`（`plugins/all/pages_test.go`）要求所有插件声明的菜单 `Component` 在宿主前端 `page-map.tsx` 里有映射。插件没带前端或没通过组装工具合并 `page-map` 时测试直接失败；若是纯后端无页面插件，把 `Meta.Menus` 置空（只提供无菜单接口/任务），或补齐前端页面与 `page-map` 条目。

### 插件启用了，但定时任务或 WebSocket 没跑

- 插件 `Start` 只在「插件处于 `enabled = true` 状态」时被拉起；刚在管理页启用后如果服务没重启，检查插件 `Start` 是否报错写进了 `sys_plugin.last_error`。
- `notice` 的定时发布有两个触发点：Cron 任务 `notice.publish_due`（依赖 `jobs-runner` 进程在线且能消费 `platform` 队列）和插件内 30 秒调度器（推送 WebSocket 时要求 `ctx.WS != nil`）。如果 `jobs-runner` 没启动，且公告又依赖分钟级队列触发，要检查 `jobs-runner` 容器/进程健康状态。

### 卸载插件会删表/删数据吗？

- `NoUninstall: true` 的插件（如 `member`）调用卸载接口会被直接拒绝。
- 普通插件卸载主要是停用并清理托管菜单/按钮和授权关系，**不会**自动执行 `DROP TABLE` 清空业务数据；除非插件显式声明了卸载清表列表（`DropTables`）。`notice` 的 `DropTables` 为空，公告核心表不会因卸载而删除。
- 源码层面的卸载（彻底从二进制移除一个插件）与运行时卸载是两回事：源码移除必须同步去掉插件注册代码、菜单残留清理和 `page-map` 映射，否则启动同步会报 unresolved 错误（见 [独立打包与交付](/plugin/package)）。

## 6. 跨标签页登录状态不同步

前端通过 `BroadcastChannel('dragz-admin:auth')` 在同源多标签页之间同步：
- `setAccessToken` 会广播新 token；`adoptAccessToken`（刷新接口回包时的被动采纳）不会重复广播，避免广播风暴。
- 新打开的标签页发现本地没 token 时发送 `token-request`，老标签页在 **200ms**（`PEER_TOKEN_TIMEOUT_MS`）内回复 `token-reply`。
- 如果一个标签页点了退出登录，广播 `logout` 会让其它标签页一并退出。如果你打开了多个域名入口（`localhost:5279` 与 `127.0.0.1:5279`），它们**不同源**，localStorage 和 BroadcastChannel 互不共享，会出现一个登了另一个没登的现象——统一用同一个域名访问即可。
