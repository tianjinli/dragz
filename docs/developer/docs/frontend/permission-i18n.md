# 前端权限与国际化

前端权限负责「看得见、点得着」的用户体验收敛（菜单树渲染、按钮显隐），真正的安全防线在后端 Guard。国际化基于 i18next 静态打包资源，配合后端 `Accept-Language` 头实现前后端同步切换。

## 1. 权限码控制（`access` store）

源码：`src/stores/access.ts`。

### 1.1 `access` store 结构

内存中持有：

- `accessToken: string | null`：JWT Access Token（仅存内存）；
- `accessCodes: string[]`：后端 `GET /api/auth/codes` 返回的当前用户拥有的按钮权限码集合；
- `userInfo: AdminUserInfo | null`：个人资料（含 `isSuperAdmin`、`mustChangePassword` 等）；
- `menus: MenuRoute[]`：后端 `GET /api/auth/menus` 返回的菜单树；
- `tenantId: number | null`：当前激活的工作区（租户）ID。

### 1.2 按钮权限判断 `hasAccessByCodes`

```ts
export function hasAccessByCodes(codes: string[]) {
  const { accessCodes, userInfo } = useAccessStore.getState();
  if (userInfo?.isSuperAdmin) return true;
  return codes.some((code) => accessCodes.includes(code));
}
```

**三条铁律**：

1. **超管短路**：`userInfo.isSuperAdmin === true` 时无条件返回 `true`。
2. **没有通配符 `*`**：代码里注释明确写道「the API never issues one, so a stray `*` in a role's grant list cannot silently unlock the whole console」。非超管哪怕授权列表里混入了一个 `'*'`，也**不会**放行任意权限——必须 `codes` 中的某一个码与 `accessCodes` 精确相等。
3. **只传数组多码时是「或（OR）」关系**：`hasAccessByCodes(['system:user:update', 'system:user:grant'])` 表示拥有其中任意一个即可。这与后端 `AnyOf` 语义对应；若你想表达「同时具备 A 和 B」需自己写 `hasAccessByCodes(['A']) && hasAccessByCodes(['B'])` 或封装 `hasEveryCode`。

### 1.3 在页面组件中使用

`hasAccessByCodes` 是一个**直接读取当前 store 快照的普通函数**（不是 React Hook）。这带来一个 React 渲染细节：

- 在普通组件中直接调用 `hasAccessByCodes(['...'])`，如果权限码是异步拉取后才更新的，组件需要订阅 `useAccessStore` 的状态触发重渲染（例如组件内已经 `const userInfo = useAccessStore(s => s.userInfo)`，或 `const accessCodes = useAccessStore(s => s.accessCodes)` 再判断 `hasAccessByCodes(...)` / 直接基于订阅的 `accessCodes` 判断）。
- `ResourceCrudPage` 等内置通用组件内部已经订阅了权限 store，传入 `createCode` / `deleteCode` 即可自动响应权限变化。

路由层面的权限由两件事保证：
- **菜单可见性**：侧边栏只渲染 `/auth/menus` 返回的树，非超管没有权限的菜单服务端根本不会下发。
- **直接输 URL**：`CachedViews` 在非固定路由上通过 `findMenu(menus, pathname)` 查找，找不到菜单即渲染 `ForbiddenPage`（403）；4 个固定应用路由里只有 `/operations/job-logs` 额外用 `hasAccessByCodes` 检查 `system:job-log:query`（详见 [路由与菜单驱动](/frontend/routing-menu)）。

## 2. 国际化架构（i18next）

源码：`src/i18n.ts` 与 `src/locales/zh.json`、`src/locales/en.json`。

### 2.1 初始化配置（几个关键的反默认值设定）

```ts
const resources = {
  'zh-CN': { translation: zh },
  'en-US': { translation: en },
};

void i18n.use(initReactI18next).init({
  resources,
  lng: 'zh-CN',
  fallbackLng: 'zh-CN',
  interpolation: { escapeValue: false },
  nsSeparator: false,   // 关键！必须关闭命名空间分隔符
  initAsync: false,     // 关键！同步初始化
});
```

