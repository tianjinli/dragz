# 内核与插件运行时

内核由两部分组成：`internal/kernel`（无状态装配：校验、拓扑排序、路由表构建）与 `platform/plugincenter`（有状态运行时：数据库目录、迁移执行、菜单/权限同步、运行期开关与快照）。

![插件生命周期](/diagrams/plugin-lifecycle.svg)

## 1. 注册与编译期开关

所有插件集中注册在 `backend/plugins/all/all.go`：

```go
func All() []plugin.Plugin {
	return []plugin.Plugin{
		system.Plugin{},
		notice.Plugin{},
		member.Plugin{},
		// scaffold:insert
	}
}
```

`// scaffold:insert` 是脚手架的固定锚点：

- `cmd/new-plugin` 会自动在这一行上方插入 import 和切片元素；
- `pluginapi` 的 `Assemble`（安装外部插件包）也会寻找并改写这个锚点；
- **不要删掉这行注释**，否则后续自动化工具会找不到插入位置。

内核本身（`internal/kernel`）是插件无关的：任何对 `all.All()` 返回切片的测试都可以直接传给 `kernel.Build` 验证，无需数据库或 Redis。

## 2. `kernel.Build` 启动前校验

`internal/kernel/registry.go` 的 `Build` 在任何数据库连接之外先完成静态校验。任何一项失败都会让 `admin-api` 在启动时直接报错退出（`logx.Must`），把问题挡在 CI 或测试阶段，而不是等运营人员点按钮时才发现。

| 校验项 | 失败条件 | 设计原因 |
| --- | --- | --- |
| 插件 ID 合法性 | 不匹配 `^[a-z][a-z0-9]{2,15}$` | ID 同时用作目录名、表前缀、配置命名空间和日志标签 |
| 插件 ID 唯一性 | 两个插件声明相同 `Meta.ID` | 避免目录与路由归属歧义 |
| 依赖完整性 | `Meta.DependsOn` 指向未编译进二进制的插件 ID | 编译进 `all.go` 就应当能解析依赖 |
| 依赖拓扑排序 | 存在循环依赖（Kahn 算法无候选节点） | 保证迁移、菜单同步和初始化按依赖先后执行 |
| 拓扑同级排序 | 按 `(Meta.Order, Meta.ID)` 升序 | 同层依赖排序结果确定，不受 map 遍历随机性影响（system Order 默认 0，notice Order 100，member Order 200） |
| 路由去重 | 两个插件声明相同的 `METHOD + PATH` | 防止后注册路由静默覆盖先注册路由 |
| 权限码归属唯一 | 同一个权限码被不同插件声明（含 `AnyOf` 内） | 按钮在 `sys_menu` 里以 `code` 为唯一键，跨插件重复会导致授权串台；同一插件内多个路由共享一个权限码是合法的 |
| 审计目录合并 | 插件 `AuditModules` / `AuditActions` 与核心或其它插件冲突、编码格式非法 | 操作日志的 `module`/`action` 有 CHECK 约束，不能写未定义值 |
| 审计契约校验 | 非公开、非 GET/HEAD/OPTIONS、且未设置 `Audit: false` 的路由，推导出的 module 或 action 不在合并后的审计目录中 | 保证每一条写操作的审计日志都有明确的分类标签；忘记声明审计分类会在启动时直接暴露 |

菜单 `code` 的全局唯一性（跨插件、与核心菜单不冲突）和 `ParentCode` 存在性/无环检查，则在随后的 `plugincenter.New` 中完成（`menuperm.OrderMenus` + `menuOwner` map），同样是**启动即失败**。

## 3. `RunStartup` 启动流程详解

`api.RegisterRoutes` 调用 `plugincenter.Service.RunStartup(ctx)` 完成数据库侧初始化。整个启动阶段持有超时 60 秒的启动锁（避免多副本同时冷启动跑迁移互相踩踏）。

执行顺序如下：

1. **获取启动互斥锁**（超时 60s），`defer` 释放。
2. **`repo.Bootstrap(ctx)`**：执行核心迁移（`schema_migration` 账本驱动的 `migrations/*.sql`）以及 `internal/store/sql/plugin.sql` 中的引导 DDL/修复语句（补齐基线后演进的字段、索引、菜单和套餐种子、清理废弃表如 `sys_platform_operator`）。
3. **`repo.Seed(ctx)`**：确保默认租户（id=1, code=`default`）、内置免费套餐（`free`）、默认租户管理员角色及初始授权存在。
4. **`SyncCatalog`**：把 `all.All()` 中所有编译期插件写入 `sys_plugin` 目录表。
   - 新编译进来的插件插入时 **`enabled = false`（出厂即暗）**。
   - 已存在的插件更新名称、版本、描述、内置标记，但**保留原有的 `enabled` 状态**。
5. **`SyncAuditCatalog`**：把核心 + 插件合并后的审计模块/动作目录同步到 `sys_audit_catalog` 表，供数据库 CHECK 约束和前端筛选使用。
6. **首次 `reload`**：加载插件快照到内存。
7. **`SyncTenantSettings`**：仅针对当前已启用的插件，把 `Meta.TenantSettings` 声明的参数同步到 `sys_config`（带 `owner_plugin` 归属与校验上下界），未启用插件的参数不污染租户设置页。
8. **逐插件检查与迁移**（按拓扑顺序，只遍历 `enabled = true` 的插件）：
   - **依赖检查**：若其 `DependsOn` 中有插件处于停用状态，写入本地化存储的错误信息 `last_error`。若当前插件是 `Builtin`，直接报错终止启动；普通插件则**自动将其置为停用**并记录日志。
   - **迁移检查**：实现 `Migrator` 的插件，通过 `platform/migrate` 执行未应用的 SQL 文件。若迁移失败：内置插件直接报错终止启动；普通插件记录 `last_error` 并**自动停用它自己**（回退内存快照），避免带着半残 schema 对外服务。
   - 迁移成功则清空该插件的 `last_error`。
