# 本地源码开发部署

本地源码开发推荐采用「**PostgreSQL + Redis 跑 Docker，Go 服务与 Vite 跑宿主机源码**」的方式：改 Go 代码重新编译秒级重启，改前端代码 Vite 热更新，同时保留真实 RLS 与队列环境。

## 1. 环境依赖

| 依赖 | 版本要求 | 说明 |
| --- | --- | --- |
| Docker Engine + Docker Compose v2 | 最新稳定版 | 提供 `postgres:16-alpine` 与 `redis:7.4-alpine` |
| Go | 与 `backend/go.mod` 声明版本一致 | 运行 `admin-api`、`jobs-runner` 与代码生成工具 |
| Node.js | Node 22（与 CI 一致，满足 Vite 8 要求） | 前端构建与开发服务器 |
| pnpm | 12（`corepack enable pnpm`） | 前端包管理 |

## 2. 方式一：全脚本启动（Linux / WSL2 推荐）

### 2.1 只起基础设施，Go 跑源码

```bash
# 启动 postgres + redis（使用 docker-compose.infra.yml，与全栈共享数据卷）
bash deploy/dev/infra.sh

# 等待脚本提示 infrastructure is up 后，在两个终端分别启动 Go 进程：
cd backend
go run ./cmd/admin-api -f etc/admin-api.local.yaml

# 第三个终端：启动任务消费者（可选，涉及定时任务/异步任务时必启）
cd backend
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml

# 第四个终端：启动前端 Vite 开发服务器
cd frontend/admin
pnpm install
pnpm dev
```

`infra.sh --stop` 可停止基础设施容器。

### 2.2 后台守护进程方式（自动编译二进制到 `.runlogs`）

仓库提供基于 PID 文件与 `.runlogs/` 目录的后台进程管理脚本，免去开多个终端：

```bash
# 启动/重启 Go 服务（默认两个都重启；也可指定 admin-api 或 jobs-runner）
# 若进程由 systemd 管理（active 或 enabled），脚本会自动改走 systemctl 重启而不是另起野进程
bash deploy/dev/backend.sh
bash deploy/dev/backend.sh admin-api

# 启动/重启前端 Vite 开发服务器
bash deploy/dev/frontend.sh
```

特点：
- 二进制固定输出到仓库根目录 `.runlogs/admin-api` 与 `.runlogs/jobs-runner`，配置固定读取 `backend/etc/admin-api.local.yaml` 和 `jobs-runner` 对应 local 配置。
- `backend.sh` 在 `GO_BIN` 未设置或找不到 Go 时支持把指定 `GO_VERSION` 自动安装到 `~/.local/share/dragz`；`frontend.sh` 类似支持 `NODE_BIN`/`NODE_VERSION` 自动引导 Node。
- 支持 `VITE_API_TARGET` 环境变量指定前端 `/api` 代理目标。

### 2.3 Windows 原生进程辅助脚本（配合 WSL2 后端）

Windows 开发机上常见组合是「Docker/WSL2 跑数据库与 Go，Windows 跑 Vite 用浏览器访问」：

- 前端直接 Windows PowerShell 运行 `deploy/dev/frontend.bat` 或 `deploy/dev/frontend.ps1`，或在 `frontend/admin` 下 `pnpm dev`。
- 前端 `vite.config.ts` 的 `resolveApiTarget()` 对 Windows 做了专门处理：
  1. 优先使用环境变量 `VITE_API_TARGET`；
  2. Vitest 运行时固定 `http://127.0.0.1:5280`（避免并发 worker 探测阻塞测试）；
  3. Windows 下依次探测 `http://127.0.0.1:5280` → `http://localhost:5280`（兼容 WSL localhost 转发只发布到 IPv6 `::1` 的情况）→ 执行 `wsl hostname -I` 取 WSL 内网 IP 探测 `5280`；
  4. 都不通时回退 `http://127.0.0.1:5280`。
- 探测函数请求 `/api/health`（400ms 超时）验证是 HTTP 服务而非端口占用，所以只有当目标端口真正跑着 API 时才会选中。

## 3. 配置文件与三个数据库连接串

宿主机源码运行使用 `backend/etc/` 下的本地配置：

| 文件 | 用途 | 默认连接目标 |
| --- | --- | --- |
| `admin-api.local.yaml` | 本机直接 `go run` 的 API 服务 | 数据库 `dragz_clean_local`（`127.0.0.1:5432`） |
| `jobs-runner.local.yaml` | 本机直接 `go run` 的调度器/Worker | 数据库 `dragz_clean_local` |
| `admin-api.yaml` / `jobs-runner.yaml` | 基础默认配置模板 | 按文件内默认值 |
| `admin-api.docker.yaml` / `jobs-runner.docker.yaml` | 容器网络内配置（host 为 `postgres`） | 数据库 `dragz_admin` |

