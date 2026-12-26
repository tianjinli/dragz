# 会员中心

会员中心是内置的 **C 端会员体系示例插件**（插件 ID `member`），演示了「平台全局会员 + 租户内会员关系 + 等级 + 积分/成长值账本 + 跨插件事件联动」的完整写法。

- **插件元数据**：`Meta{ ID: "member", Version: "0.1.0", NoUninstall: true, DependsOn: ["system"], Order: 200 }`
- **核心特点**：`NoUninstall: true` —— 可以停用（保留数据），但**永远不允许卸载**（UI 不显示卸载按钮，API 调用也会拒绝，因此它的 4 张表不会被 DROP）。
- **默认状态**：出厂未启用（`enabled = false`），需到 `/platform/plugins` 手动启用。

## 1. 两层会员模型

| 层级 | 表 | 说明 |
| --- | --- | --- |
| 平台会员账号（全局） | `member_user` | 一个自然人/C 端客户在平台上的唯一会员账号（手机号、邮箱、昵称、密码、启停状态等，**不归属单一租户**），概念上对应全局的 `sys_user` |
| 租户会员关系（租户内） | `member_tenant_member` | 某平台会员加入了某租户（品牌/店铺），记录该租户内的等级 `level_id`、积分 `points`、成长值 `growth`、启停状态等，受 `tenant_id` RLS 隔离 |

这种「全局身份 + 租户关系」双层结构与系统用户（`sys_user` + `sys_tenant_member`）完全同构：一个客户在不同租户下可以有各自独立的积分、成长值和会员等级。

### 平台会员与第三方身份

`member` 插件管理 `member_user` 时也会处理第三方登录绑定记录与手机号/邮箱唯一性校验：

- 手机号被其它会员占用返回 `40904`（`errors.member.mobile_taken`），邮箱被占用返回 `40910`（`errors.member.email_taken`）。
- 移除或解绑账号的最后一种登录方式会被拦截（`40909`，`errors.member.last_login_method`），防止会员永远无法登录。
- 解绑指定社交绑定使用 `DELETE /api/member/accounts/:id/social-bindings/:bindingId`（平台超管专属，审计 `member.account` / `unbind_oauth`）。

## 2. 会员等级（`member_level`）

| 字段 | 说明 |
| --- | --- |
| `code` | 等级编码，同一租户内不允许重复（冲突错误 `40905` `level_code_exists`） |
| `name` | 等级名称 |
| `min_growth` | 升级所需最低成长值（`>= 0`）；同一租户内存活等级的 `min_growth` 有**唯一索引**（重复报 `40906` `level_growth_exists`） |
| `points_rate` | 积分倍率（字符串形式的小数，如 `"1.50"`，默认 `"1.00"`，校验必须为正/合法数值） |
| `discount_rate` | 折扣率（业务字段，供商城等业务读取） |
| `is_default` | 是否新会员默认等级；数据库部分唯一索引保证**每个租户最多一个默认等级**（并发冲突返回 `40907` `default_level_conflict`） |
| `enabled` | 启用状态；停用某等级后新会员不能落入该等级（`40004` `level_disabled`） |

**默认等级保护**：

- 创建或调整等级时若系统还没有默认等级，相关业务会提示缺少默认等级（`40002` `default_level_missing`）。
- 不能把等级直接「取消默认」而不指定新默认（需调用设为默认接口切换到另一等级）；若等级仍被会员引用或受规则保护，删除/启停受 `level_in_use`（`40902`）、`ErrLevelDefaultConflict` 等规则约束。

## 3. 积分与成长值

### 3.1 人工调整

管理员在会员列表点击调整，调用 `POST /api/member/members/:id/adjust`（权限 `member:user:adjust`，审计动作 `adjust`），请求体字段：

```json
{
  "pointsDelta": 100,
  "growthDelta": 50,
  "remark": "活动补偿"
}
```

- `pointsDelta` 和 `growthDelta` 都是带符号整数（正数增加、负数扣减），**不能同时为 0**（否则返回参数错误 `40001`）。
- 扣减积分时若余额不足会拒绝，返回 `40903`（`errors.member.insufficient_points`）。
- 成功后返回 `{ pointsAfter, growthAfter, levelIdAfter }`，写入 `member_ledger` 流水，并发布事件 `member.points_changed`（payload 含 `points_delta`、`growth_after` 等）；若成长值跨过更高等级门槛，等级随之变动并发布 `member.level_changed`。

