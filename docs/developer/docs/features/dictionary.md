# 字典管理

字典模块用于维护系统中经常变化的枚举型下拉选项（如性别、邮件来源、业务状态等），避免把枚举值硬编码在前端页面里。

- **菜单**：平台管理 → 字典管理（code：`system_dict`，`route_path = /platform/dictionaries`，组件 `/system/dict/index`）
- **数据表**：`sys_dict_type`（字典类型）、`sys_dict_item`（字典项）

:::note 字典是平台级还是租户级？
在当前实现中，字典管理接口全部带 `Platform: true`（`system:dict:*`），属于**平台统一维护的全局字典**——`sys_dict_type` / `sys_dict_item` 用于全系统共享的标准选项。这与部分国产框架的「每租户独立字典」不同，二次开发时请注意不要默认按租户隔离查字典。
:::

## 1. 核心字段

### 字典类型（`sys_dict_type`）

| 字段 | 说明 |
| --- | --- |
| `code` | 类型编码，业务代码和前端取值用，如 `user_sex` |
| `name` | 中文名称，如「性别」 |
| `display_type` | 前端展示控件类型提示，种子数据中用到 `'segmented'`（分段选择器）和 `'dropdown'`（下拉框） |
| `enabled` | 是否启用 |
| `is_system` | 是否系统内置类型 |
| `remark` | 说明 |

### 字典项（`sys_dict_item`）

| 字段 | 说明 |
| --- | --- |
| `dict_type_id` | 所属字典类型 ID |
| `label` | 显示文本（如「男」） |
| `value` | 实际存储值（如 `male`），同一类型下不允许重复（存活数据维度） |
| `color` | 标签颜色（如 `blue`、`pink`、`green`） |
| `css_class` | 自定义样式类名 |
| `sort` | 显示顺序 |
| `enabled` | 是否可选 |
| `is_default` | 是否默认项 |
| `remark` | 备注 |

## 2. 内置种子字典

引导 SQL（`plugin.sql`）会自动补齐以下两个字典类型及其项（幂等插入，不重复）：

- **`user_sex`（性别，`display_type = 'segmented'`）**：
  - 男 `male`（blue，默认项）
  - 女 `female`（pink）
  - 保密 `unknown`（早期种子为「未知」，引导 SQL 会将其标签更新为「保密」）
- **`mail_source`（邮件来源，`display_type = 'dropdown'`）**：
  - 邀请邮件 `invite`（blue，默认项）
  - 验证码邮件 `verify`（green）

## 3. 接口清单

| 操作 | 方法 | 路径 | 权限要求 | 说明 |
| --- | --- | --- | --- | --- |
| 字典类型列表 | GET | `/api/system/dictionaries` | `Platform` + `system:dict:query` | |
| 新增字典类型 | POST | `/api/system/dictionaries` | `Platform` + `AnyOf: system:dict:create, system:dict:manage` | 兼容旧合并权限码 `system:dict:manage` |
| 修改字典类型 | PUT | `/api/system/dictionaries/:id` | `Platform` + `AnyOf: system:dict:update, system:dict:manage` | |
| 删除字典类型 | DELETE | `/api/system/dictionaries/:id` | `Platform` + `AnyOf: system:dict:delete, system:dict:manage` | |
| 字典项列表 | GET | `/api/system/dictionaries/:id/items` | `Platform` + `system:dict:item:query` | |
| 新增字典项 | POST | `/api/system/dictionaries/:id/items` | `Platform` + `AnyOf: system:dict:item:create, system:dict:manage` | |
| 修改字典项 | PUT | `/api/system/dictionary-items/:id` | `Platform` + `AnyOf: system:dict:item:update, system:dict:manage` | 注意路径不带 `dictionaries` 前缀 |
| 删除字典项 | DELETE | `/api/system/dictionary-items/:id` | `Platform` + `AnyOf: system:dict:item:delete, system:dict:manage` | 同上 |
| 按编码取字典项 | GET | `/api/system/dictionary-values/:code` | **登录即可**（无权限码、无 Platform 限制） | 业务页面、个人资料页等通过它拉取下拉选项 |

:::warning 字典接口是 `AnyOf` 与 `MenuCode` 推导的典型例子
因为 `system:dict:manage` 也在 `AnyOf` 中，按钮同步会同时生成 `system:dict:create` 和 `system:dict:manage` 两个按钮。`system:dict:manage` 的归属页候选为 `[system_dict_manage, system_dict, system]`，最长匹配的 `system_dict` 存在，因此正确挂在字典管理页下。这就是为什么 `internal/menuperm/golden_test.go` 的 `TestGoldenButtons` 要对每个权限码的归属页做金样测试。
:::

## 4. 前端使用建议

- 在表单里拉取选项统一使用 `GET /api/system/dictionary-values/:code`（封装在 `api/system.ts` 中），任何登录用户都能调用，无需额外给普通角色开 `system:dict:query`。
- 字典项的 `color` 可直接传给 Ant Design `Tag` 的 `color` 属性。
- 删除或改值前注意存量数据：字典项的 `value` 往往已经被业务表存成了编码值（或像 `sys_user.gender` 那样通过 `GENDER_CODE_TO_NUMBER` 把 `male`/`female`/`unknown` 映射成 `1`/`2`/`0` 存入 `SMALLINT`），改 `value` 不会自动迁移历史数据，通常只建议改 `label` 或停用旧项。
