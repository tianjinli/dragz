# 代码生成器 gen-module

`cmd/gen-module`（核心逻辑在 `backend/codegen` 包）是 dragz 自带的**多租户 CRUD 脚手架生成器**。它的设计目标不是替代程序员写所有代码，而是把最容易写漏的多租户安全形态一次性生成正确：`tenant_id` 列、`FORCE ROW LEVEL SECURITY`、软删除、显式租户过滤、审计列、权限码按钮声明。

> `codegen` 包注释原话：「之所以做这个生成器，是因为租户边界恰恰是手写模块最容易出错的地方：漏 `tenant_id` 的表、没校验成员的查询、没加 FORCE RLS 的迁移。」

## 1. 命令行参数

入口文件：`backend/cmd/gen-module/main.go`

```bash
cd backend

# 预览将要生成的文件（不落盘）
go run ./cmd/gen-module -spec article.yaml -dry-run

# 写入当前 backend 目录
go run ./cmd/gen-module -spec article.yaml -root .
```

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-spec` | （必填） | YAML 或 JSON 规格的存放路径；后缀为 `.json` 时按 JSON/YAML 解析 |
| `-root` | `.` | 目标 `backend` 根目录，生成文件与查找 `migrations/` 都相对它 |
| `-dry-run` | `false` | 只向标准输出打印 `==> 文件路径` 和文件全文，不修改磁盘 |

**防覆盖保证**：`codegen.Write` 写入前先检查目标文件是否已存在，**只要任意一个目标文件已存在就整体报错拒绝写入**（`xxx already exists; remove it first`），不会覆盖你手工改过的代码。迁移版本号取 `migrations/` 目录现有 `NNN_` 前缀最大值 + 1（空目录从 `001` 开始）。

## 2. 规格文件（Spec）全字段说明

```yaml
# article.yaml
module: article            # 模块名，lower_snake_case，决定文件名与默认 menuCode
table: cms_article         # 可选，表名，默认等于 module，lower_snake_case
title: 文章管理            # 必填，中文显示名（用于生成注释/菜单标签）
route: /api/cms/articles   # 必填，API 前缀，匹配 ^/[a-z0-9/_-]+$
permission: cms:article    # 必填，权限前缀，必须严格两段 ^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$
menuCode: cms_article      # 可选，按钮挂载的页面菜单 code，默认等于 module
fields:
  - name: title
    type: string           # string | text | int | bool | time | decimal | json
    label: 标题
    required: true         # 新增时拒绝空值
    nullable: false        # true 时 SQL 允许 NULL，Go 生成指针类型
    searchable: true       # string/text 字段设为 true 后参与列表关键字 ILIKE 模糊搜索
    maxLength: 200         # string 类型的 VARCHAR 长度，默认 255，最大 4000
  - name: summary
    type: text
    label: 摘要
    nullable: true
  - name: published_at
    type: time
    label: 发布时间
    nullable: true
  - name: price
    type: decimal
    label: 价格
    # 字段结构体无 defaultValue 属性，列默认值可在生成迁移后手动补 DEFAULT
