# 插件前端接入

插件前端代码在仓库内位于 `frontend/admin/src/pages/<pageDir>/` 下，通过 **菜单 `Component` → `pageMap` 映射**、**`pages.<id>` 国际化命名空间** 和 **`PluginUI` 壳层插槽** 三种方式与后台集成。本篇解释这三条接线以及打包工具对它们的自动处理规则。

## 1. 目录组织与 `componentToPageDir` 推导规则

插件声明菜单时写的 `Component`（例如 `/member/list` 或 `/demo/index`）决定了打包/组装工具去哪个目录找前端代码。核心函数是 `pluginapi/locales.go` 中的 `componentToPageDir`：

1. 去掉字符串首尾的 `/`；
2. 如果末段恰好是 `"index"` 且总段数大于 1，**去掉末段 `index`**；
3. 剩余部分就是 `frontend/pages/`（交付包内）或 `frontend/admin/src/pages/`（宿主内）下的**子目录相对路径**（`pageRel`）。

| 菜单 `Component` 声明 | `componentToPageDir` 结果（`pageRel`） | 插件包内源码位置（组装时被拷贝） | 组装到宿主的位置 |
| --- | --- | --- | --- |
| `/member/list` | `member/list` | `frontend/pages/member/list/`（整个目录） | `src/pages/member/list/` |
| `/demo/index` | `demo` | `frontend/pages/demo/` | `src/pages/demo/` |
| `/member/accounts` | `member/accounts` | `frontend/pages/member/accounts/` | `src/pages/member/accounts/` |

:::warning 这个映射方式有两个容易踩的坑
1. **每个 `manifest.Components` 项对应一个「目录」拷贝，不是单文件拷贝**：`Assemble` 是按 `src = frontend/pages/<pageRel>` 目录复制到宿主 `src/pages/<pageRel>`。如果两个菜单声明了 `/foo/a/index` 和 `/foo/a/detail`，`pageRel` 会变成 `foo/a`（前者去掉 index）和 `foo/a/detail`（后者），目录重叠或后者不在打包输出里就会报 `package missing frontend page for ...`。因此**推荐每个页面菜单的 Component 采用 `<pluginID>/<page>/index` 或 `<pluginID>/<page>` 且不互相嵌套目录**，例如 `member` 插件用的 `/member/list`、`/member/level`、`/member/accounts` 三个互不重叠的目录路径就非常干净（注意 `/member/list` 对应目录 `member/list`，`member/list/index.tsx` 放在这个目录下！）。
2. **组装只遍历 `manifest.Components` 拷贝目录**：如果你的页面目录不在 `manifest.Components` 里（比如只给固定路由用的目录），组装时不会被拷贝！非菜单固定页的映射应通过 `frontend/page-map.json` 声明，并确保它的代码位于某个被拷贝的 `pageRel` 目录内（`member` 和 `notice` 都是把附属组件、子页面放在主 `pageRel` 目录下一起打包拷贝的）。
:::

:::note 内置 `notice` 插件的目录结构参考
看 `notice` 就明白多组件目录是怎么放的：
- `pageMap` 里 `'/system/notice/index'` → 模块 `system/notice`，导出 `NoticePage`（菜单页 `src/pages/system/notice/index.tsx`）
- `pageMap` 里 `'/system/message/index'` → 模块 `system/notice/my-messages`，导出 `MyMessagesPage`（同目录下的 `my-messages.tsx` 文件！它的 `pageRel` 是 `system/notice`，是 `system/notice` 目录的子路径）
- 它的壳层挂件在 `src/pages/system/notice/plugin-ui.tsx`。

这给我们的启示是：把同一个插件的所有前端文件收拢在**同一个 `pageRel` 根目录**（例如 `src/pages/demo/` 下放主页面 `index.tsx`、子页 `detail.tsx`、弹窗组件 `components/...`、接口 `api.ts`、插件壳层入口 `plugin-ui.tsx`）最稳妥，避免多个 Component 映射出不同 `pageRel` 导致重复拷贝覆盖。如果一定要多个 `pageRel`，确保它们的目录互不重叠且每个目录下都有自己的页面文件。
:::

## 2. 页面组件编写规范

### 2.1 具名导出（Named Export）硬要求

宿主 `pageMap` 里的映射行都是下面这种形态：

```tsx
'/demo/index': named(() => import('@/pages/demo'), 'DemoPage'),
```

`named` 辅助函数要求模块必须有名为 `'DemoPage'` 的 `export`：

```tsx
// src/pages/demo/index.tsx
export function DemoPage() {
  // ...
}
// 如果再加 export default DemoPage 也可以，但绝不能只有 default 导出！
```

