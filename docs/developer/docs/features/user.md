# 用户管理

用户管理面向的是**平台级全局账号**（`sys_user` 表）。`sys_user` 本身**没有 `tenant_id` 列**——同一个账号可以通过 `sys_tenant_member` 加入多个租户。正因为如此，用户管理的全部接口都带 `Platform: true`，只能由平台超级管理员（`is_super_admin`）调用。

- **菜单**：平台管理 → 用户管理（code：`system_user`，`route_path = /platform/users`，组件 `/system/user/index`）
- **后端源码**：`backend/internal/httpapi/user.go`、`routes.go`

:::tip 租户内的人员管理在哪里？
如果你只想管理「当前租户里的成员」（加角色、调部门、移出租户），请使用「租户中心 → 租户用户」页面（`/settings/members`，接口前缀 `/api/tenant/members`），见 [成员与邀请](/features/member-invite)。不要把全局用户管理授权给普通租户角色。
:::

## 1. 核心字段与规则

`sys_user` 主要字段如下（完整字段见 [权限与租户表结构](/database/tables-core)）：

| 字段 | 含义与约束 |
| --- | --- |
| `username` | 全局唯一登录名 |
| `password_hash` / `password_usable` | 密码 bcrypt 哈希与密码可用标记（社交注册账号初始可能无可用密码），任何接口都不会返回哈希 |
| `nickname` / `avatar_file_id` | 昵称与头像文件 ID（关联 `sys_file.id`） |
| `email` / `mobile` / `birthday` / `bio` | 联系方式与个人资料，个人中心换绑邮箱/手机需验证码 |
| `gender` | `SMALLINT` 数值，与字典 `user_sex` 通过前端 `GENDER_CODE_TO_NUMBER` 映射（`unknown: 0`、`male: 1`、`female: 2`） |
| `is_super_admin` | 平台超管标记，拥有它即拥有全部权限并绕开权限码检查与 RLS |
| `enabled` | 账号启停；每次请求鉴权都会查库校验 `enabled`，禁用立即生效 |
| `must_change_password` | 下次登录强制改密标记；为 `true` 时除白名单外所有接口返回 `403 / 40302` |
| `token_version` | 令牌版本号；递增后所有已签发的 Access Token 立即失效（JWT `tv` 声明比对） |
| `tenant_id` | **不存在于 `sys_user`**，租户归属全部在 `sys_tenant_member` |

## 2. 权限与接口清单

| 操作 | 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- | --- |
| 分页查询用户 | GET | `/api/system/users` | `system:user:query` | 支持跨租户查看全局账号列表 |
| 用户详情 | GET | `/api/system/users/:id` | `system:user:detail` | 返回详情及其担任管理员等角色的租户信息 |
| 新增用户 | POST | `/api/system/users` | `system:user:create` | 创建全局账号 |
| 修改用户 | PUT | `/api/system/users/:id` | `system:user:update` | 修改昵称、邮箱、手机等资料 |
| 启停用户 | PUT | `/api/system/users/:id/enabled` | `system:user:status` | 请求体 `{ "enabled": true/false }`；禁用即无法登录与鉴权 |
| 删除用户 | DELETE | `/api/system/users/:id` | `system:user:delete` | **若账号仍属于任何租户（存在成员关系）会拒绝删除**，须先移出所有租户 |
| 重置密码 | POST | `/api/system/users/:id/reset-password` | `system:user:reset-password` | 管理员重置密码，通常配合强制改密标记 |
| 强制下线 | POST | `/api/system/users/:id/logout` | `system:user:force-logout` | 撤销该用户会话并提升令牌版本使 Access Token 失效 |
| 解绑社交账号 | DELETE | `/api/system/users/:id/social-bindings/:bindingId` | `system:user:social-unbind` | 删除指定社交绑定记录，审计动作为 `unbind_oauth` |
| 查看所属租户 | GET | `/api/system/users/:id/tenants` | `system:user:tenants` | 点击列表「成员关系数」列时弹窗展示该账号加入的租户 |

## 3. 常见业务规则

1. **删除前置校验**：`DeleteUser` 会检查该账号在 `sys_tenant_member` 中是否仍有未移除的成员关系，有则拒绝删除，避免产生孤儿成员记录。
2. **禁用与踢下线的区别**：
   - **强制下线**（`logout`）：结束当前登录会话（Refresh Token 失效、`token_version` 递增使 Access Token 失效），账号仍可重新登录。
   - **禁用**（`enabled=false`）：不仅当前会话失效，后续登录和带有效 JWT 的请求都会被拒绝（返回 `40105` 账号不可用或 `40301` 账号禁用）。
3. **社交解绑审计**：超管在用户详情里解绑第三方身份时使用 `system:user:social-unbind`，写入审计目录 `unbind_oauth`；普通用户自己在个人中心解绑走 `DELETE /api/auth/identities/:id`（见 [社交登录与绑定](/features/social-login)）。

## 4. 二次开发提示

- 新增用户相关接口时，凡是操作 `sys_user` 全局表的，都应加上 `Platform: true`，并设置 `MenuCode`（如需挂到用户管理页则默认从 `system:user:*` 推导为 `system_user` 即可）。
- 不要直接给 `sys_user` 增加 `tenant_id` 字段，否则会破坏「一个账号多租户成员关系」的模型。多租户隔离应落在 `sys_tenant_member` 或业务表上。
