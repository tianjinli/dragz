# 项目介绍

`dragz` 是一个**插件式、多租户的企业后台底座**，后端基于 Go + go-zero + PostgreSQL，前端基于 React 19 + Ant Design 6。它的目标不是塞满业务模块，而是提供一套**边界清晰、权限严密、适合二次开发**的起点。

:::tip 一句话概括
**Go 版插件化多租户基座**：用编译期插件组织业务模块，用 PostgreSQL 行级安全（RLS）在数据库层强制隔离租户，用「权限码即菜单按钮」统一前后端授权。
:::

## 设计理念

和常见的 Java / Go 后台脚手架相比，dragz 在设计上有几个鲜明的取舍：

1. **数据库兜底多租户安全**：不把 `WHERE tenant_id = ?` 当作唯一防线。所有租户表启用 `FORCE ROW LEVEL SECURITY`，应用运行角色没有 `BYPASSRLS` 权限，漏写条件的 SQL 也读不到其它租户的数据。
2. **权限模型单一**：没有独立的接口权限表，也没有第二棵授权树。`sys_menu` 里 `type = 'button'` 的行就是权限码，由路由声明在启动时自动同步。
3. **插件是声明而不是命令**：插件只声明自己贡献的路由、菜单、迁移、审计目录与租户设置，内核负责拓扑排序、冲突校验和挂载。插件之间不允许互相 import。
4. **编译期组装、运行时启停**：不引入 Go `plugin` 动态库或热重载带来的部署复杂度。源码编译进一个二进制，运行期通过开关控制启用/停用，停用后 API 返回与「路径不存在」逐字节一致的 404。
5. **只支持 PostgreSQL 16**：刻意不做多数据库方言兼容。`$1` 占位符、RLS 策略、部分唯一索引、Advisory Lock 都是核心机制的一部分，换来的是更扎实的实现。

## 功能特性一览

| 领域 | 能力 |
| --- | --- |
| 身份认证 | 账号密码 + BCrypt、JWT Access Token + HttpOnly Refresh Cookie 轮换、令牌族复用防护、登录锁定、图形验证码（滑块/点选/旋转）、首次登录强制改密、多设备会话管理 |
| 权限体系 | RBAC（角色-菜单/按钮）、Casbin 四元组内存模型、跨副本权限缓存 epoch 同步、五种数据权限范围、超级管理员直通 |
| 多租户 SaaS | 共享库 RLS 隔离、三数据库角色连接、子域名/自定义域名解析租户、租户成员与邀请、套餐与版本快照、套餐菜单边界、席位/存储配额、超管模拟进入租户、租户级参数覆盖 |
| 组织权限 | 平台用户管理、角色与授权树、菜单管理、部门树、岗位管理、租户成员与邀请记录 |
| 通知与消息 | 通知公告（草稿、定时发布、撤回窗口、受众选择）、站内消息中心、WebSocket 实时推送（跨副本 Redis Pub/Sub）、顶部消息铃铛与跑马灯 |
| 文件与存储 | 本地磁盘与 S3 兼容存储（MinIO / COS / AWS）、多存储配置与连通性测试、上传限额、文件引用追踪、回收与孤儿文件清理、存储空间配额 |
| 邮件与短信 | 多 SMTP 账号（支持 0 个默认账号）、代码定义 + 数据库覆盖的多语言邮件模板、HTML 消毒、邮件日志；阿里云/腾讯云/自定义 HTTP 短信网关与场景模板 |
| 社交登录 | 微信、企业微信、钉钉、飞书、GitHub、GitLab、Google、Apple（支持 form_post）、OIDC；`admin` 与 `member` 账号体系隔离；个人中心绑定/解绑与审计 |
| 会员中心 | 平台会员账号（`member_user`）、租户会员、会员等级、积分/成长值流水、订单支付/退款事件驱动加扣积分 |
| 运维治理 | 在线会话强制下线、登录日志（IP 归属地/UA 解析）、操作日志（模块与动作目录、提交后落库、前后快照）、社交绑定日志、定时任务（Cron `L` 扩展、Leader 选举、白名单处理器）、Prometheus 指标 |

## 技术栈

### 后端