### 2.2 `page-map.tsx` 条目格式（影响打包识别）

`pluginapi/frontend.go` 用正则从宿主 `page-map.tsx` 反向提取插件拥有的条目（打包时写入 `page-map.json`）：

```go
'([^']+)'\s*:\s*named\(\(\)\s*=>\s*import\('@/pages/([^']+)'\),\s*'([^']+)'\)
```

这意味着如果你想让打包工具 `pack-plugin` 正确识别并记录你的 `page-map` 条目（尤其是非 `manifest.Components` 的附属路由），必须严格写成这种**单行格式**：

- key、import 路径、导出名**都用单引号 `'`**（双引号 `""` 匹配不上正则）；
- 中间不要换行，保留 `named(() => import('...'), '...')` 的固定写法；
- import 路径以 `@/pages/<你的 pageRel 或子目录>` 开头（正则按 `module == dir || strings.HasPrefix(module, dir+"/")` 判断该条目归属哪个插件目录）。

手工维护条目时保持单行格式；如果用 `assemble-plugin` 自动组装，它生成的格式本身就是单行单引号格式，完全兼容。

### 2.3 `page-map.test.tsx` 的 `backendComponents` 列表

前端测试文件 `src/router/page-map.test.tsx` 中有一个 `const backendComponents` 数组，列出了预期能在 `pageMap` 找到的菜单组件 key。`PatchPageMap` 在插入新映射到 `page-map.tsx` 时，也会同步往 `page-map.test.tsx` 的这个数组里插入对应字符串 `'...'`（插入位置在 `'/profile/index':` 这一锚点行之前，并匹配缩进格式）。

`PatchPageMap` 的几个具体锚点（手改文件时保留）：

- 插入 `pageMap` 条目的锚点：**字符串 `"  '/profile/index':"`**（两个空格缩进 + `'/profile/index':`）。组装时新条目会被插在这一行前面！如果删掉或改了 `'/profile/index'` 这一行导致锚点找不到，`assemble-plugin` 会报错 `page-map.tsx: cannot find insertion anchor "  '/profile/index':"`。
- 如果 key（带单引号 `'component'`）已存在于 `page-map.tsx` 中，`PatchPageMap` 跳过插入（幂等），不覆盖已有映射。

## 3. 国际化词条：`pages.<pluginID>` 命名空间约定

插件前端词条**全部收拢在语言包根节点的 `"pages"` 对象下的 `"<pluginID>"` 子对象里**（例如 `"pages": { "demo": { "title": "演示插件" } }`），前端用 `t('pages.demo.title')` 读取。

打包与组装工具也是**只认这个路径**，不是整个 `zh.json` 随便放：

### 3.1 打包时（`extractPageLocale`）

`pack-plugin` 从宿主 `frontend/admin/src/locales/zh.json` 和 `en.json` 中只提取：

```json
{
  "pages": {
    "demo": {
      "title": "演示插件",
      "subtitle": "插件副标题"
    }
  }
}
```

生成到交付包的 `frontend/locales/zh.json` 和 `frontend/locales/en.json`。如果宿主语言包 `pages` 下没有 `demo` 这个 key，提取出来的片段就是空的 `{"pages":{}}`。

### 3.2 组装时（`mergePageLocale`）

`assemble-plugin` 读取包里的 `frontend/locales/{en,zh}.json`（可选文件，不存在则跳过）：

- 从中解析出 `pages.<pluginID>` 这一段 JSON 对象；
- 合并进宿主 `src/locales/{en,zh}.json` 的 `"pages": { ... }` 对象内——**不整体格式化或重排宿主其它语言 key**（保留原有兄弟 key 的顺序，只替换或插入该插件的 block）；
- 若 `pages.<pluginID>` 已存在，用括号配对找到整块范围替换更新；若不存在，插入到 `"pages": {` 之后（要求宿主 `"pages": {` 字符串格式匹配，所以**别乱改 `src/locales/zh.json` 里 `"pages"` 属性的冒号后空格格式**）。

写代码时页面标题用法：`const { t } = useTranslation(); ... t('pages.demo.title')`。跑 `pnpm check:i18n` 确保中英文 `pages.demo` 下的 key 集合一致。

## 4. 插件调用后端接口与共享组件

### 4.1 API 请求封装

在插件页面目录内放 `api.ts`，使用宿主 `src/api/request.ts` 的 `apiGet`/`apiPost`/`apiPut`/`apiDelete`：

