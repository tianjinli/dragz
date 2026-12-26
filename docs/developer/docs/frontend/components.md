# 通用组件与 CRUD 脚手架

前端在 `src/components/` 下沉淀了一套与后端资源接口约定高度契合的通用组件，其中最核心的是 **`ResourceCrudPage`**——列表查询、筛选、分页/树形展示、启停开关、新增/编辑抽屉表单、删除二次确认、权限码按钮显隐、字段校验错误回显全部内置，业务页面往往只需写几十行配置。

## 1. `ResourceCrudPage`（一站式 CRUD 页面）

源码：`src/components/ResourceCrudPage.tsx`。

### 1.1 最小可用示例

假设后端已经实现了 `/api/system/demo-tags` 的标准 5 个接口（见 [手写 CRUD 实战](/backend/crud-tutorial)）：

```tsx
import { ResourceCrudPage } from '@/components/ResourceCrudPage';

export function DemoTagPage() {
  return (
    <ResourceCrudPage
      title="标签管理"
      description="维护业务通用标签"
      endpoint="/system/demo-tags"      // 相对 baseURL('/api')，组件自动拼 /:id、/enabled
      createCode="system:tag:create"
      deleteCode="system:tag:delete"
      columns={[
        { dataIndex: 'name', title: '名称' },
        { dataIndex: 'sort', title: '排序' },
        { dataIndex: 'enabled', title: '状态' },
      ]}
      fields={[
        { key: 'name', label: '名称', type: 'input', required: true, rules: [{ max: 64 }] },
        { key: 'color', label: '颜色', type: 'input' },
        { key: 'sort', label: '排序', type: 'number' },
        { key: 'enabled', label: '启用', type: 'switch' },
      ]}
      defaultValues={{ sort: 0, enabled: true }}
    />
  );
}
```

:::note Props 字段名与 TS 类型以源码为准
`ResourceCrudPage` 的 Props 接口名在源码中是内部的 `interface Props`（未直接 export 类型名，但组件已导出 `export function ResourceCrudPage(...)`）。`ColumnConfig` 要求 **`dataIndex`**（字符串列字段名，另有可选 `key`、`width`、`align`、`labelMap`、`render` 等）；`FieldConfig` 的字段名属性是 **`key`**（不是 `name`），控件类型 `type` 为 `FieldType` 联合字面量：`'input' | 'textarea' | 'number' | 'password' | 'switch' | 'select' | 'tree-select' | 'segmented' | 'datetime' | 'icon' | 'image' | 'rich-text'`。`FieldConfig` 支持 `required`、`rules`、`extra`（控件下方说明文案）、`disabledOnEdit`（编辑时只读）、`hiddenOnCreate`/`hiddenOnEdit`、`listOnly`（`enabled` 开关默认就是列表内切换）、`optionLoader`/`optionDependencies`（级联下拉）等丰富选项，具体可用 IDE 自动补全查看源码 `interface Props` 与 `interface FieldConfig`。
:::

### 1.2 关键 Props 分类速查