9. **`syncPluginMenus`**：处理各插件 `Meta.Menus` 声明的菜单（分配 ID、解析 `ParentCode`、绑定 `plugin_id`、挂载到已有页面下）。
10. **`syncPermissionMenus`**：把已启用插件贡献的路由权限投影为 `sys_menu` 的按钮行（必须在菜单同步之后，因为按钮要挂到页面行下面）。
11. **最终 `reload`**：刷新内存快照，使上述同步对当前进程立即可见。

:::tip 为什么菜单要放在迁移之后同步？
历史版本插件曾在迁移 SQL 里插入菜单。先跑迁移再执行声明式菜单同步，可以保证插件新建的页面已经存在，紧接着同步权限按钮时能找到挂载点。
:::

## 4. 运行期四种生命周期操作

插件管理页面调用 `/api/system/plugins/...` 触发以下操作（HTTP 请求等待锁的超时为 10 秒，避免点击按钮卡死太久）：

| 操作 | 前置条件 | 执行动作 | 对系统的影响 |
| --- | --- | --- | --- |
| **安装** `Install` | 编译在二进制内、尚未完成安装（`installed_at` 为空） | 执行待处理迁移、盖章 `installed_at` 与 `sys_plugin_migration` 账本、同步声明菜单 | **只安装不启用**：接口继续 404，菜单不显示 |
| **启用** `Enable` | 已编译；若 `installed_at` 为空会自动先安装；依赖插件必须全部启用（不满足则拒绝并报错） | 跑迁移、同步租户设置、挂载菜单与按钮、置 `enabled = true`、更新快照、清理 `last_error` | 下一轮请求即可访问；其它副本最迟 5 秒通过 Watch 感知 |
| **停用** `Disable` | 非 `Builtin`；且没有其它**已启用**插件依赖它（或按依赖策略处理） | 仅把 `enabled` 翻为 `false`、更新快照 | **不 DROP 任何表**；菜单立即从 SQL 查询裁剪；新请求到 Gate 即 404；notice 的到期投递器在下一个 tick 检查 `Enabled` 并跳过 |
| **卸载** `Uninstall` | 非 `Builtin` 且非 `NoUninstall`；**必须处于停用状态** | 在一个事务里 `DROP TABLE`（仅限 `Meta.DropTables` 声明的普通标识符表名）、删除插件菜单、清理插件审计目录归属、删除 `sys_plugin_migration` 记录与 `sys_plugin` 行；同时清理 `Meta.TenantSettings` 对应的配置与租户覆盖值 | 插件回到「从未安装」状态；重新启用时需走完整安装迁移 |

### `Builtin` 与 `NoUninstall` 的区别

- `Builtin: true`（目前只有 `system`）：既不能停用，也不能卸载。`Enabled()` 对内置插件恒返回 `true`。
- `NoUninstall: true`（目前只有 `member`）：**可以停用**（保留全部会员、积分、等级数据），但**永远不能卸载删表**，保护用户资产数据不被误删。
- `notice`：普通业务插件，可停用也可卸载。但它的 `DropTables` **刻意留空**，因为它的三张表（`sys_notice`、`sys_notice_read`、`sys_notification`）由核心基线迁移创建，插件迁移并不重建它们；如果卸载时把表删掉，用户的历史站内信和公告阅读记录会永久丢失，而且核心仪表盘/邀请流程依赖这些表。代码对这些核心路径加了 `dragz_*` 表存在性守卫，使插件表异常缺失时降级为 no-op。

## 5. 内存快照与多副本收敛

`Service` 内部用 `atomic.Pointer[snapshot]` 保存不可变快照：

```go
type snapshot struct {
    enabled map[string]bool
    builtin map[string]bool
}
```

- 路由 Gate 读取快照是**纯内存原子读**，无锁、不查数据库，QPS 开销极小。
- 每个副本启动一个 Watch 协程，周期为 `plugincenter.DefaultWatchInterval = 5 * time.Second`，定时重读 `sys_plugin` 表并原子替换快照。
- 因此：在副本 A 上停用插件，本副本立即 404，其它副本最迟约 5 秒后同步 404。
- 若你想缩短收敛时间，可以调小 `DefaultWatchInterval`，但代码注释指出作者刻意不引入 Redis Pub/Sub 做开关广播——一张小表的轮询比重连/丢消息逻辑更可靠。

## 6. Runner 扩展点（后台常驻工作）

插件除了实现 `Plugin`（`Meta()` + `Routes()`），还可以选择实现两个可选接口：

- `plugin.Migrator`：`Migrations() []Migration` —— 提供迁移脚本；
- `plugin.Runner`：`Start(ctx *app.Context) func()` —— 在 `RunStartup` 完成、快照就绪后调用一次。

`Start` 的规则（写在接口注释里）：

1. **绝对不能阻塞**，应当启动 goroutine 后立刻返回停止函数。
2. 此时 `ctx.Plugins` 已经可用，插件内部应在每次工作时检查插件是否启用，保证运行中被「停用」后无需重启就能停下实际动作（notice 插件的 30 秒到期投递器就是这么做的）。
3. 返回的 `stop` 函数（可为 `nil`）会被 `app.Context.Defer` 收集，在进程关闭 `ctx.Close()` 时**逆序执行**。
