# 数据访问层与 sqlc

dragz 的数据访问层由三部分组成：

1. **PostgreSQL 16**：唯一数据库引擎，重度依赖**行级安全（RLS）**和会话参数 `app.tenant_id` / `app.rls_bypass`。
2. **`database/sql` + pgx v5**：统一底层驱动接口（**不使用** go-zero 的 `sqlx`）。项目有三个独立的数据库连接池角色：`ctx.DB`（运行态受限角色 `dragz_app`）、`ctx.SchemaDB`（迁移/属主角色 `dragz_migrate`）、`ctx.PlatformDB`（旁路角色 `dragz_platform`）。
3. **sqlc v2**：把 `backend/queries/*.sql` 编译成类型安全的 Go 代码到 `internal/store/sqlc`（包名 `sqlcstore`）。Repository 层在其之上封装事务路由、错误映射与领域逻辑。

## 1. 事务上下文如何传到查询里（核心机制）

这是整套存储层最精妙也最容易被误解的地方。相关文件：`backend/internal/store/session_dbtx.go`。

### 1.1 为什么 Repository 构造时不绑定固定连接

Repository 通常在构造时执行一次 `sqlcstore.New(...)`。如果直接把底层 `*sql.DB` 连接池绑死给 `Queries`，那么即使请求进了 `Tenant` 中间件开启的事务，sqlc 发出的 SQL 依然会走连接池里的**另一条连接**，导致：

- 业务多步写入不在同一个事务里（部分成功无法回滚）；
- SQL 所在连接没有 `set_config('app.tenant_id', ...)`，RLS 策略匹配不到当前租户。

### 1.2 `ctxDBTX` 与 `DBTX(ctx, fallback)`

项目通过 `ctxDBTX` 包装器把「选连接」的时机推迟到**每一次方法调用**：

- 每次调用 `QueryContext` / `QueryRowContext` / `ExecContext` 时，先查 `ctxkey.TxFrom(ctx)`：
  - 若 `ctx` 里存有 `Tenant` 事务（`Tenant` 中间件 BeginTx 后通过 `ctxkey.WithTx` 放入 context），则所有查询都走这个 `tx`，自动继承 `SET LOCAL`（`set_config(..., true)`）设置的租户 ID；
  - 若 `ctx` 里没有事务，则直接走底层连接池（`ctxDBTX.pool`）执行。
- 三个 helper 供你使用：

| 函数 / 类型 | 用法 | 场景 |
| --- | --- | --- |
| `store.DBTX(ctx, fallback)` | 返回 `sqlcstore.DBTX`：若 `ctx` 有事务则返回 `*Tx`，否则把 `fallback`（`*store.DB` 或 `*sql.DB`）包装成 `ctxDBTX` | 手写原生 SQL 仓库或动态构造 `Queries` |
| `store.Queries(ctx, fallback)` | 等价于 `sqlcstore.New(DBTX(ctx, fallback))` | 每次需要按当前 ctx 获取 sqlc `*Queries` 时最简洁的写法 |
| `newSessionDBTX(db)`（包内私有） | 构造时绑定 `ctxDBTX{pool: db.DB}`，每次方法调用自动从传入的 `ctx` 里取事务 | Repository 初始化一次 `q := sqlcstore.New(newSessionDBTX(db))` 后，直接 `r.q.Method(ctx, ...)` 即可 |

:::danger 它故意不自动帮你 BeginTx
`session_dbtx.go` 注释明确记录了一段历史：早期曾尝试在没有事务时**隐式开启事务**，甚至用 `unsafe` patch `database/sql` 内部状态去猜测该何时 Commit——后来彻底废弃了这个做法。

现在的规则是：**`ctxDBTX` 绝不自己开事务**。没有事务上下文时查询直接打到连接池上，在 FORCE RLS 且非超管角色下会因为 `tenant_id = app_current_tenant_id()`（返回 NULL）匹配不到任何行而**失败关闭（fail-closed）**，而不是泄露别的租户数据。
:::

