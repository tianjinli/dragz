# 测试与质量门禁

dragz 的质量保障分两层：**本地 pre-commit 钩子（快）**与 **GitHub Actions CI（全量且真实数据库验证）**。项目内大量「金样测试（golden test）」把路由表、权限按钮归属、页面组件映射、OpenAPI 等隐式契约固化成了显式断言，改动路由或菜单时务必理解它们。

## 1. 后端测试体系

### 1.1 运行命令

```bash
cd backend

# 常规单元测试
go test ./...

# 与 CI 一致：开启竞态检测（WebSocket Hub、限流器、插件快照 Watch 都是并发代码）
go test -race ./...

# 只跑某个包 / 某个测试
go test ./internal/menuperm/... -v
go test ./plugins/member/... -v
```

### 1.2 真实 PostgreSQL 测试开关（`DRAGZ_VERIFY_DSN`）

很多关键 SQL 测试（RLS 行级安全隔离、菜单同步、角色授权守卫、插件卸载 DROP 表）不能靠 mock 数据库验证。它们的约定是：

- 若环境变量 **`DRAGZ_VERIFY_DSN`** 未设置（例如 `postgres://dragz:dragz@127.0.0.1:5432/dragz_verify?sslmode=disable`），这些测试会 **`t.Skip` 自动跳过**。
- 设置后指向一个**一次性、可丢弃的 PostgreSQL 数据库**：每个测试会建立自己的临时 schema 并在结束时回滚/清理，因此可以共享同一个空数据库跑整套测试。

```bash
# 本地起一个干净 postgres 后开启数据库集成测试
DRAGZ_VERIFY_DSN="postgres://dragz:dragz@127.0.0.1:5432/dragz_verify?sslmode=disable" go test ./internal/store/... ./plugins/member/...
```

### 1.3 三种「金样测试」改路由时最容易遇到

金样（golden）文件把期望的输出冻结在 `testdata/*.golden` 文本里，测试把当前实际生成结果与文件比对，不一致即失败。修改时明确知道自己在改契约：

| 金样文件 / 测试 | 位置 | 守护什么 |
| --- | --- | --- |
| 路由基线 `routes.golden` | `backend/internal/kernel/testdata/routes.golden`（225 条 = 21 公开 + 204 受保护，以当前代码为准） | 每条路由的 `METHOD`、`PATH`、权限码、`AnyOf`、公开/受保护分类。文件头部用中文注释记录历次路由增删原因，约定**追加式（append-only）演进**，防止顺手挪动共享路由改变按钮 `method/path` |
| 权限按钮归属 `buttons.golden` | `backend/internal/menuperm/testdata/buttons.golden`（`TestGoldenButtons`） | 每个权限码生成的按钮 `code\|name\|parent`（归属页面菜单 code）。防止权限按钮因为推导规则或 `MenuCode` 写错而挂到错误的菜单下 |
| 菜单组件映射测试 `TestPluginMenuComponentsMapped` | `backend/plugins/all/pages_test.go` | 校验所有插件在 `Meta.Menus` 中声明的前端 `Component` 路径，在测试收集到的页面映射表中都能找到（防止插件声明了菜单却忘了写前端组件映射导致用户点开白屏/UnknownComponent） |

金样不匹配时，先判断是不是**你预期的改动**：如果是预期的（例如新增了路由或把按钮挪到正确页面），用对应测试包的 `-update` flag 重新生成 golden 文件（例如 `go test ./internal/menuperm -run TestGoldenButtons -update`），并**人工 review diff** 确认变化合理后再提交。不要因为测试红了就盲目 `-update`。

## 2. 三个 Bash 静态检查脚本

位于 `backend/scripts/`：

| 脚本 | 检查内容 | 失败后果 |
| --- | --- | --- |
| `check-imports.sh` | 基于 `go list` 检查三层单向依赖、插件间隔离、非 `system` 插件不得 import `internal/httpapi`、`platform`/`kernel` 不得 import `plugins` | 打印每条违规的源包和目标包（例如 `plugins/xxx must not import ...`）并退出码 1 |
| `check-migrations.sh` | `migrations/*.sql` 文件名必须匹配 `NNN_snake_name.sql`（三位数字 + 下划线小写名），且三位数字前缀不能重复 | 打印不合规文件名或重复前缀并失败 |
| `check_fail_i18n.sh` | 扫描 `fail`/`failData` 的 `"errors.*"` 字面量、`StoredMessage("...")`、登录失败 `"login_log.*"` 键，要求 `zh.json` 和 `en.json` 都包含 | 打印缺失的语言文件与缺失 key 并失败 |

此外 CI 还跑 **`go run ./cmd/gen-api`** 并检查 `git diff --exit-code -- api/openapi/openapi.json`（OpenAPI 零漂移检查），详见 [后端开发规范](/backend/conventions)。

## 3. 独立 RLS 验证脚本（`verify-rls.sh`）

位置：`deploy/scripts/verify-rls.sh`（仅 Linux/WSL2 环境运行，CI 中作为独立的 `Tenant isolation (real PostgreSQL)` job 执行）。

为什么普通 `go test` 不能替代它？

> 普通测试和本地默认开发经常直接用数据库属主（甚至是 superuser 或带 BYPASSRLS 的账号）连库，而 **PostgreSQL 的 superuser 和 `BYPASSRLS` 角色默认豁免 RLS 策略**，所以普通连接下测不出 RLS 漏配。

