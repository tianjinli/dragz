# 成员与邀请

在 dragz 中，「账号」与「租户成员」是两个概念：`sys_user` 是全局唯一的登录账号，`sys_tenant_member` 是「某账号加入某租户」的关系记录（携带成员在该租户内的角色、部门、岗位、状态）。邀请（`sys_tenant_invite`）则是让新账号或已有账号加入当前租户的途径之一。

## 1. 租户成员管理

- **菜单**：租户中心 → 租户用户（code：`system_member`，`route_path = /settings/members`，组件 `/system/member/index`）
- **接口前缀**：`/api/tenant/members`（注意不是 `/api/system/users`）

| 操作 | 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- | --- |
| 成员列表 | GET | `/api/tenant/members` | `system:member:query` | 查询当前租户成员，支持按昵称/账号等条件筛选 |
| 调整成员 | PUT | `/api/tenant/members/:id` | `system:member:update` | 调整角色集合、部门、岗位、启用状态等 |
| 移出成员 | DELETE | `/api/tenant/members/:id` | `system:member:delete` | 解除该账号与本租户的成员关系（不删除全局账号） |
| 邀请候选人查询 | GET | `/api/tenant/invite-candidates` | `system:member:invite` | 查找尚未加入本租户的可邀请账号 |

### 业务约束

1. **席位配额**：成员加入会消耗当前套餐的席位额度（`quota.seats`，默认免费版为 `100`）。超出配额时返回 HTTP `409` 和业务码 `40900`（`quota_exceeded`），见 [多租户与 SaaS 架构](/architecture/multi-tenant)。
2. **防越权分配角色**：给成员分配角色时同样受角色授权边界与套餐菜单边界约束；最后一个管理员的移除会被保护性拦截。
3. **移除 ≠ 删除账号**：从租户移出成员只删除或失效 `sys_tenant_member` 关系行，`sys_user` 全局账号仍然存在，仍可通过其它租户登录，或接受新邀请重新加入。

## 2. 成员邀请全流程

### 2.1 角色与菜单分工

「发起邀请」的权限按钮挂在「租户用户」页（`system_member`）下；「邀请列表与撤销」则挂在运维审计下的独立页面「邀请记录」（code `system_invite`，`route_path = /operations/invites`，组件 `/system/invite/index`）下。

这样拆分的目的是：可以只给某个管理员开通「邀请新成员」和「查看成员」权限，而不让他翻查全租户的邀请历史审计记录。

| 操作 | 方法 | 路径 | 权限码 | 挂载菜单 (`MenuCode`) |
| --- | --- | --- | --- | --- |
| 邀请记录列表 | GET | `/api/tenant/invites` | `system:invite:query` | `system_invite` |
| 发起邀请 | POST | `/api/tenant/invites` | `system:member:invite:create` | `system_member`（审计动作 `invite`） |
| 撤销/删除邀请 | DELETE | `/api/tenant/invites/:id` | `system:invite:delete` | `system_invite`（审计模块仍为 `system.member`） |

### 2.2 邀请链接与公开落地页

邀请不强制要求收信人已经有账号，完整流程如下：

1. 管理员在「租户用户」页点击邀请，填写目标邮箱等信息。若配置了可用默认 SMTP 网关，系统发送模板编码为 `tenant_member_invite` 的邀请邮件；即使邮件网关不可用，也可直接复制生成的邀请链接发给对方（未配置邮件时相关发送控件前置禁用或走链接方式）。
2. 系统生成包含随机 `token` 的邀请记录，有效期由配置项 **`security.inviteTtlHours`**（默认 `72` 小时）控制。注意该配置 `tenant_overridable = FALSE`，是平台级安全参数，租户不能在「租户设置」里自行调长有效期。
3. 受邀人打开前端静态公开路由 **`/auth/invite/:token`**：
   - 页面调用公开接口 `GET /api/auth/invites/:token` 预览邀请信息（租户名称、邀请人、有效期等）。预览接口限速 `sensitiveRateLimit = 20 次/分钟`。
   - **已有账号**：登录后点击接受，前端调用受保护接口 `POST /api/auth/invites/:token/accept`（限速 20/分钟），后端把当前登录账号写入成员关系。
   - **没有账号**：在落地页直接走 `POST /api/auth/invites/:token/register`（公开接口，限速 20/分钟），一步完成「注册全局账号 + 接受邀请加入租户」。这条路径绕开了自助注册开关，因为它自带有效邀请凭证。
4. 邀请过期、被撤销或已被接受后再次使用会被拒绝。`security.inviteTtlHours` 与 `mail.invite.baseUrl` 都在启动时被显式设为 `tenant_overridable = FALSE` 并清理已有租户覆盖值，防止租户绕过平台统一的安全/邮件域名策略。

## 3. 自助开通注册的限制

前端有静态页面 `/auth/register`，后端也有公开路由 `GET /api/auth/signup-status` 和 `POST /api/auth/register`（限速 `5 次/分钟`），但请注意：

- `registerHandler` 内部**硬编码关闭了开放注册**（注释明确写明：需要在部署需要开放注册时改代码开启）。
- 因此在默认代码下，访客访问 `/auth/register` 会看到未开放提示，提交返回失败。
- 平台超管要开通新租户，应使用「平台管理 → 租户管理」后台创建（见 [租户与套餐运营](/features/tenant-plan)）。

## 4. 相关表

| 表 | 作用 |
| --- | --- |
| `sys_tenant_member` | 租户-成员关系（角色通过关联表绑定） |
| `sys_tenant_invite` | 邀请凭证（token、邮箱、邀请人、过期时间、状态） |
| `sys_user_position` | 成员与岗位多对多关系 |