所以：
- **HTTP 受保护请求**（非 Public）：自动有 `Tenant` 中间件的事务（`Tenant` 中间件还会负责按 HTTP 状态码提交/回滚，>=500 或 panic 回滚，其余提交，见 [请求处理链与事务](/architecture/request-pipeline)）。
- **后台任务 / 事件订阅 / `Public: true` 但需要查库的接口**：没有自动 `Tenant` 事务，你需要在 Repository 或 Service 方法里**显式开事务**并设置正确的会话变量（参考下面第 4 节模板）。

## 2. sqlc 配置详解（`backend/sqlc.yaml`）

```yaml
version: "2"
sql:
  - engine: postgresql
    schema: schema            # 从 schema 目录解析 DDL 推导表结构
    queries: "queries/*.sql"  # SQL 查询源文件
    gen:
      go:
        package: sqlcstore
        out: internal/store/sqlc
        sql_package: "database/sql"
        emit_json_tags: true
        emit_empty_slices: true
        emit_pointers_for_null_types: false
        overrides: ...        # 见下方类型覆盖表
```

### 2.1 类型覆盖（overrides）

| 配置 | 映射结果 | 原因 / 注意事项 |
| --- | --- | --- |
| `pg_catalog.int8`（非空默认） | `uint64` | 全项目主键和 ID 默认 `uint64`；普通计数/数值列若为 int8 也会映射成 `uint64`，负数场景注意下面的例外 |
| `pg_catalog.int8`（nullable） | `sql.NullInt64` | 可空 bigint |
| `pg_catalog.int4` / `int2` | `int32` / `int16` | |
| `pg_catalog.bool` | `bool` | |
| `uuid` | `string` | |
| `pg_catalog.numeric` | `string` | 防止金额/倍率浮点精度丢失，在 Go 里用 `strconv.ParseFloat` 或 decimal 库解析（member 的 `points_rate` 就是这么做的） |
| 列级覆盖：`member_ledger.points_delta`、`growth_delta`、`points_after`、`growth_after`、`member_tenant_member.points`、`growth`、`member_level.min_growth` | **`int64`** | 积分/成长值有正负增减（负数 delta），不能被全局 `int8 → uint64` 覆盖成无符号整数 |
| 列级覆盖：`sys_notice_read.read_at` | `sql.NullTime` | 标量子查询可能返回 NULL，sqlc 从列定义误判为 NOT NULL，强制指定 `NullTime` |

**给你的启示**：新增积分/库存增减类 `BIGINT` 列时，如果允许负值，必须检查 `sqlc.yaml` 是否需要加 `column` 级 `int64` 覆盖，否则生成出来的 Go 代码是 `uint64`，负数增量会在编译或转换时出问题。

## 3. 编写 sqlc 查询与生成代码

### 3.1 在 `queries/` 下新增 SQL 文件

例如 `backend/queries/demo_order.sql`：

```sql
-- name: ListDemoOrders :many
SELECT id, tenant_id, order_no, status, created_at
FROM demo_order
WHERE deleted_at IS NULL
  AND tenant_id = app_current_tenant_id()
  AND ($1::text = '' OR order_no ILIKE '%' || $1 || '%')
ORDER BY id DESC
LIMIT $2 OFFSET $3;

-- name: GetDemoOrderByID :one
SELECT id, tenant_id, order_no, status, created_at
FROM demo_order
WHERE id = $1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL;

-- name: CreateDemoOrder :one
INSERT INTO demo_order (order_no, status, created_by, updated_by)
VALUES ($1, $2, $3, $3)
RETURNING id;

-- name: SoftDeleteDemoOrder :execrows
UPDATE demo_order
SET deleted_at = NOW(), updated_at = NOW(), updated_by = $2
WHERE id = $1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL;
```

编写规范：

- 查询标签放在文件顶部（sqlc 支持文件级 `-- name: ... :exec` 前缀），参数统一用 `$1` 位置占位符（或用 `sqlc.arg(...)` / `sqlc.narg(...)` 命名参数）；类型不明确时用 `($1::text = '' OR ...)` 显式 cast，避免 sqlc 推断参数类型报错。
- 显式写 `deleted_at IS NULL` 和 `tenant_id = app_current_tenant_id()` 双保险：RLS 是底线，显式 SQL 谓词让你即使临时在 `rls_bypass` 会话中跑复用查询也不会误捞全表。
- 更新返回影响行数用 `:execrows`（返回 `int64` 行数，方便 0 行时返回 `sql.ErrNoRows` 表示资源不存在或不属于本租户），比 `:exec` 更安全。