| 分类 | Props | 作用与默认值 |
| --- | --- | --- |
| 接口与标识 | `endpoint: string`（必填） | 资源基础路径（如 `/system/roles`），组件默认按约定请求 `GET endpoint`、`POST endpoint`、`PUT endpoint/:id`、`DELETE endpoint/:id`，启停走 `PUT endpoint/:id/enabled` |
| 权限码 | `createCode: string`（必填）、`deleteCode: string`（必填） | 内部调 `hasAccessByCodes([code])` 控制「新增」按钮和「删除」按钮是否展示（超管恒 true） |
| 展示内容 | `title`、`description`、`columns`（必填）、`rowKey`（默认 `'id'`）、`listClassName` | 页头标题、副标题说明、表格列配置 |
| 表单与抽屉 | `fields: FieldConfig[]`（必填）、`defaultValues`（默认 `{ sort: 0, enabled: true }`）、`hideCreate`、`hideDelete`、`createTitle` | 定义抽屉里的表单项；默认值为排序 0、启用 true |
| 编辑增强 | `loadDetailOnEdit`（默认 false）、`enrichRecordOnEdit`、`mapRecordValues`、`mapSubmitValues` | `loadDetailOnEdit = true` 时点编辑先 `GET ${endpoint}/:id` 拉详情回填表单；`mapRecordValues` 在数据进表单前转换（如字节转 MB）；`mapSubmitValues` 在提交前反向转换（如 MB 转字节）；`enrichRecordOnEdit` 可异步合并额外数据（如角色已勾选权限 ID） |
| 抽屉扩展区 | `drawerExtra` | 在表单下方渲染额外内容，签名是 `(context: { editing, reloadDetail, reloadList }) => ReactNode`，适合放「该用户的社交绑定列表」「子表」等独立模块 |
| 搜索与过滤 | `searchMode`（默认 `'auto'`）、`searchKeys`（默认 `['name', 'code']`）、`searchPlaceholder`、`extraSearchFilters`、`extraQuery`、`statusFilterAfterExtra`、`createDefaultsFromFilters` | 关键字过滤与额外下拉筛选；`extraQuery` 每次列表请求都带上的固定参数；`createDefaultsFromFilters` 把当前筛选值（如左侧部门树选中的部门 ID）预填到新建表单 |
| 树形与级联 | `parentKey`（默认 `'parentId'`）、`cascadeEnabled`（默认 false） | `cascadeEnabled` 开启停用父节点时级联置灰停用子树的本地状态 |
| 删除定制 | `deleteLabel`（如改为「移除」）、`deleteIcon`、`deleteConfirmation: { title(name), description?, okText? }`、`deleteSuccessMessage`、`deleteDisabled(record)`、`deleteDisabledReason(record)`、`onDelete(record)` | `deleteDisabled` 可禁用特定行删除并给 `Tooltip` 原因（例如系统内置行）；`onDelete` 替换内置 DELETE 请求（例如按业务 code 删除或调用撤销邀请接口） |
| 行操作与回调 | `rowActions`（默认空）、`rowLabel`、`onChanged` | 自定义行操作按钮；`onChanged` 在任何写操作（增/改/删/开关/行操作）成功后触发，可用来刷新侧边统计或权限缓存 |
| 详情补充 | `reloadToken` | 外部递增这个 token 可强制页面重新拉取列表 |

### 1.3 内置细节行为

- **空列表安全**：组件内部将列表统一规范为数组，空数据渲染空表格而非报错。
- **启停开关确认与树级联**：通过 `statusSwitchConfirm` 可配置关闭前二次确认，`statusSwitchDisabled(record)` 可禁用某些行的启停开关（如内置超管角色）。
- **字段错误回显**：`showFieldErrors` 开启后，可将后端 `40001` 校验错误映射回对应表单项下方显示。
- **树形下拉工具函数**：同文件还导出了几个实用工具，可直接复用：
  - `buildSelectTree(items, parentId?, renderTitle?)`：把扁平 `{ label, value, parentId }[]` 构造成 AntD `TreeSelect` 需要的树结构（`SelectTreeNode`）；
  - `normalizeTreeSelectIds(value)`：把普通 ID 数组或 `labelInValue`（`treeCheckStrictly` 下形如 `{ value, label }` 的对象）数组统一转成纯 `number[]`；
  - `searchTreeItems`（保留父级链路的树搜索过滤）等。

## 2. 其它核心通用组件

下表列出了 `src/components/` 中日常开发最常用的现成轮子，优先复用而不是重造：

