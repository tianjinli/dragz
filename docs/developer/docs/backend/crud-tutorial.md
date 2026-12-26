# 手写 CRUD 实战

本章手把手写一个符合 dragz 架构规范的「客户标签（`demo_tag`）」增删改查接口。完成后你会理解：迁移 SQL、Repository、Handler、路由声明、审计目录、按钮权限、OpenAPI 和前端挂载之间的完整串联关系。

## 0. 放哪里：核心扩展还是独立插件？

- 如果是**一个独立业务域**（CRM、商城、工单等），推荐做成插件 `plugins/crm`（`plugin` 前缀避免依赖核心 `httpapi`），参考 [插件开发快速上手](/plugin/quickstart)。
- 本章为了展示核心链路，演示在 `system` 核心域增加一个 `demo_tag` 小模块（放在 `internal/httpapi/demo_tag.go`）。若写成插件，Handler 内只需把 `ok`/`fail`/`decode` 换成 `httpx.OK`/`httpx.Fail`/`httpx.Decode` 即可，逻辑完全一样。

## 1. 数据库迁移（带 RLS 与审计列）

dragz 租户表的标准安全形态包含：

- `id` 自增主键、`tenant_id` 非空租户列；
- 业务列 + `created_at` / `updated_at` / `created_by` / `updated_by` 审计列 + `deleted_at` 软删除列；
- `ENABLE` + `FORCE ROW LEVEL SECURITY` 与 `app_rls_bypass()` 策略；
- `app_fill_tenant_id()` 触发器（缺省填充当前会话 `app.tenant_id`，若连会话租户也为空则报错拒绝猜测）。

在 `backend/migrations/` 新建符合 `NNN_snake_name.sql` 规则的迁移文件（例如 `002_demo_tag.sql`，`scripts/check-migrations.sh` 要求三位数字前缀全局唯一）：

```sql
CREATE TABLE IF NOT EXISTS demo_tag (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(64) NOT NULL,
  color VARCHAR(32) NOT NULL DEFAULT '',
  sort INT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL
);

-- 软删除语义下租户内名称唯一：用部分唯一索引而不是表级 UNIQUE 约束
CREATE UNIQUE INDEX IF NOT EXISTS uk_demo_tag_tenant_name
  ON demo_tag (tenant_id, name) WHERE deleted_at IS NULL;

ALTER TABLE demo_tag ENABLE ROW LEVEL SECURITY;
ALTER TABLE demo_tag FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS demo_tag_tenant_policy ON demo_tag;
CREATE POLICY demo_tag_tenant_policy ON demo_tag
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

CREATE TRIGGER demo_tag_fill_tenant_id
  BEFORE INSERT ON demo_tag
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();
```

:::warning 权限与属主角色
迁移以 `MigrateDataSource`（`dragz_migrate` 角色）执行。建表后确认运行账号 `dragz_app` 拥有对表和序列的增删改查权限（基线初始化与 `ALTER DEFAULT PRIVILEGES FOR ROLE dragz_migrate` 已为默认授权，若换过角色名请检查 grants）。
:::

## 2. 审计目录声明

操作日志的 `module` 和 `action` 必须在 `sys_audit_catalog` 中存在，否则插入日志时违反 CHECK 约束。

- 如果选择 `AuditModule` 能匹配现有模块（比如挂在系统通用模块下）就不需要加新 module；
- 本例模块用 `system.tag`，动作复用已有 `create`/`update`/`delete`，需给 `sys_audit_catalog` 增加一条模块目录记录（可在迁移 SQL 中执行 `INSERT INTO sys_audit_catalog (kind, code, label_zh, label_en, owner_plugin) VALUES ('module','system.tag','标签管理','Tag Management','') ON CONFLICT (kind, code) DO NOTHING;`，主键为 `(kind, code)`）。

`kernel.Build` 在启动时会校验非公开非 GET 路由的审计契约：模块/动作必须在目录里，因此漏掉这一步启动会直接报错提示。

