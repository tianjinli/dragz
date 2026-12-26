# 插件体系总览

dragz 采用 **编译期注册 + 运行期启停** 的插件模型。它借鉴了传统单体应用插件的模块边界和 SaaS 插件中心的生命周期管理，但刻意避开了运行时动态加载 `.so` 或远程脚本带来的安全与性能不确定性。

![插件生命周期](/diagrams/plugin-lifecycle.svg)

## 1. 核心设计哲学：编译进二进制，运行期开关

一句话概括 `pluginapi` 包注释里的模型：

> 插件以交付包（zip 或 GitHub 仓库）分发源码；在**构建期**通过 `assemble-plugin` 合入宿主的 `backend/plugins/<id>` 与前端页面目录，然后编译出**同一个 Go 二进制**和**同一个前端 SPA 包**。运行时的启用/停用由 `platform/plugincenter` 管理，**不存在运行时热加载二进制**。

为什么选这个模型？

1. **强类型编译保证**：插件 Handler 直接调用宿主的 `app.Context`、`httpx`、数据库驱动，Go 编译器在构建期就能发现接口签名不兼容，而不是上线运行后 `plugin.Open` 报 symbol 错误。
2. **RLS 与审计契约可静态验证**：内核 `kernel.Build` 在进程启动时就能枚举全部路由做权限冲突、菜单归属、审计目录契约检查。
3. **多副本安全收敛**：运行期启停只需要改数据库 `sys_plugin.enabled`，所有 `admin-api` 副本通过定时 Watch 数据库快照（默认间隔 **5 秒**）自动收敛路由 404 开关和菜单树，无需重启容器。

## 2. 与「独立包交付」两个维度的关系

开发 dragz 插件时有两种来源，最终运行形态完全一致：

| 维度 | 仓库内置插件（如 `member`、`notice`） | 外部独立交付插件 |
| --- | --- | --- |
| 源码初始位置 | 直接位于本仓库 `backend/plugins/<id>/` 和 `frontend/admin/src/pages/...` | 独立 zip 包或独立 GitHub 仓库（含 `manifest.json` + `backend/` + `frontend/`） |
| 进入主工程方式 | 直接在主工程开发，手动或用 `new-plugin` 写入 `plugins/all/all.go` | 在构建/部署前运行 `assemble-plugin -zip ...` 或 `-repo ...` 拷入主工程并自动打补丁 |
| 是否带 `manifest.json` | `new-plugin` 会写一份 `manifest.json` 放在 `backend/plugins/<id>/` 下（便于后续 `pack-plugin` 再分发），但**内置运行期不读 `manifest.json` 决定能否启动**——内置插件元数据来自 Go 代码里的 `Meta()` | 包的 `manifest.json` 是交付契约（校验版本、engineRange、依赖、组件列表），合入后同样把内容体现在 `plugin.go` 的 `Meta()` 中 |
| 运行时启停与卸载 | 完全一样：走 `sys_plugin` 表与 `plugincenter` 生命周期逻辑 | 完全一样 |

## 3. 三层契约接口

后端契约定义在 `internal/plugin/plugin.go`（纯声明，插件只声明而不主动调框架）：

```go
// 最小契约：所有插件必须实现
type Plugin interface {
	Meta() Meta
	Routes() []Route
}

// 可选能力：通过类型断言收集，按需实现
type Migrator interface {
	Migrations() []Migration
}

type Runner interface {
	Start(ctx *app.Context) func()
}
```

### 3.1 必需实现：`Plugin`

- `Meta() Meta`：声明 ID、名称、版本、依赖、菜单、卸载时删表清单、审计目录项、租户设置项、是否内置（`Builtin`）、是否禁止卸载（`NoUninstall`）。详见 [插件契约参考](/plugin/contract)。
- `Routes() []Route`：返回插件的所有 HTTP 路由声明（方法、路径、权限码、是否公开、是否 Platform、限流、审计、Handler 工厂函数）。停用插件时这些路由统一返回 404。

### 3.2 可选能力：`Migrator`

实现 `Migrations() []Migration` 后，启用/安装插件时迁移引擎 `platform/migrate` 会按 `Version` 字典序执行未应用过的 SQL 文件，并把版本与 SHA-256 checksum 记入 `sys_plugin_migration`（迁移与记账同一事务提交）。已应用过的文件若内容被修改导致 checksum 变化，会返回 `ErrChecksumMismatch` 失败关闭。详见 [插件数据库迁移](/plugin/migration)。

### 3.3 可选能力：`Runner`

实现 `Start(ctx *app.Context) func()` 后：

- 在插件运行时初始化完成后（`ctx.Plugins` 快照已就绪、路由已挂载）被调用一次；
- 适合做：订阅事件总线（如 `member` 订阅订单事件）、启动周期投递器（如 `notice` 的到期公告循环）、认领历史遗留菜单归属（`notice` 的 `adoptLegacyMenu`）；
- **`Start` 本身绝不能阻塞**：需要持续循环的工作要在内部 `go func()` 或 ticker goroutine 里跑；
- 返回的 `func()` 是**停止函数**，框架会注册到 `app.Context.Defer` 在进程退出/清理时调用；如果返回 `nil` 表示没有需要额外停止的资源（例如只订阅了同步事件总线）。
- 注意：`Start` 调用一次后，插件被「停用 → 再启用」**不会重新调用 `Start`**。所以后台循环内部必须自己检查 `ctx.Plugins` 里的插件启用状态再干活（`notice` 的 30 秒投递循环就内置了启用态检查，停用时自动静默跳过）。

