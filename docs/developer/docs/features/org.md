# 部门与岗位

部门（`sys_department`）和岗位（`sys_position`）是租户内部的组织结构基础数据。部门树除了用于行政组织展示，还直接服务于**角色数据权限**（DataScope `2`/`3`/`4`）和成员归属。

- **菜单**：部门管理位于「租户中心」（`/settings/departments`），岗位管理位于「租户中心」（`/settings/positions`）
- **多租户隔离**：两张表都带 `tenant_id` 并启用 PostgreSQL RLS 强制隔离，请求在 `Tenant` 事务内读写时自动限定当前租户

## 1. 部门管理

### 1.1 数据结构与约束

| 字段 | 说明 |
| --- | --- |
| `parent_id` | 父部门 ID，顶级为 `0` |
| `name` | 部门名称 |
| `code` | 部门编码（租户内） |
| `leader_user_id` / 负责人 | 负责人（取自本租户成员候选列表） |
| `sort` | 同级排序 |
| `enabled` | 启用状态，停用后不参与正常业务下拉选择 |
| `tenant_id` | 所属租户，由 `app_fill_tenant_id()` 触发器兜底填充，禁止跨租户设置父级 |

关键约束：

- **父级同租户校验**：修改部门或移动节点时，后端会校验 `parent_id` 指向的部门属于当前租户（数据库上还有 `uk_department_tenant_id (tenant_id, id)` 复合唯一索引支撑引用完整性）。防止通过构造 `parent_id` 挂到别的租户节点下。
- **防循环挂接**：不能把部门移动到自己或自己的子孙节点下面。
- **删除保护**：存在子部门或仍有关联引用时，删除操作受约束；删除为软删除。

### 1.2 接口清单

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 部门列表（树） | GET | `/api/system/departments` | `system:department:query` |
| 新增部门 | POST | `/api/system/departments` | `system:department:create` |
| 修改部门 | PUT | `/api/system/departments/:id` | `system:department:update` |
| 启停部门 | PUT | `/api/system/departments/:id/enabled` | `system:department:status` |
| 删除部门 | DELETE | `/api/system/departments/:id` | `system:department:delete` |

跨页面下拉选项：`GET /api/system/options/departments` 支持 `AnyOf` 多码访问（`system:department:query`、`system:role:query`、`system:role:update`、`system:role:grant`、`system:role:grants`、`system:member:query`、`system:member:invite`、`system:member:update` 任一即可）。角色授权弹窗选择数据权限部门、成员管理选部门时调用它而不会误触「按钮未声明」问题。

## 2. 岗位管理

岗位是轻量级的职位标签，与部门解耦（一个成员可以在 A 部门担任「前端工程师」岗位）。

| 字段 | 说明 |
| --- | --- |
| `name` | 岗位名称，如「产品经理」 |
| `code` | 岗位编码 |
| `sort` | 排序值 |
| `enabled` | 启用状态 |
| `remark` | 备注 |

岗位与用户之间通过多对多关联表 **`sys_user_position`** 连接（一个成员可以有多个岗位）。修改成员时提交的岗位 ID 集合会被同步到该表。

| 操作 | 方法 | 路径 | 权限码 |
| --- | --- | --- | --- |
| 岗位列表 | GET | `/api/system/positions` | `system:position:query` |
| 新增岗位 | POST | `/api/system/positions` | `system:position:create` |
| 修改岗位 | PUT | `/api/system/positions/:id` | `system:position:update` |
| 启停岗位 | PUT | `/api/system/positions/:id/enabled` | `system:position:status` |
| 删除岗位 | DELETE | `/api/system/positions/:id` | `system:position:delete` |

跨页面下拉选项：`GET /api/system/options/positions` 允许 `system:position:query`、`system:member:query`、`system:member:invite`、`system:member:update` 任一权限访问。

## 3. 在其它模块中的联动

- **角色管理**：`data_scope = 4`（自定义部门）时勾选的部门写入 `sys_role_department`；`data_scope = 2`/`3` 运行时按用户所属部门动态计算部门子树。
- **成员管理**：调整成员所属部门和岗位在「租户用户」编辑弹窗完成，接口见 [成员与邀请](/features/member-invite)。
- **公告受众**：`notice` 插件按部门选择公告接收人时，内部复用部门树数据；公告页面无需额外向公告管理员开放用户管理接口（见 `notice` 专用的 `/api/system/notice-targets`）。
