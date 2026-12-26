# 定时任务全解

dragz 的定时任务与异步队列采用 **Asynq（基于 Redis）+ robfig/cron v3** 组合，核心职责划分非常清晰：

- **`admin-api` 只负责管理配置和入队触发**，不在 HTTP 进程里跑 Cron 调度循环（多副本部署下避免重复调度）。
- **`jobs-runner` 是独立的常驻进程**，负责 Cron 触发调度、领导者选举、消费 Asynq 队列并执行白名单处理器。

## 1. 进程与配置

入口：`backend/cmd/jobs-runner`（本地配置 `backend/etc/jobs-runner.yaml`）。

### 1.1 启动顺序与共享配置约束

1. **必须在 `admin-api` 之后启动**：插件表结构迁移由 `admin-api` 启动时执行，`jobs-runner` 启动时不负责插件表迁移，提前启动可能因为表不存在而报错。
2. **`Asynq.Location` 时区必须一致**：`admin-api`（入队手动执行/计算预览）和 `jobs-runner`（调度触发）必须使用相同的 IANA 时区名（例如 `"Asia/Shanghai"`）。
   - 配置结构在 `internal/config/config.go` 的 `AsynqConf.Location`（`json:",optional"`）。
   - 为空时 `SchedulerLocation()` 返回 `nil`（回落到进程本地时区），非法时区名在启动时报错（`time.LoadLocation` 失败）。
3. **本地示例配置关键值**：
   - `Host: 127.0.0.1`、`Port: 8890`（本地默认只监听回环地址，健康/指标端口与业务 API 分离）
   - `Asynq.Concurrency: 10`、`Asynq.Queues: { platform: 10 }`、`Asynq.ShutdownTimeoutSeconds: 60`
   - `Metrics.Enabled: true`（默认示例给 `jobs-runner` 开了指标）

### 1.2 内置健康与监控端点（jobs-runner 自身 HTTP 服务）

代码位于 `backend/internal/jobs/runner/server.go`：

| 端点 | 说明 |
| --- | --- |
| `GET /api/health` | 进程存活探针 |
| `GET /api/ready` | 就绪探针，返回体中除基础状态外还包含 **`schedulerLeader`**（本实例当前是否是调度领导者）和 **`timezone`**（调度使用的时区） |
| `GET /api/metrics` | 指标端点（需 `Metrics.Enabled: true`），包含进程/HTTP 指标以及一组丰富的调度与队列指标（见第 6 节） |

## 2. 数据表与种子任务

- **任务定义表**：`sys_scheduled_job`（`handler` 名称、`cron` 表达式、`payload` JSON 参数、`enabled` 启停、超时/并发策略字段等）。
- **执行日志表**：`sys_scheduled_job_log`（每次触发的状态、输出文本、错误信息、耗时、触发方式手动/调度等）。

### 2.1 种子任务

数据库初始化了 ID 为 **1–5 和 7** 的内置任务（种子示例）：

| 种子 ID | 处理器 `handler` | 默认参数（`payload`） | 默认 Cron / 说明 |
| --- | --- | --- | --- |
| 1–5 | 各 `cleanup.*` 清理处理器（refresh token、审计日志、失败上传、存储测试文件、孤儿文件） | 见第 4 节各自默认保留期 | 清理过期数据 |
| `7` | `notice.publish_due` | — | **`0` 省略、精确 Cron 为 `* * * * *`（每分钟执行）**，任务名「自动发布到期公告」，用于把到点的待发布草稿公告转为已发布 |

你可以在「平台管理 → 定时任务」（`/platform/jobs`）页面新增、修改 Cron、启停、手动「立即执行」和查看每个任务的执行日志。管理端所有 `/api/system/jobs` 接口都是 `Platform: true`（超管专属）。

## 3. Cron 表达式与月末 `L` 扩展

解析逻辑位于 `backend/internal/jobs/cron.go`：

