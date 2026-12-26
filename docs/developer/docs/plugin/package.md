# 独立打包与交付

dragz 支持把插件作为**独立交付物**（一个 zip 文件，或一个可直接推送的 GitHub 仓库目录）分发给其它项目。接收方在自己的 monorepo 根目录执行一条 `assemble-plugin` 命令，就能把插件源码合入工程并自动打补丁，最后编译成一个标准的 dragz 二进制。

这套机制由 `backend/pluginapi` 包实现，命令行入口为 `cmd/pack-plugin` 和 `cmd/assemble-plugin`。

## 1. 版本与宿主兼容性契约

### 1.1 引擎版本（`pluginapi/version.go`）

- **`EngineVersion = "1.0.0"`**：当前宿主插件引擎版本（打包/组装/manifest `engineRange` 都拿它和宿主比对）。注释规定：当破坏 `Plugin` / `Meta` / `Route` / `app.Context` / `eventbus` 契约时，应提升主版本号（major）。
- **`DefaultEngineRange = ">=1.0.0 <2.0.0"`**：新 manifest 默认的兼容引擎范围，接受任何 `1.x` 宿主。

### 1.2 `manifest.json` 全字段参考

| 字段 | JSON 类型 | 必填 | 校验规则（`Manifest.Validate()`） |
| --- | --- | --- | --- |
| `id` | string | **是** | 满足 `^[a-z][a-z0-9]{2,15}$`；且 `pack-plugin` 校验它与命令行 `-id` 完全一致 |
| `name` | string | **是** | 去空格后非空 |
| `version` | string | **是** | 合法 **semver** 版本（`validateSemver`），如 `"0.1.0"`、`"1.2.0"` |
| `description` | string | 否 | 简介 |
| `dependsOn` | `[]string` | 否 | 依赖插件 ID 列表，每个元素都必须是合法插件 ID（正则同上） |
| `dependsOnRepos` | `map[string]string` | 否 | 键是依赖插件 ID，**必须同时出现在 `dependsOn` 列表中**；值是 GitHub 仓库 URL（支持 `owner/repo` 短写或完整 URL，可带 `#subdir` 指定 monorepo 子目录，如 `"https://github.com/acme/dragz-plugin-notice#plugins/notice"`）。供 `-with-deps` 自动拉依赖用 |
| `goRequires` | `[]string` | 否 | 第三方 Go 依赖，每条格式 `"module@version"`（如 `"github.com/google/uuid@v1.6.0"`）：模块路径匹配 `^[A-Za-z0-9][A-Za-z0-9._~/-]*$`，版本必须合法 semver；列表内模块不可重复声明 |
| `npmDependencies` | `map[string]string` | 否 | 前端 npm 包依赖，键为合法 npm 包名（支持 `@scope/pkg`），值为非空合法版本范围（不能换行、不能 `-` 开头） |
| `engineRange` | string | 是（可留空字符串） | 空格分隔的版本约束表达式，如 `">=1.0.0 <2.0.0"`；空字符串按默认范围处理。**当前宿主 `EngineVersion` 必须满足该范围，否则 `Validate` 直接拒绝** |
| `components` | `[]string` | **是（至少 1 个）** | 管理后台页面组件路径列表：每个元素必须以 `/` 开头且**不能包含 `..`**（例如 `["/demo/index"]`） |
| `builtin` | bool | 否（默认 false） | **`true` 直接报错**（`builtin plugins are not delivered as packages`）——内置核心插件不允许作为独立包分发 |

### 1.3 交付包目录结构

顶层目录名为固定格式（`manifest.PackageDirName()`）：**`plugin-<id>-v<version>`**，例如 `plugin-demo-v0.1.0/`。

