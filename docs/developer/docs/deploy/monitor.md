# 监控告警与上线安全

本篇说明 dragz 内置的健康探针、Prometheus 指标、任务运行状态监控手段，以及生产上线前后的安全核查清单。

## 1. 探针端点与容器编排集成

| 端点 | 认证 | 检查内容 | 适用探针 |
| --- | --- | --- | --- |
| `GET /api/health` | 公开 | 进程存活（固定返回 `status: ok`） | Docker `HEALTHCHECK`、K8s `livenessProbe` |
| `GET /api/ready` | 公开 | PostgreSQL `PingContext` + Redis `Ping()`（`ctx.Cache != nil` 时）；任一失败返回 HTTP 503 + `code: 50300` | K8s `readinessProbe`（`jobs-runner` 已使用） |
| `GET /healthz` | 公开（Nginx） | 前端 Nginx 直接返回 `200 ok`（`access_log off`） | 前端容器/K8s 探针 |
| `GET /api/metrics` | 公开，受配置开关控制 | Prometheus 文本格式指标；`Metrics.Enabled: false` 时返回 **404** | Prometheus / VictoriaMetrics 抓取 |

### 各部署形态中的探针配置

- **本地 Docker Compose**：`postgres` 用 `pg_isready -U ... -d ...`，`redis` 用 `redis-cli ping`（生产用 `redis-cli -a $REDIS_PASSWORD ping | grep PONG`），`admin-api` 用容器内 `wget -q -O - http://127.0.0.1:5280/api/health`，`admin-web` 用 `wget` 请求 `/healthz`。
- **K3s 清单**：
  - `admin-api`：readiness/liveness 都打 `/api/health`（因为 `admin-api` 启动本身强依赖迁移完成，进程能监听 HTTP 即说明启动链路已完成）。
  - `jobs-runner`：readiness 打 `/api/ready`（队列消费者必须先能连上 Redis/PG 才接流量/判活），liveness 打 `/api/health`。
  - 所有 Pod 配置 `automountServiceAccountToken: false`，减少集群内不必要的 API 凭据暴露。

## 2. 开启与配置 Prometheus 指标

在 YAML 配置中打开开关（修改后需重启进程）：

```yaml
Metrics:
  Enabled: true
```

默认行为：
- `admin-api` 本地示例配置中需显式开启；`jobs-runner` 本地/生产配置默认开启（K3s `config/jobs-runner.yaml` 中 `Metrics.Enabled: true`）。
- K3s `jobs-runner.yaml` 已在 Pod 模板声明抓取注解：
  ```yaml
  prometheus.io/scrape: "true"
  prometheus.io/path: /api/metrics
  prometheus.io/port: "8890"
  ```
  如果你使用 Prometheus Operator（ServiceMonitor）而不是注解自动发现，需自建 ServiceMonitor 指向 `jobs-runner:8890` 与 `admin-api:5280`。

:::warning `/api/metrics` 是公开路由，不要直接暴露公网
`routes.go` 中 `/api/metrics` 声明为 `Public: true`，与 `/api/health` 采用相同的暴露模型：设计上只允许**内网抓取器**访问。由于 Ingress 是 `path: /api` 前缀全转发，公网用户理论上也能访问 `https://你的域名/api/metrics`。生产建议在 Traefik Ingress 上加 Middleware 拒绝公网访问 `/api/metrics`，或在 Nginx/边界网关层屏蔽该路径（仅允许内网网段）。
:::

## 3. 指标清单与含义

### 3.1 HTTP 进程指标（`internal/metrics/metrics.go`，admin-api 与 jobs-runner 探针端口通用）

| 指标名 | 类型 | 标签/说明 |
| --- | --- | --- |
| `dragz_http_requests_total` | counter | 请求总数，标签为 `method`（HTTP 方法）、`route`（路由模板）、`status`（HTTP 状态码字符串） |
| `dragz_http_request_duration_seconds_sum` / `_count` | summary | 请求耗时累计与次数（可算平均延迟） |
| `dragz_http_requests_in_flight` | gauge | 当前正在处理的在途请求数 |
| `dragz_process_start_time_seconds` | gauge | 进程启动的 Unix 时间戳（可用于计算进程 uptime 或检测重启） |

### 3.2 定时任务与队列指标（`internal/metrics/jobs.go` 与 `jobs/runner/server.go`，`jobs-runner:8890`）