- **标准 5 段 Cron**：分、时、日、月、星期（`ParseSchedule` 使用 robfig/cron 标准 5 段解析器）。
- **支持月末 `L`**：支持在「日」字段使用 `L`（每月最后一天）。
  - 约束：使用 `L` 时**另一个日期相关字段（星期字段）必须为通配符 `*`**，否则报歧义错误（避免「最后一天且周一」这种永不命中的语义）。
  - `RequiresLastDay(expression)` 判断该表达式是否需要月末特判。
  - `SchedulerCron(expression)` 把 `L` 改写为普通调度器可理解的 **`28-31`** 区间返回给 robfig/cron 注册；随后 `jobs-runner` 在真正触发那一刻用 `IsLastDayOfMonth(t)`（判断明天是否为下个月 1 号）过滤掉非月末的那几天。

## 4. 7 个白名单处理器（`AllowedHandlers`）

源码：`backend/internal/jobs/handlers.go`。

:::warning 处理器名称必须命中白名单
任务行是数据库里的数据，因此 `handler` 列**绝不能**被拿来反射调用任意函数名。`HandlerAllowed` 强制校验 `AllowedHandlers` 白名单，不在名单里的值拒绝保存/执行，防止后台越权代码执行。所有任务都通过 `QueueFor(handler)` 固定进入 Asynq 的 **`platform` 队列**。
:::

所有处理器的 `payload` 都解析为一个统一的 JSON 结构（字段不用的忽略），并做**服务端边界钳制**——即使有人在数据库里手改 payload 塞了极端值，也不会一条 SQL 把整张表删光：

- `retentionDays`：若 `<= 0` 回落为 `30`，若 `> 3650`（10 年）直接返回错误拒绝执行。

| 处理器名称 | 功能说明 | 参数与默认值 / 上下限 | 执行上下文 |
| --- | --- | --- | --- |
| `cleanup.refresh_tokens` | 清理过期/失效的 Refresh Token | `retentionDays` 种子默认 `7` | `runPlatformScope`（开启 RLS 旁路事务） |
| `cleanup.audit_logs` | 清理过期操作日志与登录日志 | `retentionDays` 种子默认 `180` | 同上 |
| `cleanup.failed_uploads` | 清理上传失败残留的文件记录/对象 | `retentionDays` 种子默认 `7` | 同上 |
| `cleanup.storage_test_files` | 清理存储连通测试产生的 `_storage-test/` 前缀文件 | 使用 **`retentionHours`**（种子默认 `1` 小时；代码内若为空默认 `24`，上限 `168` 小时） | 同上 |
| `cleanup.orphan_files` | 清理无任何业务引用的孤儿文件 | `maxFiles` 单次上限 `5000`（种子 `1000`），`graceDays`（宽限期，默认 `7` 天），`recycleDays`（回收保留天数，默认 `30` 天） | 同上 |
| `cleanup.job_logs` | 清理历史任务执行日志自身 | `retentionDays`（受全局 `30` / `3650` 规则钳制） | 同上 |
| `notice.publish_due` | 自动发布已到发布时间的公告 | 无时间参数；执行前检查 `sys_plugin` 中 `notice` 是否处于 `enabled = true`，未启用直接跳过（停用插件不干活） | 同上 |

`runPlatformScope` 为什么要包一层 `ctxkey.WithRLSBypass`？因为清理语句没有具体的单个租户 ID，而目标表启用了 FORCE RLS；不带旁路的普通连接在清理时会匹配 0 行（表面成功、实际什么都没清）。

### 扩展自定义处理器（二次开发）

当前 `RunHandler` 是一个硬编码 `switch job.Handler` 的集中分发器（接收 `ctx`、`env HandlerEnv{DB, Repo, Secrets, Tenants}` 和 `job store.ScheduledJob`，返回 `(output string, err error)`）。如果你要写新的清理/同步任务：

1. 在 `AllowedHandlers` 列表中登记你的新处理器名（建议 `<domain>.<verb>` 格式）。
2. 在 `RunHandler` 的 `switch` 中增加 `case`，复用 `runPlatformScope` 或按指定 `tenant_id` 开启事务，解析并校验 `payload` 参数，返回简明的中文/英文摘要文本作为 `output`（会写入执行日志表）。

## 5. 调度器运行机制（`internal/jobs/runner`）