| 组件 | 版本 / 选型 | 用途 |
| --- | --- | --- |
| Go | `1.26.0`（`backend/go.mod`） | 开发语言 |
| go-zero | `v1.10.3` | 使用 `rest` HTTP 服务、`conf` 配置加载、`logx` 日志、`core/stores/redis`；**不使用 goctl 代码生成** |
| PostgreSQL / pgx | PG 16 · `pgx/v5 v5.10.0` | 唯一数据库引擎，`database/sql` + stdlib 驱动 |
| sqlc | `v2` 配置 | 由 `queries/*.sql` 生成类型安全的 `internal/store/sqlc` |
| Casbin | `casbin/v3 v3.11.0` | 内存 Enforcer，四元组 `(role, tenant, code, access)` |
| JWT | `golang-jwt/jwt/v5` | Access Token 签发与校验 |
| Asynq + robfig/cron | `asynq v0.25.1` · `cron v3.0.1` | 异步任务队列与五段式 Cron 解析（含月末 `L` 扩展） |
| go-i18n | `v2.6.0` | 后端消息键国际化（中英双语） |
| go-captcha | `v2.0.5` | 滑块、点选、旋转验证码 |
| minio-go | `v7` | S3 兼容对象存储客户端 |
| gorilla/websocket | 最新兼容版 | WebSocket 实时推送 Hub |

:::note 关于指标采集
项目没有引入 Prometheus SDK，`internal/metrics` 直接输出 Prometheus Text Exposition 格式文本，零额外依赖且保持低开销。
:::

### 前端

| 组件 | 版本 / 选型 | 用途 |
| --- | --- | --- |
| React / TypeScript | `19.2` / `~6.0.2` | UI 框架与严格类型检查（`tsc -b`） |
| Ant Design | `^6.6.1` | UI 组件库（另有自封装表格组件 `components/vxe-table`） |
| Vite | `^8.2.0` | 构建工具与开发服务器（端口 5279） |
| React Router | `^7.18.5` | 静态路由 + 后端菜单驱动的动态页面映射 |
| Zustand | `^5.0.8` | 状态管理（access、preferences、tabs、locale、plugins 等） |
| Axios | `^1.20.0` | HTTP 请求、自动刷新令牌队列、并发 GET 去重 |
| i18next / react-i18next | `^26` / `^17` | 前端国际化（`zh.json` / `en.json`） |
| Tiptap + DOMPurify | `^3.35` / `^3.5` | 富文本编辑器（公告、模板）与 HTML 安全清洗 |
| Vitest + Testing Library | `^4` | 单元测试与组件测试（jsdom 环境） |
| oxlint | `^1.75` | 轻量 Lint 门禁（不使用 ESLint/Prettier） |

## 界面预览

| 登录页 | 工作台 |
| --- | --- |
| ![登录页](/screenshots/01-login.png) | ![工作台](/screenshots/02-dashboard.png) |

| 用户管理 | 菜单管理 |
| --- | --- |
| ![用户管理](/screenshots/03-users.png) | ![菜单管理](/screenshots/04-menu.png) |

| 插件管理 | 定时任务 |
| --- | --- |
| ![插件管理](/screenshots/05-plugins.png) | ![定时任务](/screenshots/06-jobs.png) |

## 已知边界与刻意限制

- **单数据库引擎**：`Database.Driver` 只接受 `postgres` 或 `postgresql`，其它值启动直接报错。
- **开放注册默认硬关闭**：`internal/httpapi/lifecycle.go` 中 `openRegistration = false`，避免未配置好的部署被批量注册租户。
- **多副本有最长 5 秒生效窗口**：插件启用状态与权限策略通过定时轮询（默认 5 秒）在副本间收敛，不依赖 Redis 订阅做开关广播（实时消息推送仍走 Redis Pub/Sub）。
- **卸载不做逆向迁移**：迁移是只增不改的，卸载依赖插件在 `Meta.DropTables` 中显式声明拥有的表。
- **平台控制台仅超级管理员可见**：代码中的 `requirePlatform` 校验 `user.IsSuperAdmin`；早期版本的 `sys_platform_operator` 表已在引导升级语句中移除。

## 仓库与许可证

- 开源地址：<https://github.com/tianjinli/dragz>
- 许可证：[MIT License](https://github.com/tianjinli/dragz/blob/main/LICENSE)

## 下一步

- 想先把系统跑起来 → [快速开始](/guide/quick-start)
- 想看完整功能 → [功能清单与菜单地图](/guide/feature-list)
- 想理解为什么这么设计 → [总体架构](/architecture/overview)