## 3. 编写数据访问层（`internal/store/demo_tag.go`）

两种方式任选：
1. **sqlc（主流）**：在 `backend/queries/demo_tag.sql` 写带 `-- name: ... :one/:many/:exec` 注释的 SQL，运行 `sqlc generate` 生成 `internal/store/sqlc` 代码，在 Repository 里通过 `sqlcstore.New(DBTX(ctx, r.db))` 调用。详见 [数据访问层与 sqlc](/backend/store-sqlc)。
2. **原生 `database/sql`**（`gen-module` 采用的方式）：用 `DBTX(ctx, r.db)` 获取执行器。

下面用方式 2 展示完整 Repository：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type DemoTag struct {
	ID        uint64     `json:"id"`
	TenantID  uint64     `json:"-"` // 不往前端暴露内部租户 ID 或按需返回
	Name      string     `json:"name"`
	Color     string     `json:"color"`
	Sort      int        `json:"sort"`
	Enabled   bool       `json:"enabled"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

type DemoTagInput struct {
	Name    string `json:"name"`
	Color   string `json:"color"`
	Sort    int    `json:"sort"`
	Enabled *bool  `json:"enabled"`
}

type DemoTagRepository struct{ db *DB }

func NewDemoTagRepository(db *DB) *DemoTagRepository { return &DemoTagRepository{db: db} }

func (r *DemoTagRepository) List(ctx context.Context, keyword string, page, pageSize int) ([]DemoTag, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	exec := DBTX(ctx, r.db)
	var total int64
	// 显式带 tenant_id = app_current_tenant_id() 双保险，即使管理员在旁路会话下跑也按租户过滤
	where := `deleted_at IS NULL AND tenant_id = app_current_tenant_id()
	          AND ($1 = '' OR name ILIKE '%' || $1 || '%')`
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM demo_tag WHERE `+where, keyword).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := exec.QueryContext(ctx, `SELECT id, tenant_id, name, color, sort, enabled, created_at, updated_at
		FROM demo_tag WHERE `+where+` ORDER BY sort ASC, id DESC LIMIT $2 OFFSET $3`,
		keyword, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]DemoTag, 0) // 空列表返回 [] 而不是 null
	for rows.Next() {
		var t DemoTag
		if err := rows.Scan(&t.ID, &t.TenantID, &t.Name, &t.Color, &t.Sort, &t.Enabled, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, t)
	}
	return items, total, rows.Err()
}

func (r *DemoTagRepository) Create(ctx context.Context, operatorID uint64, in DemoTagInput) (uint64, error) {
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	var id uint64
	// created_by 和 updated_by 初始都取当前操作人
	err := DBTX(ctx, r.db).QueryRowContext(ctx, `
		INSERT INTO demo_tag (name, color, sort, enabled, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $5) RETURNING id`,
		in.Name, in.Color, in.Sort, enabled, operatorID).Scan(&id)
	return id, err
}

func (r *DemoTagRepository) Update(ctx context.Context, id, operatorID uint64, in DemoTagInput) error {
	res, err := DBTX(ctx, r.db).ExecContext(ctx, `
		UPDATE demo_tag SET name=$2, color=$3, sort=$4, enabled=COALESCE($5, enabled),
		  updated_at=NOW(), updated_by=$6
		WHERE id=$1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL`,
		id, in.Name, in.Color, in.Sort, in.Enabled, operatorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows // 统一按「不存在或不属于当前租户」处理
	}
	return nil
}

