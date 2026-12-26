# 插件数据库迁移

插件的数据库表变更通过实现可选接口 `Migrator` 提供 SQL 文件来管理，底层由平台迁移引擎 **`platform/migrate`** 执行。它和核心基线迁移（`backend/migrations/`）是两套**独立记账、独立生命周期**的机制。

## 1. 两套迁移机制对比

| 对比项 | 核心基线迁移 | 插件迁移（本篇） |
| --- | --- | --- |
| 代码位置 | `backend/migrations/NNN_name.sql` | `backend/plugins/<id>/migrations/<version>_<name>.sql` |
| 加载方式 | `migrations/embed.go` 嵌入 | 插件自己的 `//go:embed migrations/*.sql` 嵌入 |
| 执行者 | `admin-api` 启动时的核心 bootstrap 流程 | `platform/migrate.Engine`，由 `plugincenter` 在插件安装/启用/启动流程中触发 |
| 版本字段 | 三位数字前缀（`001` 等，`check-migrations.sh` 约束） | `plugin.Migration.Version` 字符串（**按字典序排序**），`Notice`/`member` 用 `"001"`、`"002"` 补零三位数 |
| 记账表 | 核心 `schema_migration` 表 | **`sys_plugin_migration`** 表（按 `(plugin_id, version)` 记录，含 checksum） |
| 能否卸载删除表 | 核心基线不可删除 | 卸载插件时按 `Meta.DropTables` 删表并清除迁移记账记录 |
| 插件停用 | 不影响核心表 | **不删表、不回滚数据**（保留所有表和数据供重新启用） |

## 2. 声明迁移文件的代码模板

官方标准写法（`notice`、`member`、`new-plugin` 脚手架完全一致）：

```go
import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"dragz-admin/backend/internal/plugin"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

func (Plugin) Migrations() []plugin.Migration {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		panic("<pluginID>: read embedded migrations: " + err.Error())
	}
	migrations := make([]plugin.Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), ".sql")
		version, migName, found := strings.Cut(base, "_")
		if !found || version == "" {
			panic("<pluginID>: migration " + entry.Name() + " must be named <version>_<name>.sql")
		}
		body, err := migrationFS.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			panic("<pluginID>: read migration " + entry.Name() + ": " + err.Error())
		}
		migrations = append(migrations, plugin.Migration{
			Version: version, // 例如 "001"
			Name:    migName, // 例如 "init"
			SQL:     string(body),
		})
	}
	return migrations
}
```

`Engine.Run` 内部会调用 `sortedFiles` 再按 `Version` **字符串字典序**做一次稳定排序（`sort.SliceStable`），所以即使 `fs.ReadDir` 返回顺序不同，执行顺序依然确定。

**版本号命名铁律**：因为排序是字符串字典序而非数字大小比较，**`"10"` 会排在 `"2"` 前面**！所以版本号必须统一补零位数（统一用三位 `001`、`002`……`010`），保证 `Version` 在插件内唯一且单调递增。

## 3. SQL 编写的硬规则

### 3.1 禁止 `$1` 绑定占位符，允许一次多条语句

`plugin.Migration` 注释与 `plugincenter` 的 `ApplyMigration` 实现明确规定：迁移 SQL 是**不带任何绑定参数**执行的（pgx 走 simple protocol 一次性执行整个 SQL 文本块），因此：

- 一个 `.sql` 文件里可以写多条 `CREATE TABLE`、`ALTER TABLE`、`INSERT`、`DO $$ ... $$` 语句；
- **绝对不能出现 `$1` 这样的占位符**（会把 `$1` 当语法/未替换参数报错）；
- 如果需要插入业务种子参数，直接在 SQL 里写字面量（记得单引号转义），或用 `DO $$ DECLARE ... BEGIN ... END $$` PL/pgSQL 块。例如 `notice` 插件的迁移就是在纯 SQL 里写死菜单 code 字面量 `'notice'` 做 `UPDATE`。

