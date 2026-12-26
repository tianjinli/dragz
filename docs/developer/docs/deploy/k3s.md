# K3s 生产环境部署

仓库内置的单节点 K3s 方案位于 `deploy/k3s/`。核心架构思想：**PostgreSQL 与 Redis 放在宿主机 Docker Compose 里、独立于 K3s 集群之外**，Pod 通过无 selector 的 Service + 手写 Endpoints 访问数据库——这样集群重建、K3s 升级都不会碰到数据。

## 1. 架构拓扑

```text
公网域名（示例 diy.cszqq.top，A 记录指向节点公网 IP）
        │ :443 / :80
        ▼
  Traefik Ingress（k3s 自带，ingressClassName: traefik，TLS 终止）
   ├── path /api (Prefix) ──► Service/admin-api:5280
   └── path /    (Prefix) ──► Service/admin-web:80（nginx 托管构建好的 SPA，不再反代 /api）

Deployment/admin-api     replicas: 1（strategy: Recreate），hostPath 挂载 /data/dragz/uploads
Deployment/jobs-runner   replicas: 2（RollingUpdate maxSurge:1 maxUnavailable:0），不对外暴露 Ingress
Deployment/admin-web     replicas: 1（RollingUpdate），hostPath 共享上传目录

宿主机 docker compose（项目名 dragz-prod，docker-compose.prod-infra.yml）：
  postgres:16-alpine（容器名 dragz-postgres）+ redis:7.4-alpine（容器名 dragz-redis）
  只绑定内网 IP ${DB_BIND_IP}:5432 / :6379，不暴露公网
  Pod 通过 dragz-postgres.${NS}.svc.cluster.local（无 selector Service + Endpoints → 节点内网 IP）访问
```

| 工作负载 | 关键配置（见对应 `*.yaml`） |
| --- | --- |
| `admin-api` | 容器端口 `5280`；`readinessProbe` 与 `livenessProbe` 均打 `/api/health`（延迟 5s/30s）；requests `200m/256Mi`、limits `500m/512Mi`；策略 `Recreate`（避免多副本同时执行启动迁移与菜单引导写冲突） |
| `jobs-runner` | 容器端口 `8890`；readiness 打 `/api/ready`、liveness 打 `/api/health`；`terminationGracePeriodSeconds: 330`（大于 `ShutdownTimeoutSeconds: 300`）；`replicas: 2` 多实例靠 leader 选举保证 Cron 只由一个实例触发；带 Prometheus scrape 注解；requests `100m/192Mi`、limits `300m/384Mi` |
| `admin-web` | 容器端口 `80`；探针 `/healthz`；使用 `Dockerfile.admin-web.prod` + `nginx.admin.prod.conf`（只服务静态文件和安全响应头，`/api` 由 Traefik 直接转给 `admin-api`） |
| 命名空间与 Secret | Namespace `dragz-prod`；ConfigMap `dragz-config`（挂载 `admin-api.yaml` 与 `jobs-runner.yaml`）；Secret `dragz-app-secrets`（DSN、Redis、密钥）；拉镜像 Secret `hub-registry` |

## 2. 准备 `deploy/.env.prod`

把模板复制一份并填真实随机值（`deploy/.env.prod` 已加入 gitignore）：

```bash
cp deploy/.env.prod.example deploy/.env.prod
```

推荐生成命令：
- `ADMIN_AUTH_SECRET`：`openssl rand -base64 48`（至少 32 字符，admin-api 与 jobs-runner 共用）。
- `CONFIG_MASTER_KEY`：`openssl rand -base64 32`（解码后恰好 32 字节，**admin-api 与 jobs-runner 必须完全相同**，否则加密存储的 SMTP/OAuth/存储密钥无法解密）。
- `PG_PASSWORD` / `REDIS_PASSWORD` / 三个业务角色密码：`openssl rand -hex 16`。

`deploy-app.sh` 使用 `require_secret` **强制拦截空值与开发默认密码**，下面任何一项是空或默认值都会 `FATAL` 退出：

