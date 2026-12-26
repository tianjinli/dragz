# 路由与菜单驱动

前端采用「**静态认证/错误页路由 + 后端动态菜单树 + 组件映射表（`pageMap`）**」的路由模型。浏览器访问的 URL 由 `sys_menu.route_path` 决定，页面渲染哪个 React 组件由 `sys_menu.component` 在 `pageMap` 中精确查表决定——数据库不存模块文件路径代码，只存受信任的映射 key。

## 1. 静态路由（`App.tsx`）

`src/App.tsx` 里写死的路由分两类：

### 公开或半公开固定路由

| 路径 | 页面/用途 |
| --- | --- |
| `/auth/login` | 登录页（`LoginFormPanel` 密码表单 + 社交登录图标 + 图形验证码） |
| `/auth/register` | 自助注册页（后端 `registerHandler` 当前硬关闭，见 [成员与邀请](/features/member-invite)） |
| `/auth/invite/:token` | 邀请落地页（公开预览，支持登录接受或免登录注册接受） |
| `/auth/no-workspace` | 登录后没有任何可用租户成员关系时的引导提示页 |
| `/auth/oauth-callback` | 社交登录结果页（`OAuthExchangeCard`，处理交换码/绑定引导） |
| `/403`、`/404`、`/500` | 权限拒绝、页面不存在、服务器错误页 |
| `/offline`、`/coming-soon` | 离线页、占位页 |
| `/__preferences-preview`、`/__resizable-table`、`/__vxe/base`、`/__vxe/group-header` | **仅 `import.meta.env.DEV` 下注册**的组件调试预览路由，生产构建不包含 |

### 受保护通配路由

其余路径都进入受保护的 `/*` 分支，由 `AdminLayout` 承载，内部通过 `CachedViews.tsx` 根据当前路径决定渲染哪个页面。此外 `App.tsx` 全局挂载 `ForcePasswordChangeModal`（改密拦截）和 `LoginExpiredModal`（登录失效处理）。

## 2. 菜单数据来源与类型

登录/刷新会话后，前端请求 **`GET /api/auth/menus`** 获取 `MenuRoute[]`（树形结构），存入 `useAccessStore` 的 `menus` 字段（**不持久化到 localStorage**，只存在内存中）。

`sys_menu` 到前端 `MenuRoute` 的关键对应关系：

| 后端字段 | 前端用途 |
| --- | --- |
| `name` / `code` | 菜单标题来源（预设标签 key 或原始中文名）与业务标识 |
| `type` | `directory`（分组目录，渲染子菜单，自身不对应页面组件）或 `page`（叶子页面，挂载按钮权限）。`button` 类型不出现在 `/auth/menus` 的导航树中 |
| `routePath`（`sys_menu.route_path`） | 浏览器路由路径，如 `/settings/departments`；允许带 query 如 `/platform/config?tab=mail` |
| `component` | **`pageMap` 的精确 key**，例如 `/system/user/index` |
| `redirect` | 目录默认重定向子路径（如 `/operations` → `/operations/online-users`） |
| `icon` | 图标标识（如 `lucide:users`），由侧边栏图标渲染器映射到 Lucide 图标组件 |
| `visible` | `false` 时不在侧边栏渲染，但菜单树查找和按钮授权仍有效 |
| `enabled` | 停用后不下发或不可见 |

:::note 菜单标题与语言切换
菜单中文名称默认存于数据库（`name`）；前端对内置菜单/权限按钮有 `perm.*` / 菜单 i18n 词条映射，`router/menu-utils.tsx` 中的 `menuTitlesByPath` 和 `resolveRouteTabTitle` 负责在切换语言时把已打开的多标签页标题重新翻译成当前语言。不在可访问菜单树中的路径，`fallbackRouteTitle` 返回 `t('pages.fallback.forbiddenTitle')`（避免已失效标签页标题退化成无意义的通用字符串）。
:::

## 3. `pageMap` 组件映射机制

文件：`src/router/page-map.tsx`。

### 3.1 结构示例

```tsx
const named = <T extends object, K extends keyof T>(
  loader: () => Promise<T>,
  name: K,
): LazyPage =>
  lazy(async () => {
    const module = await loader();
    const Component = module[name] as unknown as ComponentType | undefined;
    if (!Component) {
      throw new Error(`page-map: missing named export "${String(name)}" in lazy-loaded page module`);
    }
    return { default: Component };
  });

export const pageMap: Record<string, LazyPage> = {
  '/system/user/index': named(() => import('@/pages/system/users'), 'UserPage'),
  '/system/notice/index': named(() => import('@/pages/system/notice'), 'NoticePage'),
  '/member/list': named(() => import('@/pages/member/list'), 'MemberListPage'),
  '/member/accounts': named(() => import('@/pages/member/accounts'), 'MemberAccountsPage'),
  '/profile/index': named(() => import('@/pages/profile/ProfilePage'), 'ProfilePage'),
  // ...
};
```

要点：