### 5.1 领导者选举（Leader Election）

`jobs-runner` 支持多副本部署，但同一时刻**只能有一个 Cron 调度者**负责往 Asynq 投递周期任务，避免重复执行：

- 通过 `leader.go` 实现领导者锁；非 Leader 副本只待命并周期性参与竞选/对账（reconcile）。
- 可通过 `/api/ready` 返回的 `schedulerLeader` 和 Prometheus 指标 `dragz_job_scheduler_leader` 观察谁是当前 Leader。
- `reconcile`（对账循环）定期把数据库 `sys_scheduled_job` 中启用任务的期望 Cron 集合与实际注册进内存 Cron 调度器的任务对齐（改配置无需重启进程即可生效）。

### 5.2 并发与执行策略

- **防重入（Overlap Prevention）**：同一任务上一次还没执行完，下一次触发会被跳过并计数（指标 `dragz_job_overlap_skipped_total`），`policy_test.go` 对此策略有覆盖。
- **手动执行与立即执行**：前端点击「执行」调用 `POST /api/system/jobs/:id/run`（权限 `system:job:run`），`admin-api` 只往 Asynq `platform` 队列塞一个任务消息并返回，真正的 Handler 执行发生在 `jobs-runner` 的消费 worker 里。
- **输出与错误截断**：
  - 成功输出（`output`）最多保存 **64 KiB**，超长截断防止撑爆 TEXT 列。
  - 错误信息最多保存 **4000 字符**。
- **优雅停机**：收到退出信号后按 `Asynq.ShutdownTimeoutSeconds`（示例 60 秒）等待正在运行的任务收尾，不再接收新任务。

## 6. 调度器与队列监控指标

`jobs-runner` 的 `/api/metrics` 在标准 HTTP 指标之外额外暴露以下 Prometheus 文本格式指标（自研文本格式输出，不依赖 prometheus client SDK）：

| 指标名 | 类型/标签 | 含义 |
| --- | --- | --- |
| `dragz_job_executions_total` | counter，`handler`, `trigger`, `result` | 按处理器、触发来源（cron/manual）、结果统计执行次数 |
| `dragz_job_duration_seconds_sum` / `_count` | summary 计数对 | 任务执行总耗时与次数（可算平均耗时） |
| `dragz_job_executions_in_flight` | gauge | 当前正在执行的任务数 |
| `dragz_job_scheduler_leader` | gauge | 本实例是否为调度领导者（1 是 0 否） |
| `dragz_job_scheduler_reconciles_total` / `dragz_job_scheduler_reconcile_failures_total` | counter | 任务定义对账次数与失败次数 |
| `dragz_job_overlap_skipped_total` | counter | 因上一次未执行完而跳过的次数 |
| `dragz_asynq_queue_tasks` | gauge，`queue`, `state` | Asynq 队列中各状态任务数：`pending`、`active`、`retry`、`scheduled`、`archived`（进入 archived 说明重试耗尽需人工关注） |
| `dragz_asynq_queue_latency_seconds` | gauge | 队列中等待任务的处理延迟 |
| `dragz_asynq_queue_scrape_error` | gauge | 采集队列指标本身是否出错（1 表示 Redis/Asynq 查询异常） |

## 7. 常见问题排查

- **任务配了 Cron 一直不跑**：确认 `jobs-runner` 进程已启动且在 `admin-api` 之后启动；查 `/api/ready` 的 `schedulerLeader` 是否为 true（多实例集群里非 Leader 不调度属正常）；确认任务行 `enabled = true` 且 Handler 在白名单内；检查 `Asynq.Location` 时区是否与你预期一致。
- **手动执行按钮点了没反应**：`admin-api` 只入队，如果 `jobs-runner` 没启动或 Redis 连接配置与 `admin-api` 不一致，任务会堆在队列里无人消费。查 `dragz_asynq_queue_tasks{state="pending"}` 是否持续上涨。
- **公告到期没自动发布**：检查 `notice` 插件是否启用（`notice.publish_due` 会检查插件启用态），以及公告状态是否处于待发布草稿。