| 变量 | 禁止的开发默认值 |
| --- | --- |
| `PG_PASSWORD` | 不能为空 |
| `APP_DB_PASSWORD` | `dragz_app` |
| `MIGRATE_DB_PASSWORD` | `dragz_migrate` |
| `PLATFORM_DB_PASSWORD` | `dragz_platform` |
| `REDIS_PASSWORD` | 不能为空 |
| `ADMIN_AUTH_SECRET` | `development-only-replace-before-production-123456` |
| `CONFIG_MASTER_KEY` | `MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=` |
| `BOOTSTRAP_ADMIN_PASSWORD` | `Dragz123` |

其他重要变量：
- `DB_BIND_IP`：宿主机内网 IP（生产宿主机 Postgres/Redis 只监听该内网地址和本机，**不要填 `0.0.0.0`**）。
- `REGISTRY_SERVER` / `REGISTRY_USERNAME` / `REGISTRY_PASSWORD` / `APP_TAG`：镜像仓库地址与版本标签（默认示例仓库为 `hub.cszqq.top`）。
- `ALIDNS_ACCESS_KEY_ID` / `ALIDNS_ACCESS_KEY_SECRET`：用于 cert-manager DNS-01 签发证书的阿里云 RAM 凭据（需目标域名的 DNS 管理权限）。

:::warning 关于生产改密与 SQL 初始密码
`deploy/postgres-init.sql` 在空卷首次执行时会创建开发默认密码（`dragz_app` 等）的角色，`deploy-app.sh` 每次部署也会用 `docker exec -i dragz-postgres psql ... < deploy/postgres-init.sql` 幂等重跑该脚本（重跑不会改已有角色密码，但脚本 `ALTER ROLE` 属性部分会重设）。首次初始化后、应用启动前，务必手动把数据库里三个业务角色的密码改成 `.env.prod` 里的值：

```bash
docker exec -i dragz-postgres psql -U "$PG_USER" -d "$PG_DATABASE" <<'SQL'
ALTER ROLE dragz_app WITH PASSWORD '这里填 APP_DB_PASSWORD';
ALTER ROLE dragz_migrate WITH PASSWORD '这里填 MIGRATE_DB_PASSWORD';
ALTER ROLE dragz_platform WITH PASSWORD '这里填 PLATFORM_DB_PASSWORD';
SQL
```

另外：`001_system_init.sql` 种子本身已经写入 `admin`（密码 `Dragz123`），所以 `Bootstrap.AdminPassword` 只在 `sys_user` 为空时兜底生效；K3s 首次上线后应立即用种子密码登录并修改 `admin` 密码。
:::

## 3. 一键端到端部署

### 3.1 首次准备服务器

参考 `deploy/k3s/scripts/bootstrap-server.sh`（由 `deploy.sh` 远程 sudo 调用）：

- 安装 `apt` 版 `docker.io` + `docker-compose-v2`（**移除 snap 版 docker**：snap 版受 AppArmor 限制无法 bind-mount `/data/dragz`）。
- 安装 K3s（中国大陆用 `INSTALL_K3S_MIRROR=cn` 走 `rancher-mirror.rancher.cn`）。
- 安装 Helm、cert-manager。
- 写入 containerd 加速 `/etc/rancher/k3s/registries.yaml`（`docker.io` → `mirror.ccs.tencentyun.com`，`quay.io`/`ghcr.io` → DaoCloud 镜像）与宿主机 `/etc/docker/daemon.json`。

如果你的服务器在海外、网络可直连 GitHub/Docker Hub，可按标准 k3s 文档自行准备环境后跳过 bootstrap（传 `--skip-bootstrap`）。

### 3.2 执行一键脚本（本地 Linux 或 WSL2）

```bash
# 默认部署到脚本内置示例服务器；正式使用通过参数或环境变量指定你自己的服务器与私钥
bash deploy/k3s/deploy.sh \
  --server 1.2.3.4 \
  --user ubuntu \
  --key ~/.ssh/id_ed25519 \
  --tag v1.0.4
```