1. **必须使用具名导出（named export）**：`named()` 包装器在加载模块后按字符串 `name` 取导出值，若组件文件只写了 `export default ...` 而没写对应的 `export function XxxPage`，运行时会抛 `page-map: missing named export "..."`。页面文件需写成 `export function UserPage() { ... }` 形式。
2. **懒加载**：所有页面都是 `React.lazy` 动态 import，构建时 Vite 自动按页面拆包，并在 `CachedViews` 中用 `<Suspense>` 包裹配合过渡动画展示 loading。
3. **精确字符串匹配**：`menu.component` 必须与 key **完全一致**（大小写敏感、前导 `/` 必须带、无多余空格）。
4. **金样测试兜底**：`src/router/page-map.test.tsx` 和 Go 端 `plugins/all/pages_test.go` 的 `TestPluginMenuComponentsMapped` 会检查插件声明的 `Component` 在 `pageMap` 中有映射；开发环境还能用测试或工具脚本确认所有后端菜单的 `component` 均有对应项。找不到映射时前端渲染 `UnknownComponentPage` 明确报错提示，不白屏。

### 3.2 添加一个新页面的完整步骤

1. 新建 `src/pages/crm/CustomerPage.tsx`，使用**具名导出** `export function CustomerPage() { ... }`。
2. 在 `pageMap` 中加一行：
   ```tsx
   '/crm/customer/index': named(() => import('@/pages/crm/CustomerPage'), 'CustomerPage'),
   ```
3. 在 `sys_menu` 中新建（或修改）一个 `type = 'page'` 菜单，`route_path` 填 `/crm/customer`，`component` 填 `/crm/customer/index`（去掉首尾空格的纯路径字符串）。
4. 确保该菜单在当前租户的套餐（`sys_plan_menu`）内，且分配给当前角色的菜单权限中包含它（超管自动拥有全部非受限菜单）。

## 4. 固定应用路由（Fixed App Routes）

有些高频入口不希望强依赖 `sys_menu` 中必须有一条可见菜单行（管理员可以隐藏或删掉侧边栏菜单），前端通过 `isFixedAppRoute` 和 `componentFor`（`src/layout/CachedViews.tsx`）提供了 **4 个绕开菜单树的固定路由**：

```ts
// menu-utils.tsx
export function isFixedAppRoute(pathname: string): boolean {
  return pathname === '/analytics'
    || pathname === '/profile'
    || pathname === '/messages/mine'
    || pathname === '/operations/job-logs';
}
```

| 路径 | `CachedViews` 固定映射到 | 访问权限逻辑（`isDeniedFixedRoute`） |
| --- | --- | --- |
| `/analytics` | `pageMap['/dashboard/analytics/index']`（工作台） | 所有登录用户可访问——代码注释明确写明「工作台是每个登录账号的默认首页，即使角色授权树里没有工作台菜单行也可进」 |
| `/profile` | `pageMap['/profile/index']`（个人中心） | 登录即可 |
| `/messages/mine` | `pageMap['/system/message/index']`（我的消息） | 登录即可（即使我的消息不在侧边栏，从顶部铃铛点进去仍然能打开） |
| `/operations/job-logs` | `pageMap['/system/job/log/index']`（任务执行日志） | **需通过 `isDeniedFixedRoute` 权限检查**：必须持有 `system:job-log:query` 或旧码 `system:job:logs` / `system:job:manage` 之一，否则渲染 `<ForbiddenPage>` |

**为什么固定路由要特殊注意权限**：前 3 个页面调用的都是「登录即可」的后端接口，所以放开固定路由没有风险；而 `/operations/job-logs` 调的是 `Platform: true` 且要求 `system:job-log:query` 的后端接口，因此 `CachedViews` 在前端也补了一道权限码判断，避免非超管访问时刷出一堆 403 错误提示。引导 SQL 会删除旧的 `personal`、`profile`、`change_password`、`system_my_message` 菜单行，但个人中心和我的消息依然能靠这里的固定映射正常打开。

## 5. 多标签页缓存与组件卸载

`CachedViews.tsx` 使用 `keepalive-for-react` 的 `<KeepAlive>`：

- 标签页切换时默认缓存页面组件状态（表单填写到一半切走再切回来还在），受偏好设置 `tabbar.keepAlive`（默认 `true`）控制。
- 标签页缓存的 key 由 `tab.path` 与 `refreshKey` 组成：切换标签或手动「刷新当前页」时不会串数据；组件内部通过 `findMenu(menus, pathname)` 读取当前菜单元信息（面包屑、标题、图标）。
- 当角色权限被收回、菜单从 `menus` 消失且不是固定路由时，`componentFor` 返回 `undefined` 或权限拦截命中，渲染 `ForbiddenPage`；路径完全不存在时渲染 `NotFoundPage`。
- 语言切换时 `dropPendingGetDedupes()` 被调用（防止复用旧语言的在途 GET 请求），同时组件因 `useTranslation()` 触发重渲染。

## 6. 关于 `/plugin` 路径与历史 README 的纠正

如果你之前看过旧版 README 或第三方笔记，注意以下过时说法在本项目中**不适用**：

- 旧文档常写「菜单接口是 `/auth/routes`」——实际是 **`GET /api/auth/menus`**；权限码是 **`GET /api/auth/codes`**。
- 旧文档常写「菜单 `component` 存 `views/xxx` 相对路径」——本项目存的是**以 `/` 开头的映射 key**，对应 `pageMap` 的对象属性名，不带 `views/` 前缀也不带 `.tsx` 后缀。例如插件管理页的准确映射是 `'/system/plugin/index': named(() => import('@/pages/system/plugins'), 'PluginPage')`，菜单管理的映射是 `'/system/menu/index': named(() => import('@/pages/system/menus'), 'MenuPage')`。完整 30 个映射 key 可直接查看 `src/router/page-map.tsx`。
