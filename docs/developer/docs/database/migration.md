# 数据库迁移机制

dragz 有**三套相互独立又按顺序衔接的迁移机制**，搞清它们的边界能避开 90% 的启动报错和「改 SQL 不生效」问题：

1. **PostgreSQL 首次空卷初始化**：`/docker-entrypoint-initdb.d/` 直接按文件名顺序执行 `backend/migrations/*.sql`，再执行 `999_roles.sql`（`deploy/postgres-init.sql`）。
2. **核心迁移（Core Migrations）**：`admin-api` 启动时由 `PluginRepository.Bootstrap()` → `applyCoreMigrations()` 执行 `backend/migrations/*.sql`，用 `schema_migration` 表记账。
3. **启动引导语句（Bootstrap Statements）**：每次 `Bootstrap()` 在核心迁移后无事务台账地**幂等重放** `plugin.sql` 中约数百条 `-- name:` 命名 SQL，并做外键断言与序列校准。
4. **插件迁移（Plugin Migrations）**：插件声明的 `[]plugin.Migration` 由 `platform/migrate.Engine` 按插件执行，用 `sys_plugin_migration` 记账，通常发生在插件启用或启动拉起插件时。

## 1. 启动时的完整执行顺序

`Bootstrap()`（代码位于 `backend/internal/store/plugin.go` 与 `core_migrate.go`）的精确步骤：

1. 在上下文和单连接上开启 `app.rls_bypass`（引导要做跨租户结构修复）。
2. 连接使用 **`MigrateDataSource`**（`ctx.SchemaDB`，即 `dragz_migrate` 角色；留空时回退 `DataSource`）。直接用 `dragz_app` 跑迁移会报 `SQLSTATE 42501`（`dragz_app` 在 public schema 上没有 CREATE 权限）。
3. 执行 `applyCoreMigrations`（见下节）。
4. 顺序执行 `bootstrapStatements`（`plugin.sql` 全部命名 SQL）。任意一条报错立即中止启动。
5. 执行 `assertSchemaConstraints`：检查 11 个关键外键是否存在，缺失则启动失败并列出外键名。
6. `warnIfRLSBypassed`：检查当前连接角色是否 `SUPERUSER`/`BYPASSRLS`，若是则打印醒目 WARNING（表所有者虽然受 FORCE RLS 约束，但超级用户和 `BYPASSRLS` 角色完全豁免 RLS）。
7. `migrateLegacyAPIPermissions`：把早期独立 API 权限表迁移成菜单按钮并删除旧表。
8. 后续应用启动流程继续执行插件同步、菜单权限归属检查（`syncPermissionMenus`）、种子角色/管理员兜底和审计目录同步。

## 2. 核心迁移：`migrations/*.sql` 与 `schema_migration`

### 2.1 文件命名规则

`backend/migrations/embed.go` 对文件名有**硬校验**：

- 必须匹配 **`NNN_snake_name.sql`**：三位数字前缀 + 下划线 + 仅含小写字母/数字/下划线的名称。
- 三位数字前缀**全局唯一**，重复前缀（如两个 `002_...`）在 `migrations.List()` 直接报错。
- `version` = 文件名去掉 `.sql`（如 `001_system_init`）。
- `checksum` = 文件完整字节内容的 **SHA-256 十六进制字符串**（64 位）。
- 文件按 `version` 字符串字典序排序执行。

### 2.2 `applyCoreMigrations` 的三种分支

`core_migrate.go` 每次启动先建 `schema_migration`（若不存在），读出 `version -> checksum` 后分三种情况：

| 场景 | 判定条件 | 行为 |
| --- | --- | --- |
| 全新空库（非 Docker initdb） | `schema_migration` 为空，且 `sys_user` 不存在（`to_regclass('public.sys_user') IS NOT NULL` 为 false） | 按版本顺序逐个执行所有未记录 SQL，执行后插入 `(version, checksum)` |
| 老库首次接入台账（Baseline） | `schema_migration` 为空，但 `sys_user` **已存在** | **不执行 SQL**，只在一个事务里把所有当前文件的 `version, checksum` 盖章写入 `schema_migration`（防止重放历史清库/改种子脚本） |
| 已有台账的常规升级 | `schema_migration` 非空 | 跳过已记录版本；对未记录的新文件执行 SQL 后插入台账 |

### 2.3 为什么「核心迁移必须幂等」且「绝对不能改已应用的 SQL 文件」

核心迁移与插件迁移的事务模型**不同**，这是源码注释明确强调的：

- 核心迁移文件**自带 `BEGIN/COMMIT`**，引擎通过 `conn.ExecContext` 原样执行文件，**执行完后再单独 INSERT 一行到 `schema_migration`**。如果进程在两步之间崩溃，重启会**重新执行这个文件**——所以每个核心迁移文件必须可重复执行（`IF NOT EXISTS`、`ON CONFLICT DO NOTHING`、幂等 UPDATE 等）。
- 如果某个 `version` 已在 `schema_migration` 中，而当前二进制的文件 SHA-256 与台账里的 `checksum` 不一致，启动立即报错：
  ```text
  schema migration 001_system_init was edited after it was applied (applied ..., current ...)
  ```
  **绝不自动修复或强行覆盖**，因为改历史文件会造成不同环境数据漂移。

### 2.4 当前工作区的一个真实风险点

当前 Git 工作区中有一份未提交改动：把 `002_social_provider_one_enabled.sql` 折叠合并进了 `001_system_init.sql` 并删除了 `002` 文件。

- 在**全新空数据卷**上：PostgreSQL initdb 或全新 `applyCoreMigrations` 只跑 `001`，一切正常。
- 在**已经记录过旧版 `001_system_init` 校验和的老库**上：新版本二进制一启动就会因 `001` 的 SHA-256 变化而拒绝启动。

