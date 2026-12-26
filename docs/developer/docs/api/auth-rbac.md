# 认证与权限接口

本篇整理认证会话、个人资料、用户/部门/岗位/角色/菜单，以及租户成员与邀请相关接口。所有路由均来自 `backend/internal/httpapi/routes.go` 的真实声明。

标记说明：
- **公开**：`Public: true`，无需 Token。
- **登录**：需 `Authorization: Bearer` 有效令牌，无特定权限码要求。
- **平台**：`Platform: true`，要求平台身份（超管/平台操作员），普通租户管理员不可调用。

## 1. 登录、刷新与 OAuth（公开为主）

| 方法 | 路径 | 权限/守卫 | 说明与限流 |
| --- | --- | --- | --- |
| POST | `/api/auth/login` | 公开 | 账号密码登录；限流 `loginRateLimit`（10）；记审计 `auth.session.login` |
| GET | `/api/auth/captcha` | 公开 | 获取图形验证码（`captchaId` + 图片）；限流 `loginRateLimit` |
| GET | `/api/auth/login-challenge` | 公开 | 获取登录前挑战参数（按部署开启的挑战策略返回） |
| POST | `/api/auth/refresh` | 公开 | 用 HttpOnly Cookie（或 body `refreshToken`）刷新令牌；限流 `60`；记审计 `auth.session.refresh` |
| POST | `/api/auth/logout` | 公开 | Cookie 认证登出（保证 Access Token 过期后仍能结束会话）；记审计 `auth.session.logout` |
| GET | `/api/auth/providers` | 公开 | 获取登录页可用的认证方式/提供方列表（更多社交登录路由见第 3 节） |
| GET | `/api/auth/tenant-context` | 公开 | 根据当前请求 Host/上下文解析租户信息（域名/slug 命中结果） |
| GET | `/api/auth/signup-status` | 公开 | 查询平台是否开放自助注册及当前注册限制 |

### 登录请求与响应示例

`POST /api/auth/login` 请求体（`loginRequest`）：

```json
{
  "username": "admin",
  "password": "Dragz123",
  "captchaId": "",
  "captchaCode": "",
  "deviceId": "web-macbook-01",
  "deviceName": "Chrome on macOS"
}
```

成功时 `data` 为 `tokenResponse`：

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "accessToken": "eyJhbGciOiJIUzI1NiIs...",
    "tokenType": "Bearer",
    "expiresIn": 900,
    "refreshExpiresIn": 604800
  }
}
```

同时响应通过 `Set-Cookie` 写入 HttpOnly 刷新 Cookie。`deviceId` 用于多设备会话列表聚合与「按设备踢出」，不传时服务端生成或按默认设备处理。

## 2. 个人中心与登录态信息（登录即可）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/auth/profile` | 获取当前用户资料、角色、权限码、`isSuperAdmin`、`mustChangePassword`、`tenantId` 与可切换租户列表 `tenants` |
| PUT | `/api/auth/profile` | 修改昵称、头像 ID、性别、生日、简介等个人资料；审计 `auth.profile.update` |
| POST | `/api/auth/avatar` | 上传个人头像（**登录即可**，不要求 `system:file:upload` 权限）；审计 `auth.profile.upload` |
| POST | `/api/auth/contact/send-code` | 换绑邮箱/手机号发送验证码；审计 `auth.contact.execute` |
| PUT | `/api/auth/email` | 修改绑定邮箱（校验验证码）；审计 `auth.contact.change_email` |
| PUT | `/api/auth/mobile` | 修改绑定手机号（校验验证码）；审计 `auth.contact.change_mobile` |
| POST | `/api/auth/change-password` | 修改密码（校验旧密码或短信/邮件验证流程）；审计 `auth.password.change_password` |
| POST | `/api/auth/verify-password` | 校验当前密码（敏感操作二次确认，如解绑/换绑）；审计 `auth.password.execute` |
| GET | `/api/auth/codes` | 获取当前用户在当前租户上下文中的权限码数组（前端按钮权限） |
| GET | `/api/auth/menus` | 获取当前用户可见菜单树（已按角色授权、菜单 `enabled`/`visible` 与套餐边界过滤） |
| POST | `/api/auth/switch-tenant` | 切换当前登录租户，签发带新 `tenant_id` 的令牌对；审计 `auth.session` |

`GET /api/auth/profile` 响应中 `gender` 为数值（`int8`，0/1/2），`permissions` 为当前生效权限码列表，`homePath` 为登录后的首页路径。

## 3. 自助注册、邀请与社交身份

### 3.1 自助注册与邀请

