# 目录结构

了解目录职责是避免改错地方的第一步。dragz 采用 monorepo 组织：`backend/`、`frontend/admin/`、`deploy/`、`docs/` 各司其职。

## 1. 仓库根目录

```text
dragz/
├── backend/                 # Go 后端（go.mod 所在目录）
├── frontend/admin/          # React 管理后台 SPA
├── deploy/                  # Docker Compose、K3s 清单、部署与运维脚本
├── docs/                    # 文档资源与官方文档站
│   ├── screenshots/         # README 与文档共用的系统截图
│   └── developer/           # Docusaurus 官方文档站（你正在看的站点）
├── .github/workflows/       # GitHub Actions CI 门禁
├── .githooks/               # 本地 pre-commit 钩子（需手动启用 core.hooksPath）
├── README.md                # 英文简介
└── README_CN.md             # 中文简介
```

## 2. 后端目录（backend/）

```text
backend/
├── cmd/
│   ├── admin-api/           # HTTP API 进程入口（构建 app.Context，跑插件启动，监听 HTTP）
│   ├── jobs-runner/         # 定时任务调度与消费进程入口（HTTP 探针 + 指标 + Asynq Worker）
│   ├── gen-api/             # 从插件路由注册表生成 api/openapi/openapi.json
│   ├── new-plugin/          # 插件脚手架生成器（支持前端页面与初始迁移）
│   ├── gen-module/          # 根据 YAML Spec 生成带 RLS 的核心 CRUD 模块代码
│   ├── pack-plugin/         # 把树内插件打包成独立 zip 或仓库目录布局
│   └── assemble-plugin/     # 把 zip 或 GitHub 仓库插件组装回本 monorepo
├── api/
│   ├── register.go          # 启动编排：内核装配、插件中心启动、Runner 启动、权限重载、挂载路由
│   └── openapi/             # 自动生成的 openapi.json（禁止手改）
├── internal/                # 宿主内部实现（外部插件不应直接 import internal/httpapi）
│   ├── app/                 # 运行时依赖容器 app.Context、Casbin 权限重载与缓存、邮件/短信装配
│   ├── auditlog/            # 操作日志模块/动作目录、合并插件审计贡献、字段脱敏与注解
│   ├── captcha/             # 滑块 / 点选 / 旋转图形验证码封装（go-captcha）
│   ├── config/              # YAML 配置结构、默认密钥拒绝规则、调度时区解析
│   ├── filestore/           # 对象存储抽象 Provider：local 与 S3 实现
│   ├── httpapi/             # system 插件的 HTTP 处理器、路由表 routes.go、中间件实现、logic 编排层
│   ├── jobs/                # 任务契约、白名单维护处理器、Cron 解析、执行器
│   │   ├── asynq/           # Asynq 客户端封装与 Redis 配置转换
│   │   ├── runner/          # 调度器、Leader 选举、任务消费服务与探针/指标服务
│   │   └── sql/             # 任务相关内嵌 SQL
│   ├── kernel/              # 插件注册表构建（依赖拓扑排序、冲突检查）、声明式路由挂载与中间件链
│   ├── mailtemplate/        # 代码内置邮件模板目录（4 个场景）、HTML 渲染与消毒
│   ├── menuperm/            # 权限码 → 菜单按钮推导纯函数（仅依赖标准库）
│   ├── metrics/             # 自研轻量 Prometheus 文本指标（HTTP 与任务）
│   ├── pkg/
│   │   ├── casbinx/          # Casbin 四元组内存 Enforcer 封装
│   │   ├── ctxkey/           # context 键（用户/租户/事务/RLS 绕过/提交后钩子/审计结果）
│   │   ├── errors/          # 业务错误码常量与 HTTP 状态映射
│   │   ├── i18n/            # go-i18n 翻译器、语言回退、StoredMessage
│   │   └── ipgeo/           # IP 归属地解析
│   ├── plugin/              # 核心插件契约（Meta / Route / Menu / Plugin / Migrator / Runner / Hooks）
│   ├── pluginstate/         # 插件启用状态运行时接口（边界纯包）
│   ├── ratelimit/           # 固定窗口限流器（Redis Lua 原子计数 + 本地降级）
│   ├── security/            # TokenManager（JWT）与 SecretBox（AES-256-GCM）
│   ├── sms/                 # 阿里云 / 腾讯云 / 自定义 HTTP 短信网关实现
│   ├── smstemplate/         # 代码内置短信模板目录（4 个场景）与参数渲染
│   ├── store/               # PostgreSQL 仓储实现、事务/RLS 会话管理、数据权限、引导 SQL
│   │   ├── sql/             # 以 `-- name:` 索引的手工 SQL 语句文件（sql_loader.go 加载）
│   │   └── sqlc/            # sqlc 生成代码（不要手改）
│   ├── validation/          # 通用输入校验
│   └── ws/                  # WebSocket Hub（Redis Pub/Sub 跨副本广播、踢下线、心跳）
├── platform/                # 平台能力（不依赖具体插件）
│   ├── eventbus/            # 进程内同步事件总线（跨插件解耦通信）
│   ├── httpx/               # 插件与核心共用的响应包络、错误输出、参数解析助手
│   ├── mailer/              # SMTP 发信接口与实现
│   ├── migrate/             # 插件前向迁移引擎（排序、checksum 校验、单文件事务）
│   └── plugincenter/        # 插件中心运行时：目录、安装/启停/卸载、快照 Watch、租户设置同步
├── pluginapi/               # 独立插件包契约：manifest.json 校验、pack/assemble、page-map 补丁、前端语言包合并
├── plugins/
│   ├── all/all.go           # 唯一插件注册开关（包含 //scaffold:insert 标记）
│   ├── system/              # 系统核心插件：Meta 定义 + 重导出 internal/httpapi.Routes()
│   ├── notice/              # 通知公告插件（含 migrations/、handlers、Runner、notify）
│   └── member/              # 会员中心插件（含 migrations/、handlers、service、repo）
├── codegen/                 # gen-module 的 YAML 解析、字段校验与代码模板
├── migrations/              # 核心迁移（go:embed，001_system_init.sql 基线 + 增量 NNN_*.sql）
├── schema/tables.sql        # 当前完整表结构快照，作为 sqlc 解析 schema 的依据
├── queries/                 # sqlc 查询源文件（按业务域拆分 .sql）
├── scripts/                 # 质量门禁脚本：check-imports.sh、check-migrations.sh、check_fail_i18n.sh
├── etc/                     # admin-api 与 jobs-runner 的本地及 docker 配置样例
└── data/uploads/            # 本地 local 存储默认数据目录（容器内挂载 upload-data 卷）
```

