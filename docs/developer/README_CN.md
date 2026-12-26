# dragz 文档中心

`docs/developer` 是 dragz 的官方文档站，采用 [Docusaurus 3](https://docusaurus.io/) 构建（与芋道文档站 doc.iocoder.cn 同类技术栈）。

## 特点

- **原生编写**：65 篇正文直接维护在 `docs/` 各栏目目录下，不搬运、不同步仓库其它位置的 README 或零散说明。
- **中文优先**：默认语言为简体中文（`zh-Hans` / `zh-CN`），路由不带语言前缀（如 `/guide/introduction`）。
- **独立分栏侧边栏**：顶部导航与 10 个独立侧边栏分别在 `docusaurus.config.ts` 与 `sidebars.ts` 中显式维护，每个栏目只显示自己的侧边栏。
- **本地全文搜索**：内置 `@easyops-cn/docusaurus-search-local`（支持中文分词、无需外部搜索服务），快捷键 `Ctrl/Cmd + K`。
- **定制门户首页**：`src/pages/index.tsx`（路由 `/`），正文页的 Markdown 链接 `/guide/...` 与静态资源 `/diagrams/...`、`/screenshots/...` 路径均直接对应站点根路径。
- **静态资源**：截图位于 `static/screenshots/`，矢量架构图位于 `static/diagrams/`（由 `node scripts/generate-diagrams.mjs` 生成）。

## 本地运行

```bash
cd docs/developer
pnpm install
pnpm dev        # 开发服务器 http://localhost:5178
pnpm build      # 构建到 build/，并执行死链与锚点检查（onBrokenLinks: 'throw'）
pnpm preview    # 预览构建产物 http://localhost:4178
```

## 新增文档

1. 在对应栏目目录（`guide/`、`features/`、`architecture/`、`backend/`、`frontend/`、`plugin/`、`database/`、`api/`、`deploy/`、`faq/`）下新建 `.md` 文件（首行 `# 标题` 即页面标题）。
2. 在 `sidebars.ts` 对应栏目的 `items` 中补充 `doc('栏目/文件名', '显示标题')`；新栏目还需在 `docusaurus.config.ts` 的 `navbar.items` 中登记。
3. 运行 `pnpm build`，确认没有死链、锚点或 MDX 语法错误。
