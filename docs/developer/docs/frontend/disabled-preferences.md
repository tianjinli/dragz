# 禁用态规范与偏好设置

本篇讲两件事：一是前端如何在「前置条件不满足」时把按钮**提前禁用并解释原因**（而不是等用户点了再报错）；二是系统丰富的界面偏好设置（`preferences` store）如何存储与生效。

## 1. 禁用态（Disabled-first）设计规范

### 1.1 原则：前置条件不满足时，不允许触发无效请求

后端在基础设施层面做了防呆（如未配置默认邮件网关时返回 50300 `errors.mail_unconfigured`），但如果只靠用户点了按钮再弹报错，用户体验很差。因此 dragz 前端设计了配套的**可用性预检接口 + 自定义 Hook + Tooltip 解释原因**模式：

| 预检接口（登录即可，不要求管理权限） | 返回内容 | 影响的界面操作 |
| --- | --- | --- |
| `GET /api/system/mail-status` | 是否存在启用的默认 SMTP 账号 | 个人中心「发送邮箱验证码」、成员管理「邮件邀请」、邮件模板「测试发送」 |
| `GET /api/system/sms-status` | 是否存在启用的默认短信网关 | 个人中心「换绑手机号 / 发送短信验证码」 |
| `GET /api/system/upload-limit` | 默认存储配置的上传大小上限（MiB） | 上传弹窗提示最大文件大小并在前端直接拦截超限文件（省掉白跑大文件上传的流量） |
| `GET /api/auth/plugins` | 已启用插件 ID 列表 | 顶部通知铃铛等插件专属挂件：插件未启用或不在构建里时**直接不渲染**，而不是渲染出来点进去报 404 |

### 1.2 现成的可用性 Hooks

在 `src/hooks/` 下可以直接使用：

- **`useMailConfigured(enabled?: boolean, refreshKey?: number)`**（`useMailConfigured.ts`）：
  拉取邮件网关可用状态，返回是否已配置可用默认邮件。第二个参数 `refreshKey` 可用于依赖变化时重新拉取（例如刚在配置页保存了邮件配置切回来）。
- **`useSmsConfigured`**（`useSmsConfigured.ts`）：
  同理查询短信网关可用性。
- **`useMailGuard`**（`useMailGuard.tsx`）：
  封装邮件操作守卫——当邮件未配置好时提供统一的拦截/提示行为，供邀请、模板测试等按钮复用。
- 配套测试文件：`useMailConfigured.test.tsx`、`useSmsConfigured.test.tsx`、`useMailGuard.test.tsx` 为这类行为提供了单元测试范例。

### 1.3 禁用按钮的正确交互姿势

写「条件不满足时禁用」的按钮时遵循项目惯例：

1. **禁用但可解释**：按钮 `disabled={disabledCondition}`，外层包 AntD `Tooltip`（disabled 元素在部分浏览器下鼠标事件被吞，必要时外套一层 `<span>`）提示具体原因，例如：
   - `未配置默认邮件服务，请联系平台管理员在「配置管理 → 邮件配置」中启用默认账号`
   - `缺少 system:member:invite 权限`（无权限时按钮通常直接隐藏，业务不可用时才禁用并说明）
2. **区分「无权限」与「前置条件不满足」**：
   - **无权限**：按钮不渲染（`hasAccessByCodes` 返回 false 时不显示），或者固定路由场景下明确显示 403。
   - **前置条件不满足**（如没配 SMTP、内置行不可删、同步托管行不可改）：按钮**展示但禁用**，鼠标悬停给出原因。典型例子是 `ResourceCrudPage` 的 `deleteDisabled(record)` 与 `deleteDisabledReason(record)` Props——专门用来对「启动同步创建的菜单/角色」等行禁用删除并弹出原因 Tooltip。
3. **列表行不可勾选场景**：表格批量删除时，内置受保护行通过 `disabledRowCheckboxProps` / `isDisabledRow`（`src/utils/` 表格辅助函数）禁用行选择框并用 `listRowClassName` 给出置灰样式。

## 2. 偏好设置（`stores/preferences.ts`）

偏好设置对应用户界面右上角齿轮打开的偏好设置面板，控制布局、外观、标签栏、动画、多语言等行为。

### 2.1 存储与持久化

- Store 定义：`usePreferencesStore`（`create<PreferencesStore>()(persist(...))`）。
- localStorage 键名：`storageKey('preferences')`，即 `${namespace}-${version}-${MODE}-preferences`（默认前缀 `dragz-admin-1.0.0-development` 或 production）。
- 持久化版本 `version: 2`。
- 在组件中订阅值的标准方式：
  ```tsx
  const preferences = usePreferencesStore((state) => state.preferences);
  // 例如
  const enableRefresh = preferences.app.enableRefreshToken;
  ```