## 4. 插件 ID 命名规则与菜单归属

- **ID 正则**：`^[a-z][a-z0-9]{2,15}$`（函数 `plugin.ValidID` 统一用于内核、数据库和 API 校验）。
  - 首字符必须是小写字母 `a-z`；后续只能是**小写字母或数字**；
  - **总长度 3–16 位**；
  - **不能含下划线、连字符或大写字母**！例如 `crm`（3 位合法）、`crm2`（合法）、`my_shop`（含下划线，**非法**）、`crm-x`（含连字符，**非法**）、`ab`（长度 2，**非法**）。
- **ID 的多重身份**：插件 ID 同时是目录名（`backend/plugins/<id>`）、数据库表建议前缀（如 `<id>_...`）、租户设置键命名空间前缀（`<id>.xxx`）和权限按钮归属插件标识（`sys_menu.plugin_id`）。
- **菜单归属**：`Meta.Menus` 声明菜单，`ParentCode` 指向已有菜单 code（核心或插件菜单均可），`plugin_id` 由平台自动设为插件 ID。停用插件时平台用 SQL 裁剪其菜单，启用时恢复；具体同步规则见 [插件契约参考](/plugin/contract)。

## 5. 插件与核心的边界（Imports 纪律）

`scripts/check-imports.sh` 硬性要求：

- 插件不能 import 其它插件（`plugins/all` 组装包除外）；
- 除 `plugins/system`（P0 过渡期特例）外，插件不能 import `internal/httpapi`；
- `platform` 和 `kernel` 不能 import `plugins/*`。

插件标准可依赖的包（`pluginapi/version.go` 的 `AllowedImportPrefixes` 列出核心白名单前缀）：

- `dragz-admin/backend/internal/plugin`（契约结构体与接口）
- `dragz-admin/backend/internal/app`（`app.Context` 共享上下文）
- `dragz-admin/backend/platform/eventbus`（跨插件事件总线）
- `dragz-admin/backend/pluginapi`（manifest 与引擎版本常量，注意正常业务插件不需要在代码里 import 它，它是给打包工具用的）

此外，插件实际开发还**普遍使用**平台公开能力与内部基础包（因为它们不属于 `plugins/*` 互相引用）：

- `dragz-admin/backend/platform/httpx`（`httpx.OK`、`httpx.Fail`、`httpx.Decode` 等统一响应封装——**必须用它，不要自己往 ResponseWriter 写非标准 JSON**）
- `dragz-admin/backend/internal/store`（`DBTX`、共享 Repository 方法、`*store.DB` 等）
- `dragz-admin/backend/internal/pkg/ctxkey`、`errors`、`i18n`（上下文取值、错误映射、延迟本地化消息）
- 标准库与 `go.mod` 中已有的第三方库（额外第三方依赖需在 `manifest.json` 的 `goRequires` 中声明，见 [独立打包与交付](/plugin/package)）

`AllowedImportPrefixes` 注释也明确说明它是「文档 + 组装期指导清单」，硬隔离靠 `check-imports.sh` 与插件间互不 import 的审查保证。

## 6. 内置插件速览（理解官方范本的最好材料）

| 插件 | 目录 | 特别属性 | 声明的能力 | 学习了哪个范本 |
| --- | --- | --- | --- | --- |
| `system` | `backend/plugins/system` | `Builtin: true`（不可停用、不可卸载） | `Routes()` 直接返回 `httpapi.Routes()`（核心全部路由） | 了解核心如何被纳入插件框架统一管理 |
| `notice` | `backend/plugins/notice` | `DependsOn: ["system"]`、`Order: 100`；`DropTables` 为空（三张表在核心基线） | 15 条路由、`Meta.Menus`（认领 `system_notice`）、`TenantSettings`（撤销时限）、`Migrations`（认领菜单 SQL）、`Runner.Start`（认领菜单 + 30s 公告循环） | 「如何把核心功能剥离成可插拔插件」的官方示范 |
| `member` | `backend/plugins/member` | `DependsOn: ["system"]`、`NoUninstall: true`、`Order: 200`、4 个真实业务表 | 22 条路由（含 8 条 `Platform: true` 平台会员接口）、4 个菜单、2 个租户设置、3 个审计模块 + `adjust` 审计动作、`Migrations`（4 张表 + 索引）、`Runner.Start`（订阅订单事件） | 「包含自有表、平台端+租户端双层模型、跨插件事件联动」的完整示范 |

推荐动手前先把 `backend/plugins/member/plugin.go` 和 `backend/plugins/notice/plugin.go` 通读一遍（两个文件都只有 180 行左右）。

## 7. 下一步

- 想 10 分钟跑通第一个插件：直接读 [插件开发快速上手](/plugin/quickstart)，用 `cmd/new-plugin` 一键生成脚手架。
- 交付给他人或在多项目间复用：读 [独立打包与交付](/plugin/package)，了解 `manifest.json`、`pack-plugin`、`assemble-plugin` 全流程。
