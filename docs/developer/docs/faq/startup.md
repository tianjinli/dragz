# 启动与数据库问题

本篇集中收录 `admin-api` / `jobs-runner` 启动失败、数据库迁移报错、RLS 权限问题与容器启动异常的根因和解决方法。

## 1. 绑定日志菜单 `system_oauth_audit` 缺失导致启动失败

### 现象

在**全新数据库**上启动 `admin-api`，核心表和引导 SQL 都跑完后，进程在菜单/权限同步阶段报错退出，日志含类似内容：

```text
permission "system:oauth-audit:query" of built-in plugin "system" has no owning menu
```

### 根因（源码核对）

- `backend/internal/httpapi/routes.go` 声明了路由 `GET /api/system/logs/oauth`，并带 `Permission: "system:oauth-audit:query"`、`MenuCode: "system_oauth_audit"`、`MenuName: "查询绑定日志"`。
- 前端 `page-map.tsx` 也已注册了对应组件：`'/system/log/oauth'` → `OAuthAuditPage`（`src/pages/system/oauth-audit`）。
- 但是 `001_system_init.sql` 和 `plugin.sql` 都**没有插入 `code = 'system_oauth_audit'` 的菜单行**。权限同步器（`menuperm.Build`）解析 `MenuCode` 时找不到 `MenuCodeIndex` 对应项，把它归入 `unresolved`；`plugincenter` 的 `syncPermissionMenus` 对**内置插件**的未解析权限采取 fail-closed 策略，直接返回错误拒绝启动。
- 已修复此菜单种子、或后来手工补了该菜单行的数据库不受影响；全新环境或重建卷后第一次启动才会踩中。

### 解决方法（不改源码，直接补菜单行）

用有写权限的数据库连接（如 `psql` 连到对应库）执行下面这条**幂等** SQL（放在 `运维审计` 目录 `code = 'operations'` 下）：

```sql
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, visible, plugin_id)
SELECT p.id, 'page', '绑定日志', 'system_oauth_audit', '/operations/oauth-audit', '/system/log/oauth',
       '', 'lucide:history', 56, TRUE, TRUE, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_oauth_audit' AND deleted_at IS NULL
  );
```

执行后重新启动 `admin-api` 即可通过权限归属检查：

- 超管（`is_super_admin`）登录后侧边栏「运维审计」下会出现「绑定日志」入口；页面组件键 `'/system/log/oauth'` 在 `page-map.tsx` 中已有映射，可直接打开。
- 如果希望菜单先不出现在侧边栏，把上面 SQL 里的 `visible` 改为 `FALSE`（或直接执行 `UPDATE sys_menu SET visible = FALSE WHERE code = 'system_oauth_audit';`），然后通过直达路径 `/operations/oauth-audit` 访问；是否显示只影响菜单树展示，**不影响** `MenuCode` 归属解析（`menuperm` 索引包含不可见菜单）。
- 非超管角色需要查看该页时，在「角色管理」给角色勾选「绑定日志」菜单与对应查询按钮权限。

## 2. 启动报 `schema migration ... was edited after it was applied`

### 根因

`schema_migration` 台账记录了每个核心 SQL 文件应用时的 **SHA-256** 校验和（`core_migrate.go`）。如果修改了已经执行过的 `backend/migrations/NNN_*.sql`（例如把后续补丁合并进 `001_system_init.sql`），启动时当前文件哈希与台账不一致，内核拒绝继续启动以防历史数据漂移。

### 解决

- **正规做法（生产/共享环境）**：把原文件恢复为原始字节内容，把新增 DDL/数据变更写成一个**新编号**文件（如 `003_xxx.sql`），命名符合 `NNN_snake_name.sql` 且三位前缀不重复。
- **纯本地一次性开发库**：确认数据可丢弃时，执行 `bash deploy/scripts/reset.sh`（交互输入 `yes`）清空数据卷后由 Docker 重新初始化全新库。

插件迁移报 `migration checksum mismatch: plugin=...` 同理：不要改已应用的插件迁移 SQL，新增一个版本号更大的 `plugin.Migration` 文件。详见 [数据库迁移机制](/database/migration)。

## 3. 启动报 `SQLSTATE 42501`（无建表/改表权限）或缺少外键

### 现象与根因

- 报错 `permission denied for schema public (SQLSTATE 42501)`：运行时连接用了 `dragz_app`，而 `MigrateDataSource` 留空回退到了 `DataSource`。`dragz_app` 按最小权限设计在 public schema 上没有 CREATE/DDL 权限。
- 报错 `bootstrap plugin schema: missing foreign keys [...]`：`plugin.sql` 的 11 个强制跨租户外键（`requiredConstraints`）有缺失，常见于手工用外部工具重建过某张表（`DROP`/`CREATE` 连带删了外键）或用不完整脚本导入了库。

### 解决

1. 正确填写 `Database.MigrateDataSource`（用户名为 `dragz_migrate` 的连接串），让结构变更走 schema 所有者身份：
   ```yaml
   Database:
     DataSource: postgres://dragz_app:...@127.0.0.1:5432/dragz_admin?sslmode=disable
     MigrateDataSource: postgres://dragz_migrate:...@127.0.0.1:5432/dragz_admin?sslmode=disable
     PlatformDataSource: postgres://dragz_platform:...@127.0.0.1:5432/dragz_admin?sslmode=disable
   ```
