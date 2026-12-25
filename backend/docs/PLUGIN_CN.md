# 插件开发指南

[English](PLUGIN.md) | **中文**

后端的业务功能以**编译期插件**的形式接入。插件只负责「声明自己贡献了什么」，装配、排序、开关、迁移全部由内核和平台层完成。这份文档说明怎么写一个插件，以及写完必须自检什么。

相关文档：[CONVENTIONS_CN.md](CONVENTIONS_CN.md)（分层与授权约定）、[../../README_CN.md](../../README_CN.md)（快速开始）。

## 1. 什么时候做成插件

做成插件，而不是往 `internal/` 里塞：

- 会**整块上下线**的功能（某个业务模块）。
- 拥有**自己的表**和**自己的菜单页面**。
- 需要「出厂即暗、管理员打开才生效」的交付形态。

不要做成插件：跨插件共享的基础设施（那是 `platform/`）、框架契约本身（那是 `kernel/`）、以及需要被所有插件直接 import 的工具（放 `internal/pkg/`）。

## 2. 目录结构

```
plugins/<id>/
  manifest.json          独立交付元数据（id/version/engineRange/components）
  plugin.go              Meta() + Routes()，可选 Migrations()
  migrations/
    001_init.sql         迁移文件，只增不改
  <其他实现文件>.go
```

`<id>` 必须匹配 `^[a-z][a-z0-9]{2,15}$`（`plugin.ValidID`）。它同时是目录名、表名前缀、配置命名空间和 `sys_menu.plugin_id` 的值。

**表前缀约定**：`sys_*` 只给核心基线表；插件自有表用 `<id>_*`（不带 `sys_`），例如 `demo` 插件的 `demo_item`、`member` 插件的 `member_user` / `member_level`。历史遗留的 `sys_notice*` 等插件外置表是例外，不再作为新插件的命名范本。

## 3. 契约

宿主引擎版本与允许依赖写在 `pluginapi`（当前 `EngineVersion = 1.0.0`）。组装进主仓后，插件 Go 代码应只依赖：

- `internal/plugin` — `Meta` / `Route` / `Migrator` / `Runner`
- `internal/app` — `*app.Context`（DB、缓存、翻译、Casbin…）
- `platform/httpx` — 与核心一致的响应封套与请求助手（`OK` / `Fail` / `FailHTTP` / `Decode` / `Localized` / `CurrentUserID` / `PathID` / `QueryInt`），插件不要自己复制一套
- `platform/eventbus` — 跨插件异步协作
- `pluginapi` — 可选；读取引擎版本或复用交付工具类型

禁止依赖 `internal/httpapi`（唯一豁免是 `plugins/system`，P6 之后会删掉）。

最小运行时契约只有两个方法：

```go
type Plugin interface {
    Meta() Meta
    Routes() []Route
}
```

需要建表时再实现可选能力 `Migrator`（`Migrations() []Migration`）——能力接口用类型断言收集，所以插件只选择自己需要的部分。

需要后台常驻工作（轮询、到期投递）时实现可选能力 `Runner`：

```go
// Start 在插件运行时快照就绪后调用一次（此时 ctx.Plugins 已可用），
// 不能阻塞；返回的停止函数会注册到 app.Context.Defer。
func (Plugin) Start(ctx *app.Context) func() { ... }
```

`Start` 在每次启动时都会调用，与插件是否启用无关，因此常驻循环内部要用
`ctx.Plugins.Enabled("<id>")` 判断当前是否启用（参考 `plugins/notice`）。

```go
type Plugin struct{}

func (Plugin) Meta() plugin.Meta {
    return plugin.Meta{
        ID: "demo", Name: "演示插件", Version: "0.1.0",
        DependsOn: []string{"system"},   // 依赖的插件必须先初始化
        Order:     10,                   // 同层排序的 tiebreaker，无语义
        DropTables: []string{"demo_item"}, // 卸载时 DROP 的表
        Menus:     []plugin.Menu{{Code: "demo_page", Name: "演示插件", /* 见第 6 节 */}},
        Builtin:   false,                // true = 不可停用
    }
}
```