### `internal/httpapi` 与 `plugins/system` 的关系

目前项目处于插件化迁移的过渡阶段（代码注释中标记为 **P0**）：

- 系统核心功能的 Handler 实现仍放在 `internal/httpapi/`；
- `plugins/system/system.go` 声明 `Meta{ID: "system", Builtin: true}`，并在 `Routes()` 中返回 `httpapi.Routes()`；
- `scripts/check-imports.sh` 明确把「`plugins/system` import `internal/httpapi`」列为**唯一允许的例外**，其它业务插件一律禁止 import `internal/httpapi`；
- 非 `system` 插件（如 `notice`、`member`）已经拥有独立的 `handlers.go`、`service`/`repo` 结构，可作为新插件的标准参考。

## 3. 前端目录（frontend/admin/）

```text
frontend/admin/
├── index.html
├── package.json
├── vite.config.ts           # Vite 配置：@ 别名、5279 端口、/api 代理与 WSL 自动探测
├── scripts/
│   └── check-i18n.mjs       # 文案门禁：硬编码中文扫描 + 中英 key 集合对齐检查
├── docs/
│   └── DISABLED_STATES_CN.md # 早期禁用态设计说明（本手册「禁用态规范」章节已按源码重新整理）
└── src/
    ├── api/                 # request.ts（axios 封装/刷新队列/去重）与各模块接口函数
    ├── components/          # 通用组件：ResourceCrudPage、DataTablePage、FormDrawer、上传预览等
    │   ├── auth/            # 登录与认证相关面板组件
    │   ├── preferences/     # 偏好设置抽屉及预览组件
    │   └── vxe-table/       # 项目内置的表格封装目录（基于项目内 Table 体系实现，非 npm vxe-table）
    ├── constants/           # 静态常量与布局/表单常量
    ├── hooks/               # useDictionary、useMailGuard、useSmsConfigured、useMixedMenu 等
    ├── layout/              # AdminLayout、AuthLayout、TabsBar、CachedViews、HeaderWidgets
    ├── locales/             # zh.json 与 en.json（全站唯一静态文案来源，key 集合必须一致）
    ├── pages/
    │   ├── auth/            # 登录、注册、邀请落地页、OAuth 结果页、无工作区页
    │   ├── dashboard/       # 工作台
    │   ├── fallback/        # 403 / 404 / 500 / 离线 / ComingSoon 页面
    │   ├── member/          # 会员中心插件页面（租户会员、等级、平台会员）
    │   ├── platform/        # 平台租户与套餐页面
    │   ├── preview/         # DEV 专用组件预览页
    │   ├── profile/         # 个人中心与社交绑定
    │   └── system/          # 系统管理各页面；notice/ 子目录为通知公告插件页面（含 plugin-ui.tsx）
    ├── plugins/registry.tsx # 插件前端贡献注册表（铃铛、跑马灯、会话回调插槽）
    ├── router/              # page-map.tsx（component → 组件映射）与 menu-utils.tsx
    ├── stores/              # Zustand stores：access、auth、locale、lock-screen、plugins、preferences、storage、system-config、tabs
    ├── styles/              # 全局样式与主题变量
    ├── test/                # Vitest setup
    ├── types/               # 与后端 DTO 对齐的 TypeScript 类型
    └── utils/               # 纯函数工具（分页、时间、文件类型、上传、鉴权广播等）
```

