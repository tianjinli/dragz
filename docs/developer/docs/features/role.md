# 角色管理

角色管理负责租户内的权限分配：为角色勾选菜单与按钮、设置数据权限范围（DataScope）。角色与权限数据存储在租户维度下（`sys_role` 带 `tenant_id` 并启用 RLS）。

- **菜单**：租户中心 → 角色管理（code：`system_role`，`route_path = /settings/roles`，组件 `/system/role/index`）
- **后端源码**：`backend/internal/httpapi/rbac.go`、`internal/store/rbac.go`、`internal/menuperm`

## 1. 核心规则

### 1.1 角色编码与内置保护

| 字段 | 说明 |
| --- | --- |
| `name` | 角色显示名称，如「运营专员」 |
| `code` | 角色编码，同一租户内唯一（唯一索引 `uk_role_code (tenant_id, code)`） |
| `data_scope` | 数据权限范围，取值 `0`–`4`，见下文 |
| `enabled` | 停用后用户不再通过该角色获得权限（鉴权与授权树均过滤停用角色） |
| `is_system` / 内置标记 | 内置角色（如 `super_admin`）受保护：删除、停用或越权修改编码会被拒绝（返回业务码 `40904 Protected`） |
| `sort` / `remark` | 排序与备注 |

### 1.2 授权边界：角色不能授出自己都没有的权限

系统强制两条防越权规则：

1. **套餐菜单边界（`sys_plan_menu`）**：角色授权树只能从当前租户订阅套餐所包含的菜单集合中挑选。即使管理员手动构造 `menuIds` 提交，`sys_plan_menu` 外的菜单也会被过滤或拒绝。`platform`（平台管理）子树被引导 SQL 明确排除在套餐之外。
2. **授权者可授范围（authority guard）**：非超管用户给用户分配角色或保存角色授权时，后端校验其自身拥有的权限/角色范围，防止通过修改角色或把自己加入高权限角色实现提权。
3. **最后管理员保护（last-admin protection）**：如果一次操作会移除或停用某角色，导致目标成员失去最后一个有效管理角色，后端会拒绝该操作，防止租户把自己锁死在门外。

### 1.3 授权保存与即时生效

保存角色授权（`PUT /api/system/roles/:id/grants`）在一个事务中重写 `sys_role_menu` 与数据权限范围，提交后：

- 触发权限缓存清理（Redis `cache:perm:user:*` 等缓存键失效）；
- 递增 Redis `cache:perm:epoch`，其它 API 副本在最多 **5 秒**的 Watch 周期内检测到 epoch 变化并重建 Casbin 内存策略，无需重启服务。

## 2. 五种数据权限（DataScope）

| 值 | 常量含义 | 包含的数据范围 |
| --- | --- | --- |
| `0` | ALL（全部数据权限） | 当前租户下全部数据（不再按部门/创建人收窄） |
| `1` | SELF（仅本人数据） | 仅当前用户本人创建或归属本人的数据；**无任何有效角色时的兜底也是 SELF** |
| `2` | DEPT（本部门数据） | 包含**本人 + 所在部门**的数据 |
| `3` | DEPT_AND_CHILDREN（本部门及以下） | 包含**本人 + 本部门 + 递归下级部门**的数据（注意同样包含本人） |
| `4` | CUSTOM（自定义部门） | 包含本人 + 在角色-部门关系表 `sys_role_department` 中勾选的部门集合 |

**多角色并集规则**：用户拥有多个角色时，其数据权限是各角色范围的**并集**（不是交集）。例如角色 A 是 SELF、角色 B 是 CUSTOM（勾选财务部），合并后可看本人数据及财务部数据。

## 3. 权限码与按钮同步机制

权限码（如 `system:user:create`）就是 `sys_menu` 表中 `type = 'button'` 行的 `code`。按钮**不是由 SQL 种子写入的**，而是每次 `admin-api` 启动时由 `SyncPermissionMenus` 根据编译期路由表自动同步：

- **来源唯一**：路由声明中的 `Permission`（单码）和 `AnyOf`（任一码数组）都会被收集为按钮。
- **归属页面（`parent_id`）**：优先取路由的 `MenuCode`；未指定时按权限码段推导——去掉最后一段动作码、把连字符换成下划线后逐级找最长匹配的菜单 `code`。例如 `system:login-log:query` 推导出 `system_login_log`，`system:dict:item:create` 依次尝试 `system_dict_item`（不存在）再落到 `system_dict`。
- **确定性**：一个权限码被多条路由引用（例如共享下拉选项接口）时，只生成**一个**按钮，`method`/`path` 取**第一条声明**的路由。因此共享选项接口总是追加在 `routes.go` 末尾。
- **按钮名称**：`MenuName` 非空时优先使用；否则按内置动作词表（`create`→新增、`update`→修改、`query`→查询、`status`→状态等）自动生成。
- **继承授权（`GrantFrom`）**：如果某个细粒度权限码是从旧的共享权限码拆分出来的（`splitGrantSources` 表声明），首次插入按钮行时会自动复制源按钮的 `sys_role_menu` 和 `sys_plan_menu` 授权，避免老角色突然失去权限。后续人工收回权限不会在重启后被恢复。
- **删除与复活**：路由表不再声明的 `managed = TRUE` 按钮会被**软删除**（保留 `sys_role_menu` 行不动），路由恢复后软删除行被复活并保留原授权；管理员手工创建的 `managed = FALSE` 按钮不会被自动清理。

按钮名称、排序、启停允许管理员在菜单管理中修改；`code`、`method`、`path`、`parent_id` 归启动同步所有。

## 4. 接口清单

| 操作 | 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- | --- |
| 角色列表 | GET | `/api/system/roles` | `system:role:query` | 支持分页/筛选 |
| 新增角色 | POST | `/api/system/roles` | `system:role:create` | |
| 修改角色 | PUT | `/api/system/roles/:id` | `system:role:update` | 含名称、数据权限等 |
| 启停角色 | PUT | `/api/system/roles/:id/enabled` | `system:role:status` | |
| 删除角色 | DELETE | `/api/system/roles/:id` | `system:role:delete` | 受内置角色保护与成员关联校验约束 |
| 查看角色授权 | GET | `/api/system/roles/:id/grants` | `system:role:grants` | 返回 `menuIds`、`dataScope` 等 |
| 保存角色授权 | PUT | `/api/system/roles/:id/grants` | `system:role:grant` | 保存菜单/按钮与数据范围，事务提交后刷新权限缓存 |
| 角色下拉选项 | GET | `/api/system/options/roles` | `AnyOf` 多码共享 | 供成员管理等页面下拉选择角色（见下表说明） |

共享下拉接口说明：`/api/system/options/departments`、`positions`、`roles` 以及 `/api/tenant/options/members` 使用 `AnyOf` 允许多个相关页面的按钮权限访问，这样「成员管理」的用户即使没有「角色管理」页面的查询权限，也能在分配角色弹窗里拿到角色下拉列表。

## 5. 相关阅读

- 权限模型、Casbin 四元组与缓存收敛细节：[RBAC 与数据权限](/architecture/rbac-datascope)
- 前端按钮显隐与 `hasAccessByCodes`：[前端权限与国际化](/frontend/permission-i18n)