`DropTables` 只在插件**卸载**时使用（见第 7 节）。迁移是只增不改的，无法从中反推出建了哪些表，
所以建表插件必须自己声明；不声明就卸载，表会留在库里变成孤儿。名字必须是纯标识符
（`^[a-z][a-z0-9_]{0,62}$`），带 schema、带引号、大写的都会被拒绝，一条 DDL 都不会执行。

`Route` 的字段里，除了 `Method/Path/Handler` 与 go-zero 一一对应，其余都交给内核中间件：

| 字段 | 作用 |
|------|------|
| `Public` | 免认证（登录、健康检查、验证码）。仍然会走本地化和限流 |
| `Permission` | 单个权限码；留空表示「登录即可」 |
| `AnyOf` | 命中任一权限码即放行 |
| `Audit` | `nil` = 按默认规则记录写操作；`false` = 跳过审计 |
| `AuditPermission` | 覆盖审计行里记录的权限码 |
| `MenuCode` | 权限按钮挂载的页面码；留空则由权限码推导 |
| `MenuName` | 覆盖自动生成的中文按钮名 |

## 4. 注册

只有一个地方：`plugins/all/all.go`。

```go
func All() []plugin.Plugin {
    return []plugin.Plugin{
        system.Plugin{},
        demo.Plugin{},
        // scaffold:insert
    }
}
```

加一个 import + 一个 slice 元素即可。**推荐用生成器**（会改到 `// scaffold:insert`）：

```bash
cd backend
go run ./cmd/new-plugin -id demo -name "演示" -with-frontend -with-migration
```

**没有热加载**：启用/停用改变的是行为，不是二进制。停用后业务路由必须 **404**（Gate 在 Authenticate 外层），与路径不存在不可区分。

相关：[`SYSTEM_MIGRATION_CN.md`](SYSTEM_MIGRATION_CN.md)（system / httpapi 边界）。

## 4.1 独立交付（发布包 + 编译期组装）

业务插件可以**前后端打成一个 zip 独立交付**；装进环境时仍组装进主仓再编译，运行时模型不变。`system` 等 builtin 留在主仓，不打成交付包。

包布局：

```
plugin-<id>-v<semver>/
  manifest.json
  backend/                 # 对应 plugins/<id>
  frontend/
    page-map.json            # pack 时记录的 page-map 条目（含固定路由页，如 /system/message/index）
    pages/...                # 对应 Meta.Menus[].Component 的整个页面目录
    locales/en.json|zh.json  # 仅含 pages.<id> 片段
```

`manifest.json` 字段：`id`、`name`、`version`、`dependsOn`、`engineRange`（如 `>=1.0.0 <2.0.0`）、`components`（管理端页面路径列表）；可选依赖字段：`dependsOnRepos`、`goRequires`、`npmDependencies`（见下文「依赖处理」）。`engineRange` 必须被宿主 `pluginapi.EngineVersion` 满足。

```bash
# 从已接入主仓的插件打出交付包
go run ./cmd/pack-plugin -id demo -o dist/plugin-demo-v0.1.0.zip

# 构建流水线选装：解包写入 plugins/、page-map、locales
go run ./cmd/assemble-plugin -zip dist/plugin-demo-v0.1.0.zip
# 已存在时覆盖：加 -force

bash scripts/check-imports.sh
go build ./...
go run ./cmd/gen-api
```

### 插件前端：目录自包含 + 壳层插槽

插件的前端代码全部放在自己的页面目录 `src/pages/<dir>/` 下（页面、`api.ts`、store、组件、测试），核心壳层不包含任何插件专属实现：

- **页面入口**：pack 时扫描 `src/router/page-map.tsx`，凡是 `import` 指向该插件页面目录的条目都会写进包内 `frontend/page-map.json`；assemble 时逐条恢复（`page-map.tsx` 与 `page-map.test.tsx`）。因此一个插件可以有多个入口，例如菜单页 `/system/notice/index` 与固定路由 `/system/message/index`。
- **壳层插槽**：若页面目录下存在 `plugin-ui.tsx`（default export 实现 `PluginUI`），assemble 会把它注册进 `src/plugins/registry.tsx`（在 `// scaffold:imports` 与 `// scaffold:insert` 标记处插入，重复执行幂等）。

