# 插件契约参考

本篇是后端插件 `Meta`、`Menu`、`TenantSetting`、`AuditEntry`、`Route`、`Migration` 全部结构体字段和生命周期 API 行为的完整参考手册。所有字段定义以 `backend/internal/plugin/plugin.go` 和 `platform/plugincenter` 源码为准。

## 1. `plugin.Meta` 字段详解

| 字段 | 类型 | 默认值 / 约束 | 详细说明 |
| --- | --- | --- | --- |
| `ID` | `string` | **必填**，正则 `^[a-z][a-z0-9]{2,15}$` | 插件唯一标识，同时作为目录名、租户设置键前缀、审计归属与 `sys_menu.plugin_id` 的值。内核 `Build` 拒绝重复 ID |
| `Name` | `string` | 建议填写 | 插件显示名称（展示在插件中心列表） |
| `Version` | `string` | 建议遵循 semver | 插件声明版本号，展示于插件中心；运行期兼容性校验用的是 `manifest.json` 的 `engineRange`（独立包组装时） |
| `Description` | `string` | 可选 | 插件简介 |
| `DependsOn` | `[]string` | 默认 `nil` | 依赖的插件 ID 列表。**内核会校验依赖 ID 真实存在（拒绝 unknown dep）、无循环依赖（Kahn 拓扑排序检测环）、依赖拓扑先于本插件初始化**；启用时要求依赖插件处于已启用状态；启用某个依赖未开启的插件时，非 `Builtin` 插件会被自动禁用并记录 `last_error` |
| `Order` | `int` | 默认 `0` | 拓扑同级排序的**次级平局裁决权重**（先按 `DependsOn` 拓扑层级，同级再按 `Order` 升序，再按 `ID` 字典序保证确定性）。`Order` 只决定初始化先后顺序，不表达业务依赖 |
| `Menus` | `[]Menu` | 可选 | 插件声明的侧边栏菜单/目录节点，平台负责写入 `sys_menu` 并分配自增 `id` |
| `DropTables` | `[]string` | 可选 | 卸载（Uninstall）时物理 DROP 的表名列表。必须是**纯标识符**（`^[a-z_][a-z0-9_]*$` 风格的简单表名，**禁止带 schema 前缀 `public.xxx`、双引号、反引号或分号**），DDL 执行前全部校验，有非法字符直接拒绝卸载。若表已在库中删除通常配合 `IF EXISTS` 处理 |
| `AuditModules` | `[]AuditEntry` | 可选 | 贡献的操作日志模块代码及中英文标签，内核 `Build` 校验编码格式与唯一性并检查冲突，启动同步到 `sys_audit_catalog` |
| `AuditActions` | `[]AuditEntry` | 可选 | 贡献的操作日志动作代码及中英文标签，规则同上 |
| `TenantSettings` | `[]TenantSetting` | 可选 | 插件贡献的「租户可覆盖设置」，展示在「租户中心 → 租户设置」 |
| `Builtin` | `bool` | 默认 `false` | 内置核心插件标记。`Builtin: true` **不能停用、不能卸载**，启动迁移或启用失败会直接导致整个进程启动失败（非内置插件则会自动禁用并记 `last_error` 而允许进程启动）。只有 `system` 使用 |
| `NoUninstall` | `bool` | 默认 `false` | 可停用（保留表和数据），但**禁止卸载**。`member` 插件使用它保护自己的会员资产表不被 DROP。注意停用本身不受 `NoUninstall` 限制 |

## 2. `plugin.Menu` 字段与同步语义

```go
type Menu struct {
	Code       string // sys_menu.code，全表业务唯一键（含核心菜单）
	ParentCode string // 父菜单的 Code；空字符串表示顶级菜单
	Type       string // "page"（空字符串默认视为 page）或 "directory"
	Name       string // 首次插入写入 sys_menu.name 的名称
	RoutePath  string // 前端路由路径（directory 可给分组路径）
	Component  string // pageMap 中的 key，如 "/member/list"；directory 留空
	Redirect   string // 目录默认重定向路径（可选）
	Icon       string // 图标名，如 "lucide:contact"
	Sort       int    // 首次插入时的排序序号
}
```