```text
plugin-demo-v0.1.0/
├── manifest.json                 # 包元数据（必填）
├── backend/                      # 后端插件源码（必填目录）：对应宿主 backend/plugins/<id>/ 内容
│   ├── plugin.go
│   ├── handlers.go
│   └── migrations/001_init.sql
└── frontend/
    ├── pages/                    # 前端页面目录集合（按 manifest.Components 推导子路径）
    │   └── demo/                 # 对应 component /demo/index（去掉末尾 /index）
    │       ├── index.tsx
    │       └── plugin-ui.tsx     # 可选：壳层扩展入口（默认导出 PluginUI）
    ├── locales/                  # 可选：词条片段
    │   ├── en.json               # 仅含 { "pages": { "demo": { ... } } }
    │   └── zh.json
    └── page-map.json             # 可选：打包时自动生成的映射记录 [{ "component": "...", "module": "...", "export": "..." }]
```

:::danger 包内严禁出现的文件（`validatePackageTree` 硬拦截）
以下文件如果出现在交付包解压后的任意位置，`assemble-plugin` 会直接报错拒绝安装（`... is not allowed in a plugin package`）：

- `go.mod`、`go.sum`、`go.work`、`go.work.sum`（防止把插件变成独立 Go module——依赖必须声明在 `manifest.json` 的 `goRequires` 中，由宿主统一控制 `go.mod`）
- `package.json`、`package-lock.json`、`pnpm-lock.yaml`、`yarn.lock`（同理，npm 依赖必须声明在 `npmDependencies`，由宿主控制 `package.json`）

如果你给插件写 README 说明文档是可以的，但不要放 `package.json` 或本地调试残留的 lock 文件进包！
:::

## 2. 使用 `pack-plugin` 打包

命令：`backend/cmd/pack-plugin/main.go`。它把**已经合入当前宿主树**的插件（`backend/plugins/<id>` + 对应前端页面/词条）抽取成独立包。

```bash
cd backend

# 方式一：输出 zip（默认文件名 ./plugin-<id>-v<ver>.zip）
go run ./cmd/pack-plugin -id demo -o dist/plugin-demo-v0.1.0.zip

# 方式二：输出未压缩的「GitHub 仓库目录布局」（manifest.json 在根目录）
go run ./cmd/pack-plugin -id demo -dir dist/repo-demo
```

| 参数 | 说明 |
| --- | --- |
| `-id` | 必填，插件 ID |
| `-o` | 输出 zip 文件路径；为空默认写到当前工作目录 `./plugin-<id>-v<ver>.zip` |
| `-dir` | 输出解包后的仓库布局目录；**与 `-o` 互斥**，同时传会报错 `output dir and output zip are mutually exclusive` |

### 打包过程做了什么

1. 定位宿主根目录（`ResolveHostPaths` 从当前目录逐级向上查找 `plugins/all/all.go` 或 `backend/plugins/all/all.go`）。
2. 检查 `backend/plugins/<id>` 存在；解析 manifest（插件目录里若已有 `new-plugin` 生成的 `manifest.json` 则读取校验，也可在代码 API 传 `Manifest` 覆盖）；强制 `manifest.ID == -id`。
3. 拷入后端源码 `backend/plugins/<id>` → 包内 `backend/`；拷入 `manifest.Components` 推导的各 `frontend/pages/<pageRel>` 目录。
4. 用 `extractPageLocale` 从宿主 `zh.json`/`en.json` 提取 `pages.<id>` 块写入 `frontend/locales/`。
5. 用正则扫描宿主 `page-map.tsx` 中属于插件页面目录的所有映射行，写成 `frontend/page-map.json`（这样附属固定路由如 `/system/message/index` 也能原样还原）。
6. 输出 zip 或目录，并在终端提示接收方如何安装。

## 3. 使用 `assemble-plugin` 安装插件包

命令：`backend/cmd/assemble-plugin/main.go`。

### 3.1 参数全解