### 3.2 迁移只执行 SQL，不要直接操作菜单权限

菜单行**优先用 `Meta.Menus` 声明**而不是在迁移里 `INSERT INTO sys_menu`，原因：

- 迁移执行一次后就被 checksum 锁定，后续改菜单结构改不了；
- `Meta.Menus` 声明每次启动/启用都会重新对齐，平台自动分配 `id` 和 `plugin_id`。

唯一例外是像 `notice` 那样的**历史遗留菜单所有权认领**：

- `sys_notice` 页面菜单原本在核心基线 `001_system_init.sql` 里以 `plugin_id = ''` 种入（而基线文件不可改）；
- 插件菜单同步拒绝接管一个 `plugin_id = ''`（属于核心）的菜单行；
- 因此 `notice` 的 `migrations/001_init.sql` 只做一句幂等更新：
  ```sql
  UPDATE sys_menu SET plugin_id = 'notice', updated_at = NOW()
  WHERE code = 'system_notice' AND plugin_id = '' AND deleted_at IS NULL;
  ```
  同时它的 `Start(ctx)` 里也幂等执行同一更新作为启动兜底（用 `ctx.SchemaDB` 加 RLS 旁路事务跑，保证菜单 id 和所有角色/套餐授权原封不动）。

### 3.3 多租户表的安全三件套

任何带租户数据的插件表都必须包含：

1. `tenant_id BIGINT NOT NULL` 列；
2. `ALTER TABLE ... ENABLE ROW LEVEL SECURITY;` **和** `ALTER TABLE ... FORCE ROW LEVEL SECURITY;`（少 `FORCE` 的话表属主默认不受策略约束）；
3. `CREATE POLICY` 使用 `app_rls_bypass() OR tenant_id = app_current_tenant_id()` 同时作为 `USING` 与 `WITH CHECK`；
4. 建议加 `BEFORE INSERT` 触发器调用 `app_fill_tenant_id()`，自动用会话 `app.tenant_id` 填充缺省的 `tenant_id`。

这三个辅助函数由核心多租户迁移安装到数据库中，插件迁移直接调用即可（**不要在自己的迁移里重新定义或覆盖它们**）。更完整的 DDL 模板见 [手写 CRUD 实战](/backend/crud-tutorial)。

## 4. 迁移执行保证（`platform/migrate/engine.go`）

`Engine` 设计得非常精简（只依赖一个 `Store` 接口，完全不 import `internal/*`，所以 `platform` 层保持无业务依赖）：

### 4.1 四个核心保证

1. **按 `Version` 字典序执行**：未应用的版本按序逐个执行。
2. **已应用文件跳过，但校验 checksum**：每次读取数据库 `sys_plugin_migration` 里 `(version → checksum)` 映射；如果该 version 已存在且 checksum 一致则跳过，若 checksum 不一致则返回 **`ErrChecksumMismatch`** 错误并中止运行：
   ```text
   migration checksum mismatch: plugin=demo version=001 (applied ab12..., current cd34...)
   ```
   **绝不静默带错继续运行**（防止代码里的表结构和数据库实际表结构分叉）。
3. **一个文件 = 一个事务（SQL + 记账行原子提交）**：`Store.ApplyMigration` 在同一个事务里执行整份 SQL 脚本并插入 `sys_plugin_migration` 记账行。如果第 3 个文件失败，前 2 个文件已成功提交并记录，第 3 个文件完整回滚（不会出现表建了一半的脏状态），下次启用插件可从失败的第 3 个文件断点续跑。
4. **失败即停止当前批次**：返回错误给上层 `plugincenter`。

### 4.2 `Pending` 与 `PendingAll`（待执行迁移数展示）