### 菜单同步的精确规则（重点理解）

1. **平台拥有 ID，声明只给业务键**：插件永不指定 `sys_menu.id`，平台自动通过 `ParentCode` 查父菜单 ID 并写入 `parent_id` 和 `plugin_id = Meta.ID`。
2. **为什么放声明而不放迁移**：迁移有 checksum 冻结——一旦写入迁移把菜单 `name` 拼错或 `id` 撞车就永久固化了；而声明式菜单在**每次启动和每次启用插件时**都会被重新对齐，改代码里的声明即可修复配置。
3. **管理员改过的字段不覆盖**：`Name` 和 `Sort` 只在**首次插入**时使用；之后管理员在菜单管理里改名、调序，插件重启同步**不会覆盖**管理员的心血。结构性归属（`plugin_id`、父子归属关系、路由与组件对齐）由平台同步维护。
4. **唯一性与冲突**：`Code` 必须与整个 `sys_menu`（包括核心菜单）中其它存活行不冲突。如果插件声明的 `Code` 已被另一个插件或手工菜单占用，同步会**大声报错失败**，绝不静默跳过或抢占。
5. **组件映射硬检查**：仓库测试 `TestPluginMenuComponentsMapped`（`backend/plugins/all/pages_test.go`）会扫描 `all.All()` 中每个插件 `Meta.Menus` 里所有非空 `Component`，要求前端 `page-map.tsx` 文本里包含该字符串 key。漏写 `page-map` 会直接测试失败。
6. **停用与启用时的表现**：插件停用时其所属菜单被隐藏/裁剪，不再出现在侧边栏与 `/auth/menus` 中；重新启用时按声明恢复菜单结构。卸载插件时删除属于该插件的菜单及对应授权关联。

## 3. `plugin.Route` 字段详解

```go
type Route struct {
	Method          string
	Path            string
	Public          bool
	Permission      string
	Platform        bool
	AnyOf           []string
	Audit           *bool
	AuditPermission string
	AuditModule     string
	AuditAction     string
	MenuCode        string
	MenuName        string
	RateLimit       int
	Handler         func(ctx *app.Context) http.HandlerFunc
}
```

| 字段 | 默认行为 | 说明 |
| --- | --- | --- |
| `Method` / `Path` | 必填 | 如 `http.MethodPost` 与 `"/api/demo/orders/:id/pay"`；内核拒绝任何插件间重复的 `Method+Path`（路由冲突） |
| `Public` | `false`（受保护） | 为 `true` 时跳过鉴权、Tenant 事务和权限 Guard，只走 `Localize → HostTenant → Gate → RateLimit → Handler`。受保护链为 `Localize → HostTenant → Gate → Authenticate → Tenant → RateLimit → Audit → Guard → Handler` |
| `Permission` | `""` | 单个权限码；为空且无 `AnyOf` 时表示**登录即可访问**（受保护，但不卡特定权限码，适合个人中心等场景） |
| `AnyOf` | `nil` | 权限码数组，满足其中任意一个即放行。与 `Permission` 的码一起参与权限按钮同步与跨插件重复码检查 |
| `Platform` | `false` | 限制仅平台超管（`is_super_admin` 且启用）可访问，自动开启 RLS 旁路。不单独产生按钮，可与 `Permission` 叠加使用 |
| `Audit` | `nil`（默认审计非公开写方法） | `nil` 时非 Public 且非 GET/HEAD/OPTIONS 自动写操作日志；显式 `Audit: &falseBool` 可关闭特定路由的审计（需用辅助函数取指针，Go 不能直接 `boolPtr` 字面量取地址，可用包内 `func boolPtr(b bool) *bool`） |
| `AuditPermission` | 空 → 回退到 `Permission` 再回退 `AnyOf[0]` | 审计行里记录的权限码字段值（当多条权限共享一个 Handler 或想统一归档审计来源时使用） |
| `AuditModule` | 空 → 取权限码前两段（点号连接） | 必须在 `sys_audit_catalog` 中存在（由种子、核心或 `Meta.AuditModules` 声明同步而来），内核启动校验非空合法性 |
| `AuditAction` | 空 → 取权限码最后一段，再退化到 HTTP 方法 | 必须在 `sys_audit_catalog` 动作目录中存在；非标准动作名请用 `AuditAction` 指定通用动作（如 `update`、`execute`）并在 `Meta.AuditActions` 补充 |
| `MenuCode` | 空 → 按权限码去掉最后一段、`-` 换 `_` 逐级找最长匹配菜单 | **插件强烈建议显式填写**，因为插件菜单 code 常与权限码前缀不一致（例如权限 `member:user:query` 配 `MenuCode: "member_list"`） |
| `MenuName` | 空 → 按内置词表从权限码生成中文名 | 生成按钮的中文显示名（如「调整会员积分」）。注意 `nameperm.Name` 只在新建/复活时或特定逻辑写入，管理员后续改名不会被频繁覆盖 |
| `RateLimit` | `0` → 按默认匿名 120 / 登录 600 次每分钟 | 每分钟请求预算上限。设置正整数覆盖默认值，如 `RateLimit: 5` 限制测试发送接口 |
| `Handler` | 必填 | 签名 `func(ctx *app.Context) http.HandlerFunc`：接收共享上下文返回标准 handler，闭包中可安全读取 `ctx.DB`、`ctx.Redis`、`ctx.Bus` 等 |

