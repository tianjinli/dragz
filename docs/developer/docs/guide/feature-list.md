# 功能清单与菜单地图

本文列出 dragz 内置的全部功能模块、对应菜单编码（`sys_menu.code`）、前端路由与组件映射，方便你在「菜单管理」、角色授权和代码检索时对照。

## 1. 功能模块矩阵

| 业务域 | 主要功能 | 核心数据表 | 提供方 |
| --- | --- | --- | --- |
| 工作台 | 核心指标卡片、趋势与统计、页面 PV/UV 埋点（`POST /api/analytics/page-view`） | `sys_page_view` 等 | system 核心 |
| 平台用户 | 全局账号增删改查、启停、重置密码、强制下线、社交解绑、查看所属租户 | `sys_user` | system 核心（平台超管） |
| 角色与权限 | 角色 CRUD、菜单/按钮授权树、五种数据权限、内置角色保护 | `sys_role`、`sys_role_menu`、`sys_role_department` | system 核心 |
| 菜单资源 | 目录/页面/按钮维护、显隐（`visible`）与启停（`enabled`）、图标、外链 | `sys_menu` | system 核心 |
| 部门与岗位 | 部门树（父级同租户校验、负责人）、岗位 CRUD 与用户多对多关联 | `sys_department`、`sys_position`、`sys_user_position` | system 核心 |
| 租户成员 | 成员列表、角色/部门调整、移除成员、席位配额占用 | `sys_tenant_member` | system 核心 |
| 成员邀请 | 发起邀请（邮件发送守卫）、生成邀请链接、候选成员查询、撤销邀请、公开预览与注册接受 | `sys_tenant_invite` | system 核心 |
| 租户运营 | 租户 CRUD、订阅套餐变更、状态启停、模拟登录、邀请初始管理员 | `sys_tenant`、`sys_tenant_subscription` | system 核心（平台超管） |
| 套餐管理 | 套餐 CRUD、版本递增与快照（`sys_plan_version`）、套餐菜单边界、配额权益 | `sys_plan`、`sys_plan_menu`、`sys_plan_entitlement` | system 核心（平台超管） |
| 域名与入口 | 租户 `slug` 子域名、自定义域名绑定/验证/设为主域名、Host → 租户解析 | `sys_tenant_domain`、`TenantHost` 配置 | system 核心 |
| 字典管理 | 字典类型与字典项 CRUD、显示类型、颜色与排序、登录后按 code 取值 | `sys_dict_type`、`sys_dict_item` | system 核心 |
| 配置中心 | 参数配置、租户覆盖参数、邮件/存储/短信/社交配置、参数变更日志 | `sys_config`、`sys_tenant_config`、`sys_config_log` 等 | system 核心 |
| 通知公告 | 公告 CRUD、发布/定时发布/撤回（可配置撤销时限）、受众选择、我的公告 | `sys_notice`、`sys_notice_read` | `notice` 插件（默认停用） |
| 站内消息 | 顶部铃铛、消息中心（我的通知）、全部已读/单条已读、测试推送、WebSocket 实时到达 | `sys_notification` | `notice` 插件 + 核心 WS Hub |
| 文件与存储 | 文件上传（表单/URL 拉取）、重命名、下载、删除、文件引用绑定、公开内容读取、配额扣减 | `sys_file`、`sys_file_reference` | system 核心 |
| 邮件中心 | SMTP 账号配置（唯一默认、允许 0 默认）、邮件模板覆盖/预览/测试、邮件发送日志 | `sys_mail_config`、`sys_mail_template*`、`sys_mail_log` | system 核心 |
| 短信中心 | 阿里云/腾讯云/自定义网关、默认互斥（允许 0 默认）、场景模板覆盖/预览/测试 | `sys_sms_config`、`sys_sms_template*` | system 核心 |
| 社交登录 | 8 家厂商适配、账号类型隔离、每类型单启用、OAuth 登录/绑定/解绑、连通性测试 | `sys_social_provider`、`sys_social_user`、`sys_social_bind_log` | system 核心 |
| 会员中心 | 平台会员（全局账号）、租户会员、会员等级、默认等级、积分/成长值调整与流水、订单事件监听 | `member_user`、`member_tenant_member`、`member_level`、`member_ledger` | `member` 插件（默认停用） |
| 在线会话 | 按账号聚合会话、查看用户令牌、单个/批量/按用户撤销、踢下线即时生效 | `sys_refresh_token` | system 核心 |
| 日志审计 | 登录日志、操作日志（模块/动作筛选、前后快照）、社交绑定日志 | `sys_login_log`、`sys_operation_log`、`sys_social_bind_log` | system 核心 |
| 定时任务 | 任务 CRUD、启停、cron 预览、手动执行、运行状态与队列积压、执行日志 | `sys_scheduled_job`、`sys_scheduled_job_log` | system 核心 + `jobs-runner` |
| 插件中心 | 查看编译期插件、待执行迁移数、安装、启用/停用、卸载（仅非内置且允许卸载） | `sys_plugin`、`sys_plugin_migration` | system 核心 + `plugincenter` |
| 个人中心 | 基础资料、头像裁剪上传、修改密码、换绑邮箱/手机号（验证码）、社交绑定、偏好设置 | `sys_user`、`sys_social_user` | system 核心（登录即可） |