```

### 字段校验规则（`Spec.Normalize()`）

`Load` 在写文件前执行严格预检，任何非法配置都会拒绝生成（不会生成一半报错）：

| 规则 | 细节 |
| --- | --- |
| `module` / `table` | 必须匹配 `^[a-z][a-z0-9_]*$`（字母开头的小写字母数字下划线） |
| `route` | 必须匹配 `^/[a-z0-9/_-]+$`，末尾 `/` 自动去除 |
| `permission` | 正则 `^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$`，**只能是两段**（如 `cms:article` 合法，`cms:blog:article` 不合法！） |
| `fields` | 至少一个字段；字段名 `lower_snake_case` 且不可重复 |
| 保留列名冲突 | `id`、`tenant_id`、`created_at`、`updated_at`、`deleted_at` **禁止在 fields 里声明**，由生成器自动加 |
| `nullable` + `required` | 二者不能同时为 `true` |
| `maxLength` | `string` 默认 255，超过 `4000` 报错「too large for VARCHAR」；`label` 为空默认取字段名 |

### 字段类型映射表

| Spec `type` | PostgreSQL 列类型 | Go 字段类型（非空） | Go 字段类型（`nullable: true`） |
| --- | --- | --- | --- |
| `string` | `VARCHAR(maxLength)` | `string` | `*string` |
| `text` | `TEXT` | `string` | `*string` |
| `int` | `BIGINT` | `int64` | `*int64` |
| `bool` | `BOOLEAN` | `bool` | `*bool` |
| `time` | `TIMESTAMPTZ` | `time.Time` | `*time.Time` |
| `decimal` | `NUMERIC(18, 2)` | `float64` | `*float64` |
| `json` | `JSONB` | `json.RawMessage` | `*json.RawMessage` |

注意：`decimal` 在 Go 里映射为 `float64`，如果业务对金额精度极端敏感（分厘计算），生成后建议把该字段改为以「分」为单位的 `int64` 并在数据库用 `BIGINT`。

## 3. 生成产物详解

无论 spec 多复杂，固定只生成 **3 个文件**：

### 3.1 `migrations/%03d_<table>.sql`

- 自动包含 `id`、业务列、`tenant_id`、审计列（`created_at`, `updated_at`, `created_by`, `updated_by`）、`deleted_at`；
- 自动添加 RLS 启用与强制策略（`app_rls_bypass() OR tenant_id = app_current_tenant_id()`）。

:::warning 生成器迁移走的是「核心迁移目录」
`gen-module` 把 SQL 写到 `backend/migrations/` 下（核心迁移机制）。如果你是想给**独立插件**生成代码：
- 建议先用 `-dry-run` 拿到内容，或生成后把 SQL **移动到** `plugins/<pluginID>/migrations/001_<table>.sql`，按插件迁移规范改名与登记 `Migrations()`（插件迁移用 `embed` + 字典序 version，规则见 [插件数据库迁移](/plugin/migration)）；
- 插件表卸载自动 DROP 还依赖你在 `Meta.DropTables` 中登记表名，生成器不会替你改 `plugin.go`。
:::

### 3.2 `internal/store/<module>.go`

生成一个**原生 `database/sql` 仓库**（注意：生成代码内嵌 SQL 字符串，不走 `queries/*.sql` 的 sqlc 文件，尽管包注释里提到了 sqlc 风格）：

- 类型：`<Type>`（读模型）、`<Type>Create`（插入参数）、`<Type>Update`（部分更新参数，所有业务字段均为指针，`nil` 表示不修改）；
- 构造函数：`New<Type>Repository(db *DB) *<Type>Repository`；
- 方法：
  - `List<Type>s(ctx, keyword, page, pageSize) ([]<Type>, int64, error)`：`pageSize` 限幅 1–200（越界回落 20），关键字只对 `searchable` 的 `string`/`text` 字段做 `ILIKE '%'||$1||'%'`，无搜索字段时条件为 `TRUE`；分页 SQL 通过 `DBTX(ctx, r.db)` 执行并显式带 `tenant_id = app_current_tenant_id() AND deleted_at IS NULL`。
  - `Get<Type>(ctx, id)`：查不到返回 `ErrNotFound`。
  - `Create<Type>(ctx, input <Type>Create) (uint64, error)`：INSERT 带 `RETURNING id`，自动写入 `created_by`/`updated_by`。
  - `Update<Type>(ctx, id, input <Type>Update) error`：动态拼接非 nil 字段 + `updated_at = NOW()`，带 `tenant_id` 与 `deleted_at IS NULL` 条件。
  - `Delete<Type>(ctx, id)`：**软删除**（`UPDATE ... SET deleted_at = NOW()`，不是物理 DELETE）。

### 3.3 `internal/httpapi/<module>.go`

生成 `func <Type>Routes() []plugin.Route`，包含 5 条受保护路由（**没有单独的 `:detail` 权限码，详情接口也复用 `:query`**）：

| 方法 | 路径 | 权限码 | 默认 `MenuCode` |
| --- | --- | --- | --- |
| GET | `<route>` | `<permission>:query` | `<menuCode>` |
| GET | `<route>/:id` | `<permission>:query` | `<menuCode>` |
| POST | `<route>` | `<permission>:create` | `<menuCode>` |
| PUT | `<route>/:id` | `<permission>:update` | `<menuCode>` |
| DELETE | `<route>/:id` | `<permission>:delete` | `<menuCode>` |

- 所有 5 条路由都显式带上 `MenuCode`，方便按钮准确挂到目标页面菜单下。
- Handler 内包含输入校验（`required`、长度上限等）与响应封装，返回分页 `items`/`total`/`page`/`pageSize` 结构。

## 4. 生成之后还必须手工做的 6 件事

生成器只写上述 3 个文件，**不会修改任何已有文件**，所以还要手动接线：

1. **注册路由**：把 `<Type>Routes()` 的返回值展开合并进 `internal/httpapi/routes.go` 的 `Routes()`（核心）或你插件 `Routes()` 的切片中。
2. **确认页面菜单行存在**：`menuCode` 对应的菜单（默认 `module`，如 `article`）必须在 `sys_menu` 中存在且为非 button 类型，否则按钮挂不上（核心路由未解析会直接报错，插件则跳过）。你可以提前用引导 SQL / 迁移插入该菜单，或在菜单管理里手工创建（注意 `managed` 与 code 一致）。
3. **确认审计目录**：生成路由的权限码形如 `<permission>:query`（例如 `cms:article:query`），自动推导出的 `AuditModule` 取权限码前两段，即 `cms.article`（冒号换成点号连接前两段）。这个模块编码必须在 `sys_audit_catalog` 中已声明，否则 `kernel.Build` 审计契约检查会失败。若模块编码未在目录里，需补充目录记录或在生成后的 `Routes()` 中显式指定一个已存在的 `AuditModule`。
4. **更新路由金样与 OpenAPI**：`routes.golden`（append-only 金样测试）与 `go run ./cmd/gen-api` 更新 `backend/api/openapi/openapi.json`。
5. **套餐与角色授权**：把新页面菜单加入套餐 `sys_plan_menu`（如果要给非超管租户用），并在角色管理中勾选按钮权限。
6. **前端页面与组件映射**：`gen-module` **不生成前端代码**。需手写 React 页面并注册 `page-map.tsx` 映射、`sys_menu.component` 值和 `zh.json`/`en.json` 词条。

## 5. 自测保障

`backend/codegen/generate_test.go` 为生成器提供单元测试（可运行 `go test ./codegen/...` 查看）。当你修改 `templates.go` 或 `spec.go` 时，建议先用 `-dry-run` 检查生成出的 SQL 占位符编号与 `args` 顺序是否一一对应。