2. 如果数据库角色还不存在（老卷升级），用初始化超级用户执行 `deploy/postgres-init.sql` 创建角色、移交表所有权并授权（生产执行后记得改默认密码）。详见 [权限与租户表结构](/database/tables-core)。

## 4. 启动报 `database application role ... is a superuser or has BYPASSRLS`

`internal/app/context.go` 会主动查询 `pg_roles` 检查 `DataSource` 对应角色的 `rolsuper` / `rolbypassrls`：只要为 true，就拒绝启动并报：

```text
database application role "..." is a superuser or has BYPASSRLS; use a separate non-bypass role for Database.DataSource
```

**原因**：`FORCE ROW LEVEL SECURITY` 对超级用户和 `BYPASSRLS` 角色完全无效，用它们跑业务请求等于全租户裸奔。

**解决**：把 `DataSource` 改成 `dragz_app`（或你自己创建的 `NOSUPERUSER NOBYPASSRLS` 角色）；`dragz_admin`（Docker `POSTGRES_USER` 自动创建的账号）只用于运维管理，不能给应用 `DataSource` 用。

## 5. 全新空库 `schema_migration` 被 baseline 盖章，SQL 没执行

如果你用 `pg_restore` 导入了一个空壳 schema 或部分表（已含 `sys_user`），但 `schema_migration` 是空的，`applyCoreMigrations` 会判断「老库已有核心表」走 **baseline** 分支：只把迁移文件写进台账而不重放 SQL。随后可能因为缺列或缺外键失败。

**处理**：先把缺失的列/索引/外键通过新编号增量 SQL 补齐，或在确认环境允许的情况下重建空库（让 `001_system_init.sql` 从头完整执行）。

## 6. 配置密钥相关启动报错

| 报错表现 | 原因 | 处理 |
| --- | --- | --- |
| 拒绝开发默认密钥 / secret too short | `AllowDevSecrets: false` 时 `Auth.AccessSecret` 长度不足 32 字符，或仍是开发默认值 | 用 `openssl rand -base64 48` 生成新密钥填入 |
| `ConfigMasterKey` 非法 / 长度不对 | base64 解码后不是恰好 **32 字节** | 用 `openssl rand -base64 32` 生成 |
| 启动后解密失败（SMTP 密码、社交 `client_secret`、存储 AK/SK 读不出） | 更换了 `CONFIG_MASTER_KEY`，或 `admin-api` 与 `jobs-runner` 两把 key 不一致 | 统一两进程 key；换 key 后需在管理后台重新保存这些加密配置项 |
| `Bootstrap` 管理员相关 | `sys_user` 非空但种子密码期望不匹配等 | 种子只在表空或显式引导逻辑下生效，直接登录已有账号或在库中检查 `sys_user` |

完整配置字段说明见 [配置文件全解](/guide/env-config)。

## 7. Docker / Compose 一键部署启动失败

### `up.sh` 报 Linux only / 权限或命令不存在

- 脚本只支持 **Linux / WSL2**，不支持 Git Bash。WSL2 中确认路径在 Linux 文件系统内（如 `~/code/dragz`）而非 `/mnt/c/...`（跨文件系统性能差且权限位容易出问题）。
- 确认已安装 Docker Compose v2（`docker compose version` 可用）且当前用户在 `docker` 组或能免 sudo 调 docker。

### 端口被占用（5432 / 6379 / 5280 / 5279）

`up.sh` 在 `compose up` 失败时已经给出提示。使用 `ports.override.yml` + `DRAGZ_EXTRA_COMPOSE` 机制替换映射端口，不要直接改基础 compose 文件，详细步骤见 [Docker Compose 一键部署](/deploy/docker)。

### `admin-api` 容器一直 unhealthy 或 `up.sh` 等待 `/api/health` 超时

查看容器日志定位具体失败阶段：

```bash
bash deploy/scripts/logs.sh admin-api
# 或直接查看最近 100 行
docker compose --project-directory deploy -f deploy/compose/docker-compose.yml -f deploy/compose/docker-compose.local.yml logs --tail=100 admin-api
```

常见原因排序：
1. `postgres` 健康检查未过 → `admin-api` `depends_on: condition: service_healthy` 根本没启动；用 `bash deploy/scripts/ps.sh` 看 Postgres 状态。
2. 全新库触发本文第 1 条的 `system_oauth_audit` 未归属错误。
3. 老卷上的 `001_system_init` 校验和被改动（第 2 条）。
4. `jobs-runner` 或 API 的 `DATABASE` 连的是宿主机 `127.0.0.1`：容器里 `127.0.0.1` 是容器自己，容器配置必须用服务名 `postgres`（参考 `backend/etc/admin-api.docker.yaml`）。

## 8. 页面能开但接口 404 / 502，或 Vite 代理连不上

- 先用 `curl --noproxy '*' -s http://127.0.0.1:5280/api/health` 绕过系统代理直接测后端（Windows/macOS 配了 HTTP_PROXY 时，本机回环请求有时会被代理截走导致假超时）。
- 前端开发服务器（端口 **5279**）代理目标由 `vite.config.ts` 的 `resolveApiTarget()` 决定；如果后端跑在另一台机器或改了端口，显式设置：
  ```bash
  VITE_API_TARGET=http://127.0.0.1:25280 pnpm dev
  ```
- 改了 `vite.config.ts` 或代理目标后需要**重启 `pnpm dev`**，Vite 不会热重载代理配置。