### 内核 `kernel.Build` 在启动时替你拦截的错误

- 插件 ID 不合法或重复；依赖不存在或成环；
- 两条相同 `Method + Path` 路由；
- 跨插件权限码冲突（同一个权限码在不同业务路由/不同插件中重复定义冲突场景——`Permission`/`AnyOf` 统一检查）；
- 审计目录声明冲突（与已有 `sys_audit_catalog` 或另一插件声明的同 code 不一致）；
- 非公开非 GET/HEAD/OPTIONS 且 `Audit != false` 的路由缺失合法审计模块/动作声明。

## 4. `plugin.AuditEntry` 格式约束

```go
type AuditEntry struct {
	Code string // 模块码：小写点分格式（如 member.user、demo.order）；动作码：小写下划线格式（如 adjust、publish_batch）
	ZH   string // 中文显示名（用于操作日志筛选下拉）
	EN   string // 英文显示名
}
```

- `Code` 全局唯一，不能与核心目录或其它插件已声明的 code 冲突或重定义；一旦存入 `sys_audit_catalog` 并被操作日志引用就**不能改名定义**（历史日志需要保持可读）。
- 插件 `Routes()` 声明了自定义 `AuditModule: "demo.order"` 时，**务必同时**在 `Meta.AuditModules` 写 `{Code: "demo.order", ZH: "演示订单", EN: "Demo Orders"}`——启动时 `SyncAuditCatalog` 会先把它写进 `sys_audit_catalog` 以满足表的 CHECK 约束。

## 5. `plugin.TenantSetting` 字段详解

```go
type TenantSetting struct {
	Key          string
	Group        string // 分组 code，空默认等于插件 ID
	GroupZH       string // 分组中文标题，空回退到 Meta.Name
	GroupEN       string // 分组英文标题
	NameZH       string // 设置项中文名称
	NameEN       string // 设置项英文名称
	RemarkZH     string // 中文说明
	RemarkEN     string // 英文说明
	ValueType    string // "string" / "number" / "boolean" / "json"
	DefaultValue string // 默认值（统一以字符串形式存 sys_config.config_value）
	Required     bool   // 是否必填（不允许为空）
	Min          *float64 // 数值型最小值（含边界，仅 ValueType = number 用）
	Max          *float64 // 数值型最大值（含边界，仅 ValueType = number 用）
}
```

规则：

