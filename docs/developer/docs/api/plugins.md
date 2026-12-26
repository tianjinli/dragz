# 业务插件接口

当前源码仓库内置了两个非系统核心插件示例：`notice`（通知公告）与 `member`（会员中心）。它们的接口由各自包的 `Routes()` 声明，编译进 `admin-api` 二进制，随插件在数据库中的 `enabled` 状态生效。

:::info 插件停用时的接口表现
插件被停用后，其路由守卫与生命周期按内核与插件中心的停用策略处理（`enabled = false` 持久化在 `sys_plugin`）；前端菜单在下次同步时隐藏对应入口，页面加载时若遇到 404 会触发节流插件状态同步（见 [请求层与会话同步](/frontend/request-auth)）。重启服务后只有 `enabled = true` 且依赖满足的插件会自动 `Start()`。
:::

## 1. `notice` 插件接口（15 条）

`notice` 的路由分两组：管理端公告接口（有权限码，归属菜单 `MenuCode: "system_notice"`）和用户端「我的消息/通知中心」接口（**登录即可**，不带权限码，所以不生成按钮权限）。

### 1.1 公告管理（归属菜单 `system_notice`）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/system/notices` | `system:notice:query` | 分页查询公告/通知列表（按类型、状态、标题关键字过滤） |
| GET | `/api/system/notice-targets` | `system:notice:targets` | 查询定向发送可选目标（用户、部门、角色候选） |
| GET | `/api/system/notices/:id` | `system:notice:detail` | 公告详情（含富文本正文与目标配置） |
| POST | `/api/system/notices` | `system:notice:manage` | 新建公告（草稿或直接发布） |
| PUT | `/api/system/notices/:id` | `system:notice:update` | 修改公告内容/定时发布时间/目标 |
| POST | `/api/system/notices/:id/publish` | `system:notice:publish` | 立即发布公告 |
| POST | `/api/system/notices/:id/revoke` | `system:notice:revoke` | 撤回已发布公告（受可撤回窗口 `revokeWindowMinutes` 配置约束，默认 5 分钟，`0` 为不限时） |
| DELETE | `/api/system/notices/:id` | `system:notice:delete` | 删除公告（软删除） |
| POST | `/api/system/notifications/test` | `system:notification:test` | 发送测试通知（验证 WebSocket 实时推送与消息中心链路） |

### 1.2 我的公告与消息中心（登录即可）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/system/my-notices` | 当前登录用户可见的公告/通知列表（按 `target_type`/`target_ids` 匹配当前用户及其部门、角色） |
| GET | `/api/system/my-notices/:id` | 查看某条公告详情（校验接收范围） |
| POST | `/api/system/my-notices/:id/read` | 标记某条公告为已读（写 `sys_notice_read`） |
| GET | `/api/system/my-notifications` | 当前用户的消息中心通知列表（`sys_notification`） |
| POST | `/api/system/my-notifications/read-all` | 当前用户全部通知一键标记已读 |
| POST | `/api/system/my-notifications/:id/read` | 标记指定一条通知为已读 |

### 关键业务约束

- `notice_type` 归一化规则：
  - `notification`（定向通知）：`targetType` 支持 `user` / `department` / `role`，`targetIds` 非空且必须经 `ctx.Auth.ValidateNoticeTargets` 校验在当前租户内合法。
  - `announcement`（普通公告，兼容旧值 `notice` 或空串）：强制 `targetType = "all"`、`targetIDs = []`。
- 富文本正文最大 **1 MiB**（`1 << 20` 字节），标题最长 **255 字符**。
- 定时发布由每分钟 Cron 任务 `notice.publish_due`（种子任务 ID 7，Cron `* * * * *`）扫描到期公告执行；插件 `Start` 内还有一个 30 秒间隔的调度器（`ctx.WS != nil` 时推送实时通知），两者都会检查插件是否处于启用状态。

功能说明与配置项详见 [通知公告与消息](/features/notice)。

## 2. `member` 插件接口（22 条）

`member` 插件 `Meta` 设置了 `NoUninstall: true`、`DependsOn: ["system"]`、`Order: 200`。它的 22 条路由分成**租户内会员运营**（14 条，带权限码）和**平台会员账号管理**（8 条，`Platform: true` 且**不带权限码**）两类。

### 2.1 租户会员与等级（14 条，受权限码保护）