| 配置 | 为什么这样设 |
| --- | --- |
| `resources` 的 key 用 `'zh-CN'` 和 `'en-US'` | 与前端 `useLocaleStore` 的 `locale` 字段和请求头 `Accept-Language` 保持一致（后端再自行 `baseTag` 归一化为 `zh`/`en`） |
| `fallbackLng: 'zh-CN'` | 英文包漏词或用户浏览器语言为 `en-US` 之外值时回落中文 |
| **`nsSeparator: false`** | **极其重要**：项目把权限码等预设标签放进 i18n key 里（例如 `perm.system:user:create` 含冒号 `:`）。i18next 默认把冒号当「命名空间分隔符」，会把 key 拆成 `ns = perm.system` 去查命名空间导致翻译失败。关掉 `nsSeparator` 后冒号就是普通字符，同时 key 中不要用冒号当多段分隔符以外的意外混用——查词条统一用完整 key |
| `initAsync: false` | 词条 JSON 通过 import 静态打包进 bundle，同步初始化让首屏第一次渲染就直接看到中文而不是 `pages.dashboard.title` 原始 key（单元测试也不需要 `await` 异步初始化） |
| `interpolation.escapeValue: false` | React 本身已经防 XSS 转义，交给 i18next 再转义会导致 HTML 实体重复编码 |

### 2.2 `<html lang>` 同步与读屏无障碍

`src/i18n.ts` 监听 `languageChanged` 事件并执行 `syncDocumentLanguage`：

- `'zh-CN'` → `<html lang="zh-CN">`
- `'en-US'` → `<html lang="en">`（`DOCUMENT_LANG` 映射表把区域标签缩窄为纯语言标签 `en`）

注释解释了原因：屏幕阅读器、拼写检查和浏览器的自动翻译启发式读取的是 DOM 上的 `lang` 属性而不是 i18next 内部状态，切到英文后如果 `<html lang>` 仍是 `zh-CN`，屏幕阅读器会用中文拼音去读英文单词。

### 2.3 在组件中使用 `t`

标准写法：

```tsx
import { useTranslation } from 'react-i18next';

export function SomePanel() {
  const { t } = useTranslation();
  return <span>{t('system.content.myMessages')}</span>;
}
```

因为组件里 `useTranslation()` 订阅了 i18n 实例，切换语言后组件自动重新渲染。在非 React 文件（如 `utils/`、常量函数）中需要翻译时，直接 `import i18n from '@/i18n'` 调 `i18n.t('key')`（如 `request.ts` 的报错兜底文案 `i18n.t('requestFailed')`），但要注意普通函数在非响应式上下文中拿到的只是调用瞬间的翻译。

### 2.4 语言切换时的联动清理

切换界面语言不仅是改 `i18n.changeLanguage(...)`，项目完整联动还包括：

1. 更新 `useLocaleStore` 的 `locale`（后续请求头 `Accept-Language` 随之改变）；
2. 调用 `dropPendingGetDedupes()` 清空在途 GET 去重缓存（防止拿到旧语言响应，见 [请求层](/frontend/request-auth)）；
3. 触发 `refreshPluginSession()`（即 `plugins/registry.tsx` 里的函数，遍历当前启用的插件调用各自的 `onLocaleChange?.()`），让插件内部缓存的多语言文案重新计算；
4. 触发页面重拉菜单/字典标签或利用 `menuTitlesByPath` 更新已打开多标签页的标题。

## 3. 预设标签 key（菜单、字典、权限按钮名称）

数据库里菜单和按钮的名称（`sys_menu.name`）是中文文本。为了让英文界面下侧边栏按钮和菜单也显示英文：

- 前端在 `zh.json` / `en.json` 中维护了 `perm.*`（权限/按钮）和菜单相关的预设 key（前面提到的 `nsSeparator: false` 正是为了容纳这类 key）；
- 预设标签翻译逻辑优先按菜单 code / 权限码映射到 `perm.<code>` 等 i18n key；自定义或新建的菜单如果找不到预设词条，则原样显示数据库里的 `name` 文本。

## 4. `pnpm check:i18n` 词条对齐检查

运行 `cd frontend/admin && pnpm check:i18n` 执行 `scripts/check-i18n.mjs`，检查 `src/locales/zh.json` 与 `src/locales/en.json` 的 key 集合是否一致（并检查代码引用完整性，具体规则见该脚本）。

**提交代码前的习惯**：每当你在组件里写 `t('crm.customer.title')`，立刻在 `zh.json` 和 `en.json` **两边同层级路径**都加上这个 key（JSON 按层级嵌套，不要写扁平带点的假层级 key，否则 `t` 解析嵌套路径找不到），然后跑 `pnpm check:i18n` 验证。CI 的 `Frontend (admin)` job 会强制运行这一步。
