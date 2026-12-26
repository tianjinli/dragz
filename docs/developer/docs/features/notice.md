# 通知公告与消息

通知公告（`notice` 插件）与站内消息（共享核心 WebSocket Hub）为系统提供面向租户内部的通知能力。它包含两层概念：

- **公告（Notice）**：存在 `sys_notice` 表中，由管理员撰写、发布、定时发布或撤回；用户端有「我的公告」列表和阅读状态记录（`sys_notice_read`）。
- **站内通知 / 我的消息（Inbox Notification）**：存在 `sys_notification` 表中，出现在顶部铃铛下拉与「我的消息」中心（`/messages/mine`），支持未读数、单条已读、全部已读和 WebSocket 实时推送。

## 1. 插件启停前提

`notice` 是一个 `Order = 100`、`DependsOn = ["system"]` 的插件，**默认未启用**（出厂即暗）。

1. 用平台超管登录，进入「平台管理 → 插件管理」（`/platform/plugins`）。
2. 找到 `notice`，点击「安装 / 启用」。启用过程会执行插件迁移（`plugins/notice/migrations/001_init.sql`）、认领遗留菜单 `system_notice` 的 `plugin_id`，并同步菜单与按钮权限。
3. 启用后，侧边栏「租户中心」下出现「通知公告」（`/settings/notices`，组件 `/system/notice/index`）。
4. **停用插件的效果**：所有 `/api/system/notices`、`/api/system/my-notifications` 等 `notice` 插件路由返回 **404**（与路由不存在字节级一致），菜单从侧边栏移除；后台到期公告推送循环停止投递（循环每 30 秒 tick 一次并检查插件启用快照），但**已发布的表数据全部保留**。

:::note notice 的三张表为什么不在插件迁移里建表，也不在卸载时 DROP？
`sys_notice`、`sys_notice_read`、`sys_notification` 属于**核心基线表**（在 `001_system_init.sql` 中创建，WebSocket 等核心基础设施也会用到），因此：
- `plugins/notice/migrations/001_init.sql` 只做一件事：把基线种子里 `plugin_id = ''` 的 `system_notice` 菜单行 `UPDATE` 为 `plugin_id = 'notice'`，保留原菜单 ID 和全部角色/套餐授权。
- `notice` 的 `Meta.DropTables` **故意为空**，卸载插件绝不会 DROP 这三张核心表（这与历史旧 README 的描述不同，以源码为准）。
:::

## 2. 公告类型、受众与字段规则

### 2.1 公告类型（`noticeType`）

`normalizeNoticeType` 只接受两种规范值（`announcement` 与别名 `notice` 会归一化为 `announcement`）：

| 类型值 | 含义 | 受众规则 |
| --- | --- | --- |
| `announcement` | 公告（面向全体的广而告之） | **强制全员广播**：`targetType` 被固定设为 `"all"`，`targetIDs` 清空为 `[]` |
| `notification` | 定向通知 | 支持指定接收对象，默认 `targetType` 为 `"all"` |

### 2.2 受众类型（`targetType`）与校验

仅当 `noticeType == "notification"` 且 `targetType != "all"` 时执行严格受众校验：

- 合法值：`"user"`（按用户 ID）、`"department"`（按部门 ID）、`"role"`（按角色 ID）。
- `targetIDs` 必须是合法 JSON 非空数组，如 `[1,2,3]`，元素为大于 0 的整数；空数组、`null`、非法 JSON 返回 `400 / 40001`（`errors.notice_targets_required`）。
- 后端调用 `ValidateNoticeTargets` 校验每个目标在当前租户真实存在且有效——防止绕过前端选择器直接调 API 保存失效受众（失败返回 `errors.notice_targets_invalid`）。
- 非法 `targetType` 返回 `errors.notice_scope_invalid`；非法 `noticeType` 返回字段校验失败。

### 2.3 正文与长度限制

- 标题 `title` 非空且不超过 **255** 字符。
- 富文本正文 `content` 非空，服务端硬上限 **`maxRichTextContentBytes = 1 MiB`（1,048,576 字节）**。前端富文本编辑器（Tiptap + DOMPurify 消毒）也有自己的输入约束，但直接调 API 同样受这 1 MiB 硬限制保护。
- 提供受众选择器专用接口 `GET /api/system/notice-targets`：只返回 ID 和标签，挂在 `system:notice:targets` 权限下，这样公告管理员不需要拥有「用户管理」「部门管理」等敏感接口权限就能挑选接收人。

