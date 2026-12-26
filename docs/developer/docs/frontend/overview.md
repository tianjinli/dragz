# 前端工程概览

管理后台前端位于 `frontend/admin`，包名为 `dragz-admin-react`，是一个**React 19 + TypeScript 6 + Ant Design 6 + Vite 8** 的单页应用（SPA），强调多租户工作区切换、后端菜单驱动路由、跨标签页会话同步和插件化壳层扩展。

## 1. 技术栈与版本

| 类别 | 依赖 | 版本（`package.json`） |
| --- | --- | --- |
| 视图框架 | `react` / `react-dom` | `^19.2.0` |
| 语言与构建 | `typescript` / `vite` / `@vitejs/plugin-react` | TS `~6.0.2` / Vite `^8.2.0` / plugin-react `^6.0.0` |
| 组件库 | `antd`、`@ant-design/icons` | `^6.6.1` / `^6.3.2` |
| 路由 | `react-router-dom` | `^7.18.5` |
| 状态管理 | `zustand`（含 `persist` 中间件） | `^5.0.8` |
| 请求层 | `axios` | `^1.20.0` |
| 国际化 | `i18next` / `react-i18next` | `^26.7.2` / `^17.1.13` |
| 富文本 | `@tiptap/react`、`@tiptap/starter-kit`、`@tiptap/extensions` / `dompurify` | `^3.35.x` / `^3.5.0` |
| 表格 | 原生 AntD Table + 自研封装、`@tanstack/react-table`（`^8.21.3`）、以及 `src/components/vxe-table` 目录与 `keepalive-for-react`（`5.0.11`） | 见 `src/components/vxe-table` |
| 图标 | `lucide-react`（配合 `IconPicker` 选择 `lucide:*` 图标名） | `^0.544.0` |
| 测试 | `vitest`（`^4` 系列）、`@testing-library/react`、`@testing-library/jest-dom`、`jsdom` | 见 `package.json` |
| 代码检查 | **`oxlint`**（`^1.75.0`，**没有使用 ESLint，也没有 Prettier**） | 见 `package.json` |

## 2. npm 脚本

```bash
cd frontend/admin
pnpm install

pnpm dev             # 启动 Vite 开发服务器（默认 0.0.0.0:5279）
pnpm typecheck       # tsc -b --pretty false（提交钩子与 CI 强制）
pnpm lint            # oxlint src（轻量快速静态检查）
pnpm check:i18n      # node scripts/check-i18n.mjs（校验中英文语言包 key 对齐）
pnpm test            # vitest run
pnpm build           # tsc -b && vite build
pnpm build:prod      # tsc -b && vite build --mode production
```

注意：`build` 脚本自带 `tsc -b`，如果类型检查不过，Vite 构建根本不会开始。

## 3. 目录结构（`src/`）

| 目录/文件 | 职责 |
| --- | --- |
| `main.tsx` / `App.tsx` | 应用入口、AntD ConfigProvider 主题/国际化配置、React Router 静态路由注册（登录/注册/邀请/回调/403/404/500 等）+ 受保护的 `/*` 管理壳路由，全局挂载 `ForcePasswordChangeModal` 和 `LoginExpiredModal` |
| `api/` | 按领域划分的 API 封装：`request.ts`（Axios 实例与拦截器）、`auth.ts`（认证/个人资料/OAuth）、`system.ts`（核心系统资源 CRUD）、`lifecycle.ts`（邀请、注册、换绑等生命周期流程）、`platform.ts`（租户/套餐/插件/定时任务等平台接口）、`member.ts`（会员中心） |
| `router/` | 动态路由辅助 `menu-utils.tsx`（菜单树扁平化、路径匹配、固定路由识别）与组件映射表 `page-map.tsx` |
| `layout/` | 管理后台外壳 `AdminLayout.tsx`、顶栏挂件 `HeaderWidgets.tsx`、多标签页 KeepAlive 渲染器 `CachedViews.tsx` |
| `pages/` | 页面实现，按业务域分目录：`auth/`、`dashboard/`、`system/`、`member/`、`profile/`、`fallback/`、`platform/` 等；插件前端页面与专属组件放在 `src/pages/<plugin>/...` |
| `components/` | 通用业务组件库：`ResourceCrudPage.tsx`、`DataTablePage.tsx`、`FormDrawer.tsx`、`ResizableTable.tsx`、`RichTextEditor.tsx`、`FileUploadModal.tsx`、`AvatarCropModal.tsx` 等 |
| `stores/` | Zustand 状态仓库：`auth.ts`（认证流程编排）、`access.ts`（token、权限码、菜单、用户信息）、`access` 权限判定、`plugins.ts`（启用插件列表）、`preferences.ts`（界面偏好设置）、`locale.ts`、`tabs.ts`（多标签页）、`lock-screen.ts`、`system-config.ts`（公开系统配置缓存） |
| `hooks/` | 业务预检与数据 hooks：`useMailConfigured`、`useSmsConfigured`、`useMailGuard`、`useDictionary`、`useDetailRecord`、`useMixedMenu`、`useTagOverflow` |
| `plugins/` | 插件壳层扩展注册表 `registry.tsx`（`PluginUI` 接口与激活态过滤） |
| `locales/` | `zh.json`、`en.json` 两个前端词条文件（由 `src/i18n.ts` 静态打包引入） |
| `utils/` | 跨标签页认证同步 `auth-sync.ts`（BroadcastChannel）、插件启用态收敛 `plugin-sync.ts` 等 |
| `types/` | TypeScript 类型定义（含 `Preferences` 全量类型） |

