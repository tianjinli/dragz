# 请求处理链与事务模型

dragz 的中间件链顺序定义在 `backend/internal/kernel/router.go`，实现注入在 `backend/internal/httpapi/routes.go` 的 `Hooks()` 中。理解这个顺序，是排查「为什么权限不足返回了 404」「为什么审计日志没写」「为什么越权 SQL 查不到数据」的关键。

![请求处理链](/diagrams/request-chain.svg)

## 1. 完整执行顺序（受保护路由）

注意：Go 中「后包装的先执行」，所以 `wrapRoute` 从内向外包，实际请求**从外向内**执行：

| 顺序 | 环节 | 主要职责 | 拒绝时的响应 |
| --- | --- | --- | --- |
| 0 | `Metrics.Middleware` + `securityHeaders` | 包在整条链最外层，**连被 Gate/认证拒绝的请求也计入指标**；写入 `X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`（允许同源 PDF 预览 iframe）、`Referrer-Policy` | 无（永远放行） |
| 1 | `Localize` | 解析 `Accept-Language` 并挂载翻译器；放在最外层保证**后续中间件产生的错误（含 Gate 404）也是翻译后的文案** | 无 |
| 2 | `HostTenant` | 根据请求 `Host` 解析租户 ID 放入 context，使公开登录页与后续受保护请求共享同一个 Host → 租户结果 | 域名配置异常时按解析逻辑处理 |
| 3 | `Gate` | 读取内存快照判断 `PluginID` 是否启用（内置插件恒启用） | HTTP 404 + 与未知路由完全相同的包络（业务码见 `CodeNotFound`） |
| 4 | `Authenticate` | 校验 `Authorization: Bearer <jwt>`，查 `sys_user` 检查 `enabled` 与 `token_version` 是否和 Claims 的 `tv` 一致；写入用户 ID、`MustChangePassword`、可选 `ImpersonationID` | HTTP 401，业务码 `40100` |
| 5 | `Tenant` | 校验用户对 Claims 中 `tid` 的成员关系（或超管/模拟登录授权）、校验 Host 租户与 Token 租户一致性、开启请求事务并设置 RLS 会话变量、挂载提交后钩子和审计结果容器 | `40320`（非成员）/ `40920`（Host 与租户不匹配）/ `50000` |
| 6 | `RateLimit` | 按「路由 + 用户/租户」或「路由 + IP」执行 Redis 固定窗口限流；放在 Tenant 之后是为了登录用户按账号限流而非按共享 NAT IP 误伤全公司；放在 Audit 之前避免限流拒绝刷爆审计表 | HTTP 429，业务码 `42900`，响应头带 `Retry-After` |
| 7 | `Audit` | 对非 GET/HEAD/OPTIONS 且未设 `Audit: false` 的路由准备审计上下文（模块、动作、权限码、IP、UA、请求参数/结果快照与密码脱敏），并注册 `AuditFinalizer` | 无（不拦截业务，除非后续返回） |
| 8a | `Guard`：`requirePasswordChanged` | 若用户 `must_change_password = true`，拦截所有不在白名单内的接口 | HTTP 403，业务码 `40302` |
| 8b | `Guard`：`requirePlatform` | 若路由 `Platform: true`，校验当前用户是启用状态的**超级管理员**（`IsSuperAdmin`），并在 context 上标记 `RLSBypass` | HTTP 403，业务码 `40300`（`errors.platform_forbidden`） |
| 8c | `Guard`：权限码校验 | `AnyOf` 非空时要求任一码命中；否则若 `Permission` 非空则要求该码命中。两者都为空则只需登录 | HTTP 403，业务码 `40300` |
| 9 | `observe` + `Handler` | 给日志上下文注入 `plugin` 字段，调用业务 Handler | 由业务返回 |

### 公开路由（`Public: true`）的差异

公开路由（如登录、健康检查、OAuth 回调）跳过 `Authenticate`、`Tenant`（事务）、`Audit`、`Guard`，只执行：

```text
Metrics/安全头 → Localize → HostTenant → Gate → RateLimit → Handler
```

- 未显式设置 `RateLimit` 时，公开路由默认每分钟 **120** 次，受保护路由默认每分钟 **600** 次；登录相关默认 **10** 次。
- 注意：`/api/auth/logout` 被刻意设计成公开路由——这样即使 Access Token 已过期，浏览器带着 Refresh Cookie 依然能正常注销会话。
- `/api/ws` 也是公开路由：浏览器 WebSocket 握手无法自定义 `Authorization` 请求头，所以由 `wsHandler` 自行校验 URL 查询参数中的 `?token=`。

## 2. 授权 Guard 的执行细节

看 `internal/httpapi/routes.go` 的 `guard()` 函数：

```go
switch {
case len(route.AnyOf) > 0:
    next = requireAnyPermission(ctx, route.AnyOf, next)
case route.Permission != "":
    next = requirePermission(ctx, route.Permission, next)
}
if route.Platform {
    next = requirePlatform(ctx, next)
}
return requirePasswordChanged(next) // 最外层，最先执行
```

关键结论：

1. `requirePasswordChanged` 在最外层，**先于** Platform 和权限码判断，确保未改密用户只使用改密流程。
2. `requirePlatform` 在权限码外层：平台路由先检查是否超级管理员，再进入权限码检查（超级管理员在 `requireAnyPermission` 中直接短路放行，所以平台权限按钮主要用于菜单可见性组织，而非限制超管）。
3. 如果一个路由同时声明了 `Permission` 和 `AnyOf`，`AnyOf` 优先。
4. 权限码判断内部会读取最新用户状态（若用户被禁用返回业务码 `40105`），非超管调用 `ctx.PermissionAllowed`（结合 Redis 缓存与内存 Casbin）。