| 组件 | 文件 | 用途与特点 |
| --- | --- | --- |
| `DataTablePage` | `DataTablePage.tsx` | 轻量/自定义度更高的列表页骨架，导出 `RowAction`、`DataTableSelectOption`、`DataTableQuery` 类型；内建搜索区、重置按钮（`RotateCcw`）、查询按钮，配合 `ListPagePanel` 和表格列规范化 `normalizeListColumns` |
| `ListPagePanel` / `TablePanel` | `ListPagePanel.tsx` / `TablePanel.tsx` | 列表页容器与面板布局；`ListPagePanel` 会渲染插件提供的 `listBanners()` 顶部横幅扩展插槽（见 [插件前端扩展机制](/frontend/plugin-ui)） |
| `FormDrawer` | `FormDrawer.tsx` | 通用新增/编辑右侧抽屉容器，封装打开/关闭动画、底部确定取消按钮、提交 loading 状态与表单布局 |
| `RecordDetailDrawer` | `RecordDetailDrawer.tsx` | 只读详情抽屉（字段描述列表展示），适合日志详情、审计快照查看 |
| `ResizableTable` | `ResizableTable.tsx` | 支持拖拽列宽调整的 AntD Table 包装组件（含专门的测试用例） |
| `TableActionGroup` | `TableActionGroup.tsx` | 表格行内操作按钮组（自动处理主操作外露、更多操作折叠进下拉、图标/文案排列与权限过滤） |
| `RichTextEditor` | `RichTextEditor.tsx` | 基于 **Tiptap 3** 的富文本编辑器，配合 **DOMPurify** 做内容 XSS 消毒（公告正文等使用）；服务端另有 1 MiB 正文硬上限 |
| `FileUploadModal` / `StorageImageUpload` | `FileUploadModal.tsx` / `StorageImageUpload.tsx` | 封装文件上传弹窗与存储图片选择/上传；内部自动读取 `GET /api/system/upload-limit` 展示上传大小限制并在前端预校验 |
| `FileThumb` / `FilePreviewCell` / `FilePreviewOverlay` | `FileThumb.tsx` 等 | 文件缩略图、表格预览单元格与图片/附件预览浮层 |
| `AvatarCropModal` / `UserAvatar` / `DefaultAvatar` | `AvatarCropModal.tsx` 等 | 头像裁剪弹窗、用户头像展示（无头像时的默认头像兜底）；头像上传走 `/api/auth/avatar` |
| `IconPicker` | `IconPicker.tsx` | 菜单管理里的图标选择器（支持 `lucide:*` 图标选择，含弹层 overlay） |
| `EntityTags` / `NameTags` / `PositionTags` | `EntityTags.tsx` 等 | 成员/部门/岗位等多值标签聚合展示（配合 `useTagOverflow` hook 折叠超出部分） |
| `FormItemLabel` | `FormItemLabel.tsx` | 带说明 Tooltip / 提示图标的表单 label 组件 |
| `NumberStepper` | `NumberStepper.tsx` | 数字步进输入器 |
| `SwitchSettingRow` | `SwitchSettingRow.tsx` | 带标题与描述的开关设置行（租户设置、偏好设置面板通用行样式） |
| `Page` | `Page.tsx` | 通用页面标题/面包屑容器 |
| `ThemeModeButton` | `ThemeModeButton.tsx` | 明暗主题切换按钮 |
| `InviteIssuedModal` | `InviteIssuedModal.tsx` | 邀请发出成功后的结果弹窗（展示可复制的邀请链接、有效期与复制按钮） |

## 3. 表格与表单扩展（`vxe-table`）

项目 `src/components/vxe-table/` 下还有基于 vxe 风格的表格封装（开发环境可通过 `/__vxe/base` 和 `/__vxe/group-header` 预览基础用法与分组表头）。对常规 CRUD 用 `ResourceCrudPage` 即可；遇到超宽复杂表头或多级表头需求时，可在页面内组合 `DataTablePage` 或自定义 AntD Table 列分组。

## 4. 资源 API 封装建议（`src/api/system.ts`）

写新页面时 API 层直接放在对应的 `src/api/*.ts` 里，遵循以下项目约定：

1. **启停分离于普通编辑**：不要把 `enabled` 混在普通 `PUT /:id` 里全量提交，项目标准是有独立的 `PUT /:id/enabled`（body `{ enabled }`），对应按钮权限也是独立的 `:status` 权限码。`visible` 同理走 `/:id/visible`（`{ visible }`）。
2. **类型定义**：列表行类型继承或包含 `id: number` 与 `enabled?: boolean`（`ResourceCrudPage` 的 `ResourceRecord` 默认期望 `id` 字段）。
3. **使用 `apiGet` / `apiPost` 等包装**：它们会自动解包信封并享受单飞去重与静默刷新（见 [请求层与会话同步](/frontend/request-auth)）。
4. **跨页下拉接口**：下拉选项若调用别的模块数据，优先使用 `/api/system/options/...` 系列接口（它们的权限是 `AnyOf` 多码共享，普通角色也能调通），不要直接硬调要求目标页管理权限的接口。例如：
   - `/api/system/options/departments`
   - `/api/system/options/positions`
   - `/api/system/options/roles`
   - `/api/tenant/options/members`
