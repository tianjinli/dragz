# 后端约定（对齐 Simple Admin）

[English](CONVENTIONS.md) | **中文**

## 分层

- `internal/httpapi` —— 薄处理器（解析请求、写响应）
- `internal/httpapi/logic` —— 业务编排；已迁移模块的处理器不得直接调用 `store`
- `internal/store` —— 通过仓储接口做数据访问；PostgreSQL 实现可以使用 `internal/store/sqlc`
- `internal/pkg` —— 共享的错误、i18n、ctx key、casbin 包装

**铁律：** `logic` 与 `httpapi` 不得 import `internal/store/sqlc`（生成代码必须待在仓储接口后面）。

## 文案与 i18n

**铁律：Go 代码里不写用户可见的字面量。** 每个标签、消息和错误都走 message ID，
并且两份语言文件都要有它。

- store 返回 `internal/store/errors.go` 里的哨兵错误
- HTTP 映射用 `internal/pkg/errors/mapper.go`，返回的是 **message key**，不是散文
- `fail` / `failData` 只接受 i18n key；本地化发生在 `localized()` 里
- 语言文件：`internal/pkg/i18n/locale/{zh,en}.json`；**每个 key 必须在两边都存在**。
  `scripts/check_fail_i18n.sh` 校验传给 `fail`/`failData` 的 `errors.*`
  key、传给 `i18n.StoredMessage` 的 ID 以及 `login_log.reason.*` 的值在 `zh`
  和 `en` 中都存在，所以拼错也不可能把裸 key 发给客户端。
- 优先用 `errors.*` key；带参数的文案用 go-i18n 的 `TemplateData`（例如 `{{.Remaining}}`）
- 放进响应体的东西一律用 `localized(r, ...)`；它要求请求上带着 translator
  （凡经 `kernel.Register` 注册的路由都有）。

### 写入数据库的文案

生命周期长于请求的行（登录日志的失败原因、插件最近一次错误）也不能存渲染好的中文/英文：

- 存 message ID：`"login_log.reason.invalid_credentials"`。
- 带模板数据时存 `i18n.StoredMessage(id, data)`；它会在文本列里写入
  `i18n:{"id":...,"data":{...}}`。
- 读取时用 `localizedStored(r, value)` 渲染。旧版本写下的纯文本原样返回，
  所以这次切换不需要数据迁移。
- 日志、`fmt.Errorf` 包装和其他运维诊断信息保持英文（ASCII），永不本地化 ——
  它们是给开发者看的，不是给用户看的。

### 三层文本：界面文案 / 预设数据 / 管理员内容

同一个句子可能来自三个不同的地方，改文案前先判断它属于哪一层：

1. **界面文案** —— 随二进制发布的 chrome（按钮、表单标签、提示）。走 message key，
   两份语言文件 `locale/{zh,en}.json` 都写，`check_fail_i18n.sh` 校验。
   **不进翻译管理**：翻译管理页没有、也不该有界面文案的入口，改这类文字就是改代码、
   发版本。
2. **预设数据** —— 迁移或插件种子创建的菜单、权限按钮、内置字典类型/条目、角色、部门、
   定时任务、存储配置。中文是**默认语言**，直接存在各自的文本列里；**没有翻译表**
   （原来的 `sys_translation` 与翻译管理页已在 migrations/106 退役）。
   **代码定义实体** —— 菜单页/目录、权限按钮、内置字典类型与条目、`operation.*`
   审计标签 —— 的英文文案放在前端语言包
   （`frontend/admin/src/locales/{zh,en}.json`）里，key 固定为 `menu.<code>` /
   `perm.<code>` / `dict.<code>` / `dict.<type>.<value>` / `operation.*`。
   前端按 `t(key)` 读取，key 缺失时回退数据库里的中文名，所以新种子的行在语言包
   补上 key 之前也能正常显示。改 code 时同一次改动里同步挪 key。
   操作日志的 module/action 文案由 `internal/auditlog` 的内置目录
   （`ModuleLabel` / `ActionLabel`）提供，不查数据库。
   其余（角色、部门、职位、定时任务、存储配置、管理员输入的文本）只存中文原文，
   任何语言下原样展示；语言切换不改写运行时数据。
3. **管理员内容** —— 自定义字典类型与条目（非 `is_system`）、配置项名称/描述、公告
   正文、用户数据：管理员随手新增，没有稳定的实体编码，也不该被语言切换改名，原文
   就是最终值。

