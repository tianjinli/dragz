# 快速开始

本章带你在 **10 分钟内**把 dragz 跑起来。提供两种方式：

- **方式一（推荐体验）**：Docker Compose 一键启动全栈（前端、API、任务调度器、PostgreSQL、Redis 全部容器化）。
- **方式二（推荐二次开发）**：Docker 只跑 PostgreSQL + Redis，后端用 `go run`、前端用 Vite 跑在宿主机上，改代码即时生效。

## 1. 环境要求

| 场景 | 环境要求 |
| --- | --- |
| Docker 一键部署 | Linux 上的 Docker Engine + Compose v2 + Bash；**Windows 必须在 WSL2 内执行**，不支持在 Git Bash 中运行部署脚本，也不支持 macOS |
| 本地源码开发（后端） | 上述基础设施环境 + Go 工具链（`go.mod` 声明 `go 1.26.0`）；非容器运行后端建议同样在 Linux / WSL2 内 |
| 本地源码开发（前端） | Node.js（满足 Vite 8 要求）+ `pnpm`；Windows 原生运行 Vite 可以配合 `deploy/dev/frontend.bat` / `.ps1` |

:::warning Windows 用户必读
`deploy/scripts/` 下的 `up.sh` / `down.sh` / `reset.sh` 等脚本**只支持 Linux / WSL2**。Windows 上打开 PowerShell 或终端进入 WSL 发行版后再执行。仓库里的 `.bat` / `.ps1` 只覆盖部分本地开发进程重启场景。
:::

## 2. 方式一：Docker Compose 一键启动

在仓库根目录执行：

```bash
# 全栈启动：构建前端产物 + 拉起 postgres / redis / admin-api / jobs-runner / admin-web
bash deploy/scripts/up.sh

# 只想启动后端和基础设施，跳过前端构建
bash deploy/scripts/up.sh --api-only
```

启动后验证状态与日志：

```bash
bash deploy/scripts/ps.sh                 # 容器状态 + 健康探针
bash deploy/scripts/logs.sh               # 跟随全部日志
bash deploy/scripts/logs.sh admin-api     # 只看某个服务
```

停止与重置：

```bash
bash deploy/scripts/down.sh               # 停止容器，保留数据卷
bash deploy/scripts/reset.sh              # 停止并清空数据库后重建（需手动输入 yes 确认）
```

### 启动后的访问地址

| 服务 | 默认地址 | 说明 |
| --- | --- | --- |
| 管理后台 | <http://127.0.0.1:5279> | Nginx 托管前端 SPA，并代理 `/api` |
| API 存活探针 | <http://127.0.0.1:5280/api/health> | 进程存活即返回 `{"code":0,"message":"...","data":{"status":"ok"}}` |
| API 就绪探针 | <http://127.0.0.1:5280/api/ready> | 额外检查 PostgreSQL 与 Redis 连通性 |
| Prometheus 指标 | <http://127.0.0.1:5280/api/metrics> | 需在配置中打开 `Metrics.Enabled: true`，否则返回 404 |

### 默认账号

- 用户名：`admin`
- 初始密码：`Dragz123`（对应 `etc/admin-api.yaml` 中的 `Bootstrap.AdminPassword`，密码哈希由基线迁移写入）
- **首次登录强制修改密码**：后端 `must_change_password` 标记会让除改密和基础引导接口外的所有请求返回业务码 `40302`，前端自动弹出改密窗口。

:::note 初始密码只对全新数据库生效
密码哈希由迁移种子写入数据库。如果数据库已经初始化过，`Bootstrap.AdminPassword` 不会覆盖现有用户的密码。生产环境务必在首次登录后立即修改。
:::

## 3. 方式二：本地源码开发（后端不走容器）

这种方式改 Go 代码后用 `deploy/dev/backend.sh` 一键重启进程，前端由 Vite 热更新。

### 第一步：只启动 PostgreSQL 和 Redis

```bash
bash deploy/dev/infra.sh
```

该脚本启动的容器与 `docker-compose.yml` 共享数据卷，因此两种模式切换时数据不会丢。