### 2.2 主要偏好项与默认值（`defaultPreferences`）

下面列出 `defaultPreferences` 的核心默认值（完整字段见 `src/types/index.ts` 的 `Preferences` 接口和 `src/stores/preferences.ts`）：

| 分组 | 字段 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `app` | `name` | `import.meta.env.VITE_APP_TITLE \|\| 'Dragz Admin'` | 系统标题 |
| `app` | `layout` | `'sidebar-nav'` | 整体布局模式（侧边栏导航） |
| `app` | `authPageLayout` | `'panel-center'` | 登录/认证页布局 |
| `app` | `defaultHomePath` | `'/analytics'` | 登录后默认首页 |
| `app` | `locale` | `'zh-CN'` | 默认语言（对应 `zh-CN` / `en-US` 两套资源） |
| `app` | `timezone` | `'Asia/Shanghai'` | 前端显示时区 |
| `app` | `loginExpiredMode` | `'page'` | 登录失效模式：`'page'`（清会话跳登录）或 `'modal'`（保留页面状态弹内联重登框，见 [请求层](/frontend/request-auth)） |
| `app` | `enableRefreshToken` | `true` | 是否允许 401 自动刷新重试 |
| `app` | `enablePreferences` | `true` | 是否允许打开偏好设置面板 |
| `app` | `enableCheckUpdates` | `true` | 检查前端新版本更新（`CheckUpdates` 组件） |
| `app` | `dynamicTitle` | `true` | 浏览器 `document.title` 跟随当前页面标题变化 |
| `app` | `contentCompact` / `contentCompactWidth` | `'wide'` / `1200` | 内容区宽度模式 |
| `app` | `watermark` / `watermarkContent` | `false` / `''` | 全局水印开关与内容 |
| `app` | `colorGrayMode` / `colorWeakMode` | `false` | 灰色模式 / 色弱模式辅助滤镜 |
| `app` | `compact` / `contentPadding` | `false` / `0` | 紧凑模式与内容内边距 |
| `breadcrumb` | `enable` 等 | `enable: true` | 面包屑显示开关、图标显示 |
| `copyright` | `companyName` 等 | `companyName: 'Dragz Admin'` | 底部版权信息（`system.companyName` 等后端配置也可覆盖展示） |
| `footer` | `enable` | `false` | 底部版权栏默认关闭 |
| `header` | `height` / `mode` | `50` / `'fixed'` | 顶栏高度与固定方式 |
| `navigation` | `accordion` / `split` | `true` / `true` | 菜单手风琴展开、分割导航模式 |
| `sidebar` | `width` / `collapseWidth` | `220` / `60` | 侧边栏展开与折叠宽度 |
| `sidebar` | `collapsed` / `expandOnHover` | `false` / `true` | 默认折叠状态与折叠时悬停展开 |
| `tabbar` | `enable` / `height` | `true` / `38` | 多标签页栏开关与高度 |
| `tabbar` | `keepAlive` / `draggable` | `true` / `true` | 标签页组件 KeepAlive 缓存与拖拽排序 |
| `tabbar` | `maxCount` | `0` | 最大打开标签数（`0` 表示不限数量） |
| `transition` | `enable` / `name` | `true` / `'fade-slide'` | 页面切换过渡动画 |

:::tip 偏好设置与多租户品牌配置的关系
界面偏好（如主题、布局、动画）存在浏览器本地，是「个人客户端偏好」；而公司名称、版权、备案号（`system.companyName`、`system.copyright`、`system.icp` 等）在数据库中同时支持**平台全局值与租户覆盖值**（`tenant_overridable = true`，见 [配置中心](/features/config)）。前端通过登录即可读取的 `GET /api/system/configs/public`（`system-config` store）拉取公开品牌参数来覆盖页脚/登录页的展示文案，无需超管权限。
:::

## 3. 锁屏与其它客户端状态

除 `preferences` 外，`stores/` 下还有几个独立的客户端小状态仓库：

- `lock-screen.ts`：界面锁屏状态（锁屏密码/解锁状态，纯前端安全辅助，不等同于服务端会话失效）。
- `tabs.ts`：多标签页打开列表、激活标签、缓存刷新 key 管理（与 `preferences.tabbar` 配合）。
- `system-config.ts`：缓存公开系统配置（`configs/public`）并提供给页脚、登录页展示。
- `locale.ts`：当前界面语言（与 i18n 实例同步）。

清理全部本地缓存时优先使用 `storage.ts` 导出的 `clearAdminStorage()`（按当前环境命名空间前缀精确删除，不误伤同源部署在同域名下的其它应用）。
