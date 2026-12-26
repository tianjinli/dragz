# 插件前端扩展机制

插件的前端代码分为两部分：

1. **页面级组件**：正常放在 `src/pages/<plugin>/` 下，通过 `src/router/page-map.tsx` 与后端 `Meta.Menus` 声明的 `Component` 关联（与核心页面完全同一套机制，见 [路由与菜单驱动](/frontend/routing-menu)）。
2. **壳层（Shell）级扩展**：如果插件不仅提供独立页面，还想向后台公共外壳注入东西——比如**顶栏右侧的铃铛通知组件**、点击铃铛的下拉动作、列表页顶部的紧急通知跑马灯横幅、登录后建立 WebSocket 长连接并在登出时关闭——这些统统通过 `src/plugins/registry.tsx` 的 **`PluginUI`** 契约声明，**不需要去改 `HeaderWidgets.tsx`、`AdminLayout.tsx` 的核心源码逻辑**。

## 1. 核心设计：壳层只认插槽，不认具体插件

`src/plugins/registry.tsx` 顶部注释阐述了这套机制的核心思想：

> 核心外壳只渲染这些插槽，而不包含任何插件特定的硬编码：
> - `HeaderWidgets` → `headerWidgets` / `widgetActions`
> - `ListPagePanel` → `listBanners`
> - `AdminLayout` → `onSessionStart` / `onSessionStop`

当插件不在构建树里（干净宿主）时，它的 import 和注册项不存在，壳层自然什么都不渲染；当插件**已编译进前端但被服务端停用**时，`registry.tsx` 用 `usePluginsStore` 里缓存的已启用插件列表把它的贡献过滤掉——后端的 404 Gate 是最终安全边界，前端的过滤负责「不让已停用的功能露出来」。

## 2. `PluginUI` 接口全字段说明

定义在 `src/plugins/registry.tsx`：

```ts
export interface PluginUI {
  id: string; // 必须与后端 Meta.ID 完全一致（例如 'notice'）

  /** 顶栏挂件组件，按核心 WidgetKey 注册（例如 'notification' 铃铛位） */
  headerWidgets?: Partial<Record<WidgetKey, ComponentType>>;

  /** 当挂件位置被放入用户下拉菜单时，对应的点击动作回调 */
  widgetActions?: Partial<Record<WidgetKey, () => void>>;

  /** 渲染在列表页搜索面板之上的横幅组件列表（例如紧急公告跑马灯） */
  listBanners?: ComponentType[];

  /** 登录会话建立后调用一次，用于启动插件自己的 WebSocket 或轮询 */
  onSessionStart?: () => void;

  /** 登出或令牌丢失（会话结束）时调用，用于断开连接、清理定时器 */
  onSessionStop?: () => void;

  /** 界面语言切换时调用，让插件缓存的文案按新语言重新本地化 */
  onLocaleChange?: () => void;
}
```

### 2.1 `WidgetKey` 与插件专属挂件

- `WidgetKey` 定义在 `src/types` 中，代表顶栏挂件位置/槽位标识（例如 `'notification'`）。
- 代码里有一个明确清单：
  ```ts
  const pluginOwnedWidgetKeys: WidgetKey[] = ['notification'];
  ```
  含义：**`notification`（通知铃铛）这个槽位的实现完全归属插件，核心没有兜底实现**。因此 `widgetAvailable(key)` 的判断逻辑是：
  - 若 `key` 不在 `pluginOwnedWidgetKeys` 里（核心自带的槽位）：返回 `true`；
  - 若是插件专属槽位（如 `notification`）：只有当 `headerWidgetFor(key)` 在当前**已启用插件**里找到了注册组件时才返回 `true`（即 `notice` 插件既被编译进来又在服务端启用了，顶部通知铃铛才会出现）。

## 3. 激活过滤与生命周期协调

### 3.1 `activePluginUI()` 过滤规则

注册表数组 `pluginUI` 静态包含所有已编译进来的插件 UI 声明：

```ts
export const pluginUI: PluginUI[] = [
  noticePluginUI,   // 导入自 @/pages/system/notice/plugin-ui
  // scaffold:insert
];
```

注意数组末尾的 **`// scaffold:insert`** 注释：它是组装工具的锚点（下文第 5 节详解），自己手动加插件时也保持这个锚点。

`activePluginUI()` 每次从 `usePluginsStore.getState().enabled` 读取当前服务端启用的插件 ID 数组，过滤出 `plugin.id` 在启用列表中的项（并剔除可能的空项）。`usePluginsStore` 的列表在登录时由 `GET /api/auth/plugins` 填充，并在以下时机更新：

- 重新登录 / 刷新会话拉取权限包时；
- 插件同步机制 `syncPluginAccess()` 检测到启用列表变化时（例如路由 404 触发或手动触发同步）；
- 前端跨标签页 `access-changed` 广播触发刷新时。

### 3.2 壳层消费函数（已导出，无需改动）

| 导出函数 | 返回值 | 被谁消费 |
| --- | --- | --- |
| `headerWidgetFor(key)` | 第一个已启用插件为该 key 注册的组件（或 `null`） | `HeaderWidgets.tsx` 渲染顶栏挂件 |
| `widgetActionFor(key)` | 对应的点击动作回调（或 `null`） | 用户头像下拉菜单里的挂件菜单项 |
| `widgetAvailable(key)` | 该槽位是否可用 | 控制槽位或占位开关显隐 |
| `listBanners()` | 所有已启用插件贡献的横幅组件数组（按声明顺序扁平拼接） | `ListPagePanel.tsx` 在列表页搜索面板上方渲染 |