### 第二步：启动后端服务

打开两个终端（建议在 WSL2 / Linux 中）：

```bash
cd backend

# 终端 1：HTTP API 服务（端口 5280），负责数据库迁移、菜单同步、插件启动
go run ./cmd/admin-api -f etc/admin-api.yaml

# 终端 2：定时任务调度与消费进程（可选，但启动后台账、定时公告等依赖它）
go run ./cmd/jobs-runner -f etc/jobs-runner.yaml
```

:::info 启动顺序有要求
`jobs-runner` 必须在 `admin-api` 之后启动，因为插件表迁移由 `admin-api` 的启动流程负责执行。另外，`admin-api` 与 `jobs-runner` 的 `Asynq.Location`（Cron 时区）配置必须保持一致。
:::

### 第三步：启动前端开发服务器

```bash
cd frontend/admin
pnpm install
pnpm dev
```

- Vite 监听 `0.0.0.0:5279`，访问 <http://127.0.0.1:5279>。
- `/api`（含 WebSocket）默认代理到 `http://127.0.0.1:5280`。
- Windows 上如果后端跑在 WSL 里且 `127.0.0.1` 不通，`vite.config.ts` 会自动探测 `localhost` 和 WSL 容器 IP；也可以显式指定：

```bash
# 临时指向其它后端（不要写进 vite.config.ts 提交）
VITE_API_TARGET=http://192.168.1.100:5280 pnpm dev
```

## 4. 首次登录后建议做的事

1. **修改初始管理员密码**（强制改密窗口会直接引导完成）。
2. **检查插件中心**：进入左侧顶级菜单「平台管理 → 插件管理」（菜单编码 `system_plugin`，路由 `/platform/plugins`，仅平台超管可见）。内置插件中：
   - `system`（系统核心）：`Builtin = true`，默认启用且不可停用。
   - `notice`（通知公告）与 `member`（会员中心）：**出厂即暗**（编译进二进制但默认 `enabled = false`），需要在插件管理中点击「安装 / 启用」后才会跑插件迁移并显示菜单。
3. **配置基础集成**：在「配置管理」中按需配置存储（未配置对象存储前可使用 `local` 本地存储）、邮件 SMTP 和短信网关；未配置默认邮件/短信网关时，相关验证码与测试按钮会显示禁用态和引导提示。
4. **启用指标（可选）**：本地配置文件 `backend/etc/admin-api.yaml` 和 `jobs-runner.yaml` 默认只给 `jobs-runner` 开了 `Metrics.Enabled: true`，如需 API 请求指标请为 `admin-api` 也加上：

```yaml
Metrics:
  Enabled: true
```

## 5. 端口冲突处理

本机 5432 / 6379 / 5280 / 5279 已被占用时，不要直接改仓库里的 compose 文件，使用 override：

```bash
cp deploy/compose/ports.override.example.yml deploy/compose/ports.override.yml
DRAGZ_EXTRA_COMPOSE="$PWD/deploy/compose/ports.override.yml" bash deploy/scripts/up.sh
```

`ports.override.yml` 使用 `!override` 标签**替换**端口列表（普通 YAML 合并是追加列表，旧端口仍在），`up.sh` 和 `ps.sh` 会自动读回真实映射端口来探测健康状态。详见 [Docker Compose 部署](/deploy/docker)。

## 6. 一键验证脚本是否健康

```bash
# API 存活与就绪
curl --noproxy '*' -s http://127.0.0.1:5280/api/health
curl --noproxy '*' -s http://127.0.0.1:5280/api/ready

# 登录获取 accessToken（默认账号首次改密前其它接口会被 40302 拦截）
curl --noproxy '*' -s -X POST http://127.0.0.1:5280/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"Dragz123"}'
```

如果请求卡死或连接被拒，优先看 [常见问题：启动与数据库](/faq/startup)。

## 下一步

- [功能清单与菜单地图](/guide/feature-list)
- [配置文件全解](/guide/env-config)
- [本地源码开发部署细节](/deploy/local-dev)