### 3.2 商城订单自动累积（事件驱动）

`member` 插件的 `Start` 方法调用 `NewService(ctx, ctx.DB).SubscribeEvents()`，在平台事件总线（`platform/eventbus`）上订阅两个外部主题：

| 订阅主题 | 期望 payload 字段 | 会员动作 |
| --- | --- | --- |
| `mall.order.paid` | `tenant_id`、`member_user_id`、`pay_amount_fen`（单位：**分**） | 按租户比例与等级倍率计算并增加积分、成长值 |
| `mall.order.refunded` | `tenant_id`、`member_user_id`、`refund_amount_fen`（单位：**分**） | 按退款金额回退/扣减相应积分 |

计算公式（`calcEarn`，`amountFen` 为支付金额的分值）：

- 读取当前租户设置 `member.pointsPerYuan`（每元积分，默认 `"1"`）和 `member.growthPerYuan`（每元成长值，默认 `"1"`），可在「租户设置 → 会员设置」按租户覆盖，最小值 `0`。
- `points = floor(amountFen × pointsPerYuan × levelPointsRate / 100)`（其中 `levelPointsRate` 为该会员等级的 `points_rate` 积分倍率）。
- `growth = floor(amountFen × growthPerYuan / 100)`（成长值不乘积分倍率）。
- 根据累计后的成长值查找满足 `min_growth <= growth` 的最高等级（`GetHighestQualifiedMemberLevel`）自动升级/调整。

:::info 跨租户后台事件如何处理 RLS？
`mall.order.paid` 事件由其它进程（如商城服务）发布，消费时不处于 HTTP `Tenant` 中间件的请求上下文里。`member` 的事件处理函数**显式开启带有 RLS 旁路（`ctxkey.WithRLSBypass`）的事务，并在事务内使用 payload 里明确给出的 `tenant_id`** 执行操作。这是后台任务/事件订阅处理多租户数据的规范写法（详见 [跨插件通信](/plugin/communication)）。
:::

### 3.3 账本流水（`member_ledger`）

每次积分/成长值变动（人工调整、订单奖励、退款扣回、入会初始赠送）都会写入一条 `member_ledger` 记录，包含变动前后数值或增量、变动类型/备注、操作人等，通过 `GET /api/member/members/:id/ledger` 查询（复用 `member:user:detail` 权限码）。

## 4. 菜单位置

插件在 `Meta.Menus` 声明 4 个菜单节点：

| code | 名称 | 类型 | 父级 | route_path | 前端 component |
| --- | --- | --- | --- | --- | --- |
| `member` | 会员中心 | directory | `settings` | `/settings/member` | （无） |
| `member_list` | 租户会员 | page | `member` | `/member/list` | `/member/list` |
| `member_level` | 会员等级 | page | `member` | `/member/level` | `/member/level` |
| `member_account` | 平台会员 | page | `platform` | `/platform/members` | `/member/accounts` |

注意「平台会员」挂在 `platform`（平台管理）子树下，**只给平台超管访问**（接口 `Platform: true` 且注释明确说明不生成权限按钮），不进租户套餐；而「租户会员」和「会员等级」在租户内通过权限按钮授权。

## 5. 接口清单

### 5.1 租户会员与等级接口（受权限码保护）