| 指标名 | 类型 | 说明 |
| --- | --- | --- |
| `dragz_job_executions_total` | counter | 任务执行次数，标签 `handler`、`trigger`（调度/手动）、`result`（成功/失败） |
| `dragz_job_duration_seconds_sum` / `_count` | counter | 按 `handler`/`trigger`/`result` 统计任务耗时总和与次数 |
| `dragz_job_executions_in_flight` | gauge | 当前正在执行的任务尝试次数 |
| `dragz_job_scheduler_leader` | gauge | 当前实例是否为 Cron 调度 leader（`1` 是，`0` 否）。**多副本中任何时刻全集群应恰好为 1**（正在重新选主的极短窗口除外） |
| `dragz_job_scheduler_reconciles_total` / `dragz_job_scheduler_reconcile_failures_total` | counter | 调度器对齐数据库任务定义的总次数与失败次数（失败持续增长说明 DB/Redis 异常） |
| `dragz_job_overlap_skipped_total` | counter | 上一轮任务还没跑完、本轮触发被跳过（防重叠入队）的次数；持续增长说明 Cron 周期短于任务耗时 |
| `dragz_job_scheduler_register_failures_total` | counter | 注册任务到 asynq scheduler 失败的次数（如非法 Cron 表达式） |
| `dragz_asynq_queue_tasks` | gauge | 按 `queue` 和 `state`（`pending`、`active`、`scheduled`、`retry` 等）统计队列任务数；**只暴露 `platform` 等实际消费队列** |
| `dragz_asynq_queue_latency_seconds` | gauge | 各队列最老待处理任务延迟秒数（任务积压核心指标） |
| `dragz_asynq_queue_scrape_error` | gauge | `1` 表示抓取 asynq 队列统计本身失败（如 Redis 断连） |

注意：所有内置任务的队列名都是 `platform`（`internal/jobs/handlers.go` 的 `QueueFor` 固定返回 `platform`），K3s `jobs-runner.yaml` 里 `Asynq.Queues` 配的也是 `platform: 10`，所以看板与告警不要只盯 `default` 队列。

## 4. 推荐告警规则（PromQL 示例）

以下表达式可直接配置到 Prometheus Alertmanager / Grafana 告警：

| 告警 | 示例 PromQL / 条件 | 含义与处置 |
| --- | --- | --- |
| 就绪探针失败 | `up{job="dragz"} == 0` 或持续抓取 `/api/ready` 非 200 超过 2 分钟 | 实例宕机、DB 或 Redis 连接异常 |
| 高 5xx 比例 | `sum(rate(dragz_http_requests_total{status=~"5.."}[5m])) / sum(rate(dragz_http_requests_total[5m])) > 0.05` | 持续 5 分钟 5xx 比例超 5% |
| 任务失败激增 | `increase(dragz_job_executions_total{result!="success"}[10m]) > 10` | 检查 `sys_scheduled_job_log.error_message` 与具体 `handler` |
| 队列严重积压 | `max(dragz_asynq_queue_latency_seconds{queue="platform"}) > 300` 持续 5 分钟 | 最老任务排队超 5 分钟：worker 并发不足、Redis 慢或某任务死循环 |
| 队列抓取失败 | `dragz_asynq_queue_scrape_error == 1` 持续 3 分钟 | 无法连 Redis，任务可能全面停摆 |
| 无调度 leader | `sum(dragz_job_scheduler_leader) == 0` 持续 3 分钟（多副本环境） | 所有 `jobs-runner` 都没当选 leader，Cron 不再触发；检查 Redis 连通性 |
| 任务重试/重启过多 | `time() - max(dragz_process_start_time_seconds) < 120` 频繁触发 | 进程反复崩溃重启（OOM 或 panic） |

> 注：HTTP 指标的完整标签集合固定为 `{method, route, status}`（见 `metrics.go` 的 `labels()` 函数），可按需加上 `method="GET"` 或具体 `route` 缩小范围。

## 5. 日志与业务审计监控

### 5.1 日志位置

- 两个 Go 服务配置均为 `Log.Mode: console`、`Encoding: plain`（go-zero 标准日志输出到 stdout/stderr）：
  - Docker：`docker logs dragz-admin-api-1` 或 `bash deploy/scripts/logs.sh admin-api`。
  - K3s：`sudo k3s kubectl -n dragz-prod logs -f deploy/admin-api`。宿主机 compose 数据库/Redis 已配 `max-size: 20m, max-file: 5` 日志滚动，防止磁盘被打满。
- 启动阶段重点看输出中的 **`WARNING: database role ... is SUPERUSER/BYPASSRLS`**：看到它说明你的 `DataSource` 配错了身份（应用启动自检在 `context.go` 会拒绝超级用户/BYPASSRLS，但 `plugin.sql` 引导连接走的是 `MigrateDataSource`，若迁移角色带了 BYPASSRLS 会打这条警告，提醒检查角色分离）。

### 5.2 数据库内审计（运维安全审计数据源）

