# RBAC 与数据权限

dragz 的权限体系可以浓缩成一句话：**菜单按钮即权限码，角色勾选按钮，Casbin 在内存里判码，数据权限按角色并集过滤行。**

![RBAC 模型](/diagrams/rbac-model.svg)

## 1. 数据模型与关系

| 表 | 作用 | 关键列 |
| --- | --- | --- |
| `sys_user` | 全局登录账号（跨租户唯一用户名） | `username`、`is_super_admin`、`enabled`、`token_version`、`deleted_at` |
| `sys_tenant_member` | 用户在某个租户内的成员身份 | `tenant_id`、`user_id`、`department_id`、`is_tenant_admin`、`enabled` |
| `sys_user_role` | 用户拥有的角色（带 `tenant_id`） | `tenant_id`、`user_id`、`role_id` |
| `sys_role` | 角色定义（按租户隔离） | `code`、`name`、`data_scope`（0~4）、`is_system`、`enabled` |
| `sys_menu` | 菜单树与权限按钮的唯一载体 | `type`（`directory`/`page`/`button`）、`code`、`route_path`、`component`、`plugin_id`、`managed`、`scope` |
| `sys_role_menu` | 角色被授予的菜单/按钮行 ID | `tenant_id`、`role_id`、`menu_id` |
| `sys_role_department` | `data_scope = 4`（自定义部门）时勾选的部门集合 | `tenant_id`、`role_id`、`department_id` |

### 与芋道（yudao）菜单模型的对照

如果你熟悉芋道或若依，很容易上手，但有几个关键区别：

| 对比点 | dragz | 常见传统 RBAC（若依/芋道风格） |
| --- | --- | --- |
| 按钮权限存哪 | `sys_menu` 里 `type = 'button'` 的行，`code` 列即权限码 | 独立 `sys_menu` 按钮类型 + `perms` 字段（思路相近） |
| 按钮由谁创建 | **主要由后端路由声明 `Permission` 自动同步**（`managed = true`） | 管理员手工在菜单页面逐个新增按钮 |
| 接口权限是否单独存表 | **否**，没有 `sys_api` 权限表；`method`/`path` 只是按钮上的参考列 | 部分框架另建接口权限表做 URL 拦截 |
| 授权是否区分租户域 | 是，Casbin 策略带 `dom = tenantID`，角色和用户-角色关系都有 `tenant_id` | 视 SaaS 实现而定 |

## 2. 权限码命名与声明

### 命名规范

- 推荐格式：`<模块>:<资源>:<动作>`，例如 `system:user:create`、`system:role:grant`、`member:user:adjust`。
- 平台域权限常以 `platform:...` 开头，例如 `platform:tenant:query`、`platform:plan:update`。
- 动作常见后缀：`query`（查询/列表/详情）、`create`、`update`、`delete`、`status`（启停）、`manage`（综合管理）、`grant` / `grants`（授权）。

### 路由声明方式

在插件 `Routes()` 中通过 `plugin.Route` 声明三种守卫粒度：

1. **`Permission: "code"`**：要求单一权限码；留空表示**登录即可**（如个人中心修改资料、字典按 code 取值）。
2. **`AnyOf: []string{"codeA", "codeB"}`**：满足其中任意一个权限码即可。典型场景是跨页面下拉选项接口：
   - `GET /api/system/options/roles` 同时允许 `system:role:query` 或成员管理相关权限持有者访问——因为成员编辑弹窗里需要角色下拉，而操作员未必拥有「角色管理」页面的查询按钮。
   - 菜单列表 `GET /api/system/menus` 允许 `system:menu:query` 或 `system:role:query`，这样租户管理员在编辑角色授权树时能拿到套餐边界内的菜单树。
3. **`Public: true`**：无需登录（登录、验证码、健康检查、OAuth 回调等），跳过整个 Guard。

## 3. 权限按钮的自动同步机制

启动（`RunStartup`）时，`syncPermissionMenus` 会把已启用插件的路由声明同步到 `sys_menu`：