`deploy.sh` 参数与流程：

| 参数 / 环境变量 | 说明 |
| --- | --- |
| `--server` / `SERVER` | 目标主机 IP 或域名（脚本校验字符合法性） |
| `--user` / `SSH_USER` | SSH 登录用户（需 sudo 免密，默认 `ubuntu`；校验合法 Linux 用户名字符） |
| `--key` / `SSH_KEY` / `DRAGZ_KEY_PATH` | SSH 私钥路径（必填，脚本会自动 `chmod 600`） |
| `--tag` | 镜像标签（不传则用 `build-and-push.sh` 读取的 `APP_TAG`） |
| `--skip-build` | 跳过本地构建推送镜像（复用远端已有同名 tag 镜像） |
| `--skip-bootstrap` | 跳过首次系统初始化（已装过 docker/k3s/cert-manager 时增量发布用） |

脚本内部顺序：
1. `build-and-push.sh`：加载 `.env.prod`，`docker login`，在 `frontend/admin` 跑 **`pnpm build:prod`**，构建三个镜像（`admin-web` 用 `Dockerfile.admin-web.prod` 且构建上下文为**仓库根目录**；`admin-api` 与 `jobs-runner` 用 `backend/Dockerfile` 和 `backend/Dockerfile.jobs-runner`）并 push 到 `${REGISTRY_SERVER}/dragz/<name>:<TAG>`。
   - 注意：`build-and-push.sh` 构建前端用的是 pnpm，而后端 Go 镜像由 Dockerfile 内多阶段构建。
2. 在远端准备 `/opt/dragz`（`chown` 给 SSH 用户），用 `scp` 上传整个 `deploy/` 目录和 `backend/migrations/*.sql`（上传到 `/opt/dragz/backend/migrations/`，供 PostgreSQL bootstrap 镜像构建 `COPY` 使用）。
3. 远端 `sudo bash /opt/dragz/deploy/k3s/scripts/bootstrap-server.sh`（除非 `--skip-bootstrap`）。
4. 远端 `sudo bash /opt/dragz/deploy/k3s/scripts/deploy-app.sh`。

### 3.3 `deploy-app.sh` 在服务器上做了什么

1. 严格校验 `.env.prod` 中的密钥（上文 `require_secret` 表）。
2. 启动宿主机 `docker-compose.prod-infra.yml`（Postgres + Redis，`/data/dragz/pg` 与 `/data/dragz/redis` 绑定目录持久化，配置 json-file 日志单文件 20MB、保留 5 个）。
3. 幂等执行 `deploy/postgres-init.sql` 确保 RLS 角色存在。
4. `kubectl apply` `namespace.yaml`；生成/更新 ConfigMap `dragz-config`、Secret `dragz-app-secrets`（自动拼好 `ADMIN_DB_DSN`/`ADMIN_MIGRATE_DSN`/`ADMIN_PLATFORM_DSN` 与 `JOBS_*` 三个 DSN，host 指向 `dragz-postgres.dragz-prod.svc.cluster.local`）、拉镜像 Secret `hub-registry`；若配置了 AliDNS Key 则生成 `alidns-secret`。
5. 用节点内网 IP 替换 `external-db.yaml.tpl` 里的 `__NODE_IP__` 后 apply（无 selector Service `dragz-postgres`/`dragz-redis` 指向节点内网 IP 的 Endpoints）。
6. apply `tls.yaml`（`letsencrypt-prod` ClusterIssuer + `dragz-tls` Certificate）。
7. apply 三组 Deployment/Service 与两个 Ingress（`dragz-api` 匹配 `/api` 前缀、`dragz-web` 匹配 `/` 前缀，TLS secret 均为 `dragz-tls`），`kubectl set image` 更新为本次 `APP_TAG`。
8. 依次 `kubectl rollout status`（每个最多 240 秒）并打印 Pod/Service/Ingress/Certificate 状态与健康检查命令。