| 方法 | 路径 | 权限码 | MenuCode | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/api/member/members` | `member:user:query` | `member_list` | 分页查询当前租户的会员档案（关联等级、成长值、积分） |
| GET | `/api/member/members/:id` | `member:user:detail` | `member_list` | 查询会员详情 |
| GET | `/api/member/members/:id/ledger` | `member:user:detail` | `member_list` | 查询该会员的积分/成长值变动流水（复用 `detail` 权限码） |
| POST | `/api/member/members` | `member:user:create` | `member_list` | 在当前租户下创建会员（关联或新建 `member_user`） |
| PUT | `/api/member/members/:id` | `member:user:update` | `member_list` | 修改会员昵称、备注等资料 |
| PUT | `/api/member/members/:id/enabled` | `member:user:status` | `member_list` | 启用/停用当前租户下的会员资格 |
| DELETE | `/api/member/members/:id` | `member:user:delete` | `member_list` | 移除当前租户下的会员关系（或软删，按业务层规则） |
| POST | `/api/member/members/:id/adjust` | `member:user:adjust` | `member_list` | 手动调整积分/成长值并记流水（权限码生成 `adjust` 动作） |
| GET | `/api/member/levels` | `member:level:query` | `member_level` | 等级列表 |
| POST | `/api/member/levels` | `member:level:create` | `member_level` | 新建等级 |
| PUT | `/api/member/levels/:id` | `member:level:update` | `member_level` | 修改等级门槛、倍率、折扣、权益 |
| PUT | `/api/member/levels/:id/enabled` | `member:level:status` | `member_level` | 启停等级 |
| PUT | `/api/member/levels/:id/default` | `member:level:default` | `member_level` | 设为默认等级 |
| DELETE | `/api/member/levels/:id` | `member:level:delete` | `member_level` | 删除等级 |

手动调整请求体（`adjustMemberRequest`）：

```json
{
  "pointsDelta": 100,
  "growthDelta": 50,
  "remark": "活动补偿"
}
```

`pointsDelta` 与 `growthDelta` 不能同时为 0；成长值变化后按当前等级门槛重算等级。等级列表和会员菜单挂载位置为：
- 目录 `member`（`/settings/member`，父目录 `settings` 即「租户中心」）
  - `member_list`（`/member/list`，组件 `/member/list`）
  - `member_level`（`/member/level`，组件 `/member/level`）
- `member_account`（`/platform/members`，组件 `/member/accounts`，父目录 `platform` 即「平台管理」）

### 2.2 平台会员账号管理（8 条，`Platform: true` 且无权限码）

这些接口面向平台操作员管理全局 `member_user` 账号，声明了 `Platform: true` 但**没有 `Permission` 字段**，因此：
- 只有平台超管/平台操作员能调用，普通租户管理员即使有 `member:*` 权限也无法访问；
- **不会自动生成对应的 `button` 权限行**（前端菜单权限码列表里也不会出现 `member:account:*`）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/member/accounts` | 平台分页查询全局会员账号 |
| POST | `/api/member/accounts` | 平台直接创建会员账号 |
| GET | `/api/member/accounts/:id` | 查询会员账号详情（含各租户会员身份摘要） |
| PUT | `/api/member/accounts/:id` | 修改全局会员资料（昵称、邮箱等） |
| PUT | `/api/member/accounts/:id/mobile` | 修改会员绑定手机号（校验唯一性） |
| PUT | `/api/member/accounts/:id/enabled` | 启用/禁用会员全局账号 |
| DELETE | `/api/member/accounts/:id` | 删除/注销全局会员账号（按引用保护规则） |
| DELETE | `/api/member/accounts/:id/social-bindings/:bindingId` | 解绑会员的社交登录绑定 |

### 会员计分公式与专用错误码

消费获得积分与成长值的计算公式（在消费上下文调用，插件内通过 `recover`/错误吞没保证不阻断主交易，并在显式 RLS 绕过事务中处理跨租户写入）：

```text
points  = floor(amountFen * pointsPerYuan * levelPointsRate / 100)
growth  = floor(amountFen * growthPerYuan  / 100)
```

- `amountFen`：消费金额（分）；`levelPointsRate` 为等级积分倍率百分比（如 `100` 表示 1 倍，`120` 表示 1.2 倍）。

`member` 专用业务错误码：

| 错误码 | 标识/场景 | 说明 |
| --- | --- | --- |
| `40001`–`40004` | 参数校验类 | 调整量全 0、缺少必填字段、分页或数值参数非法等 |
| `40401` / `40402` | 资源不存在 | 会员（或租户会员关系）不存在 / 等级不存在 |
| `40901` | 通用冲突 | 状态冲突或重复创建 |
| `40902` | `level_in_use` | 等级已被会员使用，不可删除 |
| `40903` | `insufficient_points` | 扣减后积分不足（不允许扣成负数） |
| `40904` | `mobile_taken` | 手机号已被其他会员占用 |
| `40905` | `level_code_exists` | 同租户下等级 `code` 重复 |
| `40906` | `level_growth_exists` | 同租户下 `min_growth` 门槛重复 |
| `40907` | `default_level_conflict` | 默认等级唯一性冲突 |
| `40908` | `in_use` | 资源被引用占用 |
| `40909` | `last_login_method` | 解绑的是最后一个可用登录方式（如未设密码的社交账号） |
| `40910` | `email_taken` | 邮箱已被其他会员占用 |
| `50000` | 内部错误 | 未预期服务端异常（具体 message 经 i18n） |

完整功能说明见 [会员中心](/features/member)。

## 3. 自己新增插件接口时如何出现在这里

1. 在插件包的 `Routes() []plugin.Route` 中声明 `Method`、`Path`（以 `/api/` 开头）、`Permission`、`MenuCode`、`AuditModule`/`AuditAction`。
2. 如果希望前端侧边栏出现入口：在 `Meta.Menus` 声明页面 `Menu`（`Code` 与路由 `MenuCode` 对应，`Component` 指向前端 `src/pages/` 下的目录键），并在前端 `src/pages/...` 提供页面组件；若通过 `pack-plugin`/`assemble-plugin` 交付，组装工具会自动把 `page-map` 条目和 locale 合并进主工程。
3. 自定义模块的写操作审计：在 `Meta.AuditModules`（必要时还有 `Meta.AuditActions`）声明模块/动作编码与中英文名称，否则启动时的审计契约检查会报错。
4. 重新运行 `cd backend && go run ./cmd/gen-api` 更新 `api/openapi/openapi.json`，并跑 `go test ./internal/kernel/... ./internal/menuperm/... ./plugins/...` 验证路由黄金文件（`routes.golden`）、按钮黄金文件（`buttons.golden`）和 `TestPluginMenuComponentsMapped`。