| 方法 | 路径 | 权限/守卫 | 说明与限流 |
| --- | --- | --- | --- |
| POST | `/api/auth/register` | 公开 | 自助开通租户/注册账号；限流 `5`；审计 `auth.session` 组 |
| GET | `/api/auth/invites/:token` | 公开 | 按明文邀请 token 查询邀请详情（角色名、部门名、邀请人）；限流 `sensitiveRateLimit`（20） |
| POST | `/api/auth/invites/:token/register` | 公开 | 受邀新用户注册账号并接受邀请；限流 `sensitiveRateLimit` |
| POST | `/api/auth/invites/:token/accept` | **登录** | 已登录用户接受邀请加入租户；限流 `sensitiveRateLimit` |

### 3.2 社交登录与身份绑定

| 方法 | 路径 | 权限/守卫 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/auth/providers` | 公开 | 公开登录方式列表（含启用的第三方登录入口） |
| GET | `/api/auth/oauth/:id/start` | 公开 | 发起 OAuth 跳转（生成 PKCE state/verifier，支持 `?returnPath=` 安全回跳路径）；限流 `loginRateLimit` |
| GET | `/api/auth/oauth/:id/callback` | 公开 | OAuth 授权回调（GET query `code`/`state`/`error`）；限流 `loginRateLimit` |
| POST | `/api/auth/oauth/:id/callback` | 公开 | OAuth `form_post` 回调（Apple/部分企业微信场景表单 POST，读取 `FormValue`）；限流 `loginRateLimit` |
| POST | `/api/auth/oauth/exchange` | 公开 | 用一次性 exchange 凭证换正式 Token（前端回调页兑换）；限流 `loginRateLimit` |
| POST | `/api/auth/oauth/bind` | 公开 | 社交身份绑定/登录合并（携带绑定票据）；限流 `loginRateLimit` |
| GET | `/api/auth/identities` | 登录 | 列出当前用户已绑定的社交账号身份列表 |
| DELETE | `/api/auth/identities/:id` | 登录 | 解绑指定社交身份（保护最后一个可用登录方式，避免账号无法登录） |

## 4. 用户管理（全局账号，`Platform` 控制台）

`sys_user` 是跨租户全局账号，这些接口全部声明 **`Platform: true`**。租户内的人员管理请用第 8 节的 `/api/tenant/members`。

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/users` | `system:user:query` | 分页查询用户（`page`/`pageSize`/`keyword`/`departmentId`/`enabled`/`socialBound` 等）；平台超管可跨租户 |
| GET | `/api/system/users/:id` | `system:user:detail` | 用户详情 |
| GET | `/api/system/users/:id/tenants` | `system:user:tenants` | 查询该账号所属租户列表及在哪些租户担任管理员 |
| POST | `/api/system/users` | `system:user:create` | 新建用户 |
| PUT | `/api/system/users/:id` | `system:user:update` | 修改用户资料 |
| PUT | `/api/system/users/:id/enabled` | `system:user:status` | 启用/禁用用户 |
| DELETE | `/api/system/users/:id` | `system:user:delete` | 删除用户（若仍存在于任何 `sys_tenant_member` 中会被拒绝，需先移出全部租户） |
| POST | `/api/system/users/:id/reset-password` | `system:user:reset-password` | 重置密码；请求体 `{ "password": "...", "mustChangePassword": true }` |
| POST | `/api/system/users/:id/logout` | `system:user:force-logout` | 强制下线（吊销该用户全部刷新令牌并提升会话失效标记） |
| DELETE | `/api/system/users/:id/social-bindings/:bindingId` | `system:user:social-unbind` | 管理员解绑指定用户的社交绑定（审计动作 `unbind_oauth`） |

## 5. 部门与岗位