`PluginUI` 可声明的插槽与消费方：

| 字段 | 壳层消费方 | 说明 |
|------|-----------|------|
| `headerWidgets` | `HeaderWidgets` | 按 `WidgetKey` 提供头部组件（如 `notification` 铃铛） |
| `widgetActions` | `HeaderWidgets` | 同一 key 放在用户下拉菜单时触发的动作 |
| `listBanners` | `ListPagePanel` | 列表页搜索区上方横幅（如紧急公告跑马灯） |
| `onSessionStart` / `onSessionStop` | `AdminLayout` / `stores/auth` | 登录后启动、登出时停止插件自己的轮询/实时连接 |
| `onLocaleChange` | `stores/locale` | 切换语言后刷新插件缓存 |

核心壳层只渲染注册表里的贡献，不含插件实现：干净宿主中没有该插件时，`widgetAvailable(key)` 对插件独占的 widget（如 `notification`）返回 `false`，偏好设置与用户菜单自动隐藏该项；插件在服务端停用时接口返回 404，插件组件需自行降级。

### 源码放在外部 GitHub 仓库

插件源码也可以不随主仓走，直接存放在**另一个 GitHub 仓库**：仓库根目录就是包布局（`manifest.json`、`backend/`、`frontend/`），不需要 zip 制品。

```bash
# 把主仓里的插件导出成仓库布局（manifest.json 在根目录），推到 GitHub 即可
go run ./cmd/pack-plugin -id demo -dir dist/repo-demo

# 构建时从 GitHub 拉取并组装
go run ./cmd/assemble-plugin -repo https://github.com/acme/dragz-plugin-demo
go run ./cmd/assemble-plugin -repo acme/dragz-plugin-demo -ref v0.1.0
# 一个仓库放多个插件时指定子目录
go run ./cmd/assemble-plugin -repo acme/dragz-plugins -subdir plugins/demo
# 私有仓库：-token 或环境变量 GITHUB_TOKEN / GH_TOKEN
# 同时拉取 dependsOnRepos 里的依赖插件，并安装缺失的 Go/npm 依赖
go run ./cmd/assemble-plugin -repo acme/dragz-plugin-demo -with-deps -sync-deps
```

- `-repo` 接受 `https://github.com/<owner>/<repo>`、`owner/repo`、`git@github.com:<owner>/<repo>.git`，也接受 `/tree/<ref>`、`/releases/tag/<tag>` 形式的地址（此时可省略 `-ref`）；`-ref` 可填分支、tag 或 commit，留空用仓库默认分支。
- 下载的是 GitHub 归档 zip（公共仓库走 `/archive/<ref>.zip`，带 token 走 API zipball），解包后复用与 `-zip` 完全相同的校验与组装流程（`plugins/<id>`、`plugins/all`、page-map、locales）；组装后仍需重新编译发版，运行时模型不变。
- `-repo` 与 `-zip` 互斥；`-subdir` 必须位于归档内，不能是绝对路径或含 `..`。
- 外部仓库**不是** Go module 依赖：`internal/plugin` 等契约包在 `internal/` 下，Go 不允许外部模块 import，所以源码必须先拉进 `plugins/<id>` 再编译，这样也继续受 `scripts/check-imports.sh` 约束。

### 依赖处理

插件包内**不允许**出现 `go.mod` / `go.sum` / `go.work` 或 `package.json` / lockfile（`pack-plugin` 与 `assemble-plugin` 都会直接拒绝）：它们会形成嵌套 module 或独立 npm 工程，导致主仓编译失败。第三方依赖统一在 `manifest.json` 声明，由宿主 `assemble-plugin` 检查：

```json
{
  "dependsOn": ["system", "notice"],
  "dependsOnRepos": {
    "notice": "https://github.com/acme/dragz-plugin-notice",
    "extra": "acme/dragz-plugins#plugins/extra"
  },
  "goRequires": ["github.com/foo/bar@v1.2.3"],
  "npmDependencies": {"some-lib": "^2.1.0"}
}
```