## 4. 环境变量与开发代理（`vite.config.ts`）

- `VITE_GLOB_API_URL`：Axios `baseURL`（默认 `'/api'`）。开发时一般保持 `'/api'`，由 Vite dev server 代理。
- `VITE_API_TARGET`：可选，覆盖 `/api` 代理目标（默认 `http://127.0.0.1:5280`）。`vite.config.ts` 会自动探测 Windows 本机 `localhost` 与 WSL 发行版 IP，方便「前端在 Windows 跑、后端在 WSL2 跑」的混合开发模式；代理同时开启 WebSocket 转发（`ws: true`）。
- `VITE_APP_NAMESPACE`（默认 `dragz-admin`）、`VITE_APP_VERSION`（默认 `1.0.0`）、`import.meta.env.MODE` 共同组成前端本地存储键前缀（见下节）。
- `VITE_APP_TITLE`：偏好设置中应用名称 `app.name` 的默认值（默认 `'Dragz Admin'`）。

## 5. 本地存储隔离与持久化策略

`src/stores/storage.ts` 统一为 Zustand `persist` 提供带环境隔离的键名：

```text
<namespace>-<store>  =  ${VITE_APP_NAMESPACE || 'dragz-admin'}-${VITE_APP_VERSION || '1.0.0'}-${import.meta.env.MODE}-<store>
```

`clearAdminStorage()` 会清理所有以该前缀开头的 localStorage 键。这样同一浏览器同时跑开发（`MODE=development`）和生产预览/构建产物时，登录缓存与偏好设置互不污染。

哪些状态持久化到 localStorage、哪些只放内存？

| 状态 | 存储位置 | 原因 |
| --- | --- | --- |
| Access Token | **仅内存**（`access` store `partialize` 只持久化 `accessCodes`） | 防止同源 XSS 脚本直接从 localStorage 盗走 token；`version: 2` 迁移会丢弃旧版持久化过的 token 字段 |
| Refresh Token | **HttpOnly Cookie `ua_refresh_token`**（浏览器自动携带，`withCredentials: true`），JS 读不到 | 防 XSS 窃取刷新凭证 |
| 权限码 `accessCodes` | localStorage（`...-access`） | 页面刷新时先用缓存码渲染骨架，再由后台重新拉取 `/auth/codes` 刷新 |
| 菜单 `menus`、用户信息 `userInfo`、`tenantId` | **仅内存**（每次刷新页面重新请求 `/auth/menus` 和 `/auth/profile`） | 权限/菜单变更或租户切换后必须拿到服务端最新结果 |
| 偏好设置 `preferences` | localStorage（`...-preferences`，`version: 2`） | 主题、布局、标签栏、刷新开关等界面偏好 |
| 语言 `locale` | `locale` store | 与 `i18n` 实例同步，切换后设置 `<html lang>` |

## 6. 启动与鉴权引导流程

1. 浏览器进入 `/` → React Router 落到受保护的 `/*` 管理路由。
2. `access` store 里如果没有 `accessToken`（例如刚刷新页面），应用先调 `/api/auth/refresh` 恢复会话（`withCredentials` 自动带 HttpOnly Cookie）——在刷新前会先通过 BroadcastChannel 向已打开的旧标签页请求共享内存 token（超时 200ms 再自己刷新），避免多标签同时触发严格轮换导致家族互踢。
3. 拿到 token 后并行拉取个人资料 `/api/auth/profile`、权限码 `/api/auth/codes`、菜单 `/api/auth/menus`、已启用插件 `/api/auth/plugins`。
4. 若 `userInfo.mustChangePassword` 为 true（或后端返回 `40302`），`ForcePasswordChangeModal` 强制弹出且不可关闭，直到改密成功。
5. 菜单与权限码就绪后渲染侧边栏和 `CachedViews` 标签页内容；若当前 URL 不在菜单树且不是 4 个固定应用路由之一，渲染 403 或 404 兜底页。

## 7. 二次开发指南索引

- 路由/菜单/`pageMap` 匹配细节：[路由与菜单驱动](/frontend/routing-menu)
- Axios 拦截器、无感刷新、跨标签页同步与 404 插件收敛：[请求层与会话同步](/frontend/request-auth)
- 用 `ResourceCrudPage` 快速搭建列表+抽屉表单页：[通用组件与 CRUD 脚手架](/frontend/components)
- 按钮权限、多语言 key 规范（`nsSeparator: false` 等坑点）：[前端权限与国际化](/frontend/permission-i18n)
- 禁用态交互约定与偏好设置项：[禁用态规范与偏好设置](/frontend/disabled-preferences)
- 插件向顶栏铃铛、列表横幅、会话生命周期注入扩展：[插件前端扩展机制](/frontend/plugin-ui)