正确做法是把变更写进**新编号的增量文件**（例如 `003_social_provider_one_enabled.sql`），保持 `001_system_init.sql` 字节不变。若确实是在本地开发库上原地合并了 `001` 且只想临时绕过（仅限本地可丢数据的开发环境），可删除数据库卷重建：

```bash
bash deploy/scripts/reset.sh   # 会要求手动输入 yes 确认，清空 postgres-data 重建
```

生产或已有数据的库**禁止**用删台账行来绕过校验和检查；若确属 break-glass 运维操作，必须先备份并用新编号迁移补齐差异。

## 3. 如何正确新增一个核心迁移

假设仓库当前最大编号是 `001`（`001_system_init.sql`）：

1. 新建 `backend/migrations/002_add_something.sql`（编号取当前最大前缀 + 1，不能复用 `001`）。
2. SQL 写成幂等形式，例如：
   ```sql
   BEGIN;
   ALTER TABLE public.sys_config ADD COLUMN IF NOT EXISTS example_flag BOOLEAN NOT NULL DEFAULT FALSE;
   COMMIT;
   ```
3. 不需要改 `migrations/embed.go`（`//go:embed *.sql` 自动打包）。
4. 若改了表结构且希望 `sqlc` 类型同步，同步更新 `backend/schema/tables.sql` 后重新运行 sqlc 生成。
5. 提交前在 `backend/` 下执行 `bash scripts/check-migrations.sh`（迁移命名与内容规范检查）和 `go test ./migrations/...`（对应 `backend/migrations/files_test.go`）。

:::tip 表结构变更后还要不要写 `plugin.sql`？
`plugin.sql` 是**每次启动都会执行的幂等引导层**，适合菜单改名/移动、补齐字典种子、修正序列、迁移旧权限表这类「与启动状态收敛相关」的逻辑；纯粹的表结构演进应放在编号迁移文件里。两者都可能做 `ADD COLUMN IF NOT EXISTS`，但要确保 `plugin.sql` 不会把新迁移刚改的值覆盖回旧值。
:::

## 4. 插件迁移机制

插件在 `plugin.Migrator` 接口的 `Migrations() []plugin.Migration` 中返回 `{Version, Name, SQL}`（SQL 文件通过 `//go:embed migrations/*.sql` 嵌入）。`platform/migrate/engine.go` 保证：

| 特性 | 行为 |
| --- | --- |
| 排序 | 按 `Version` 字符串**字典序**排序（所以版本号要固定位数，如 `001_init.sql` 用 `"001"`） |
| 记账与主键 | 写入 `sys_plugin_migration(plugin_id, version, name, checksum, applied_at)`，主键 `(plugin_id, version)` |
| 单文件单事务 | **一个文件 = 一个数据库事务 + 一行台账记录**，由 `Store.ApplyMigration` 原子提交 |
| 失败恢复 | 某文件失败即停止，之前已提交的文件保留；下次启用插件从失败文件继续（断点续跑） |
| 校验和锁定 | 已应用文件的 `checksum`（SHA-256）与当前嵌入文件不同 → 返回 `ErrChecksumMismatch`，拒绝继续 |
| 重复版本 | 同一插件 `Migrations()` 里两个文件 `Version` 相同会被 `sortedFiles` 拒绝 |

插件迁移 SQL 里**不要使用 `$1` 位置参数**（`migrate` 用 `ExecContext` 整段执行文本脚本，不绑定参数），也不要在里面依赖某个请求用户的事务上下文。涉及跨租户更新的种子语句（如更新 `sys_config` 或菜单）要按 RLS 规则处理，必要时由引导语句的 `app.rls_bypass` 上下文执行。

### 启用前预估与卸载清表

- 管理端 `GET /api/system/plugins` 返回列表时，服务层通过 `Engine.PendingAll`（一次查询全部已应用版本）算出每个插件的待执行迁移数，让管理员在启用前看到需要跑几个 SQL。
- 插件卸载（`DELETE /api/system/plugins/:id`）默认**只清菜单、角色授权和插件状态，不自动删业务表**；只有实现了相应卸载清表契约（`DropTables` 列表）的插件才会按声明删除数据表。`notice` 插件复用核心表，它的 `DropTables` 为空，卸载不会删公告数据。

## 5. 常见迁移报错排查

| 报错关键字 | 原因 | 处理 |
| --- | --- | --- |
| `was edited after it was applied` | 修改了已执行的 `migrations/NNN_*.sql` | 恢复原文件内容，把新变更写成下一个编号的新文件 |
| `checksum mismatch: plugin=...` | 修改了已应用的插件迁移 SQL | 恢复插件迁移文件原文；新变更放新版本号文件 |
| `core migration prefix NNN is used by ...` | 两个核心迁移文件前三位编号相同 | 重命名较新的文件为未占用的新编号 |
| `SQLSTATE 42501`（permission denied for schema public） | 用 `dragz_app` 连库做迁移，或未配置 `MigrateDataSource` | 配置 `MigrateDataSource` 为 `dragz_migrate` 连接串 |
| `missing foreign keys [...]` | 历史基线化重建库漏了 `plugin.sql` 中的复合外键，或表被外部工具重建 | 先备份，再按 `plugin.sql` 中对应 `ADD CONSTRAINT` 语句补齐缺失外键 |
| `duplicate key value violates unique constraint "sys_x_pkey"` | SQL 用了显式 `id` 种子值但序列没推进 | 重启 `admin-api` 让 `NewPluginRepositoryExecPgClass3` 自动对所有 serial 列执行 `setval` 校准 |