| 参数 | 说明 |
| --- | --- |
| `-zip` | 本地交付 zip 路径（与 `-repo` **互斥**，必须二选一） |
| `-repo` | GitHub 仓库地址（完整 URL 或 `owner/repo`），要求仓库根目录或 `-subdir` 指定子目录下包含标准包布局（`manifest.json` + `backend/` + `frontend/`） |
| `-ref` | 仅配合 `-repo`：分支、tag 或 commit hash（默认拉取仓库默认分支的归档 zip） |
| `-subdir` | 指定包内（或 zip 内）包含 `manifest.json` 的子目录（用于 monorepo；防目录穿越检查 `cleanSubdir`） |
| `-token` | GitHub 私有仓库访问令牌（默认依次读环境变量 `$GITHUB_TOKEN`、`$GH_TOKEN`） |
| `-force` | **覆盖安装**：如果宿主 `backend/plugins/<id>` 已存在，或目标前端页面目录已存在，不加 `-force` 会直接报错退出；加了 `-force` 会 `os.RemoveAll` 删除旧插件目录后重新拷贝新源码（请留意旧目录里的本地未打包改动会被删除！） |
| `-sync-deps` | 自动安装 manifest 中声明但宿主 `go.mod`/`package.json` 缺失的依赖（执行 `go get` 和 `npm install`） |
| `-with-deps` | 根据 manifest 的 `dependsOnRepos` **递归下载并组装缺失的依赖插件**（内置环检测 `visiting` map 防无限递归） |

### 3.2 常用命令示例

```bash
cd backend

# 1. 从本地 zip 安装
go run ./cmd/assemble-plugin -zip dist/plugin-demo-v0.1.0.zip

# 2. 从 GitHub 公开仓库指定 tag 安装（monorepo 子目录示例）
go run ./cmd/assemble-plugin -repo https://github.com/acme/dragz-plugins -ref v1.0.0 -subdir plugins/demo

# 3. 私有仓库 + 自动装缺失依赖插件 + 自动同步 Go/npm 依赖
GITHUB_TOKEN=ghp_xxx go run ./cmd/assemble-plugin \
  -repo acme/dragz-plugin-crm -ref v0.2.0 \
  -with-deps -sync-deps

# 4. 覆盖更新已安装插件源码
go run ./cmd/assemble-plugin -zip dist/plugin-demo-v0.2.0.zip -force
```

### 3.3 组装的执行顺序（了解它才能排错）

`pluginapi.Assemble`（源码 `assemble.go`）严格按下面顺序执行：

1. **拉取与解压**：`-repo` 模式通过 `DownloadRepoArchive` 下载 GitHub 归档 zip 到临时目录；解压并定位 `manifest.json`（注意 zip 顶层有一层 `plugin-<id>-v<ver>/` 或 GitHub 仓库归档的一层 `<owner>-<repo>-<sha>/` 目录，解压逻辑会自动识别顶层或 `-subdir`）。
2. **校验 manifest 与包树**：`LoadManifest`（含 engineRange 检查）+ `validatePackageTree`（拒绝 go.mod/package.json 等）。
3. **环依赖与目录冲突预检**：检查 `visiting` 递归栈防环；若宿主 `plugins/<id>` 已存在且未传 `-force` 立即报错退出（**注意：此时还没改任何文件**）。
4. **解析依赖插件（`dependsOn` + `dependsOnRepos`）**：
   - 若 `dependsOn` 里声明的插件宿主还没有：只有当 `-with-deps` 开启且 `dependsOnRepos` 配了对应仓库地址时才会自动递归拉取；否则提前报错给出提示，避免拷贝完代码才在 `go build` 时失败。
5. **校验 Go 与 npm 依赖**：
   - `goRequires`：对比 `backend/go.mod` 中已有的模块版本。缺依赖且未开 `-sync-deps` 时报错提示执行 `cd backend && go get module@version`；开了 `-sync-deps` 则自动执行 `go get`。
   - `npmDependencies`：对比 `frontend/admin/package.json` 的 `dependencies` + `devDependencies`。缺包且未开 `-sync-deps` 时报错提示 `cd frontend/admin && npm install ...`；开 `-sync-deps` 会把缺失包写入 `package.json` 的 dependencies 并在 `frontend/admin` 下执行 **`npm install`**。

   :::warning `-sync-deps` 使用 npm 而非 pnpm 的坑
   宿主前端日常用 **pnpm** 管理依赖（`pnpm-lock.yaml`）。`-sync-deps` 在内部硬编码执行的是 **`npm install`**！在 pnpm 项目中这会生成多余的 `package-lock.json` 并可能改变 node_modules 布局。
   建议在 pnpm 宿主中：**不带 `-sync-deps` 运行**（让它报出缺失了哪几个 npm 包），然后自己在 `frontend/admin` 执行 `pnpm add <包名>` 安装好依赖，再重新执行 `assemble-plugin`（不带 `-sync-deps` 就会通过检查）。Go 的 `go get` 没有类似冲突，可以放心用 `-sync-deps` 或手动 `go get`。
   :::