### 2.4 撤销时限配置

`notice.revokeWindowMinutes` 控制公告发布后允许撤回的窗口期：

- 默认值 `5` 分钟，允许范围 `0` 到 `525600`（一年分钟数），`0` 表示**不限时**。
- 从发布时间起算，超时调用撤回接口会被拒绝。
- 属于 `tenant_overridable = true` 配置，租户管理员可在「租户中心 → 租户设置」修改本租户窗口期；同步由 `notice` 插件的 `Meta.TenantSettings` 托管，随插件启停显示/隐藏。

## 3. 定时发布与后台任务

- 公告可保存草稿并设置发布时间，或直接发布。
- 到期自动发布有两条执行路径：
  1. **插件内 Dispatcher**：`notice` 插件 `Start` 在 `ctx.WS != nil` 时启动 30 秒周期循环，按启用状态投递。
  2. **定时任务处理器**：`jobs-runner` 内置任务处理器 `notice.publish_due`（种子任务「自动发布到期公告」，ID 为 `7`，Cron 为 `* * * * *` 每分钟执行）——执行前同样会检查 `sys_plugin` 中 `notice` 是否处于启用状态，未启用则跳过。

这保证了即使不开启 WebSocket 或经过重启，到期公告也能通过分钟级调度器稳定发布。

## 4. 接口清单

### 4.1 管理端公告接口（挂载在 `system_notice` 页面下）

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 公告分页列表 | GET | `/api/system/notices` | `system:notice:query` |
| 受众下拉候选 | GET | `/api/system/notice-targets` | `system:notice:targets` |
| 公告详情 | GET | `/api/system/notices/:id` | `system:notice:detail` |
| 新增公告 | POST | `/api/system/notices` | `system:notice:manage` |
| 修改公告 | PUT | `/api/system/notices/:id` | `system:notice:update` |
| 发布公告 | POST | `/api/system/notices/:id/publish` | `system:notice:publish`（审计动作 `publish`） |
| 撤回公告 | POST | `/api/system/notices/:id/revoke` | `system:notice:revoke`（审计动作 `revoke`） |
| 删除公告 | DELETE | `/api/system/notices/:id` | `system:notice:delete` |
| 发送测试站内通知 | POST | `/api/system/notifications/test` | `system:notification:test`（按钮名「发送测试通知」，审计模块 `system.notice` / 动作 `execute`） |

### 4.2 用户端接口（登录即可，无需权限码）

插件启用后，任何登录用户都可以访问以下接口：

| 功能 | 方法 | 路径 |
| --- | --- | --- |
| 我的公告列表 | GET | `/api/system/my-notices` |
| 我的公告详情 | GET | `/api/system/my-notices/:id` |
| 标记公告已读 | POST | `/api/system/my-notices/:id/read` |
| 我的站内消息列表 | GET | `/api/system/my-notifications` |
| 全部标记已读 | POST | `/api/system/my-notifications/read-all` |
| 单条标记已读 | POST | `/api/system/my-notifications/:id/read` |

### 4.3 WebSocket 实时通道（核心基座提供）

- 连接地址：`GET /api/ws?token=<AccessToken>`（路由声明为 `Public: true`，因为浏览器 WebSocket 握手无法自定义 `Authorization` 头，由 `wsHandler` 自行解析并校验 `?token=` 参数）。
- WebSocket Hub 属于核心共享传输层（`ctx.WS`），不随 `notice` 插件卸载而消失；插件前端挂件 `notification` 根据 `GET /api/auth/plugins` 的启用列表决定是否挂载铃铛与连接会话。
- 前端 `PluginUI` 的 `onSessionStart` / `onSessionStop` 在插件启用/停用时自动建立或关闭会话，详见 [插件前端扩展机制](/frontend/plugin-ui)。

## 5. 数据表

| 表 | 归属 | 说明 |
| --- | --- | --- |
| `sys_notice` | 核心基线 | 公告主表（标题、类型、正文、受众 JSON、优先级、发布/撤回状态与时间） |
| `sys_notice_read` | 核心基线 | 用户阅读回执 |
| `sys_notification` | 核心基线 | 用户站内消息收件箱记录（已读标记等） |