## 4. 部署目录（deploy/）

| 子路径 | 用途 |
| --- | --- |
| `scripts/up.sh` / `down.sh` / `ps.sh` / `logs.sh` / `reset.sh` | 全栈 Docker Compose 运维入口（Linux / WSL2） |
| `scripts/verify-rls.sh` | 起一次性 PG 容器验证 RLS 行级隔离谓词的验收脚本 |
| `dev/infra.sh` | 仅启动 PostgreSQL + Redis 容器供宿主机源码开发使用 |
| `dev/backend.sh` | 停止重复后端进程并重启 `admin-api` / `jobs-runner` |
| `dev/frontend.sh` / `frontend.bat` / `frontend.ps1` | 重启 Vite 开发服务器（Linux/WSL 用 `.sh`，Windows 原生可用 `.bat`） |
| `compose/docker-compose.yml` | 全栈编排（固定项目名 `name: dragz`） |
| `compose/docker-compose.infra.yml` | 仅 postgres + redis |
| `compose/docker-compose.prod-infra.yml` | 生产宿主机 PostgreSQL + Redis（持久化到 `/data/dragz/...`） |
| `compose/ports.override.example.yml` | 端口冲突覆盖模板（使用 `!override`） |
| `docker/Dockerfile.postgres` | 把全部 SQL 迁移与角色初始化打进自定义 Postgres 镜像 |
| `docker/Dockerfile.admin-web*` | 前端构建与 Nginx 镜像定义 |
| `docker/nginx.admin*.conf` | Nginx SPA 回退、`/api` 反向代理、CSP 等安全头配置 |
| `postgres-init.sql` | 创建 `dragz_app` / `dragz_migrate` / `dragz_platform` 三角色并授权 |
| `k3s/` | 生产 K3s 命名空间、工作负载、Ingress、TLS、构建推送与部署脚本 |
| `.env.prod.example` | 生产环境变量模板（复制为 `.env.prod` 使用，后者已被 gitignore） |

## 5. 单个业务插件的标准目录

以 `plugins/member` 和 `plugins/notice` 为参照，一个完整插件在 monorepo 内的形态如下：

```text
backend/plugins/<id>/
├── plugin.go              # Meta() / Routes() / 可选 Migrations() / 可选 Start()
├── manifest.json          # 独立交付清单（id、version、engineRange、components 等）
├── migrations/
│   └── 001_init.sql       # 插件迁移（实现 Migrator 后通过 //go:embed 内嵌）
├── handlers.go            # HTTP 处理器（用 platform/httpx 输出响应）
├── service.go / repo.go   # 业务与数据访问（可选拆分，注意复用请求事务）
└── *_test.go              # 单元测试与 PG 集成测试

frontend/admin/src/pages/<页面目录>/   # 页面组件（通过 page-map.tsx 暴露）
└── plugin-ui.tsx                        # 可选：向前端壳贡献铃铛/跑马灯/生命周期插槽
```