判断：**随二进制发布 → key；代码定义的种子实体 → 语言包 key + 库内中文原文；
管理员随时新增 → 纯原文。**

`internal/menuperm` 生成的按钮文案（动作模板 + 名词表）同样属于第 2 层：同步把
中文名写进 `sys_menu.name`，英文文案在前端语言包的 `perm.<code>` key 下，不落库。

### 语言范围：中文 + 英文

产品当前只交付中文和英文两套界面，所以目标语言也只有英语一门：

- `internal/pkg/i18n/languages.go` 的 `targetLanguages` 是**唯一真源**（今天只有
  `"en"`），`Accept-Language` 解析读它；
- 前端语言列表 `frontend/admin/src/constants/locales.ts` 必须与它一致
  （`zh-CN` / `en-US`），主语言标签就是发出去的 `Accept-Language`；
- 未注册的语言请求按中文返回。

真要加第三门语言：`targetLanguages` 加一项 → `locales.ts` 加一项 →
界面文案包另补 `locale/*.json` 与前端 `locales/*.json`，否则该语种界面按中文显示。
预设数据的文案属于界面文案包，不是独立的数据层。

前端文案约定见
[`frontend/admin/README_CN.md`](../../frontend/admin/README_CN.md#国际化i18n)。

## 数据访问（sqlc）

- 引擎：目前**只支持 postgresql**（`sqlc.yaml`）
- **业务 SQL 只写在 `queries/*.sql` 里** —— 跑 `sqlc generate`；不要在
  `internal/store/*.go` 里内嵌 `SELECT`/`INSERT`/`UPDATE`/`WITH` 字符串字面量
  （生成的 `sqlc/` 除外）
- **非 sqlc 的 SQL（动态 SQL、`bootstrapStatements`、jobs 清理等）一律放包内 `sql/*.sql`**：
  `internal/store/sql/`、`internal/jobs/sql/`、`internal/jobs/runner/sql/`。每条语句用
  `-- name: X` 块声明，Go 代码里 `sqlQuery("X")` 取用（各包 `sql_loader.go` 用 `go:embed`
  加载）。名字缺失或重复**启动即 panic**；`TestSQLQueriesDefined` 保证调用点与定义同步。
  **不要再往 Go 代码里写反引号 SQL 字面量**——`const`/`var` 声明也算内嵌。
- `sqlQuery` 场景允许的动态形态只有两种：① `.sql` 里写 `%s` 模板、调用点
  `fmt.Sprintf`（如 cutoff 清理、`columnEnabled` 的动态表名）；② 整体留在代码里的
  配置驱动拼接器（现存仅 `dict_refs.go` 与 `jobs/storage_orphans.go` 两处，新增必须在
  代码注释里写明理由）。别用字符串 `+` 拼接 SQL 片段。
- `bootstrapStatements` 的语句文本在 `internal/store/sql/plugin.sql`（清单本身是
  `var bootstrapStatements = []string{ sqlQuery(...) … }`）；往清单里加语句时同步加
  `-- name:` 块。
- `schema/tables.sql` 是 `migrations/` 跑完之后的 sqlc 快照。改列的迁移要在同一次改动里更新这个文件。
- 表命名：`sys_*` 是核心基线拥有；编译期插件自有表用 `<插件id>_*`（如 `member_user`、`member_level`），不带 `sys_`；历史外置的 `sys_notice*` 是过渡期例外。`cmd/new-plugin` 生成的占位表也遵循 `<id>_item`。
- 自由文本的「备注」列一律叫 **`remark`**，不叫 `description`（`sys_position`、`sys_department`、`sys_config`、`sys_plan`）。API/JSON 字段跟列名走。旧库由 `migrations/026_rename_description_to_remark.sql` 改名，同一条语句也放在 `bootstrapStatements` 开头，升级时不必手工 `psql`。
- 名叫 `is_*` 的标志是 **BOOLEAN**（`DEFAULT FALSE`），不是 SMALLINT 0/1。SQL 谓词用 `TRUE`/`FALSE`。启停列（用户、角色、租户、任务等上的 `enabled`）以及其它非 `is_` 布尔（`managed`、`success`、`must_change_password` 等）也是 **BOOLEAN**；`migrations/027_is_columns_to_boolean.sql` 及后续迁移负责转换存量库。
- `tenant_id BIGINT NOT NULL` 不设列默认值。`app_fill_tenant_id` 触发器只补 NULL/0，所以 `DEFAULT 1` 会把别的租户的写入静默送进租户 1。种子数据写明租户；`migrations/029_drop_tenant_id_default.sql`（以及插件迁移 `004`）去掉旧默认值。
- 新增另一种数据库：见 [NORMS_GAP_CN.md](NORMS_GAP_CN.md) 的 playbook —— 不要重写业务逻辑

### 核心迁移

- 文件在 `migrations/NNN_name.sql`。`NNN` 是三位且唯一；`scripts/check-migrations.sh` 拒绝重复前缀。字典序就是执行顺序。
- `admin-api` 启动时执行尚未记录的文件，把 `version` 和 SHA-256 写入 `schema_migration`。已执行的文件不再改；要修就新加一个文件。校验和不符就拒绝启动。
- 对已经有 `sys_user`、但账本还是空的库，第一次启动把二进制里的全部文件盖章为已执行，不重放。重放会把删数据的语句再跑一遍。没有核心表的库才会逐个执行。每个文件自己带 `BEGIN`/`COMMIT`，并且保持幂等：提交成功、记账之前进程挂了，下次会重跑这一个文件。
- Postgres 镜像里烘焙了同一批文件，空卷在应用启动前就是完整的。应用随后给账本盖章。`jobs-runner` 不跑这些文件；先起 `admin-api`。
- `bootstrapStatements` 仍在每次启动时重放幂等修补。新表和新列写进新的迁移文件和 `schema/tables.sql`，不要再加进这份清单。退役种子行仍由 `retiredModuleStatements` 删除，因为盖章过的库不会重放当初负责删除的那个文件。

### 软删除与业务键

- 删除一律是软删除：业务表都有 `deleted_at`，所有读取都带 `deleted_at IS NULL`。
- 所以业务键（`code`、`username` 等）**只在存活行之间唯一**：用
  `CREATE UNIQUE INDEX uk_x ON t (key) WHERE deleted_at IS NULL`，**不要**用
  `UNIQUE` 表约束。普通约束会让已删除行继续占着键，「删掉再建一条一样的」就会
  报唯一键冲突。Postgres 没法把这种部分唯一写成表约束，所以这些索引和其它
  `CREATE INDEX` 放在一起；存量库由 `internal/store/plugin.go` 的
  `bootstrapStatements` 先 DROP 旧约束再建索引。
- 对 SQL 的影响：这些表上的 `ON CONFLICT (key)` 不再能推断出索引，要么写
  `ON CONFLICT (key) WHERE deleted_at IS NULL`，要么「先复活再插入」
  （见 `queries/menu_buttons.sql`）。
- `sys_file` 保留普通 `UNIQUE (storage_id, object_key)`：它的删除是带恢复的回收站，
  恢复回来的文件不能和期间被复用的 key 撞车。
- 种子数据是**显式 id** 插入的（`migrations/001_system_init.sql`），序列因此停在
  初始值；`seedStatements` 每次启动把所有自增序列拉到 `MAX(id)` 之上，否则 UI 建的
  第一条就会撞种子行（`sys_x_pkey`）。

## 鉴权

- Casbin 策略：`(roleId, permissionCode, access)`
- 启动时重新加载；角色授权变更后经 `app.Context.AfterRoleGrantsChanged` 重载；
  插件**启用和停用**时都要重载（停用插件的码必须立刻离开 enforcer）。
- 权限缓存在 Redis 里，按用户 id 作 key
- 访问 JWT 携带 `token_version`；强制下线 / 改密会踢 DB 版本号，使已签发的访问令牌失效

## 权限按钮（接口权限）

每个权限码都是 `sys_menu` 里 `type = 'button'` 的一行。没有独立的权限表，也没有第二棵授权树。

- **一码一按钮。** `sys_menu.code` 存权限串（`system:user:create`）。
  `sys_menu.permission` 已删除：它从来没被填过，也从来没被读过。页面码
  （`system_user`）和权限码不可能撞车，因为冒号是 `validateMenu` 里的严格判别符：
  按钮码必须含冒号，其他类型必须不含。
- **目录/页面编码是稳定标识。** 管理后台在新建时从路由路径推导 `sys_menu.code`；
  编辑时编码锁定（与内置字典 type code 相同规则），路径或显示名变更不会让
  `menu.<code>` 翻译和插件归属跟着搬家。
- **路由表是唯一真源。** `plugin.Route.Permission` / `AnyOf` 声明权限码；
  启动同步（`store.SyncPermissionMenus`，由 `internal/menuperm` 驱动）在所有插件
  迁移跑完后，为每个码 upsert 一个按钮。所以新增一条路由，权限就可以被授予，不需要改 seed。
- **归属与可编辑。** `parent_id`、`method`、`path`、`plugin_id` 和 `code`
  归同步所有。管理员可以改 `name`、`sort` 和 `enabled`；
  `store.lockManagedMenuFields` 会覆盖其余字段，`DeleteMenu` 直接拒绝这些行。
  `enabled` 是启停开关：列表开关对所有存活行都可切换，它只把节点从侧边栏树里隐藏，
  永远不会吊销权限。`visible` 是独立的“侧边栏显示”开关（执行日志等隐藏页依赖它），
  侧栏查询要求 `enabled = TRUE AND visible = TRUE`，两者任一关闭都只影响展示，不影响权限。
  `enabled` 开关不联动 `visible`：重新启用一个曾随停用被隐藏的菜单时要把 `visible` 一并打开
  （092 已修复历史数据）。分别通过 `PUT …/enabled` 与 `PUT …/visible` 切换。
- **`sys_menu.managed` 是归属标记。** 路由表声明的每个码，同步都写 `1`；
  管理后台写入 `0`（列默认值）。只有 `managed = 1` 的行会被锁定，也只有它们会被退役，
  这正是管理员手工建一个权限按钮、下次启动不会被删掉的原因。手工按钮的码后来出现在
  路由表里时，会被同步接管（`managed` 翻成 1），因为码归路由表所有。手工按钮就是普通行：
  编辑、停用、删除都可用，其 type 被钉死为 `button`，所以永远不会变成页面。
  它的码是前端或外部服务可以校验的东西；它本身不授予任何接口，因为守卫读的是路由声明的码。
- **父级解析是推导出来的。** `system:dict:item:create` 沿
  `system_dict_item` → `system_dict` 往上走，取存在为真实菜单的最长候选，
  所以只有例外才需要 `Route.MenuCode`。*核心*路由解析不到会启动失败；
  插件路由会跳过，直到它的迁移建出页面（启用时会重跑同步）。
- **授权跟着码走。** `/api/auth/codes` 和 Casbin 策略查询都读
  `sys_role_menu JOIN sys_menu WHERE type = 'button'`，并按
  `(plugin_id = '' OR 插件已启用)` 过滤，和菜单树完全一致。这个过滤条件里
  故意不含 `enabled` —— 它只负责把节点从侧边栏隐藏，撤销权限要通过删除授权来表达。
  停用插件的码随页面一起消失。
- **退役是软删除。** 同步所有的按钮，路由消失时会被软删除并停用，但它的
  `sys_role_menu` 行保留：加回路由就能恢复授权。upsert 总会清掉 `deleted_at`，
  但只有墓碑会以启用状态复活 —— 存活行保留管理员设置的 enabled，因为启停只是显示偏好，
  权限查询已经不再读它。
- **历史升级。** `store.migrateLegacyAPIPermissions` 把 `sys_api_permission`
  拷成按钮、把 `sys_role_api_permission` 拷进 `sys_role_menu`，然后在一个事务里
  drop 掉三张旧表。它由 `to_regclass('public.sys_api_permission')` 守卫，
  所以只跑一次，之后是 no-op。属于已删除模块的码也会被拷过去，随后被
  `Seed` 的退役模块清理再删掉，清理紧跟在 `Bootstrap` 之后。
- **前端门控刻意做得粗。** 菜单/公告/钩子/接口用单个 `system:xxx:manage` 码
  覆盖新增、修改和删除，因为路由表就是这么声明的。不要在 UI 里发明
  `:create` / `:delete` 字面量；它们永远不会被授予。

## status 字段语义

同名 `status` 有两种含义，写代码前先确认属于哪一种：

| 类别 | 字段 | 语义与约束 |
|---|---|---|
| 启停开关（`enabled` 布尔） | user、role、department、position、menu、dict_type、dict_item、storage_config、tenant、tenant_member、plan、scheduled_job、auth_provider | `FALSE` 停用 / `TRUE` 启用。HTTP API 用 JSON 字段 `enabled` 与 `PUT …/enabled`；列表筛选用 `?enabled=true|false`。job 与 auth_provider 默认停用，其余默认启用 |
| 生命周期（字符串） | file（pending/ready/failed/recycled/purged）、notice（draft/published/revoked）、tenant_invite（pending/accepted/revoked/expired）、mail_log（sent/failed/skipped）、subscription（trial/active/overdue/cancelled） | 092/055 的 CHECK 兜底，禁止写入未知值 |

同一个“停用”的效力并不相同，必须按实体理解：

- 菜单：只隐藏侧栏，不回收权限；权限码查询刻意不过滤 `enabled`。
- 角色：立即从权限码查询中消失，等同于收回该角色。
- 岗位：只是**可授性开关**。停用后不能再分配给新成员或新邀请，但已经在岗的
  成员保留：成员列表与个人资料照常显示该岗位并标注「已停用」。岗位不承载权限，
  所以停用不回收任何权限；删除仍要求引用数为 0（含已停用成员）。
- 字典项：被业务数据引用时禁止停用；字典类型停用同样会校验其所有在用值。
- 字典类型：停用后消费者拿不到任何选项。
- 定时任务：只停止定时触发，手动执行仍然允许。
- 存储配置：默认后端不能停用，停用的后端也不能被设为默认；切换默认与启停是独立接口。
- 租户：`enabled = FALSE` 后成员无法进入。
  订阅进入 `cancelled` 会挂起租户；回到 `active`/`trial` 会恢复 `enabled = TRUE`。
- 平台用户 vs 租户用户：租户视图的用户列表只列“活跃成员”（`sys_tenant_member.enabled = TRUE`），
  禁用成员请在租户用户里查看和恢复；账号级的 `sys_user.enabled` 是全局状态，不能用来代替成员启停。
- 账号命名（界面层，2026-12-25 统一）：按「范围（平台 / 租户）+ 身份（用户 / 会员）」四个概念，
  `sys_menu.name` / 界面文案与底层术语的对应关系如下。底层表名、权限码、路由与错误 key 保持稳定：

  | 界面名 | 中文默认 / 英文 key | 实体 / 表 | 归属目录 |
  |---|---|---|---|
  | 平台用户 | `用户管理`→`平台用户` / `menu.system_user` | `sys_user` | 平台管理 |
  | 租户用户 | `租户成员`→`租户用户` / `menu.system_member` | `sys_tenant_member` | 租户中心 |
  | 平台会员 | `会员账号`→`平台会员` / `menu.member_account` | `member_user` | 平台管理 |
  | 租户会员 | `会员管理`→`租户会员` / `menu.member_list` | `member_tenant_member` | 租户中心 → 会员中心 |
  | 租户中心 | `系统管理`→`租户中心` / `menu.settings` | `sys_menu (code=settings)` | 顶级目录 |

  会员中心（`member` 目录）并入租户中心下成为二级目录；`platform_tenants`（「租户管理」页面）仍指
  平台超管管理各个租户，故顶级目录改称「租户中心」以免重名。存量库的改名与归属由
  `bootstrapStatements` 的 `UpdateAccountNamingMenus` / `ReparentMemberDirectory` 幂等完成，
  新库由插件 `Menus` 声明 + 种子语句直接落地；`001_system_init.sql` 已盖章，不修改。
  社交配置（系统设置 → 社交配置）的「适用账号」同口径：`user_type='admin'` 显示为「平台用户」
  （对应 `sys_user`），`user_type='member'` 显示为「平台会员」（对应 `member_user`）；存值不变。

菜单 `enabled` 不是安全边界。需要真正阻断接口访问时，删除角色授权或删除用户/成员，而不是只关菜单。

## 接口契约

- 手写 `api/desc/all.api`；不需要 goctl 代码生成
- 入口：`api.RegisterRoutes`
- 存活：`GET /api/health`；就绪：`GET /api/ready`（DB + Redis）
- **安全响应头**：所有路由都经 `kernel.securityHeaders` 包裹，连 401/404 也带 `X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`（同源 PDF 预览必须可用）与 `Referrer-Policy: strict-origin-when-cross-origin`。SPA 外壳的完整策略（CSP、`frame-ancestors 'none'`、`Permissions-Policy`）由 nginx 下发（`deploy/docker/nginx.admin*.conf`）；新头加在那里，不要加在 handler 里。
- **改路由必须同步金样**：新增/删除/修改任何路由（含 `Platform` 标记、权限码、方法、路径）都要在
  `internal/kernel/testdata/routes.golden` 加/改对应行——auth 列写 `platform` / 权限码，无权限写 `-`；
  然后跑 `go test ./internal/kernel -run TestRoutesGolden`。漏同步会让 CI 的金样测试直接失败。
  金样文件保持 **LF** 行尾，不要让编辑器引入 CRLF。

## 前端边界

- **access token 只存内存**。`stores/access.ts` 持久化权限码，但绝不持久化令牌；兄弟标签页通过 `BroadcastChannel`（`utils/auth-sync.ts`）共享。不要把它加回 `partialize`。
- **刷新是跨标签页串行的**。`/auth/refresh` 严格轮换 refresh cookie，复用即撤销整族，所以 `acquireAccessToken` 先抢一个短期 `localStorage` 锁再调用。采纳对端令牌必须不回发（`adoptAccessToken`），否则两个标签页会无限乒乓。
- **`hasAccessByCodes` 只是 UI**。没有通配符：超管走 `isSuperAdmin`。永远不要把它当鉴权。
- **登录锁是 UX，不是边界**。存在 `sessionStorage`，可被清掉；真正的防线是服务端限流。
- **没有数据一律显示 `—`，不留空白**。列表天然满足：`normalizeListColumns` 会把**所有**列的 render（含自定义 render）过一遍 `utils/display.ts`；详情视图要自己调 `displayText` / `EMPTY_CELL`。空白单元格会被读成渲染故障，而不是「没有值」。

## 定时任务（asynq）

- **配置**：`sys_scheduled_job` 是**平台级目录**（无 `tenant_id`、无 RLS），仍是管理后台的唯一真源
- **执行**：`cmd/jobs-runner` 跑 asynq Server + Scheduler（Redis）。所有 handler 进 `platform` 队列；触达租户表的维护任务用 RLS bypass，一次清理全部租户
- **API 进程**：`admin-api` 只经 asynq Client 入队手动执行，并递增 Redis 键
  `jobs:scheduler:epoch`；没有 15 秒一次的 DB 轮询
- **日志**：`sys_scheduled_job_log` 亦为平台级（无 `tenant_id`），由 jobs-runner 在每次尝试后写入。
  定时触发在上一轮仍活跃时不会再次入队，这种跳过只记日志和指标，不写执行日志。
  手动执行不加这把锁
- **同步**：持有调度锁的副本每 2 秒看一次 epoch，有变化就对账；
  每 60 秒再全量对账一次。旧的 `scheduler:reconcile` 任务若被非 leader 取走，
  会延迟 1 秒重新入队给 leader
- 定时任务、公告与文件上传恒为开启，不再有功能开关拦截

## 配置

- `Database.Driver` 默认 `postgres`（目前唯一支持的驱动）
- 生产环境密钥不得使用开发默认值；见 `config.Validate` 和 `etc/admin-api.example.yaml`

## 插件（运行时启停）

分层：`plugins/ → platform/ → kernel/`。依赖只能单向；
`scripts/check-imports.sh` 强制执行。

- **注册是编译期的。** `plugins/all/all.go` 是唯一的开关。没有热加载：
  启用插件改变的是行为，不是二进制。
- **import 边界。** `internal/pluginstate` 是中立的边界包（只依赖标准库），
  它之所以存在，是因为 `internal/plugin` import 了 `internal/app`；
  `app` 和 `store` 永远不得 import `internal/plugin`。
- **出厂即暗。** 新编译进来的非内置插件以 `enabled = is_builtin` 插入，
  所以它默认停用、迁移不跑，直到管理员在 系统设置 → 插件中心 里启用。
- **内置插件不能停用。** `system` 在插件目录同步、内存快照以及
  `UPDATE ... WHERE is_builtin = FALSE` 守卫里都被强制为启用。
  因此 `/api/health` 和 `/api/ready` 永远不会 404。
- **停用意味着 404，不是 403/503。** 路由闸门位于认证**外层**，所以匿名调用者拿到的响应
  与路径不存在时完全一样。`rest.WithNotFoundHandler` 对未匹配路径渲染同一个信封。
- **菜单在服务端裁剪。** `sys_menu.plugin_id`（`''` = 核心）在两个递归菜单查询里
  与 `sys_plugin.enabled` join，所以停用插件会带走整棵子树，也没有孤儿被提升成根。
  两个查询还都过滤 `type <> 'button'`，所以权限按钮永远不会进入侧边栏。
- **停用和卸载是两种操作。** `Disable` 只翻开关：不跑 DDL、不丢数据、即时可回。
  `Uninstall` 是破坏性的，只对已停用的插件开放；它在一个事务里 drop 掉
  `Meta.DropTables`、插件的 `sys_menu` 行（页面和按钮）、它的 `sys_plugin_migration`
  行和 `sys_plugin` 行。插件仍编译在二进制里，所以下次启动会以停用状态重新插入，
  启用时重放迁移 `001`。表名是被插值进 `DROP TABLE` 的，所以任何 DDL 执行前
  都要用 `^[a-z][a-z0-9_]{0,62}$` 校验 —— schema 限定、引号和大小写都会被拒绝。
- **每个副本都有自己的快照。** `Enable`/`Disable` 只重载处理请求的那个副本；
  `admin-api` 还跑着 `plugincenter.Watch`，每 5 秒重读一次 `sys_plugin`，
  让其他副本不重启也能收敛。最坏情况下陈旧一个周期。轮询是刻意的选择：
  go-zero 的 redis 客户端没有提供 subscriber，而每插件一行的查询比多一条连接
  加重连/丢消息处理更划算。

### 启动 DDL 与迁移

- 插件表（`sys_plugin`、`sys_plugin_migration`）和 `sys_menu` 的
  `plugin_id`、`method`、`path` 列，由 `store.PluginRepository.Bootstrap`
  在每次启动时执行的**运行时 bootstrap DDL** 创建。这是刻意的：Postgres 镜像只在
  空 PGDATA 上跑 `migrations/*.sql`，所以新增一个迁移文件会让每个已存在的库
  都要手工 `psql` 一次。
- 其余一切归 `queries/*.sql`（业务 SQL）或插件自己的 `migrations/NNN_*.sql`。
- **移除一个模块**意味着三件事：删它的代码、删它的 seed 文件、
  把它的行加进 `internal/store/plugin.go` 的 `retiredModuleStatements`。
  最后一步才是清理已经初始化过的库 —— 删 seed 文件只影响空卷。

### 插件迁移

- 位置：`plugins/<id>/migrations/NNN_name.sql`，用 `go:embed` 内嵌。
  `NNN` 恰好三位数字，所以字典序即数字序。
- **只增不改。** 每个已应用文件的 SHA-256 会被记录；改动已应用的文件会让下次启用
  直接失败关闭（`ErrChecksumMismatch`）。修复方式是加一个新文件。
  破窗手段是还原原文件或手工删掉记账行。
- **一个文件 = 一个事务**，连同它的 `sys_plugin_migration` 行。
  失败只回滚该文件，所以下次启用从这个文件续上。
- 一个文件可以含**多条语句**（不带绑定参数执行，这让 pgx 走 simple protocol），
  但不得含 `$1` 这类占位符。
- 插件自己的菜单写在 `Meta.Menus` 里，不从迁移插入。`Code` 是唯一键、全表唯一；
  id 由平台分配，插件既不预留也不写。插件不再声明的菜单被同步软删，授权保留以便复活。
- 所有 schema 变更都由会话级 `pg_advisory_lock` 串行化
  （bootstrap、seed、目录同步、启动迁移、启用、停用）。
- **`admin-api` 是唯一的迁移执行者。** `jobs-runner` 必须在它完成启动之后再启动。

### 跨插件通信

- 插件禁止互 import（`scripts/check-imports.sh`）。
- 异步通知用 `platform/eventbus`（挂在 `app.Context.Bus`）；同步能力走 platform / `app.Context` 共享依赖。
- 新建官方插件可用 `go run ./cmd/new-plugin -id ...`（见 `PLUGIN_CN.md`）。

### 停用

停用只翻开关：从不跑 DDL，从不删行。表和迁移记账都留着，
所以重新启用是即时且无损的。卸载（drop）和 down 迁移不在范围内。

### 已知限制：多副本

启用状态快照是每进程一份。当 `admin-api` 有多个副本时，在 A 副本上的开关
会让 B 副本继续用陈旧的闸门判定，直到重启（菜单读的是数据库，所以是一致的，
这让不一致变得可见）。目前假设单副本；升级路径是 Redis pub/sub 失效通道，
或者由闸门读取一个短 TTL 的 Redis key。