func (r *DemoTagRepository) Delete(ctx context.Context, id, operatorID uint64) error {
	res, err := DBTX(ctx, r.db).ExecContext(ctx, `
		UPDATE demo_tag SET deleted_at=NOW(), updated_at=NOW(), updated_by=$2
		WHERE id=$1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL`,
		id, operatorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

var ErrDemoTagNotFound = errors.New("demo tag not found")
```

**关键点解析**：

- `DBTX(ctx, r.db)` 返回的是一个包装执行器：若 `ctx` 上有 `Tenant` 中间件写入的 `*Tx` 事务（里面已执行 `set_config('app.tenant_id', ...)`），SQL 就在该事务中执行；若无事务上下文则落回连接池，RLS 下查不到其它租户数据。
- **软删除 + 部分唯一索引**：`uk_demo_tag_tenant_name` 带 `WHERE deleted_at IS NULL`，所以同名标签删除后可以重建；不要直接用裸 `UNIQUE(name)`。
- **分页参数边界**：`pageSize` 必须设上限（例中为 200），防止外部传 `pageSize=1000000` 拉爆内存。

## 4. 编写 Handler 与路由声明（`internal/httpapi/demo_tag.go`）

Handler 签名固定为 `func(ctx *app.Context) http.HandlerFunc`。核心包内通过 `response.go` 的薄包装函数返回结果：

- `ok(w, r, data)` → 输出 `{"code":0,"message":"ok","data":...}`（HTTP 200）
- `fail(w, r, httpStatus, bizCode, i18nKey)` → 输出本地化后的错误包（内部经 `httpx.Localized` 按请求语言翻译 `i18nKey`）
- `decode(w, r, &req)` → JSON 解析失败自动返回 400，返回 `false` 时直接 `return`

```go
package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/store"
)

// demoTagAuditModule 需在 sys_audit_catalog 中已存在，避免 kernel 启动审计契约检查失败。
// 若挂在字典模块下也可直接用 MenuCode 并把 AuditModule 设为已声明的模块。
func DemoTagRoutes() []plugin.Route {
	return []plugin.Route{
		{Method: http.MethodGet, Path: "/api/system/demo-tags", Permission: "system:tag:query", MenuCode: "system_dict", MenuName: "查询标签", AuditModule: "system.tag", Handler: listDemoTagsHandler},
		{Method: http.MethodPost, Path: "/api/system/demo-tags", Permission: "system:tag:create", MenuCode: "system_dict", MenuName: "新增标签", AuditModule: "system.tag", Handler: createDemoTagHandler},
		{Method: http.MethodPut, Path: "/api/system/demo-tags/:id", Permission: "system:tag:update", MenuCode: "system_dict", MenuName: "修改标签", AuditModule: "system.tag", Handler: updateDemoTagHandler},
		{Method: http.MethodDelete, Path: "/api/system/demo-tags/:id", Permission: "system:tag:delete", MenuCode: "system_dict", MenuName: "删除标签", AuditModule: "system.tag", Handler: deleteDemoTagHandler},
	}
}
```

:::note 权限码动作与审计动作解耦
上面把权限码设为 `system:tag:query/create/update/delete`，`AuditModule` 显式写 `system.tag`。如果你把 `Permission` 写成 `system:demo-tag:query`，其自动推导的父菜单候选是 `[system_demo_tag, system]`，只有显式指定 `MenuCode: "system_dict"`（或你自己建的 `system_demo_tag` 页面菜单）才会稳定挂到目标页面下。**不要为了图省事让权限按钮挂到 `system` 目录上**（虽然 `system` 菜单 code 不存在于页面菜单中，`parentOf` 找不到会直接成为 unresolved）。
:::

具体 Handler 实现示例：

```go
func createDemoTagHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req store.DemoTagInput
		if !decode(w, r, &req) {
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len([]rune(req.Name)) > 64 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.demo_tag_name_invalid")
			return
		}
		uid, _ := ctxkey.UserIDFrom(r.Context()) // 按项目实际 ctxkey 取值函数签名获取用户 ID
		repo := store.NewDemoTagRepository(ctx.DB)
		id, err := repo.Create(r.Context(), uid, req)
		if err != nil {
			if isUniqueViolation(err) { // 复用 store 内唯一冲突判断，或捕获 pgx 23505
				fail(w, r, http.StatusConflict, 40903, "errors.demo_tag_exists")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		ok(w, r, map[string]any{"id": id})
	}
}
```

在 `internal/httpapi/routes.go` 的 `Routes()` 末尾（插件路由同步区之前或按 golden 约定位置）追加：

```go
// 注意追加位置与 routes.golden append-only 约束保持一致
```

再运行测试更新或核对 `internal/kernel/testdata/routes.golden`（金样测试提供 `-update` 标志时仅对对应测试使用：`go test ./internal/kernel -run TestRoutesGolden -update`，具体测试名以 `internal/kernel` 下金样测试函数为准），并执行 `go run ./cmd/gen-api` 更新 `openapi.json`。

## 5. 把按钮挂到菜单并让角色可见

1. 如果按钮挂在已有页面（如 `system_dict`）下，启动时 `SyncPermissionMenus` 会自动在 `sys_menu` 插入 `system:tag:create` 等按钮行。
2. 用平台超管登录 → 「租户中心 → 角色管理」→ 给目标角色勾选新增出来的按钮权限 → 保存。
3. 若想作为独立页面出现在侧边栏，还需：
   - 在「平台管理 → 菜单管理」（`/platform/menus`）新增一个 `page` 菜单，填好 `route_path`（如 `/settings/demo-tags`）与 `component`（如 `/system/demo-tag/index`）；
   - 将该页面菜单 code 填到路由 `MenuCode` 中，使按钮挂在它下面；
   - 在套餐管理中把该菜单加入套餐的 `sys_plan_menu`（否则非超管租户即使角色勾选了也会被套餐边界过滤）；
   - 在角色管理中勾选授权。

## 6. 前端页面与 API 接入

1. 在 `frontend/admin/src/api/` 中编写请求函数（参考 `api/system.ts` 的 `GET/POST/PUT/DELETE` 与 `/enabled` 规范，见 [前端请求层](/frontend/request-auth)）。
2. 在 `frontend/admin/src/pages/system/demo-tag/index.tsx` 编写页面组件，导出页面组件并注册到 `src/router/page-map.tsx`：
   ```tsx
   '/system/demo-tag/index': named(() => import('@/pages/system/demo-tag/index'), 'DemoTagPage'),
   ```
3. 按钮显隐使用 `hasAccessByCodes(['system:tag:create'])`（超管恒为 true，无通配符），或用组件封装。
4. 补全中英文词条 `zh.json` / `en.json`（前端有 `pnpm check:i18n` 校验中英文 key 对齐）。

## 7. 常见翻车点排查表

| 现象 | 根因 | 解决办法 |
| --- | --- | --- |
| 启动报 `route conflict` | 与已有 `METHOD + Path` 重复 | 改路径或合并 Handler 用 `AnyOf` |
| 启动报 audit contract 错误 | `AuditModule`/`AuditAction` 不在 `sys_audit_catalog` | 先迁移插入目录，或改 `AuditModule` 指向已有模块，或显式 `Audit: false`（仅限纯查询/无需审计的特殊写操作） |
| 启动报 `has no owning menu` | 按钮推导不出存在的父菜单 code | 显式设置存在的 `MenuCode` 并确保菜单 SQL 已建该行 |
| 列表永远返回空数组，无报错 | 查询没跑在 `Tenant` 事务里，RLS 下匹配 0 行；或显式 SQL 写死错误 tenant | 确认路由不是 `Public: true`（公开路由不走 Tenant 事务！）且用 `DBTX(ctx, r.db)` 执行 |
| 插入报 `null value in column "tenant_id"` | 无 `app_fill_tenant_id()` 触发器且未传 `tenant_id`，或旁路事务未设 `app.tenant_id` | 按第 1 节建触发器与 RLS；旁路后台任务需显式带 `tenant_id` |
| CI 报 `openapi.json` 不一致 | 改了路由未重生成 OpenAPI | `cd backend && go run ./cmd/gen-api` |