- **插件间依赖**（`dependsOn`）：`assemble-plugin` 检查 `plugins/<id>` 是否已存在。缺失且没有 `dependsOnRepos` 条目时直接报错；有条目但未传 `-with-deps` 时报错并给出仓库地址，传 `-with-deps` 则递归拉取组装（支持 `#subdir` 指向 monorepo 子目录，并检测循环依赖）。运行期的启用/停用/卸载依赖校验仍由 `plugincenter` 负责（见 §7）。
- **Go 第三方库**（`goRequires`，格式 `module@version`，版本必须是 semver，同一 module 只能出现一次）：与宿主 `backend/go.mod` 比对，宿主版本不低于声明版本即满足；缺失时默认报错并给出 `go get` 命令，传 `-sync-deps` 自动执行 `go get module@version`。
- **前端 npm 包**（`npmDependencies`，包名 + 版本范围）：与宿主 `frontend/admin/package.json` 的 `dependencies` / `devDependencies` 比对，已存在即满足（宿主版本优先）；缺失时默认报错并给出 `npm install` 命令，传 `-sync-deps` 会写入 `dependencies` 并执行 `npm install`（会改 `package.json` 与 lockfile）。
- 依赖检查与 `-sync-deps` 都在写入 `plugins/<id>` 之前完成：依赖缺失或安装失败时不会留下半装状态。

语义区分：

| 动作 | 含义 |
|------|------|
| pack / assemble | 制品交付与构建期安装；需要重新编译发版 |
| 插件中心启用/停用 | 运行时开关；不改二进制 |
| 卸载 | 清库表/菜单；源码仍在二进制里，下次启动会以停用态重新入目录 |

## 4.2 跨插件通信（eventbus）

插件**禁止**互相 import（`scripts/check-imports.sh`）。协作方式：

- **同步能力**：调用 `platform/` 提供的接口（或 `app.Context` 上的共享依赖）
- **异步通知**：使用进程内总线 `platform/eventbus`（已挂在 `app.Context.Bus`）

```go
ctx.Bus.Publish(r.Context(), eventbus.Event{
    Name: "demo.pinged", Source: "demo", Payload: map[string]any{"pong": true},
})
// 另一插件在初始化或首次请求时：
ctx.Bus.Subscribe("demo.pinged", func(ctx context.Context, ev eventbus.Event) error { ... })
```

参考：`plugins/demo` 的 ping 会发布 `demo.pinged`。

## 5. 迁移

- 位置：`plugins/<id>/migrations/NNN_name.sql`，用 `go:embed` 读进来。`NNN` 恰好三位，保证字典序等于数字序。
- **一个文件 = 一个事务**，和它的 `sys_plugin_migration` 记录一起提交。失败只回滚这一个文件，下次启用从它继续。
- **只增不改**：已应用文件的 SHA-256 会被记录并在每次运行时比对，改动会让启用失败（`ErrChecksumMismatch`）。修就用新文件向前修。
- 一个文件可以有多条语句（无绑定参数执行，pgx 走简单协议），但**不能出现 `$1` 这类占位符**。
- 所有 schema 变更由会话级 `pg_advisory_lock` 串行化；`admin-api` 是唯一的迁移执行者，`jobs-runner` 必须在它启动完成之后再起。

## 6. 菜单与权限

### 菜单：在 `Meta.Menus` 里声明，不要写 SQL

```go
Menus: []plugin.Menu{
    {
        Code:      "demo_page",        // sys_menu.code，全局唯一
        Name:      "演示插件",          // 中文名，首次插入时写入
        RoutePath: "/demo",
        Component: "/demo/index",
        Icon:      "lucide:puzzle",
        Sort:      900,
        ParentCode: "",                // 空 = 顶级；也可以指向核心菜单
    },
},
```

四条规则：

1. **不要写 `sys_menu.id`。** id 由序列分配，插件既不用预留号段，也不会和别的插件撞号。`plugin_id` 由平台按 `Meta.ID` 自动填。
2. **`Code` 是唯一键**，和核心菜单共用同一个命名空间。撞了会在启动或启用时**直接报错**（`ErrMenuCodeTaken`），而不是像 `ON CONFLICT DO NOTHING` 那样静默跳过、留下一个"启用成功但没菜单"的插件。
3. **结构字段每次同步，展示字段只写一次。** 父级、类型、路由、图标随声明更新；`Name` / `Sort` 只在首次插入时写入，管理员改过之后不会被回写。菜单与按钮的英文文案在前端语言包里，key 为 `menu.<code>` / `perm.<code>`，不落库。
4. **声明就是全部真相。** 从 `Menus` 里删掉一个 `Code`，下次启用时那一行会被软删（侧边栏消失），但 `sys_role_menu` 的授权保留；再加回来时复活的是同一行，id 和授权都不变。后台手工建的菜单 `plugin_id` 恒为空，不在任何插件的回收范围里，不会被误删。