## 3. 请求级数据库事务（Tenant 中间件）

`resolveTenant`（`internal/httpapi/tenant.go`）不仅解析租户，还是整个系统**请求事务**的边界：

```text
1. 解析成员关系（按 Token 声称的 tenantID；为 0 时取用户第一个可用成员关系）
   - 找到成员关系 → tenantID = membership.ID
   - 未找到但声称了非零 tenantID → 检查超管身份或有效的 impersonation 授权，不允许则 40320
2. 若 HostTenantID 非零且 Token 解析出的 tenantID 非零且两者不同 → 40920 CodeTenantHostMismatch
3. 把 tenantID 写入 request context（ctxkey.WithTenantID）
4. 准备 AfterCommitHooks、TxOutcome（是否已提交）、AuditFinalizer（defer 在请求返回时必定执行）
5. appCtx.DB.BeginTx(reqCtx, nil)：
   - database/sql 开启事务
   - 执行 set_config('app.tenant_id', '<id>', true)
   - 执行 set_config('app.rls_bypass', '<bool>', true)   （第三个参数 true 表示 SET LOCAL，事务结束即失效）
   - 把 *sql.Tx 存入 request context（ctxkey.WithTx）
6. 调用下一个 handler（用 statusWriter 包装 ResponseWriter 记录 HTTP 状态码）
7. handler 返回后：
   - 若发生 panic：Rollback 并 re-panic（由 go-zero 恢复中间件兜底）
   - 若记录的 HTTP status >= 500：Rollback
   - 否则 Commit：提交成功则 outcome.Committed = true，并执行 afterCommit.Run()
```

### 这个设计的三个精妙之处

**① `SET LOCAL` 防止连接池串租户**

连接池中的物理连接会被多个请求复用。`set_config(..., true)` 只在当前事务内有效，事务 `COMMIT` 或 `ROLLBACK` 后自动还原，绝不会把 A 租户的上下文泄漏给 B 租户的请求。

**② `statusWriter` 与已提交写入的边界**

业务 Handler 如果返回 4xx（比如参数校验失败或状态冲突），请求事务默认**仍然提交**（因为 `sw.status` 是 400/409，小于 500），这允许业务在拒绝请求时保留必要的流水或状态记录。只有当发生 5xx 或 panic 时才自动回滚整个请求事务。如果你写了 `400` 但希望撤销之前的 DB 写入，应当显式返回错误（>=500）或自行在仓储层抛错，**不要在 handler 里一边写库一边提前写 `w.Write` 再依赖事务回滚**。

**③ `DBTX` 绝不偷偷自己开事务**

`internal/store/session_dbtx.go` 中的 `ctxDBTX` 逻辑非常克制：如果 `ctx` 里有事务就复用事务执行 SQL；如果没有事务，就直接在连接池上执行，**不会**自作主张开隐式事务。原因注释写得很清楚：没有事务且使用 `FORCE RLS` 的非超级用户角色时，查询会查不到行或报错——这是安全的「失败关闭」（fail-closed），而不是去猜测何时提交事务。

## 4. 嵌套事务与 Savepoint

仓储方法如果内部调用 `db.BeginTx(ctx, opts)` 而 `ctx` 中已经存在外层事务，不会另拿一个数据库连接，而是：

1. 生成唯一名字 `SAVEPOINT sp_<自增序号>` 并在父事务上执行；
2. 返回一个标记 `nested = true` 的 `*store.Tx`；
3. `Commit()` 执行 `RELEASE SAVEPOINT`；`Rollback()` 执行 `ROLLBACK TO SAVEPOINT` + `RELEASE SAVEPOINT`；
4. 用 `atomic.Bool` 的 CAS 保证重复 Commit/Rollback 安全返回 `sql.ErrTxDone`（比如 Go 惯用的 `defer tx.Rollback()` 在已 `Commit` 之后执行不会报错污染日志）。

## 5. AfterCommit 与审计最终提交判定

### AfterCommitHooks

授权变更（如修改角色权限、调整套餐、启停插件）后，往往需要重建内存 Casbin 策略。如果直接在请求事务提交前调用 `ReloadAuthorization` 读取数据库，新查询走的是**另一条连接**，只能读到旧数据。因此代码把权限重载放进 `ctxkey.AfterCommit` 钩子，等请求事务 `Commit()` 成功之后再执行。详见 `tenant.go` 中关于 "permission policy reloads cannot run inside the handler" 的注释。

### AuditFinalizer 与 TxOutcome

传统做法在 Handler 返回时直接写一条「操作成功」审计日志，但如果此时业务事务最终 `Rollback` 失败（或 500 回滚），审计日志就成了假成功。dragz 的做法是：

- 业务 `Tenant` 事务在 Commit 成功后把 `outcome.Committed` 设为 `true`；
- `defer finalizer.Run()` 在 `Tenant` 中间件函数返回的最后阶段执行审计写入（因为 `Tenant` 包装了 `Audit` 和 `Handler` 之外，注意 `Audit` 位于 `Tenant` 内层），它能读到最终的 `TxOutcome` 与真实 HTTP 状态码；
- 日志里记录本次操作的真实业务裁决（提交成功还是已回滚），避免「写了审计日志但数据没改」或「权限拦截被误记为正常变更」。