| 功能 | 方法 | 路径 | 权限码 | 挂载菜单 |
| --- | --- | --- | --- | --- |
| 会员分页列表 | GET | `/api/member/members` | `member:user:query` | `member_list` |
| 会员详情 | GET | `/api/member/members/:id` | `member:user:detail` | `member_list` |
| 新增租户会员 | POST | `/api/member/members` | `member:user:create` | `member_list` |
| 修改租户会员 | PUT | `/api/member/members/:id` | `member:user:update` | `member_list` |
| 启停租户会员 | PUT | `/api/member/members/:id/enabled` | `member:user:status` | `member_list` |
| 移出租户会员 | DELETE | `/api/member/members/:id` | `member:user:delete` | `member_list` |
| 调整积分/成长值 | POST | `/api/member/members/:id/adjust` | `member:user:adjust` | `member_list`（AuditAction `adjust`） |
| 查询会员流水 | GET | `/api/member/members/:id/ledger` | `member:user:detail` | `member_list` |
| 等级列表 | GET | `/api/member/levels` | `member:level:query` | `member_level` |
| 新增等级 | POST | `/api/member/levels` | `member:level:create` | `member_level` |
| 修改等级 | PUT | `/api/member/levels/:id` | `member:level:update` | `member_level` |
| 启停等级 | PUT | `/api/member/levels/:id/enabled` | `member:level:status` | `member_level` |
| 设为默认等级 | PUT | `/api/member/levels/:id/default` | `member:level:default` | `member_level` |
| 删除等级 | DELETE | `/api/member/levels/:id` | `member:level:delete` | `member_level` |

### 5.2 平台会员账号接口（`Platform: true`，无权限码按钮，仅超管）

| 功能 | 方法 | 路径 | 审计动作（模块 `member.account`） |
| --- | --- | --- | --- |
| 平台账号分页列表 | GET | `/api/member/accounts` | 不审计（GET） |
| 创建平台会员账号 | POST | `/api/member/accounts` | `create` |
| 平台会员详情 | GET | `/api/member/accounts/:id` | 不审计（GET） |
| 修改平台会员资料 | PUT | `/api/member/accounts/:id` | `update` |
| 修改手机号 | PUT | `/api/member/accounts/:id/mobile` | `update` |
| 启停平台会员 | PUT | `/api/member/accounts/:id/enabled` | `update` |
| 删除平台会员账号 | DELETE | `/api/member/accounts/:id` | `delete` |
| 解绑平台会员社交身份 | DELETE | `/api/member/accounts/:id/social-bindings/:bindingId` | `unbind_oauth` |

## 6. 会员插件发布的领域事件

插件在自己的业务动作后会发布以下事件，其它插件可通过 `eventbus` 订阅（如打通积分商城、消息通知）：

- `member.user_created`：平台会员账号创建
- `member.tenant_joined`：会员加入某租户
- `member.level_changed`：会员等级变动
- `member.points_changed`：会员积分/成长值变动

## 7. 会员插件专用错误码速查

| 业务码 | HTTP | 错误 i18n Key / 含义 |
| --- | --- | --- |
| 40001 | 400 | `errors.member.fields_invalid`：字段非法（如积分与成长值同时调 0） |
| 40002 | 400 | `errors.member.default_level_missing`：未设置默认等级 |
| 40003 | 400 | `errors.member.tenant_required`：缺少租户上下文 |
| 40004 | 400 | `errors.member.level_disabled`：目标等级已停用 |
| 40401 | 404 | `errors.member.not_found`：会员记录不存在 |
| 40402 | 404 | `errors.member.level_not_found`：会员等级不存在 |
| 40901 | 409 | `errors.member.duplicate`：重复数据 |
| 40902 | 409 | `errors.member.level_in_use`：等级已被使用（注意与通用 Protected 同码值，靠 message 区分） |
| 40903 | 409 | `errors.member.insufficient_points`：积分余额不足 |
| 40904 | 409 | `errors.member.mobile_taken`：手机号已被占用 |
| 40905 | 409 | `errors.member.level_code_exists`：等级编码重复 |
| 40906 | 409 | `errors.member.level_growth_exists`：最低成长值门槛重复 |
| 40907 | 409 | `errors.member.default_level_conflict`：默认等级冲突 |
| 40908 | 409 | `errors.member.in_use`：资源被占用 |
| 40909 | 409 | `errors.member.last_login_method`：不能移除最后一种登录方式 |
| 40910 | 409 | `errors.member.email_taken`：邮箱已被占用 |
| 50000 | 500 | `errors.member.failed`：内部处理失败 |

`member_ledger`、`member_tenant_member`、`member_level`、`member_user` 这 4 张表虽然列在 `Meta.DropTables` 中，但由于 `NoUninstall: true` 阻止了卸载路径，正常操作下它们不会被 DROP。所有表启用 RLS 并带 `tenant_id`（`member_user` 例外——它是全局平台会员表，结构详见插件 `migrations/001_init.sql`）。