:::caution 注意 `local.yaml` 与 Compose 初始化库名不一致！
`docker-compose.yml` 和 `docker-compose.infra.yml` 里 `POSTGRES_DB` 是 **`dragz_admin`**，而 `admin-api.local.yaml` 里的 DSN 默认指向 **`dragz_clean_local`**！直接用 `infra.sh` 起容器再 `go run -f etc/admin-api.local.yaml` 时，需要：
1. 在 `postgres` 容器里手动 `CREATE DATABASE dragz_clean_local` 并执行 `deploy/postgres-init.sql` 对该库授权，或
2. 把 `etc/admin-api.local.yaml`（不提交个人修改，或复制一份个人 yaml）里的 DSN 数据库名改为 `dragz_admin`，并确保本机 5432 连的是这套容器而不是另一个本地原生 Postgres。
:::

三个连接串的角色（Docker 初始化脚本 `999_roles.sql` 已建好）：

| 配置项 | 本地 Docker 连接串示例 | 角色权限 |
| --- | --- | --- |
| `Database.DataSource` | `postgres://dragz_app:dragz_app@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_app`（无 BYPASSRLS，RLS 生效） |
| `Database.MigrateDataSource` | `postgres://dragz_migrate:dragz_migrate@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_migrate`（表所有者，负责建表迁移） |
| `Database.PlatformDataSource` | `postgres://dragz_platform:dragz_platform@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_platform`（`BYPASSRLS`，跨租户平台读） |

如果数据卷是在引入 `postgres-init.sql` **之前**创建的老卷，里面只有 `dragz_admin` 超级用户，必须手工补建三个角色（initdb 不会重跑）：

```bash
docker compose --project-directory deploy -f deploy/compose/docker-compose.infra.yml \
  exec -T postgres psql -U dragz_admin -d dragz_admin < deploy/postgres-init.sql
```

若超级用户密码不是默认的，把命令里的用户名替换为实际 `POSTGRES_USER`。

## 4. Vite 开发服务器细节

`frontend/admin/vite.config.ts` 关键配置：

- `server.host: '0.0.0.0'`，**端口 `5279`**，`allowedHosts: true`。
- `/api` 代理：`changeOrigin: true`、`ws: true`（支持 `/api/ws` WebSocket 代理到后端），目标由 `resolveApiTarget()` 决定。
- 常用命令（在 `frontend/admin` 下）：

```bash
pnpm install            # 安装依赖
pnpm dev                # 启动开发服务器 http://localhost:5279
pnpm build              # tsc -b && vite build（开发产物）
pnpm build:prod         # tsc -b && vite build --mode production（生产构建，生产部署用这条）
pnpm typecheck          # 仅 TS 类型检查
pnpm lint               # oxlint src
pnpm check:i18n         # 检查中英文语言包 key 对齐
pnpm test               # vitest run
```

## 5. 本地调试常见检查项

启动顺序建议：**PostgreSQL/Redis 健康 → `admin-api`（负责核心迁移、引导 SQL、菜单同步、插件自动拉起）→ `jobs-runner`（复用同一套库表与 Redis）→ 前端**。

1. 访问 <http://127.0.0.1:5280/api/ready>，返回 `code: 0` 表示数据库与 Redis 都就绪。
2. 如果浏览器登录后一直 401 或登录接口跨域异常：开发环境走 Vite `/api` 同源代理（前端请求 `VITE_GLOB_API_URL=/api`），不要在前端绕过代理直接写死后端 IP 导致 Cookie `SameSite` 或跨域问题。
3. 如果启动报 `schema migration ... was edited after it was applied`：你本地修改了已入库的核心迁移文件，恢复该文件并把改动写成新编号文件，或用 `reset.sh` 重置本地数据卷（见 [数据库迁移机制](/database/migration)）。
4. 如果启动报 `system:oauth-audit:query` 找不到归属菜单：全新库缺少 `system_oauth_audit` 菜单行，按 [启动与数据库问题](/faq/startup) 中的 SQL 补一行即可。
5. 想重置数据库到完全干净状态（WSL2/Linux）：`bash deploy/scripts/reset.sh`（会要求输入 `yes`，删除 postgres/redis/upload 卷后重新拉起）。