## 2. 侧边栏菜单地图

以下菜单来自基线迁移 `migrations/001_system_init.sql`、引导 SQL `internal/store/sql/plugin.sql` 和插件 `Meta.Menus` 声明。管理员可以重命名、调整排序或修改父级，因此下表是**全新数据库跑完启动流程后的默认结构**。

:::warning 基线菜单会被引导 SQL 大幅重排
`001_system_init.sql` 里早期的菜单位置**不是最终侧边栏结构**。启动时的 `plugin.sql` 会执行以下收敛（以源码为准）：

- `settings` 目录更名为 **租户中心**（不是「系统管理」）。
- `organization`（组织权限）目录被**软删除**，其子菜单被迁移走。
- `system_menu`（菜单管理）、`system_dict`（字典管理）、`system_config`（配置管理）、`system_plugin`（插件管理）、`system_user`（用户管理）、`system_job`（定时任务）全部迁移到 **`platform`（平台管理）** 下，并从租户套餐（`sys_plan_menu`）和非超管角色的授权（`sys_role_menu`）中移除。
- 历史菜单 `messages`、`files`、`file_assets`、`tools`、`security`、`ops`、`my_messages`、`system_file_recycle`、`system_storage`、`system_token`、`system_error_log`、`system_webhook` 会被引导 SQL 删除。
:::

### 顶级与一级目录

| 菜单 | 类型 | code | route_path | 归属 / 备注 |
| --- | --- | --- | --- | --- |
| 工作台 | page | `dashboard` | `/analytics` | 顶级菜单 |
| 租户中心 | directory | `settings` | `/settings` | 由「系统管理」重命名而来，面向租户管理员 |
| 运维审计 | directory | `operations` | `/operations` | 默认重定向到 `/operations/online-users` |
| 平台管理 | directory | `platform` | `/platform` | 超管专属子树，默认重定向到 `/platform/tenants`；禁止进入套餐 |

### 页面菜单明细（最终默认归属）

| 菜单名称 | code | route_path | 前端 component | 最终父级 / 备注 |
| --- | --- | --- | --- | --- |
| 工作台 | `dashboard` | `/analytics` | `/dashboard/analytics/index` | 顶级 |
| 用户管理 | `system_user` | `/platform/users` | `/system/user/index` | 平台管理（全局账号） |
| 菜单管理 | `system_menu` | `/platform/menus` | `/system/menu/index` | 平台管理 |
| 字典管理 | `system_dict` | `/platform/dictionaries` | `/system/dict/index` | 平台管理 |
| 配置管理 | `system_config` | `/platform/config` | `/system/config/index` | 平台管理 |
| 插件管理 | `system_plugin` | `/platform/plugins` | `/system/plugin/index` | 平台管理，sort=78 |
| 租户管理 | `platform_tenants` | `/platform/tenants` | `/platform/tenants/index` | 平台管理 |
| 套餐管理 | `platform_plans` | `/platform/plans` | `/platform/plans/index` | 平台管理 |
| 定时任务 | `system_job` | `/platform/jobs` | `/system/job/index` | 平台管理，sort=79 |
| 执行日志 | `system_job_log` | `/platform/job-logs` | `/system/job/log/index` | 平台管理，`visible=FALSE`（默认不在侧边栏显示） |
| 部门管理 | `system_department` | `/settings/departments` | `/system/department/index` | 租户中心（settings） |
| 岗位管理 | `system_position` | `/settings/positions` | `/system/position/index` | 租户中心（settings） |
| 角色管理 | `system_role` | `/settings/roles` | `/system/role/index` | 租户中心（settings） |
| 租户用户 | `system_member` | `/settings/members` | `/system/member/index` | 租户中心（settings），由引导 SQL 建立 |
| 租户设置 | `system_tenant_config` | `/settings/tenant-config` | `/system/tenant-config/index` | 租户中心（settings），仅显示 `tenant_overridable` 或插件贡献项 |
| 文件管理 | `system_file` | `/settings/files` | `/system/file/index` | 租户中心（settings） |
| 通知公告 | `system_notice` | `/settings/notices` | `/system/notice/index` | 租户中心（settings），由 `notice` 插件声明；插件未启用时菜单被隐藏/剔除 |
| 邀请记录 | `system_invite` | `/operations/invites` | `/system/invite/index` | 运维审计（operations） |
| 邮件日志 | `system_mail_log` | `/operations/mail-logs` | `/system/mail-log/index` | 运维审计（operations） |
| 在线用户 | `system_online` | `/operations/online-users` | `/system/security/online-user` | 运维审计（operations） |
| 登录日志 | `system_login_log` | `/operations/login-logs` | `/system/log/login` | 运维审计（operations） |
| 操作日志 | `system_operation_log` | `/operations/operation-logs` | `/system/log/operation` | 运维审计（operations） |