### 3.3 会话生命周期同步（`syncPluginSession` 及三个包装函数）

长连接（如 WebSocket）不能在「插件停用后」还继续空跑，也不能重复建立多个连接。`registry.tsx` 内部维护了一个 `runningSessions = new Set<string>()` 记录已启动会话的插件 ID：

- `syncPluginSession()`（幂等对账，可反复调用）：
  - 遍历 `pluginUI`，若某插件在 `activePluginUI()` 中且尚未在 `runningSessions` 里 → 调用它的 `onSessionStart?.()` 并把 ID 加入 `runningSessions`；
  - 若某插件之前在 `runningSessions` 里但现在已不在激活列表中 → 从集合删除并调用 `onSessionStop?.()`。
- `startPluginSession()`：内部直接调用 `syncPluginSession()`（登录成功或启用列表同步后调用）。
- `stopPluginSession()`：清空 `runningSessions` 并调用**所有**已注册插件的 `onSessionStop?.()`（在登出、令牌彻底丢失时调用，保证长连接全断干净）。
- `refreshPluginSession()`：遍历当前激活插件调用 `plugin.onLocaleChange?.()`（界面语言切换时调用）。

调用入口位于 `AdminLayout` 和认证流程中，所以**插件作者只需实现好回调，不需要自己监听路由或登录状态**。

## 4. 实战：为插件编写一个壳层挂件

假设你的插件叫 `crm`（`id: "crm"`），想在顶栏加一个客户消息小图标，并在登录期间每分钟同步一次未读数：

1. 在插件专属目录下创建 `src/pages/crm/plugin-ui.tsx`（默认导出 `PluginUI` 对象）：

```tsx
import type { PluginUI } from '@/plugins/registry'; // 若类型循环依赖可本地声明同形 interface 后用 as const satisfies
import { CRMBadge } from './components/CRMBadge';

let timer: ReturnType<typeof setInterval> | undefined;

const crmPluginUI: PluginUI = {
  id: 'crm',
  headerWidgets: {
    // 注意：若注册的是非插件专属 key，需确认核心没有同名槽位冲突；
    // 'notification' 槽位只能有一个插件提供（headerWidgetFor 取第一个匹配项）
    notification: CRMBadge,
  },
  onSessionStart: () => {
    // 登录或插件被动态启用时执行：建立连接/立即拉取一次
    void window.dispatchEvent(new CustomEvent('crm:session-start'));
    if (timer) clearInterval(timer);
    timer = setInterval(() => {
      // 仅在有 token 时轮询，定时器记得在 onSessionStop 清理
    }, 60_000);
  },
  onSessionStop: () => {
    if (timer) clearInterval(timer);
    timer = undefined;
  },
  onLocaleChange: () => {
    // 清理插件自己的字典缓存、重拉提示文案等
  },
};

export default crmPluginUI;
```

2. 在 `src/plugins/registry.tsx` 的 `pluginUI` 数组里注册它（放在 `// scaffold:insert` 前一行，或直接让组装工具自动打补丁）。

:::caution 顶栏 `'notification'` 槽位是「单槽位先到先得」
从 `headerWidgetFor(key)` 的实现（`for ... return` 第一个非空组件）可以看出，`headerWidgets` 的同一个 `WidgetKey` **不会并列渲染多个插件组件**，而是取第一个匹配项。因此非必要不要抢占已被占用的 `notification` 主槽位；如果你的插件想放自定义独立按钮，优先检查 `WidgetKey` 是否有其它可用槽位或放在 `widgetActions`/页面横幅中，或者实现自己的顶栏组件组合。对于主通知铃铛，复用系统 `notice` 插件的 `POST /api/system/notifications/test` 与 `sys_notification` 体系比另起炉灶更合理。
:::

## 5. 与后端插件开关和打包工具的自动联动

### 5.1 双端一致的状态来源

插件前端不需要（也不应该）自己判断「服务端插件启没启用」去写一套接口。统一读 `usePluginsStore`：

- `registry.tsx` 的 `activePluginUI()` 已经帮你过滤了所有插槽与会话；
- 你自己写的业务页面组件如果需要判断插件是否启用，可 `const enabled = usePluginsStore((s) => s.enabled.includes('member'))`。

### 5.2 `assemble-plugin` 自动打补丁

在「独立插件包」开发模式中（见 [独立打包与交付](/plugin/package)）：

- 插件仓库包含 `frontend/pages/`（页面代码）和可选的插件前端入口；
- 当执行 `assemble-plugin` 把插件合入宿主前端时，如果插件提供了 `plugin-ui` 默认导出文件，组装工具会自动在 `src/plugins/registry.tsx` 中插入 import 和 `pluginUI` 数组成员（利用文件里的 `// scaffold:imports` 与 `// scaffold:insert` 锚点），同时给 `page-map.tsx`、`zh.json` / `en.json` 打补丁。
- 这就是为什么手改 `registry.tsx` 时**不要删除 `// scaffold:imports` 和 `// scaffold:insert` 两行锚点注释**——删了以后自动组装和卸载清理会找不到插入位置。

## 6. 测试建议

修改 `registry.tsx` 或插件会话逻辑后，跑一下已有的单元测试：

```bash
cd frontend/admin
pnpm exec vitest run src/plugins/registry.test.ts
```

该测试覆盖了插件启用/停用切换时 `headerWidgetFor` / `listBanners` / `syncPluginSession` 的行为，以及停用后正确触发 `onSessionStop` 清理等边界条件。