`ParentCode` 可以指向核心菜单或另一个插件的菜单，所以插件也能挂进核心目录树。指向不存在的 code 会报 `ErrMenuParentMissing`——拼错不会悄悄变成顶级菜单。

为什么不再写在迁移里：迁移只跑一次，之后被 checksum 冻结，写错一个 id 就永久错下去（只能再补一个迁移去修，而旧行已经占了坑）。声明在每次启用时重放，改代码就修好了。

### 从旧写法迁移

已有的插件如果菜单写在迁移的 `INSERT INTO sys_menu` 里，按插件在**目标库**里的状态分两种：

- **从未启用过**（`sys_plugin_migration` 里没有它的记录）：直接改 `001`，把菜单 INSERT 删掉、改成 `Meta.Menus` 声明。没有 checksum 记录，改文件是安全的。
- **已经启用过**：`001` 一个字节都不能动。只需要在 `Meta.Menus` 里补上**同样的 code**，启用一次即可——同步会接管原来的行，id 和授权都保留。迁移里那句 INSERT 留在那里无害，它只在首次安装时跑一次。

无论哪种，都建议先部署声明、确认菜单正常，再考虑清理迁移。反过来（先删 SQL 再补声明）会让侧边栏空一个版本。

### 权限：从 `Route` 生成，不要 seed

权限码由启动同步从 `Route.Permission` / `AnyOf` 生成，挂到 `MenuCode` 指定的页面上：

```go
{
    Method: http.MethodGet, Path: "/api/demo/ping",
    Permission: "demo:ping",
    MenuCode:   "demo_page",      // 推导不出来时必须显式写
    MenuName:   "连通性检查",
    Handler:    pingHandler,
}
```

推导规则：把权限码最后一段当动作丢掉，剩下的部分连字符转下划线，从长到短取第一个真实存在的非 button 菜单。`demo:ping` 的候选只有 `demo`，而页面码是 `demo_page`，所以要显式声明。

**核心插件的权限码解析不到页面会让启动失败**（这是编程错误）；**普通插件的会跳过并打日志**，等它的菜单建出来，启用时再补。

### 操作日志目录：在 `Meta` 里声明，不要改核心闭目录

写路由默认会记操作日志，module / action 必须落在目录里（否则启动期 `kernel.Build` 直接失败，运行期也会跳过落库）。插件引入新业务模块或动作时，在 `Meta` 声明即可，无需改 `internal/auditlog` 或新增 CHECK 迁移：

```go
func (Plugin) Meta() plugin.Meta {
    return plugin.Meta{
        ID: "demo",
        AuditModules: []plugin.AuditEntry{{Code: "demo.invoice", ZH: "发票管理", EN: "Invoices"}},
        AuditActions: []plugin.AuditEntry{{Code: "reconcile", ZH: "对账", EN: "Reconcile"}},
        ...
    }
}
```

- module 为小写点分 `domain.resource`；action 为小写下划线动词；中英文标签都要给。
- 不能与核心目录或其他插件的 code 重复；启动同步会把目录写入 `sys_audit_catalog`，`sys_operation_log` 的 CHECK 函数按这张表校验。
- 若路由的权限码已能推导成已声明的 module/action（如 `demo:invoice:reconcile`），无需再写 `AuditModule` / `AuditAction`；否则在 `Route` 上显式指定。

### 租户设置：在 `Meta` 里声明，不要改前端硬编码

租户设置页的分组与校验规则同样由插件声明，无需改 `tenant-config.tsx` 或新增配置迁移：