`verify-rls.sh` 的做法是：

1. 在干净数据库里完整构建**生产同款三种角色**：bootstrap 超级用户（跑初始化）、`dragz_migrate`（拥有表结构/跑迁移）、`dragz_platform`（BYPASSRLS 平台角色）、以及**无超级权限无 BYPASSRLS 的应用角色 `dragz_app`**。
2. 执行所有迁移后，**以普通应用角色身份运行租户隔离测试**，验证跨租户查询、插入伪造 `tenant_id`、跨租户修改/删除全部被 RLS 挡住。

任何涉及新表 RLS 策略、`postgres-init.sql` 角色权限、`SET LOCAL` 会话变量改动的 PR，都必须跑这个脚本。

## 4. 前端测试与检查

前端目录 `frontend/admin`，包管理器 `pnpm`（CI 使用 Node 22 + pnpm 12）。

`package.json` 中的脚本：

| 脚本 | 命令 | 说明 |
| --- | --- | --- |
| `pnpm run typecheck` | `tsc -b --pretty false` | TypeScript 全项目类型检查（项目未用 ESLint） |
| `pnpm run lint` | `oxlint src` | 使用高性能 Rust linter **oxlint** 静态检查 |
| `pnpm run check:i18n` | `node scripts/check-i18n.mjs` | 校验前端中英文 locale 文件 key 对齐，防止漏译 |
| `pnpm run test` | `vitest run` | 运行 Vitest 单元/组件测试（jsdom 环境 + Testing Library） |
| `pnpm run build` | `tsc -b && vite build` | 先过类型检查再构建生产包 |

前端已有不少关键机制的测试文件，修改相关代码前先看看对应测试：`src/router/page-map.test.tsx`（菜单组件映射）、`src/router/menu-utils.test.tsx`（固定路由与标签页标题）、`src/components/auth/` 或 OAuth 回调跳转测试（`OAuthCallbackRedirect.test.tsx`）等。

## 5. 本地 Pre-commit 钩子（`.githooks/pre-commit`）

启用方式（只需执行一次）：

```bash
git config core.hooksPath .githooks
```

钩子兼容 Git Bash 直接跑原生工具链，也兼容 WSL 调用 Windows 的 `go.exe`/`pnpm.exe`（脚本里的 `resolve()` 函数会依次查找 `go` 与 `go.exe`、`pnpm` 与 `pnpm.exe`）。钩子的执行顺序：

1. **后端 `gofmt`**：`gofmt -l .` 输出非空则直接退出并提示 `run gofmt -w .`（列出的就是没格式化的文件）。
2. **后端 `go vet ./...`**。
3. **后端 `go test ./...`**：注意钩子跑的是全量后端测试，**没有加 `-race`**（`-race` 留给 CI 跑）。本地若设了 `DRAGZ_VERIFY_DSN` 则会连库跑集成测试。
4. **前端类型检查 + Lint**：`pnpm typecheck` 和 `pnpm lint`（每次都跑，不限于暂存文件）。
5. **前端关联测试**：用 `git diff --cached --name-only --diff-filter=ACMR` 找出本次暂存的 `frontend/admin/` 下文件，传给 `pnpm exec vitest related <files> --run --passWithNoTests` **只跑与改动相关的测试**；没有前端改动则跳过这一步。

## 6. GitHub Actions CI 矩阵（`.github/workflows/ci.yml`）

触发条件：push 到 `main` 分支、所有 `pull_request`、手动 `workflow_dispatch`（同一分支新提交会自动 `cancel-in-progress` 取消旧流水线）。

| Job 名称 | 运行环境 | 核心步骤 |
| --- | --- | --- |
| `Backend (Go)` | `ubuntu-latest` + `postgres:16-alpine` 服务容器（自动设置 `DRAGZ_VERIFY_DSN` 指向 `dragz_verify` 库） | `gofmt` → `go vet ./...` → `go build ./...` → **`go test -race ./...`** → 三个 `scripts/check-*.sh` → `go run ./cmd/gen-api` 零漂移检查 |
| `Tenant isolation (real PostgreSQL)` | `ubuntu-latest` | 执行 `bash deploy/scripts/verify-rls.sh` 做真实三种角色 RLS 隔离验证 |
| `Frontend (admin)` | `ubuntu-latest` + Node 22 + pnpm 12（`--frozen-lockfile` 严格按 lock 安装） | `typecheck` → `lint` → `check:i18n` → `test`（全量 Vitest） → `build` |

## 7. 推荐的日常提交流程

1. 启用本地钩子：`git config core.hooksPath .githooks`。
2. 后端改完先跑 `cd backend && gofmt -w . && go vet ./... && go run ./cmd/gen-api`。
3. 改了路由/权限码时，跑 `go test ./internal/kernel ./internal/menuperm ./plugins/all` 检查三个金样/映射测试，预期内变更再更新 golden。
4. 新建了带 `tenant_id` 的表时，本地跑 `bash deploy/scripts/verify-rls.sh` 验证 RLS 真的拦得住（别只靠本地属主账号手动 select 测试）。
5. 提交前确认 `git status`，不要把未跟踪的临时 spec 文件、构建产物或 `.workbuddy` 临时文件混入提交。