:::note 关于绑定日志页（`system_oauth_audit`）
前端 `page-map.tsx` 已注册组件 `/system/log/oauth`（`OAuthAuditPage`），接口 `GET /api/system/logs/oauth`（权限 `system:oauth-audit:query`）也声明了 `MenuCode: "system_oauth_audit"`、`MenuName: "查询绑定日志"`，但当前 `001_system_init.sql` 与 `plugin.sql` **都没有插入 `code = 'system_oauth_audit'` 的页面菜单行**。由于核心插件路由找不到父菜单会导致启动报错，全新数据库需手工补建该菜单（或调整代码），具体 SQL 见 [启动与数据库问题](/faq/startup)。
:::

### 配置管理的 7 个标签页子菜单

「配置管理」页面（`/system/config/index`）支持通过 `?tab=` 定位子标签。系统会建立以下 7 个子菜单节点（`type = 'page'`，**7 个节点的 `visible` 全部为 `FALSE`**，即不在侧边栏显示，专门用于承接对应标签页的按钮权限分组）：

| 子菜单 | code | route_path |
| --- | --- | --- |
| 网站配置 | `system_config_website` | `/platform/config?tab=website` |
| 邮件配置 | `system_config_mail` | `/platform/config?tab=mail` |
| 邮件模板 | `system_config_mail_template` | `/platform/config?tab=mail-template` |
| 存储配置 | `system_config_storage` | `/platform/config?tab=storage` |
| 短信配置 | `system_config_sms` | `/platform/config?tab=sms` |
| 短信模板 | `system_config_sms_template` | `/platform/config?tab=sms-template` |
| 社交配置 | `system_config_oauth` | `/platform/config?tab=oauth` |

:::note 为什么子菜单路由带 `/platform/config` 却能访问
菜单的 `route_path` 与接口权限是两套机制：菜单路径决定前端浏览器地址与选中态；访问数据时前端调用 `/api/system/configs` 等接口，接口自身带有 `Platform: true` 与权限码守卫。详见 [菜单管理](/features/menu)。
:::

### 插件声明的菜单

| 插件 | code | 类型 | route_path | component | 父级 |
| --- | --- | --- | --- | --- | --- |
| notice | `system_notice` | page | `/settings/notices` | `/system/notice/index` | `settings` |
| member | `member` | directory | `/settings/member` | 无 | `settings` |
| member | `member_list` | page | `/member/list` | `/member/list` | `member` |
| member | `member_level` | page | `/member/level` | `/member/level` | `member` |
| member | `member_account` | page | `/platform/members` | `/member/accounts` | `platform`（平台超管子树，不进租户套餐） |

## 3. 不在侧边栏中的固定前端路由

以下路由在前端 `src/App.tsx` 中静态注册，不依赖 `sys_menu`：

| 路径 | 页面 | 访问条件 |
| --- | --- | --- |
| `/auth/login` | 登录页 | 未登录访客 |
| `/auth/register` | 自助开通租户注册页 | 未登录访客（后端 `openRegistration` 关闭时接口拒绝） |
| `/auth/invite/:token` | 邀请落地页（查看邀请人/租户，登录或注册后接受） | 公开可读预览 |
| `/auth/no-workspace` | 无可用租户工作区提示页 | 登录后无成员关系时跳转 |
| `/auth/oauth-callback` | 社交登录回调结果确认页（处理中/成功/失败三态） | 公开 |
| `/403`、`/404`、`/500` | 无权限、页面不存在、服务器错误页 | 公开 |
| `/offline`、`/coming-soon` | 离线兜底页、敬请期待页 | 公开 |
以下 4 个路径不在 `App.tsx` 静态声明中，而是由前端 `CachedViews.tsx` 的 `isFixedAppRoute` **绕开菜单树直接渲染固定组件**（引导 SQL 已删除对应的 `personal`/`profile`/`my_messages` 菜单行）：

| 路径 | 固定映射组件 | 访问控制 |
| --- | --- | --- |
| `/analytics` | `/dashboard/analytics/index`（工作台） | 登录即可，即使角色未勾选工作台菜单也可访问 |
| `/profile` | `/profile/index`（`ProfilePage` 个人中心） | 登录即可 |
| `/messages/mine` | `/system/message/index`（`MyMessagesPage` 我的消息） | 登录即可，由顶部铃铛跳转 |
| `/operations/job-logs` | `/system/job/log/index`（执行日志） | 需 `system:job-log:query`（同时兼容旧码 `system:job:logs`、`system:job:manage`），否则渲染 403 |

另有仅在 `import.meta.env.DEV` 下注册的组件预览路由：`/__preferences-preview`、`/__resizable-table`、`/__vxe/base`、`/__vxe/group-header`，生产构建不包含入口。
