# Docker Compose 一键部署

`deploy/` 下提供完整的 Docker Compose 部署栈与运维脚本。Compose 项目名显式写死为 **`name: dragz`**（避免目录名叫 `deploy` 时误删机器上其它同名项目的容器），所有脚本都不带 `--remove-orphans`。

:::caution 脚本运行环境：仅 Linux / WSL2
`deploy/scripts/*.sh`、`deploy/dev/*.sh` 和 `deploy/k3s/*.sh` 在 `common.sh` 里硬检查 `uname -s == Linux`，**不支持 Git Bash、macOS 或 Windows 原生 PowerShell 直接执行**（PowerShell 下会报 `Linux only; on Windows run this script inside WSL2`）。Windows 用户请在 WSL2 发行版内运行全部脚本；Windows 原生开发只用 `deploy/dev/*.bat` / `.ps1` 启动宿主机进程（见 [本地源码开发部署](/deploy/local-dev)）。
:::

## 1. Compose 文件组合与端口

`deploy/compose/` 下有 4 个 Compose 文件，职责清晰分离：

| 文件 | 包含服务 | 用途 |
| --- | --- | --- |
| `docker-compose.yml` | `postgres`、`redis`、`admin-api`、`jobs-runner` | 本地后端全栈基础（不含 Web 前端容器） |
| `docker-compose.local.yml` | 追加 `admin-web` | 本地完整全栈（Nginx 托管 SPA 并反代 `/api`） |
| `docker-compose.infra.yml` | 仅 `postgres`、`redis`（与 `docker-compose.yml` 共享卷名） | 基础设施跑容器，Go 服务在宿主机跑源码（`infra.sh` 使用） |
| `docker-compose.prod-infra.yml` | 宿主机生产 `postgres`（`dragz-postgres`）+ `redis`（`dragz-redis`），项目名 `dragz-prod` | K3s 生产环境的数据库/缓存层，跑在 k3s 之外的宿主机 Docker 上 |

### 本地全栈默认端口与账号

| 服务 | 镜像/构建 | 默认映射端口（宿主机 → 容器） | 默认账号/说明 |
| --- | --- | --- | --- |
| `postgres` | 本地构建 `dragz-postgres:local`（基于 `postgres:16-alpine`） | `5432 → 5432` | 库 `dragz_admin`、超级用户 `dragz_admin`、密码 `dragz_admin`（仅本地开发）；另有 RLS 角色 `dragz_app`/`dragz_migrate`/`dragz_platform` |
| `redis` | `redis:7.4-alpine` | `6379 → 6379` | 本地无密码 |
| `admin-api` | `backend/` 下 Dockerfile 构建 | `5280 → 5280` | `GET http://127.0.0.1:5280/api/health` 健康检查 |
| `jobs-runner` | `backend/Dockerfile.jobs-runner` 构建 | 无对外端口 | 消费 `platform` 队列任务 |
| `admin-web` | `deploy/docker/Dockerfile.admin-web`（Nginx） | **`127.0.0.1:5279 → 80`** | 前端入口 <http://127.0.0.1:5279>，自带 `/healthz` 健康端点 |

本地默认登录账号：**`admin` / `Dragz123`**（`001_system_init.sql` 种子写入，`must_change_password = false`，脚本提示首次登录后尽快修改）。上传文件持久化在 named volume `upload-data`（挂载 `/app/data/uploads`）；PostgreSQL 数据在 `postgres-data`，Redis 数据在 `redis-data`。

### 为什么 PostgreSQL 镜像要本地构建？

`deploy/docker/Dockerfile.postgres` 把 SQL 文件**烘焙进镜像**的 `/docker-entrypoint-initdb.d/`：

```dockerfile
COPY backend/migrations/*.sql /docker-entrypoint-initdb.d/
COPY deploy/postgres-init.sql /docker-entrypoint-initdb.d/999_roles.sql
```

- 好处：不依赖 Docker Desktop 的宿主机目录 bind mount 文件共享（Windows 未共享路径或 CI runner 上也能直接起库）。
- `999_roles.sql` 命名刻意排在所有 `00N_*.sql` 迁移之后执行，保证它重设表/函数所有权给 `dragz_migrate`、授权 `dragz_app`/`dragz_platform` 时，所有迁移建的表都已存在。
- 镜像里的 SQL **只在数据卷为空的第一次启动执行一次**（initdb 机制），之后改 `backend/migrations/` 不会自动作用于已存在的卷，而是由 `admin-api` 启动时的 `schema_migration` 台账增量补齐新编号迁移。

## 2. 一键启动与管理脚本

仓库根目录（WSL2 内）执行：

```bash
# 构建前端 SPA（pnpm build）并构建/启动 postgres + redis + admin-api + jobs-runner + admin-web
bash deploy/scripts/up.sh

# 常用参数
bash deploy/scripts/up.sh --no-web      # 不重新构建前端（复用现有 frontend/admin/dist）
bash deploy/scripts/up.sh --no-build    # 不重新构建 Docker 镜像，只拉起容器
bash deploy/scripts/up.sh --api-only    # 只起 postgres + redis + admin-api + jobs-runner，不起 admin-web
```