- `Engine.Pending(ctx, src)` 计算单个插件还有多少个迁移文件未应用（插件中心列表「待迁移数」列用它）。
- `Engine.PendingAll(ctx, srcs)` 一次性查出**所有插件**已应用的版本集合，在内存里逐个比对，避免对每个插件发一次 SQL 查询（源码注释标记了性能优化编号 `AUDIT PLUGIN-CACHE-001`）。这就是为什么插件列表页列出全部插件待迁移数时不会触发 N+1 查询。

## 5. 运行时失败的不同后果（重要）

同样是迁移执行失败，**发生在不同生命周期入口，系统反应截然不同**：

| 发生时机 | 对插件的影响 | 对 `admin-api` 进程的影响 |
| --- | --- | --- |
| **启动时 `RunStartup` 自动对账已启用插件迁移** | 对于**非 `Builtin`** 插件：迁移失败（或依赖未启用）会**自动把插件禁用（`enabled = false`）**，并把错误文本记录到 `sys_plugin.last_error`，然后继续启动剩余插件 | **进程正常启动**，不会因为一个非核心插件坏了导致全站起不来；插件路由全部返回 404。超管在「插件管理」里能看到失败原因 `last_error` |
| **启动时 `Builtin` 插件迁移/初始化失败** | — | **启动失败退出**（核心基座必须完好） |
| **管理员手动点击「安装」或「启用」** | 事务内出错的迁移文件回滚，插件保持未安装/未启用（或记录错误状态） | 进程继续运行，HTTP 接口向超管返回具体失败错误（HTTP 错误码 + message） |

## 6. 日常改表的正确姿势

### 场景 A：插件还没发布/没人安装过，发现 001 少了一列

如果你确定该插件从未在任何正式环境应用过 `001_init.sql`（比如本地开发自己刚写的，且愿意重置本地库或手动删本地库里的记账行），可以直接改 `001_init.sql`。

否则（已有任何环境执行过它）**不要改** `001_init.sql`！正确做法是新建 `002_add_xxx.sql`：

```sql
ALTER TABLE demo_item ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT TRUE;
CREATE INDEX IF NOT EXISTS idx_demo_item_tenant_enabled ON demo_item (tenant_id, enabled) WHERE deleted_at IS NULL;
```

> 提示：SQL 语句本身尽量写成**幂等可重入**形式（`CREATE TABLE IF NOT EXISTS`、`ADD COLUMN IF NOT EXISTS`、`CREATE INDEX IF NOT EXISTS`、`DROP POLICY IF EXISTS` + `CREATE POLICY`），即便遇到管理员删库后手工补记账行之类的运维操作也更安全。

### 场景 B：误改了已执行文件导致 `ErrChecksumMismatch` 怎么办？

优先做法：**把文件内容恢复为原始版本**，把新改动移到新的 `00N_xxx.sql` 中。

应急救场（仅限你完全确认数据库真实结构已经和手工改过的 SQL 一致时的 break-glass 操作）：在数据库中删除或修正 `sys_plugin_migration` 里对应的 `(plugin_id, version)` 记账行，再重启/启用插件让它重新核对执行（SQL 必须幂等，否则会报表已存在）。这属于人工绕过保护，生产环境慎用。

### 场景 C：卸载插件时哪些表会被删？

- 只有明确列在 `Meta.DropTables` 中的表名才会被 `DROP`；
- `DropTables` 只写普通表名（如 `"demo_item"`），不能写 `public.demo_item` 或加引号——非纯标识符在任何 DDL 执行前就会被校验拒绝；
- 对于「借宿在核心表里的插件功能」（例如 `notice` 使用的核心基线表 `sys_notice`、`sys_notice_read`、`sys_notification`），`DropTables` **保持为空切片 `[]string{}`（或直接不设置）**，卸载时保留表和历史数据；
- 迁移记账表 `sys_plugin_migration` 里属于该插件的记录、插件菜单、`sys_plugin` 目录行、插件租户覆盖配置都由 `plugincenter` 在卸载流程中清理，不需要写进 `DropTables`（也**绝对不要**把 `sys_plugin_migration`、`sys_menu` 写进 `DropTables`！）。