6. **拷贝源码**：若 `-force` 先删除旧插件目录 → 拷入 `backend/` 到 `backend/plugins/<id>` 并重写 `manifest.json` → 对每个 `manifest.Components` 计算 `pageRel` 从 `frontend/pages/<pageRel>` 拷贝到宿主 `src/pages/<pageRel>`（同样检查目标目录存在与否与 `-force`）。注意**此时若发现某个前端 `pageRel` 目录缺失或已存在未加 `-force`，前面的后端目录已经拷进去了**——组装不是跨目录文件系统事务，失败后修正 `-force` 重跑一次即可（所有补丁函数都是幂等的）。
7. **合并词条**：合并 `frontend/locales/en.json` 与 `zh.json` 的 `pages.<id>` 到宿主 `src/locales/`。
8. **代码补丁（`SkipPatch` 默认 false 时执行）**：
   - `PatchAllGo`：修改 `backend/plugins/all/all.go`（import 块加 `"dragz-admin/backend/plugins/<id>"`，在 `\t\t// scaffold:insert` 前插入 `<id>.Plugin{},`）；
   - `PatchPageMap`：用 `loadPageMapEntries`（优先 `frontend/page-map.json` 中记录但包内去重的条目，再为 `manifest.Components` 里未被覆盖的项用默认导出名 `exportNameFromID(id)` 补生成 `PageMapEntry`）插入 `page-map.tsx`（锚点 `"  '/profile/index':"`）和 `page-map.test.tsx`（`const backendComponents` 数组）；
   - `PatchPluginUI`：检查各 `pageRel` 下是否有 `plugin-ui.tsx`，有则注册进 `src/plugins/registry.tsx`。

### 3.4 组装之后的收尾必做清单

`assemble-plugin` 只是做了文件复制和字符串补丁，完成后务必在宿主仓库里执行：

```bash
# 1. 后端格式化 + 依赖整理（若手工加过 go get）+ 编译与测试
cd backend
gofmt -w plugins/all/all.go plugins/<id>
go build ./...
go test ./plugins/all/... ./internal/menuperm/...

# 2. 前端类型检查与词条对齐
cd ../frontend/admin
pnpm check:i18n
pnpm typecheck

# 3. 检查全部菜单的 Component 都有具名导出
pnpm exec vitest run src/router/page-map.test.tsx
```

检查通过后，重新编译并部署 `admin-api` / `jobs-runner` / 前端镜像，然后到「平台管理 → 插件管理」启用插件（运行期启用流程与内置插件完全相同）。

## 4. 卸载（解除合入）与运行期卸载的区别

请区分两个层面的「卸载」：

1. **运行期卸载（插件管理界面点「卸载」）**：只 DROP 插件业务表、清理 `sys_plugin` 记录/菜单/迁移记账/租户设置，**不会删除宿主机代码文件里已经合入的插件 Go 源码和前端文件**。所以被运行期卸载的插件下次重启仍在插件列表里（处于未启用状态，可以重新安装），只是数据被清空了。
2. **源码级移除（从代码库彻底移除一个插件）**：需要手动从仓库删除 `backend/plugins/<id>`、对应前端 `src/pages/...` 目录，并从 `plugins/all/all.go`、`page-map.tsx`、`page-map.test.tsx`、`registry.tsx` 中移除对应 import 和数组项（`member` 和 `notice` 默认在 `pluginUI`/`all.go` 中，非内置外部插件按补丁格式移除即可）。删完后跑 `go build ./...` 和 `pnpm typecheck` 确认无残留引用。