`up.sh` 的流程：先按需执行前端 `build_web`（调用 pnpm），再用 `docker compose ... up -d [--build]` 拉起服务，最后**主动轮询等待 HTTP 就绪**（`admin-api` 的 `/api/health` 最多等 180 秒，Web 的 `/healthz` 最多等 120 秒）。若超时，自动打印 `ps` 状态和最近日志提示并以非 0 退出码失败。

日常管理脚本（都在 `deploy/scripts/` 下）：

```bash
bash deploy/scripts/ps.sh                 # 查看容器状态与健康检查
bash deploy/scripts/logs.sh               # 跟随所有服务日志
bash deploy/scripts/logs.sh admin-api     # 只看 admin-api 日志
bash deploy/scripts/down.sh               # 停止并删除容器（保留数据卷，安全）
bash deploy/scripts/down.sh --volumes     # 连 postgres/redis/upload 数据卷一起删除（交互确认，危险）
bash deploy/scripts/reset.sh              # 交互输入 yes 确认后 down --volumes 并立即重新 up 重建干净库
```

## 3. 端口冲突处理

本机 5432 / 6379 / 5280 / 5279 被其它数据库或后端占用导致 `up.sh` 失败时，**不要直接改仓库里的 compose 文件**，用官方预留的 override 机制：

```bash
cp deploy/compose/ports.override.example.yml deploy/compose/ports.override.yml

# 编辑 ports.override.yml 修改宿主机映射端口后执行：
DRAGZ_EXTRA_COMPOSE="$PWD/deploy/compose/ports.override.yml" bash deploy/scripts/up.sh
```

示例模板默认把冲突端口替换为：

| 服务 | 替换后的宿主机端口 | 容器内端口（不变） |
| --- | --- | --- |
| `postgres` | `25432` | `5432` |
| `redis` | `26379` | `6379` |
| `admin-api` | `25280` | `5280` |
| `admin-web` | `25279` | `80` |

:::tip 为什么模板里写了 `!override` 标签？
Compose 默认合并多个 `-f` 文件时对 `ports` 列表是**追加**而非替换——直接写新端口会把旧的冲突端口也保留下来继续报错。模板使用 YAML `!override` 标签强制**替换**整个 `ports` 数组。`common.sh` 支持 `DRAGZ_EXTRA_COMPOSE` 传入一个或多个（空格分隔）绝对路径或相对 `deploy/compose/` 的文件名，`up.sh`/`ps.sh` 会通过 `svc_host_port` 自动读回真实宿主机端口做健康检查。
:::

如果改了宿主机 API 端口，用源码 `pnpm dev` 连容器 API 时需设置 `VITE_API_TARGET=http://127.0.0.1:25280`（见 [本地源码开发部署](/deploy/local-dev)）。直连 PostgreSQL 排障时使用映射后的端口和对应角色（如 `dragz_app` 而非超级用户）。

## 4. 容器内 API 配置与生产差距

本地 Compose 里 `admin-api` 和 `jobs-runner` 使用的配置由镜像内配置或挂载配置决定（参考 `backend/etc/admin-api.docker.yaml`）：

```yaml
Database:
  Driver: postgres
  DataSource: postgres://dragz_app:dragz_app@postgres:5432/dragz_admin?sslmode=disable
  MigrateDataSource: postgres://dragz_migrate:dragz_migrate@postgres:5432/dragz_admin?sslmode=disable
```

注意本地 Compose 的配置面向开发便利：开发密钥、`AllowDevSecrets: true`、`CookieSecure: false`、HTTP 明文等**都不适合公网生产**。公网正式部署请使用 [K3s 生产环境部署](/deploy/k3s)，或参照其中的强校验项（`AllowDevSecrets: false`、`CookieSecure: true`、非默认密钥、`DB_BIND_IP` 仅内网绑定）自行加固单机 Docker 部署。

## 5. 数据持久化与备份

- 数据卷位置：Docker named volumes `dragz_postgres-data`、`dragz_redis-data`、`dragz_upload-data`（具体卷名以 `docker volume ls` 为准）。`down.sh`（不带 `--volumes`）**不会删除数据卷**。
- 手动备份 PostgreSQL（本地栈）：
  ```bash
  docker exec dragz-postgres pg_dump -U dragz_admin -d dragz_admin -Fc > backup-$(date +%F).dump
  ```
- 上传目录备份：容器卷内 `/app/data/uploads` 中的文件也需定期备份（若 `sys_file` 指向本地存储而非 S3，数据库与上传文件必须一起备份才一致）。
- **绝对不要**为了「升级数据库」去删数据卷；升级镜像后用 `admin-api` 启动迁移（编号 SQL）增量演进即可。详细迁移规则见 [数据库迁移机制](/database/migration)。