```go
func (Plugin) Meta() plugin.Meta {
    return plugin.Meta{
        ID: "demo",
        TenantSettings: []plugin.TenantSetting{{
            Key:          "demo.maxInvoices", // 必须以 "<pluginID>." 开头
            Group:        "demo",             // 页内分组码；留空则用插件 ID
            GroupZH:      "演示插件",
            GroupEN:      "Demo",
            NameZH:       "发票上限",
            NameEN:       "Invoice limit",
            RemarkZH:     "每月上限",
            RemarkEN:     "Monthly limit",
            ValueType:    "number",           // string | number | boolean | json
            DefaultValue: "10",
            Required:     true,
            Min:          float64Ptr(1),
            Max:          float64Ptr(60),
        }},
        ...
    }
}
```

- 声明在启动（仅已启用插件）与启用时同步进 `sys_config`，`owner_plugin` 记录归属，`plugin_meta` 保存中英文标签及必填/数值上下限；前端按 `ownerPlugin` 动态追加分组，核心分组与字段顺序不变。
- `Min`/`Max` 仅用于 `number`，后端校验与前端输入限制使用同一份声明；已有核心 key 可由对应插件“认领”（如 `notice.revokeWindowMinutes`），平台默认值与各租户覆盖原样保留。
- 停用插件时设置项从列表隐藏且拒绝写入，覆盖值保留；卸载时连同 `sys_config` 与 `sys_tenant_config` 覆盖一起删除。平台配置管理页不允许改插件声明的默认值（重启同步会覆盖）。

## 7. 启用与停用

| 动作 | 发生什么 |
|------|----------|
| 编译进来 | 插进 `sys_plugin`，`enabled = is_builtin`，即**默认停用** |
| 启用 | 跑待执行迁移 → 同步声明菜单 → 同步权限按钮 → 翻 `enabled = true` → 重载路由闸门与 Casbin |
| 停用 | 只翻开关。不跑 DDL、不删数据、不退役按钮 |

停用的效果是**三层同时消失**：路由返回 404（与路径不存在逐字节相同）、菜单在 SQL 层被裁掉、权限码从 `/api/auth/codes` 和 Casbin 里消失。重新启用即时无损。

`system` 是 builtin，三处强制启用：catalog 同步、内存快照、`UPDATE ... WHERE is_builtin = FALSE`。所以 `/api/health` 和 `/api/ready` 永远不会 404。

**多副本**：每个副本各有一份内存快照。`admin-api` 启动后会跑一个 5 秒的 watcher
（`plugincenter.Watch`），定时重读 `sys_plugin`，所以 A 副本上的开关最迟一个周期后在 B 副本生效。
不做 Redis 订阅是因为 go-zero 的 redis 客户端没有 subscriber，而一张只有十几行的表的轮询
比多一条连接加重连/丢消息处理更划算；代价是那一个周期内 B 仍按旧状态放行。

## 7.1 卸载

卸载是**破坏性**操作，和停用严格分开：停用只是关灯，卸载是把灯拆了。

| 前置条件 | 说明 |
|----------|------|
| 非 builtin | `system` / `plugincenter` 不可卸载 |
| 已停用 | 未停用直接返回 409 `errors.plugin.enabled_cannot_uninstall` |
| 无已启用的依赖方 | 否则 409 `errors.plugin.dependency_in_use` |

满足后，以下动作在**一个事务**里完成，任何一步失败都整体回滚：

1. `DROP TABLE IF EXISTS` 掉 `Meta.DropTables` 里声明的表（不加 CASCADE，被别的插件外键引用就报错）
2. 删 `sys_plugin_migration` 里该插件的迁移记录
3. 删 `sys_role_menu` → `sys_menu` 里 `plugin_id = <id>` 的行（页面和按钮一起）
4. 删 `sys_plugin` 的目录行

插件仍然编译在二进制里，所以下次启动的 catalog 同步会把它作为**停用**重新插回来；
再启用就是从 `001` 重新跑一遍迁移，等于全新安装。这就是「卸载」的完整语义，不需要额外的
"已卸载" 状态位。

`DropTables` 漏声明不会报错，只会留下孤儿表——所以自检清单里有这一项。

## 8. 响应约定

插件**不能** import `internal/httpapi`（那是核心应用的内部实现，唯一豁免是 `plugins/system`，P6 之后会删掉）。自己写响应体，保持信封一致：