1. **按钮归属页面**：优先使用路由上显式指定的 `MenuCode`（`sys_menu.code`）；若留空，由权限码前缀推导（见 `internal/menuperm`）。显式指定 `MenuCode` 的典型场景：
   - 通知公告插件的按钮都挂在 `system_notice` 下，即使审计模块或权限前缀不同（如 `system:notification:test` 也通过 `MenuCode: "system_notice"` 挂到通知公告页，并指定 `MenuName: "发送测试通知"`）；
   - 平台租户接口权限码是 `platform:tenant:query`，通过 `MenuCode: "platform_tenants"` 挂到「租户管理」页面下。
2. **按钮名称**：优先用 `MenuName`；为空时由权限码最后一段动作经 `internal/menuperm` 推导中文标签。首次创建后，管理员在菜单管理里改过的名称不会被后续同步覆盖。
3. **`managed` 标记**：自动同步出来的按钮行 `managed = true`。这类行由路由表托管——管理员只能改名、调整排序/可见性等，删除或改动其核心端点绑定会在下次同步时被纠正或退休。`managed = false` 的手工按钮则完全由管理员维护。
4. **`method` / `path` 列**：记录按钮关联的接口方法路径，主要用于展示和信息参考，**真正的后端拦截按权限码判断**。源码中有一条重要约定（见 `routes.go` 底部注释）：被多个页面共享的下拉选项路由（`/options/...`）必须追加在所有专属路由**之后**声明，因为 `menuperm` 以某权限码**第一次**声明的路由作为该按钮的 method/path，后追加就不会把已有按钮的关联接口改成 `/options/...`。
5. **插件停用时的处理**：停用插件的权限按钮不会硬删除，但查询角色可授权菜单树和计算用户权限时会按插件启用状态过滤；卸载插件时会彻底清理插件菜单和按钮。

## 4. Casbin 四元组内存模型

项目对 Casbin 的使用非常轻量（`internal/pkg/casbinx/enforcer.go`）：

```ini
[request_definition]
r = sub, dom, obj, act

[policy_definition]
p = sub, dom, obj, act

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = r.sub == p.sub && r.dom == p.dom && r.obj == p.obj && r.act == p.act
```

- `sub` = 角色 ID 字符串；`dom` = 租户 ID 字符串；`obj` = 权限码字符串；`act` = 固定 `"access"`。
- **不使用数据库 adapter**：`memoryAdapter` 的 Load/Save 全是空实现，关闭了 AutoSave。策略完全在内存中由数据库查询结果全量替换（`ReplacePolicies` 先 `ClearPolicy` 再批量 `AddPolicies`）。这样 Casbin 永远不会写出意料之外的规则到数据库。

### 一次鉴权的完整过程

1. 请求到达 `requireAnyPermission`：先确认用户存在且 `enabled`。
2. 若 `user.IsSuperAdmin == true`：**直接放行**（超管不需要任何角色或权限码）。
3. 非超管调用 `ctx.PermissionAllowed(ctx, userID, false, permission)`：
   - 先查 Redis 短期缓存（前缀 `cache:perm:user:`，TTL 较短，用于加速判定结果）；
   - 缓存未命中则查询用户在当前 `tenantID` 下所有**启用状态**的角色 ID 列表（`UserRoleIDs`）；
   - 对每个角色调用 `enforcer.AllowAny(roleIDs, tenantID, code)`；任意一个命中即通过，并写回缓存。
4. 所有候选码都未命中返回 HTTP 403 + 业务码 `40300`。

### 跨副本权限一致性（Epoch 广播）

如果只在本地改完权限后刷新本进程 Casbin，其它副本的内存 Enforcer 会永远停留在旧规则上。dragz 用 Redis 里的一个版本戳解决（`internal/app/authorization.go`）：