部门与岗位均为**租户内对象**（无 `Platform` 标记，受 `tenant_id` 与数据权限约束）：

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/departments` | `system:department:query` | 部门列表/树（支持 `keyword`、`enabled` 查询参数） |
| POST | `/api/system/departments` | `system:department:create` | 新建部门 |
| PUT | `/api/system/departments/:id` | `system:department:update` | 修改部门（移动父级会重算子树 `ancestors`） |
| PUT | `/api/system/departments/:id/enabled` | `system:department:status` | 启用/停用部门 |
| DELETE | `/api/system/departments/:id` | `system:department:delete` | 删除部门（有子部门或成员引用时拒绝） |
| GET | `/api/system/positions` | `system:position:query` | 岗位列表 |
| POST | `/api/system/positions` | `system:position:create` | 新建岗位 |
| PUT | `/api/system/positions/:id` | `system:position:update` | 修改岗位 |
| PUT | `/api/system/positions/:id/enabled` | `system:position:status` | 启用/停用岗位 |
| DELETE | `/api/system/positions/:id` | `system:position:delete` | 删除岗位 |

## 6. 角色与菜单

| 方法 | 路径 | 权限码 / AnyOf | 平台限制 | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/system/roles` | `system:role:query` | — | 角色列表（`keyword`、`enabled`） |
| POST | `/api/system/roles` | `system:role:create` | — | 新建角色 |
| PUT | `/api/system/roles/:id` | `system:role:update` | — | 修改角色名称、备注、`dataScope` 等 |
| PUT | `/api/system/roles/:id/enabled` | `system:role:status` | — | 启停角色 |
| DELETE | `/api/system/roles/:id` | `system:role:delete` | — | 删除角色（`is_system` 或已绑定用户的角色受保护） |
| GET | `/api/system/roles/:id/grants` | `system:role:grants` | — | 获取角色已授权的菜单 ID 集合与数据权限配置 |
| PUT | `/api/system/roles/:id/grants` | `system:role:grant` | — | 保存角色授权（菜单勾选 + 数据范围/自定义部门） |
| GET | `/api/system/menus` | `AnyOf: system:menu:query` 或 `system:role:query` | 否（非超管由 Handler 按套餐/授权范围裁剪返回树） | 菜单列表/树，供菜单管理页与租户角色授权抽屉共用 |
| POST | `/api/system/menus` | `system:menu:manage` | 是 | 新建菜单/按钮行 |
| PUT | `/api/system/menus/:id` | `system:menu:update` | 是 | 修改菜单属性 |
| PUT | `/api/system/menus/:id/enabled` | `system:menu:status` | 是 | 启用/停用菜单 |
| PUT | `/api/system/menus/:id/visible` | `system:menu:visible` | 是 | 设置菜单是否在侧边栏显示（`visible`） |
| DELETE | `/api/system/menus/:id` | `system:menu:delete` | 是 | 删除菜单（存在子菜单时拒绝） |

注意按钮权限行 `sys_menu.code` 存放权限码；前端角色抽屉勾选了按钮即写入 `sys_role_menu`。

## 7. 下拉选项（AnyOf 多码放行）

这些只读选项接口用 `AnyOf` 让多个业务页面都能加载下拉框，而不必给无关角色硬塞查询权限：

| 方法 | 路径 | 任一满足权限码（AnyOf） |
| --- | --- | --- |
| GET | `/api/system/options/departments` | `system:department:query`、`system:role:query`、`system:role:update`、`system:role:grant`、`system:role:grants`、`system:member:query`、`system:member:invite`、`system:member:update` |
| GET | `/api/system/options/positions` | `system:position:query`、`system:member:query`、`system:member:invite`、`system:member:update` |
| GET | `/api/system/options/roles` | `system:role:query`、`system:member:query`、`system:member:invite`、`system:member:update` |
| GET | `/api/tenant/options/members` | `system:member:query`、`system:department:query`、`system:department:create`、`system:department:update` |

## 8. 租户成员与邀请记录

以下接口在**当前登录租户**上下文内操作（有 RLS 隔离），权限码带 `MenuCode`（如 `system_member`、`system_invite`）以绑定归属菜单：

| 方法 | 路径 | 权限码（MenuCode） | 说明 |
| --- | --- | --- | --- |
| GET | `/api/tenant/members` | `system:member:query`（`system_member`） | 当前租户成员列表（关联角色、部门、岗位） |
| PUT | `/api/tenant/members/:id` | `system:member:update`（`system_member`） | 修改成员部门、角色、岗位、`is_tenant_admin` 等（保护最后一个租户管理员） |
| DELETE | `/api/tenant/members/:id` | `system:member:delete`（`system_member`） | 将用户移出当前租户（删除 `sys_tenant_member` 并撤销该租户下会话，不删全局 `sys_user`） |
| GET | `/api/tenant/invites` | `system:invite:query`（`system_invite`） | 当前租户邀请记录列表 |
| GET | `/api/tenant/invite-candidates` | `system:member:invite`（`system_member`） | 邀请候选查询（如查询已存在但尚未加入本租户的账号） |
| POST | `/api/tenant/invites` | `system:member:invite:create`（`system_member`） | 创建并发送邀请（邮件发送依赖邮件渠道配置） |
| DELETE | `/api/tenant/invites/:id` | `system:invite:delete`（`system_invite`） | 撤销指定邀请 |

更多菜单与权限码如何映射到页面，见 [RBAC 与数据权限](/architecture/rbac-datascope) 与 [功能清单与菜单地图](/guide/feature-list)。