### 3.2 运行生成与编写 Repository

```bash
cd backend
sqlc generate
```

然后在 `internal/store/<domain>.go` 写 Repository：

```go
type DemoOrderRepository struct {
    db *DB
    q  *sqlcstore.Queries // 若采用构造时绑定，q 使用 newSessionDBTX(db) 初始化
}

func NewDemoOrderRepository(db *DB) *DemoOrderRepository {
    return &DemoOrderRepository{
        db: db,
        q:  sqlcstore.New(newSessionDBTX(db)),
    }
}

func (r *DemoOrderRepository) List(ctx context.Context, keyword string, page, pageSize int) ([]sqlcstore.ListDemoOrdersRow, int64, error) {
    // 方式一：直接用 r.q.Method(ctx, ...) —— newSessionDBTX 内部就是 ctxDBTX，每次调用自动从 ctx 取 tx
    // 方式二：局部构建 sqlcstore.New(DBTX(ctx, r.db)).Method(ctx, ...)
    q := sqlcstore.New(DBTX(ctx, r.db))
    return q.ListDemoOrders(ctx, sqlcstore.ListDemoOrdersParams{ /* ... */ })
}
```

注意 sqlc 生成的列表方法当结果为空时配合 `emit_empty_slices: true` 返回空 slice；若手写扫描循环也务必 `make([]T, 0)`，让 JSON 序列化成 `[]` 而不是 `null`（前端表格对 `null` 容易报 `.map is not a function`）。

## 4. 在请求事务之外开多租户事务

### 4.1 平台后台任务：跨所有租户

清理任务、定时调度等需要跨租户处理数据时，使用 `ctxkey.WithRLSBypass(ctx, true)` 开启带旁路的事务（示例取自 `internal/jobs/handlers.go` 的 `runPlatformScope`）：

```go
err := func() error {
    tx, err := db.BeginTx(ctxkey.WithRLSBypass(ctx, true), nil)
    if err != nil {
        return err
    }
    defer func() { _ = tx.Rollback() }()
    if err := doCleanWork(ctx, tx); err != nil {
        return err
    }
    return tx.Commit()
}()
```

`store.DB.BeginTx` 内部会识别 context 上的 `WithRLSBypass` 标记并执行 `set_config('app.rls_bypass', 'on', true)`（对应 PostgreSQL 的 `SET LOCAL`，事务结束自动失效，不会污染连接池下一个借用者）。

### 4.2 事件处理器：只处理某一个指定租户

跨插件事件（如 `mall.order.paid`）的 payload 带有明确 `tenant_id`，规范做法是用 RLS 旁路开启事务，并在 SQL 里显式传入 `tenant_id` 参数（`member` 插件的订单事件处理即采用此模式），同时仍校验目标记录属于该 `tenant_id`。

### 4.3 嵌套事务与 Savepoint

在已有 `*store.Tx` 的事务中再次调用 `tx.BeginTx(...)` 不会向数据库另起一个连接，而是创建 **`SAVEPOINT sp_<n>`**。回滚内层事务只回滚到 savepoint，方便子步骤独立回滚而不毁掉外层整个业务事务。

## 5. 唯一约束与常见 SQLSTATE 错误处理

后端将 pgx 原始错误（`*pgconn.PgError` 的 `Code`，如 `23505` 唯一冲突、`23503` 外键约束）通过 `internal/store` 的包装函数（例如 `wrapDuplicate` → `ErrDuplicateEntry`）转换成领域错误，再由 `internal/pkg/errors/mapper.go` 中的 `MapRBAC` / `MapUserSave` / `MapDictionary` / `MapSettings` / `MapNotice` 等映射器映射成标准 `HTTPError`（HTTP 状态 + 业务码 + i18n 消息键）。

自定义模块建议保持同样风格：Repo 返回语义化 `ErrXxx` 哨兵错误，Handler 用 `errors.Is(err, store.ErrXxx)` 分支后调用 `fail(w, r, ...)` 或 `httpx.FailHTTP(w, r, mapped)`，不要把原始 SQL 错误字符串直接返回给前端。