- `cache:perm:epoch`：每次调用 `ReloadAuthorization`（授权变更、套餐菜单调整、插件启停后的 AfterCommit 钩子）时，把当前纳秒时间戳写入该 Redis Key，同时更新本副本 `authzEpoch` 并重建 Enforcer。
- 每个副本的后台协程每 **5 秒**（`DefaultWatchInterval`）检查一次 Redis 里的 epoch：如果发现比自己记录的 epoch 新（且不是自己刚写入的），就静默执行 `reloadPolicies` 重建内存 Enforcer，并更新本地记录的 epoch（不再回写 Redis，避免副本间互相触发乒乓重载）。
- 此外用户角色列表查询本身也有缓存，变更时会清理相关缓存 Key，保证权限收敛在一个 Watch 周期内完成。

## 5. 数据权限（DataScope）

功能权限（能不能点按钮）由 Casbin 决定，**数据权限（能看到哪些行）**由 `sys_role.data_scope` 决定。编码定义在 `internal/store/rbac.go`：

| 数值 | 常量 | 含义 |
| --- | --- | --- |
| `0` | `DataScopeAll` | 全部数据 |
| `1` | `DataScopeSelf` | 仅本人数据 |
| `2` | `DataScopeDept` | 本部门数据 + 本人数据 |
| `3` | `DataScopeDeptAndChildren` | 本部门及全部下级部门数据 + 本人数据 |
| `4` | `DataScopeCustom` | 自定义指定部门的数据（读取 `sys_role_department`） |

### 多角色并集算法（`ResolveUserDataScope`）

- 用户是超级管理员 → 直接 `{All: true}` 短路。
- 遍历用户所有**已启用**角色的 `data_scope`：
  - 遇到 `ALL(0)` 立即返回全部权限；
  - `SELF(1)`：把 `scope.SelfUserID` 设为自己；
  - `DEPT(2)`：既设 `SelfUserID` 为自己，也把所属部门 ID 加入允许集合（源码注释特意解释：**本部门必须包含持有者本人**，否则当成员还没填部门或部门被停用时会连自己的详情页都看不到）；
  - `DEPT_AND_CHILDREN(3)`：通过 `ListDepartmentAndChildrenIDs` 递归查出本部门所有子部门加入集合，同时包含本人；
  - `CUSTOM(4)`：从 `sys_role_department` 查出该角色配置的部门 ID 加入集合。
- 如果用户**什么角色都没有**：兜底退回 `SELF`（只能看自己），绝不会变成默认全量。
- 判断目标用户是否可见（`DataScopeAllowsUser`）：`scope.All` 或 `targetUserID == scope.SelfUserID` 通过；否则查目标用户的部门是否在 `DepartmentIDs` 集合内。

:::note 数据权限在哪里生效？
数据权限是由仓储层在执行成员/用户相关查询时显式应用 `DataScope` 过滤条件（结合 SQL 查询）来实现的；它不是 PostgreSQL RLS 策略的一部分。RLS 负责**租户与租户之间**的隔离，DataScope 负责**同一租户内部**不同部门/人员之间的可见范围。
:::

## 6. 授权边界与安全护栏

源码中内置了几条防止管理员误操作把自己锁死的保护（有对应的 `*_guard_test.go`）：

1. **套餐菜单边界**：非超级管理员的角色授权树受当前租户套餐绑定的菜单范围（`sys_plan_menu` / `plan_menu_bound`）约束，不能授出套餐外的页面权限；平台管理子树（`platform`）永远不会进入租户套餐。
2. **角色可分配范围**：非超管分配角色时，只能分配自己有权授予的角色（防止低权限用户通过成员管理把超管角色塞给自己），见 `role_assignable_test.go` 与 `grant_authority_test.go`。
3. **最后一个管理员保护**：禁用或删除最后一个具备管理权限的成员/账号会被拒绝（`guard_last_admin_test.go`）。
4. **内置角色保护**：`is_system = true` 的系统内置角色（如种子中的 `super_admin`）不允许删除，核心属性受保护（返回 `CodeProtected` / `40904`）。
5. **权限树回显不越界**：获取角色授权 `GET /api/system/roles/:id/grants` 和保存授权都会校验当前操作者的可授权范围。
