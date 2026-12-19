# 部署与运维脚本

[English](README.md) | **中文**

一键栈入口在 `deploy/scripts/`（compose 文件在 `deploy/compose/`，镜像定义在 `deploy/docker/`），本地进程重启助手在 `deploy/dev/`。全部脚本为仅支持 Linux 的 Bash，统一 LF 换行。Linux 原生运行，Windows 必须在 WSL2 内运行；不支持 Git Bash、Windows 原生可执行文件或 macOS。Linux 安装 Docker Engine + Compose，Windows 使用启用 WSL2 集成的 Docker Desktop。

## 本地开发

| 目标 | 一条命令 |
|------|----------|
| 全栈启动（前端构建 + postgres/redis/api/worker/nginx） | `bash deploy/scripts/up.sh` |
| 只起后端和依赖（跳过前端构建） | `bash deploy/scripts/up.sh --api-only` |
| 只起 postgres + redis，后端用 `go run` 跑 | `bash deploy/dev/infra.sh` |
| 看状态 + 健康探针 | `bash deploy/scripts/ps.sh` |
| 跟随日志（可指定服务） | `bash deploy/scripts/logs.sh [admin-api]` |
| 停止（保留数据卷） | `bash deploy/scripts/down.sh` |
| 停止并清空数据库后重建 | `bash deploy/scripts/reset.sh` |
| 重启一个后端开发进程（admin-api / jobs-runner） | `bash deploy/dev/backend.sh <service>` |
| 重启后端开发进程（默认两者） | `bash deploy/dev/backend.sh` |
| （重）启动 admin-ui Vite 开发服务器（Linux / Windows） | `bash deploy/dev/frontend.sh` · `deploy\dev\frontend.bat` |

启动完成后：

- 管理后台 <http://127.0.0.1:5279>
- API 健康检查 <http://127.0.0.1:5280/api/health>
- 默认账号 `admin` / `Dragz123`（由 `migrations/001_system_init.sql` 种入，首次登录需改密）

该种子值只影响新数据库。存量数据库保留当前密码；可使用 [`k3s/README_CN.md`](k3s/README_CN.md#从已有的-qinghe-部署升级) 中带旧哈希条件的 SQL 轮换未改过的默认账号，不会覆盖用户已经改过的密码。

`up.sh` 是幂等的：重复执行只会重建有变化的镜像层。

`deploy/dev/backend.sh` 可在任意目录执行。命令会停止所有匹配的重复进程，等待进程退出和端口释放，再为每个指定服务只启动一个新实例。admin-ui 的 Vite 开发服务器会随源码热更新，不属于后端重启范围：需要时（重）启动它——Linux/WSL 用 `deploy/dev/frontend.sh`，Windows 用 `deploy/dev/frontend.bat`（内部调用 `frontend.ps1`）；两者都使用 Vite `--strictPort`，避免静默换端口。

### 端口被占用

如果 5432 / 6379 / 5280 / 5279 已被别的服务占用（本机就长期被其他 Postgres/Redis 容器占用），用 override 文件改端口即可，不必改仓库里的 compose：

```bash
cp deploy/compose/ports.override.example.yml deploy/compose/ports.override.yml
DRAGZ_EXTRA_COMPOSE="$PWD/deploy/compose/ports.override.yml" bash deploy/scripts/up.sh
```

`ports.override.example.yml` 里用的是 `!override`，它会**替换**基础文件的 `ports` 列表；普通合并是追加，冲突的端口映射仍然存在，起不来。

`up.sh` / `ps.sh` 会用 `docker compose port` 读回真实映射端口，健康探针和最终输出的 URL 会自动跟着变。

> 注意：容器之间仍走 compose 内部网络（`postgres:5432`、`redis:6379`），override 只影响宿主机端口。

## 生产（k3s）

生产链路保持不变，入口在 `deploy/k3s/`：

| 目标 | 命令 |
|------|------|
| 构建并推送镜像 | `bash deploy/k3s/build-and-push.sh --tag vX.Y.Z` |
| 端到端部署（构建、上传、初始化、发布） | `bash deploy/k3s/deploy.sh --key /path/to/key.pem` |
| 上传部署文件并滚动发布 | `bash deploy/k3s/deploy-manual.sh [key.pem]` |
| 宿主机 postgres/redis | `docker compose --project-directory deploy --env-file deploy/.env.prod -f deploy/compose/docker-compose.prod-infra.yml up -d` |

生产密钥填在 `deploy/.env.prod`（gitignored），字段说明见 `deploy/.env.prod.example`。数据库以三身份连接（`dragz_app` / `dragz_migrate` / `dragz_platform`，见 `postgres-init.sql`），应用不再用超级用户，否则 RLS 形同虚设；详细步骤见 [`k3s/README.md`](k3s/README_CN.md)。

## 约定

- 目录布局：`dev/` 本地进程重启助手，`scripts/` 一键入口（含共用 `scripts/common.sh`），`compose/` compose 文件与端口 override，`docker/` 镜像定义，`postgres-init.sql` 数据库初始化 SQL，`k3s/` 生产清单，`.env.prod.example`（本目录根部）对应真实的 `deploy/.env.prod`。
- 脚本共用 `scripts/common.sh`，它只被 `source`，不单独执行。
- 所有 compose 调用都带 `--project-directory deploy`，因此**在哪个目录执行脚本都一样**。
- `curl` 一律加 `--noproxy '*'`：Windows 上系统代理会拦截 `127.0.0.1`，导致健康检查误报。
- 破坏性操作（`down.sh --volumes`、`reset.sh`）必须手动输入 `yes` 确认。

## 三个刻意的设计决定

1. **compose 固定 `name: dragz`**
   Compose 默认用目录名当项目名，`deploy/` 这个目录名很多项目都在用。`docker compose down` 是按项目标签删容器的，项目名撞车会顺手删掉别的项目的容器（本机就发生过一次）。显式命名后互不干扰。
2. **不使用 `--remove-orphans`**
   同理，孤儿清理按项目范围执行，跨项目会误删。代价是改过服务名后旧容器会残留，需要手动 `docker rm`。
3. **Postgres 初始化 SQL 打进镜像**（`deploy/docker/Dockerfile.postgres`）
   原来是 bind mount `backend/migrations/*.sql`。Docker Desktop 的 File Sharing 不包含仓库路径时挂载直接失败（本机 `C:\Users\snail` 都没共享），一键启动就断了。打进镜像后不依赖任何宿主机路径配置，首次建库行为与挂载完全一致。镜像烤入**全部** `backend/migrations/*.sql`（应用没有核心迁移 runner，新库必须完整建表），角色/授权脚本以 `999_roles.sql` 排在最后执行——它会把迁移建出的所有表的所有权收回 `dragz_migrate` 并授权给运行角色；排在迁移前面就会漏掉 `003+` 建的表。`deploy/compose/docker-compose.prod-infra.yml` 也使用同一个镜像，不再 bind mount 单个 SQL 文件。

前端产物 `frontend/admin/dist` 在构建前会被脚本先清空：它是纯构建产物，而让打包器自己清目录在部分受管环境下会触发文件系统保护。