- **`Key` 必须以 `"<pluginID>."` 开头**：例如 `member` 插件的键叫 `"member.pointsPerYuan"`（合法），不能叫 `"pointsPerYuan"`（缺前缀）或 `"system.xxx"`（抢核心命名空间）。核心已有键如果被插件认领（owner 认领），则保留已有租户覆盖值不清除。
- `Min` / `Max` 在**后端 API 校验和前端表单校验双重生效**（ inclusive 闭区间）。
- 同步与生命周期：启动（仅对启用插件）、安装/启用时同步进 `sys_config`（`tenant_overridable = true`、`owner_plugin = <插件ID>`、`plugin_meta` 存元数据）；插件停用期间在租户设置页隐藏；卸载插件时连同租户覆盖行一并清理。

## 6. 生命周期 API 行为对照表

插件中心接口位于 `/api/system/plugins`（全部 `Platform: true`，超管专属）：

| 接口 | 权限码 | 后端逻辑要点 | 边界限制 |
| --- | --- | --- | --- |
| 查看插件列表 `GET /api/system/plugins` | `system:plugin:query` | 返回编译期注册插件列表 + `sys_plugin` 状态 + `installed_at` + 待执行迁移数（`PendingAll` 一次查询统计）+ `last_error` | — |
| 安装 `POST /api/system/plugins/:id/install` | `system:plugin:install` | 执行迁移 + 写 `installed_at`（`Install` 方法），**不启用插件** | 已安装则幂等；迁移失败报错回滚该文件 |
| 启停 `PUT /api/system/plugins/:id/enabled` | `system:plugin:manage` | 请求体 `{"enabled": true/false}`。启用：未安装先装 → 检查依赖插件均已启用 → 迁移 → 同步菜单/按钮/租户设置 → 更新快照。停用：标记禁用，裁剪菜单，快照 5 秒内传播各副本 | `Builtin` 插件停用请求直接拒绝；启用某插件时其 `DependsOn` 有未启用的依赖会失败 |
| 卸载 `DELETE /api/system/plugins/:id` | `system:plugin:uninstall` | 执行 `DropTables` DDL 删表 → 删插件菜单与角色/套餐关联 → 删 `sys_plugin_migration` 迁移记账与 `sys_plugin` 记录 → 清理 `owner_plugin` 设置及租户覆盖 → 同步内存快照 | 必须处于**已停用**状态；`Builtin` 拒绝；`NoUninstall` 拒绝；`DropTables` 含非纯标识符拒绝。表结构 DDL 与清理事务的安全边界以 `plugincenter/service.go` 实现为准 |

操作锁：`plugincenter` 内部对启动流程有 **60 秒**启动锁，对启用/停用切换操作有 **10 秒**互斥锁，防止并发点击或多个管理员同时操作同一插件导致迁移重入。

## 7. 插件可用的 `app.Context` 字段

编写 Handler、Runner 或事件订阅时，你拿到的 `ctx *app.Context` 上常用字段：

| 字段 | 类型/说明 | 使用场景 |
| --- | --- | --- |
| `ctx.DB` | 运行态业务库连接（角色 `dragz_app`，NOBYPASSRLS） | 绝大多数租户业务读写，配合 `store.DBTX(r.Context(), ctx.DB)` 使用 |
| `ctx.SchemaDB` | 迁移/属主连接（角色 `dragz_migrate`） | 插件迁移、DDL 修复（普通业务 SQL 不要用！） |
| `ctx.PlatformDB` | 平台旁路连接（角色 `dragz_platform`，BYPASSRLS） | 平台跨租户聚合（谨慎使用，普通 Handler 不要用） |
| `ctx.Plugins` | `pluginstate.Runtime` | 查询插件当前是否启用（`notice` 后台循环靠它实现停用不干活） |
| `ctx.Bus` | `*eventbus.Bus` | 进程内跨插件发布/订阅事件（见 [跨插件通信](/plugin/communication)） |
| `ctx.WS` | WebSocket Hub（可为 nil） | 推送实时消息（`notice` 判断 `ctx.WS != nil` 后才启动推送器） |
| `ctx.Defer(fn)` | 注册进程退出清理回调 | `Runner.Start` 返回的停止函数即注册到这里 |