## 4. TLS 证书（cert-manager + 阿里云 DNS-01）

仓库 `tls.yaml` 默认用 **Let's Encrypt DNS-01**（阿里云 DNS webhook），原因与离线/内网验证需求有关。首次使用需一次性安装 AliDNS webhook 并确认 RAM 凭据 Secret：

```bash
helm repo add alidns https://wjiec.github.io/alidns-webhook
helm upgrade --install alidns-webhook alidns/alidns-webhook \
  -n cert-manager \
  --set groupName=acme.cszqq.top \
  --set image.repository=registry.cn-hangzhou.aliyuncs.com/wjiec/alidns-webhook \
  --set image.tag=latest
```

日常证书排障（在服务器上）：

```bash
sudo k3s kubectl -n dragz-prod get certificate
sudo k3s kubectl -n dragz-prod describe certificate dragz-tls

# 凭据填错导致 Challenge 卡终态失败时，清掉旧挑战与终态资源重试（不要直接删运行中的 Ingress）：
sudo k3s kubectl -n dragz-prod delete certificaterequest,order,challenge --all
sudo k3s kubectl -n dragz-prod delete certificate dragz-tls
sudo k3s kubectl -n dragz-prod delete secret dragz-tls
```

如果 `dragz-tls` secret 被删，cert-manager 重新签发前 TLS 会短暂不可用，建议优先只删 `order/challenge/certificaterequest` 让控制器自行重试。

## 5. 国内网络镜像兜底与离线交付

### 5.1 镜像仓库不可用时离线导入

```bash
# 本地导出（按 build-and-push.sh 推送的 3 个镜像 + postgres/redis 基础镜像需要另存）
docker save -o dragz-images.tar \
  hub.cszqq.top/dragz/admin-web:$TAG \
  hub.cszqq.top/dragz/admin-api:$TAG \
  hub.cszqq.top/dragz/jobs-runner:$TAG

scp dragz-images.tar user@server:/tmp/
ssh user@server "sudo k3s ctr -n k8s.io images import /tmp/dragz-images.tar"
```

工作负载声明了 `imagePullPolicy: IfNotPresent`，节点本地已有同名 tag 镜像时不会再去仓库拉取。注意：若导入后版本号与线上 Deployment 当前 image tag 不同，需执行 `kubectl -n dragz-prod set image` 或重新 apply 对应 tag。

### 5.2 配置自定义域名

清单中的 `diy.cszqq.top` 是示例域名。换成你自己的域名需要同步改三处：
1. `deploy/k3s/ingress.yaml` 中 `tls.hosts` 和 `rules.host`。
2. `deploy/k3s/config/admin-api.yaml` 和 `jobs-runner.yaml` 中的 `Auth.CookieDomain`（或留空走同域默认）。
3. `deploy/.env.prod` 的域名配置，并确认 DNS A 记录已指向节点 IP。

## 6. 日常运维命令

在 K3s 服务器上：

```bash
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml   # 或用 sudo k3s kubectl

sudo k3s kubectl -n dragz-prod get pods -o wide
sudo k3s kubectl -n dragz-prod logs -f deploy/admin-api --tail=200
sudo k3s kubectl -n dragz-prod logs -f deploy/jobs-runner --tail=200

# 滚动重启（改了 ConfigMap 里的 yaml 配置后，envFrom/ConfigMap 不会自动触发 Pod 重启，需手动 restart）
sudo k3s kubectl -n dragz-prod rollout restart deploy/admin-api deploy/jobs-runner

# 升级发布（本地构建推送新 tag 后执行增量发布）
bash deploy/k3s/deploy.sh --server <IP> --key ~/.ssh/<key> --tag v1.0.5 --skip-bootstrap
```

数据库升级：**不要删除 `/data/dragz/pg`**。升级前先 `pg_dump` 备份；新版本镜像启动时会通过 `MigrateDataSource`（`dragz_migrate`）自动执行新增的编号 SQL 与幂等引导语句。