```go
func pingHandler(*app.Context) http.HandlerFunc {
    return func(w http.ResponseWriter, _ *http.Request) {
        w.Header().Set("Content-Type", "application/json; charset=utf-8")
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"pong":true}}`))
    }
}
```

需要数据库、缓存、翻译器时，从 `*app.Context` 上取，不要自己建连接。

## 9. 自检清单

新增插件提交前：

- [ ] 优先 `go run ./cmd/new-plugin ...`，或手改 `plugins/all/all.go`；`go build ./...` 通过
- [ ] `plugins/<id>/manifest.json` 存在且 `engineRange` 覆盖当前 `pluginapi.EngineVersion`
- [ ] `Meta.Menus[].Component` 已出现在 `frontend/admin/src/router/page-map.tsx`（`go test ./plugins/all -run TestPluginMenuComponentsMapped`）
- [ ] `bash scripts/check-imports.sh` 通过（插件之间没有互相 import）
- [ ] 迁移文件名是 `NNN_name.sql`，没有 `$1`
- [ ] 菜单写在 `Meta.Menus` 里，`Code` 全局唯一，没有在迁移里写 `sys_menu.id`
- [ ] 建了表就把表名写进 `Meta.DropTables`
- [ ] 没有手工 seed 权限码
- [ ] `go run ./cmd/gen-api` 之后 `api/openapi/openapi.json` 有对应路径
- [ ] 路由基线 `internal/kernel/testdata/routes.golden` 更新了（含首行计数）
- [ ] 全新库启用一次、停用一次、再启用一次，菜单与权限码都符合预期
- [ ] 再卸载一次，确认表、菜单、迁移记录都没了，重新启用能回到初始状态
- [ ] 若需独立交付：`go run ./cmd/pack-plugin -id <id>` 能打出 zip（或 `-dir` 导出仓库布局），并在干净工作区用 `assemble-plugin -zip` / `-repo` 装回

卸载走的是真实的 `DROP TABLE`，单元测试只覆盖到标识符校验。要跑真实 DDL，起一个一次性库：

```bash
docker run -d --rm --name dragz-verify-pg \
  -e POSTGRES_USER=verify -e POSTGRES_PASSWORD=verify -e POSTGRES_DB=verify \
  -p 25433:5432 postgres:16-alpine
DRAGZ_VERIFY_DSN='postgres://verify:verify@127.0.0.1:25433/verify?sslmode=disable' \
  go test ./internal/store -run TestUninstallPlugin -v
docker stop dragz-verify-pg
```

没设 `DRAGZ_VERIFY_DSN` 时这些用例自动 skip，所以 `go test ./...` 仍然是纯离线的。

## 10. 常见错误

| 现象 | 原因 |
|------|------|
| 启动报 `permission "x:y" has no owning menu` | 核心路由的权限码推导不到页面，补 `Route.MenuCode` |
| 启用失败 `ErrChecksumMismatch` | 改了一个已经应用过的迁移文件。加新文件，或手工恢复原文件 |
| 启用成功但按钮没出现 | `Route.MenuCode` 指向的页面没在 `Meta.Menus` 里声明，或 `Code` 拼错 |
| 启动/启用报 `menu code already taken` | 两个插件声明了同一个 `Code`，或撞了核心菜单的 code |
| 报 `declared menu parent does not exist` | `ParentCode` 拼错了，或者父菜单属于一个还没启用的插件 |
| 停用后接口返回 401 而不是 404 | 路由闸门被放到了认证内层。`Gate` 必须在 `Authenticate` 外层 |
| 菜单出现了但侧边栏不显示 | 菜单 `status != 1`，或父菜单被停用 |
| 插件按钮被重启"删掉"了 | 手工建的按钮 `managed = 0` 不会被退役；同步建的才会。检查是不是码被同步接管了 |
| 卸载后表还在 | `Meta.DropTables` 没声明，或名字不合法（大写/带 schema/带引号会被拒绝并整体回滚） |
| 卸载报 409 `enabled_cannot_uninstall` | 先停用再卸载；两步分开是为了不让"停服务"和"扔数据"变成一次点击 |
