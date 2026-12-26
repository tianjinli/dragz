# 菜单管理

菜单管理维护整个系统的导航树与权限按钮资源表（`sys_menu`）。`sys_menu` 是一张同时容纳**目录、页面、按钮**三张面孔的表（通过 `type` 区分），权限按钮的 `code` 就是后端鉴权使用的权限码。

- **菜单**：平台管理 → 菜单管理（code：`system_menu`，`route_path = /platform/menus`，组件 `/system/menu/index`）
- **可见范围**：菜单的新增、修改、启停、显隐、删除全部带 `Platform: true`，属于平台超管能力；租户管理员只能在角色授权弹窗里**读取**套餐允许范围内的菜单树。

## 1. 三种节点类型

| `type` | 含义 | 关键字段 | 是否参与接口鉴权 |
| --- | --- | --- | --- |
| `directory` | 目录（侧边栏分组） | `name`、`route_path`（如 `/settings`）、`redirect`、`icon`、`sort` | 否 |
| `page` | 页面菜单 | `name`、`route_path`、`component`（`pageMap` 的 key）、`redirect`、`icon` | 不直接鉴权，但是按钮权限的挂载父节点 |
| `button` | 按钮/权限点 | `code`（即权限码）、`name`、`method`、`path` | **是**，Casbin 的 `obj` 就是这一行的 `code` |

:::info 路由接口上的 `method` / `path` 字段是信息性的
对于同步生成的按钮行，`sys_menu.method` 与 `sys_menu.path` 记录了它对应的 HTTP 方法和后端路由路径（用于列表展示和审计标签），但**权限校验只看权限码字符串本身**。同一权限码配置在多条路由上时，前端路由守卫和 Casbin 认的都是 `code`。
:::

## 2. `enabled` 与 `visible` 的区别

这是新手最容易混淆的一对开关：

- **`enabled = false`（停用）**：该菜单资源失效。对于目录/页面，不会出现在下发的可访问菜单树（`GET /api/auth/menus`）中；对于插件菜单，停用插件时会联动处理。停用按钮会影响授权树勾选。
- **`visible = false`（隐藏）**：功能本身正常可用，只是**不显示在左侧菜单栏**里。路由地址仍可直接访问（只要角色拥有对应权限），同时按钮权限照常挂在该页面节点下。

典型应用是引导 SQL 自动创建的 7 个配置页子菜单（`system_config_website`、`system_config_mail` 等），它们的 `visible` 全部为 `FALSE`，作用是分别承接 7 个配置 Tab 各自的按钮权限码，而不污染侧边栏。

## 3. 路由表托管与手工菜单（`managed` 字段）

| 来源 | `managed` | `plugin_id` | 谁能改 |
| --- | --- | --- | --- |
| 代码路由同步生成的按钮 | `TRUE` | 所属插件 ID（核心为 `system`） | 启动同步拥有 `code`、`method`、`path`、父节点；管理员可改名称、排序、状态 |
| 管理员在菜单管理手工新建 | `FALSE` | 空字符串 | 完全由管理员维护，启动同步**绝不会**因为它不在路由表里就把它软删除 |
| 插件 `Meta.Menus` 声明的菜单 | 插件所有 | 插件 ID | 首次插入用声明的 `name`/`sort`；之后管理员改名/调序不会被覆盖，但归属和路由结构由插件同步管理 |

**手工新建菜单的编码规则**：`validateMenu` 会校验编码与作用域；若未显式指定 code，可由 `store.MenuCodeFromRoutePath(routePath, name)` 根据路由路径推导。页面类型必须提供合法的 `route_path`（`rbac.go` 中 `errors.menu_code_scope_missing` 等错误码会在校验失败时返回）。

## 4. 接口清单

| 操作 | 方法 | 路径 | 权限要求 | 说明 |
| --- | --- | --- | --- | --- |
| 菜单资源列表/树 | GET | `/api/system/menus` | `AnyOf: system:menu:query` 或 `system:role:query` | 超管拿到全量；普通角色管理调用者拿到受套餐边界约束的子树 |
| 新增菜单 | POST | `/api/system/menus` | `Platform` + `system:menu:manage` | 新建后 `managed = FALSE` |
| 修改菜单 | PUT | `/api/system/menus/:id` | `Platform` + `system:menu:update` | |
| 启停菜单 | PUT | `/api/system/menus/:id/enabled` | `Platform` + `system:menu:status` | 请求体 `{ "enabled": true/false }` |
| 显隐菜单 | PUT | `/api/system/menus/:id/visible` | `Platform` + `system:menu:visible` | 请求体 `{ "visible": true/false }` |
| 删除菜单 | DELETE | `/api/system/menus/:id` | `Platform` + `system:menu:delete` | 软删除（`deleted_at`）；有子节点时受层级约束 |

:::warning 不要手工新建与已有权限码同名的按钮
`sys_menu.code` 在存活行上有唯一约束（`uk_menu_code`）。如果手工创建了一个与路由权限码相同的按钮，启动同步 `Revive` 不到 `managed=TRUE` 的行再执行 `Insert` 时会触发冲突并返回 `ErrMenuCodeTaken`，导致启动失败。手工按钮请使用独立编码，并通过 `AnyOf` 或角色授权正确使用。
:::

## 5. 前端如何消费菜单

1. 登录后前端请求 `GET /api/auth/menus` 拿到当前用户可见（`enabled` 且经角色与套餐过滤）的树形菜单。
2. 通过 `pageMap[menu.component]` 精确匹配组件（`component` 字段以 `/` 开头，如 `/system/user/index`，必须与 `frontend/admin/src/router/page-map.tsx` 中的 key 完全一致）。
3. 匹配不到组件时渲染 `UnknownComponentPage` 兜底页，而不是白屏。
4. 侧边栏渲染时过滤掉 `visible = false` 的节点。

详细机制见 [路由与菜单驱动](/frontend/routing-menu)。