| 表 | 监控关注点 |
| --- | --- |
| `sys_operation_log` | 敏感权限变更（`role.grant`、`user.reset-password`）、失败率高、异常 `ip`；`request_id` 与响应头 `X-Request-ID` 可串联单次请求 |
| `sys_login_log` | `is_suspicious = true`、`success = false` 集中爆发（撞库/暴力破解）、异地 `location` 登录 |
| `sys_plugin` | `last_error` 非空说明插件最近一次启用/运行报错，应在插件管理页或 SQL 巡检关注 |
| `sys_tenant_impersonation` | 超管代入租户操作需审计 `reason`、`started_at`、`expires_at` 是否到期未关闭（`ended_at IS NULL` 且已过 `expires_at`） |

## 6. 生产上线安全检查清单

上线前逐项核对（代码与脚本已内置部分强制检查，但仍需人工确认）：

### 6.1 配置与密钥

- [ ] `AllowDevSecrets: false`（`admin-api` 与 `jobs-runner` 都必须是 `false`）。为 `false` 时后端会拒绝开发默认 JWT 密钥、默认 `ConfigMasterKey`、弱 Bootstrap 密码，并限制 HTTP 明文 OAuth 端点与私网 SSRF 探测。
- [ ] `Auth.AccessSecret` 为至少 32 字符的高强度随机串；`Security.ConfigMasterKey` 为 base64 编码的 32 字节随机值，且 **`admin-api` 和 `jobs-runner` 完全一致**。
- [ ] 不要在运行中的多实例间单独更换 `CONFIG_MASTER_KEY`：换了之后旧密文（社交 `client_secret`、存储 AK/SK、SMTP 密码、短信 AK/SK）全部无法解密。确需轮换必须停机统一换，并逐个在后台重新录入这些凭据。
- [ ] `Auth.CookieSecure: true`（HTTPS 生产必须开启，否则 HttpOnly Refresh Cookie 会随明文 HTTP 传输），`CookieDomain` 与实际访问域名匹配。

### 6.2 数据库与 RLS

- [ ] `Database.DataSource` 用 `dragz_app`（`NOSUPERUSER NOBYPASSRLS`）——代码启动自检发现超级用户或 BYPASSRLS 会直接拒绝启动（`context.go`）。
- [ ] `Database.MigrateDataSource` 用 `dragz_migrate`，`Database.PlatformDataSource` 用 `dragz_platform`（BYPASSRLS 仅限跨租户平台逻辑，绝不能给业务 DSN 用）。
- [ ] `deploy/.env.prod` 中所有密码均已改掉默认值（`deploy-app.sh` 会硬拦截），且数据库内 `ALTER ROLE` 后的密码与 `.env.prod` 一致。
- [ ] PostgreSQL 5432、Redis 6379 只绑定内网 IP（`DB_BIND_IP`），公网安全组只开放 80/443（和受限来源的 SSH 22）。

### 6.3 传输、反代与前端安全头

- [ ] 启用 HTTPS 并配好有效 TLS 证书（cert-manager `dragz-tls` 状态为 `Ready=True`）；强制 HTTP 跳 HTTPS。
- [ ] Nginx 已配置安全响应头（仓库 `nginx.admin.conf` / `nginx.admin.prod.conf` 已内置）：`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy`、`Permissions-Policy`、`Content-Security-Policy`（生产版还含 `Strict-Transport-Security: max-age=31536000; includeSubDomains`）。
  - 这些安全头刻意只加在 `location /` SPA 壳上而不加在 API 代理响应上，避免 `X-Frame-Options: DENY` 干扰同源 PDF 预览 iframe。
- [ ] WebSocket `/api/ws` 已正确转发 `Upgrade`/`Connection` 头并**关闭 access_log**（因为 URL query 里带 `?token=`，写进访问日志会泄露令牌；仓库 Nginx 配置已对 `location = /api/ws` 设 `access_log off`）。若前面还有一层云负载均衡或外层 Nginx，外层也要确认不对 `/api/ws` 记录完整 query。
- [ ] 前端上传限制 `client_max_body_size`（Nginx 中为 `20m`）不小于业务期望上限，同时后端 `MaxBytes` 与存储 `max_file_size` 配套。
- [ ] 关闭或限制公网访问 `/api/metrics`。

### 6.4 首次上线收尾

- [ ] 立即修改初始管理员密码（SQL 种子 `admin` 初始密码为 `Dragz123`），并按最小权限原则为运营人员建独立账号 + 角色，不要共用超管。
- [ ] 在「插件管理」确认核心依赖插件和 `notice` 等所需插件处于已启用状态、无 `lastError`；菜单树已按预期初始化（`租户中心`、`平台管理`、`运维审计`）。
- [ ] 在「邮件管理」/「短信管理」配好正式发信渠道并做模板测试发送（未配置时邀请邮件与找回密码流程会因 `50300` 失败）。