```ts
import { apiGet, apiPost } from '@/api/request';

export interface DemoItem {
  id: number;
  name: string;
  enabled?: boolean;
}

export function fetchDemoItems(keyword = '') {
  return apiGet<{ items: DemoItem[]; total: number }>('/demo/items', { params: { keyword } });
}

export function createDemoItem(name: string) {
  return apiPost<{ id: number }>('/demo/items', { name });
}
```

- URL 以 `/` 开头且**不带 `/api` 前缀**（`request.ts` 默认 `baseURL = '/api'`）。
- 后端返回的非 0 业务码或 HTTP 错误由 `request.ts` 统一处理（401 自动刷新、40302 改密弹窗、错误 toast），页面里只需处理成功数据和必要的 `silent: true` 自定义场景。
- 通用列表 CRUD 直接用 `ResourceCrudPage`（`import { ResourceCrudPage } from '@/components/ResourceCrudPage'`），按钮权限传后端声明的 `Permission` 码。

### 4.2 按钮权限与插件启用态

- 按钮权限：`hasAccessByCodes(['demo:item:create'])`（来自 `@/stores/access`）或直接用 `ResourceCrudPage` 的 `createCode`/`deleteCode`。
- 判断插件自身是否启用：`usePluginsStore((state) => state.enabled.includes('<pluginID>'))`。

## 5. 壳层扩展入口：`plugin-ui.tsx` 的自动发现规则

如果插件需要顶栏挂件、横幅或登录后 WebSocket 会话管理（见 [插件前端扩展机制](/frontend/plugin-ui)），在页面目录根下放一个名为 **`plugin-ui.tsx`** 的文件，并**默认导出**符合 `PluginUI` 接口的对象：

```tsx
// 文件位置必须刚好是：<pageRel 对应宿主目录>/plugin-ui.tsx
// 例如 /demo/index 的 pageRel 是 "demo" → 宿主路径 src/pages/demo/plugin-ui.tsx
import type { PluginUI } from '@/plugins/registry';

const demoPluginUI: PluginUI = {
  id: 'demo',
  listBanners: [], // 你的横幅组件等
  onSessionStart: () => { /* 连接 WebSocket */ },
  onSessionStop: () => { /* 关闭 WebSocket */ },
};

export default demoPluginUI;
```

组装插件时，`Assemble` 会在每个 `manifest.Components` 映射出的 `src/pages/<pageRel>/plugin-ui.tsx` 路径上检查文件是否存在：

- 存在 → 调用 `PatchPluginUI` 向 `src/plugins/registry.tsx` 写入：
  - import：`import demoPluginUI from '@/pages/demo/plugin-ui';`（变量名固定为 `${id}PluginUI`），插入在 `// scaffold:imports` 标记**前面**；
  - 数组成员：`demoPluginUI,` 插入在 `// scaffold:insert` 标记**前面**（变量类型/位置与内置 `noticePluginUI` 一致）。
- 不存在 → 跳过。

`PatchPluginUI` 是幂等的：只要 `registry.tsx` 里已经包含 `'<spec>'`（import 路径字符串）就返回不重复插入。

:::caution 两个锚点千万别删
`src/plugins/registry.tsx` 中的 `// scaffold:imports` 和 `// scaffold:insert` 两个注释是 `PatchPluginUI` 强制查找的字符串常量。如果手动重构文件时删了它们，之后用 `assemble-plugin` 安装带 `plugin-ui.tsx` 的插件会直接报错退出。手加插件注册也建议贴着这两个标记写。
:::

## 6. 手动开发与组装工具的分工对照

| 你做的事 | 在宿主仓库内直接开发 | 在独立包/仓库开发后用 `assemble-plugin` 合入 |
| --- | --- | --- |
| 页面文件放哪 | 直接写 `src/pages/<pageRel>/...` | 放包里的 `frontend/pages/<pageRel>/...`，组装自动拷贝到 `src/pages/<pageRel>/...` |
| `page-map.tsx` | 手写一行 `named(...)` 并保证单引号格式，同时往 `page-map.test.tsx` 的 `backendComponents` 加 key | 组装按 `frontend/page-map.json`（优先）或 `manifest.Components` 自动调 `PatchPageMap` 插入 |
| 词条 `pages.<id>` | 手写进宿主 `zh.json` / `en.json` | 写在包里的 `frontend/locales/zh.json` 和 `en.json` 的 `pages.<id>` 下，自动合并进宿主语言文件 |
| `plugin-ui.tsx` | 手动在 `src/plugins/registry.tsx` 注册 import 和数组项 | 只要放在某个 `pageRel` 目录根下，组装自动调 `PatchPluginUI` 注册 |
