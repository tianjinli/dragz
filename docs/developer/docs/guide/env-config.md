# 配置文件全解

后端两个进程都通过 `-f` 参数指定 YAML 配置文件，加载逻辑位于 `backend/internal/config/config.go`：

```go
conf.MustLoad(*configFile, &c, conf.UseEnv())
```

- `config.Config` 内嵌了 go-zero 的 `rest.RestConf`（`Host`、`Port`、`Timeout`、`MaxBytes`、`Log` 等标准字段直接可用）。
- 加上 `conf.UseEnv()` 后，**环境变量可以覆盖 YAML 中的字段**，这在容器和 K3s 部署里被大量使用（例如 K3s 清单注入 DSN 和密钥）。嵌套字段在环境变量中按 go-zero 的字段名映射规则书写；修改配置后需重启对应进程。

## 1. admin-api.yaml 完整示例与字段说明

参考文件：`backend/etc/admin-api.yaml`（本地开发）与 `backend/etc/admin-api.docker.yaml`（容器环境）。

```yaml
Name: admin-api
Host: 0.0.0.0
Port: 5280
Timeout: 10000          # 请求超时（毫秒）
MaxBytes: 8388608       # 请求体最大字节数（默认 8 MiB，上传文件还受存储配置限额约束）

# 仅本地开发：允许使用代码内置的开发默认密钥。生产必须设为 false！
AllowDevSecrets: true

Database:
  Driver: postgres
  # 运行时应用连接：生产必须是非 superuser 且 NOBYPASSRLS 的角色（dragz_app）
  DataSource: postgres://dragz_app:password@127.0.0.1:5432/dragz?sslmode=disable
  # 结构迁移角色（拥有表所有权，用于核心/插件迁移与种子）：留空则回退用 DataSource
  MigrateDataSource: postgres://dragz_migrate:password@127.0.0.1:5432/dragz?sslmode=disable
  # 跨租户平台连接（BYPASSRLS）：留空则回退用 DataSource
  PlatformDataSource: postgres://dragz_platform:password@127.0.0.1:5432/dragz?sslmode=disable

Redis:
  Host: 127.0.0.1:6379
  Type: node
  # Pass: ""

Asynq:
  Concurrency: 10       # admin-api 主要作为入队客户端
  Queues:
    default: 3
  # Location: Asia/Shanghai

Auth:
  AccessSecret: development-only-replace-before-production-123456
  AccessExpire: 900           # Access Token 有效期（秒），默认 15 分钟
  RefreshExpire: 604800       # Refresh Token 有效期（秒），默认 7 天
  Issuer: dragz-admin
  RefreshCookieName: ua_refresh_token
  CookieSecure: false         # 生产 HTTPS 环境必须设为 true
  CookieDomain: ""            # 需要跨子域共享 Cookie 时再设置，如 .example.com

# 可选：通过 Host 解析租户
# TenantHost:
#   BaseDomain: localhost           # 开启 {slug}.localhost 形式的子域名解析；留空则只匹配已验证自定义域名
#   PlatformHosts:                  # 永不强制租户的平台 Host（localhost、127.0.0.1 和所有纯 IP 始终视为平台 Host）
#     - admin.example.com

Bootstrap:
  AdminUsername: admin
  AdminPassword: Dragz123     # 仅在用户表为空时用于创建引导管理员；必须与 SQL 种子哈希对应

Security:
  # base64 编码、解码后必须恰好 32 字节（AES-256-GCM 主密钥）
  ConfigMasterKey: MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=

Metrics:
  Enabled: true               # 打开 /api/metrics（默认关闭，关闭时访问返回 404）
```

### 字段分组说明

| 分组 | 关键字段 | 说明与注意事项 |
| --- | --- | --- |
| 服务基础 | `Host` / `Port` / `Timeout` / `MaxBytes` | go-zero REST 原生配置；`MaxBytes` 超限会被 HTTP 层拒绝（默认 8 MiB） |
| `Database` | `Driver` | 仅接受 `postgres` 或 `postgresql`（大小写不敏感），其它值启动报错 |
| `Database` | `DataSource` | 业务运行连接。生产环境若该角色是超级用户或带 `BYPASSRLS`，启动自检会拒绝启动 |
| `Database` | `MigrateDataSource` | `ctx.SchemaDB` 使用的身份，仅用于迁移、种子和引导管理员创建，业务 Handler 不使用 |
| `Database` | `PlatformDataSource` | `ctx.PlatformDB` 使用的身份，用于平台超管控制台、登录前成员查询、跨租户后台任务 |
| `Auth` | `AccessSecret` | JWT HMAC 签名密钥，生产要求非默认值且长度 `>= 32` 字符 |
| `Auth` | `AccessExpire` / `RefreshExpire` | 单位均为**秒** |
| `Auth` | `RefreshCookieName` / `CookieSecure` / `CookieDomain` | Refresh Token 放在 HttpOnly Cookie 中；跨子域 Cookie 场景需配合 `SameSite` 策略调整代码或代理 |
| `Bootstrap` | `AdminUsername` / `AdminPassword` | 只在 `sys_user` 为空时兜底创建管理员；基线 SQL 已种入 `admin` 时不再重复创建 |
| `Security` | `ConfigMasterKey` | 加密数据库中的敏感配置（社交 `client_secret`、存储 AK/SK、SMTP 密码、短信密钥）。**admin-api 与 jobs-runner 必须一致**，更换后历史密文全部无法解密 |
| `TenantHost` | `BaseDomain` / `PlatformHosts` | 留空 `BaseDomain` 时关闭子域名 slug 解析，但 `sys_tenant_domain` 中已验证的自定义域名仍可精确匹配 |
| `Metrics` | `Enabled` | 开启进程内请求计数、延迟摘要、在途请求数与进程启动时间指标 |
| 顶层 | `AllowDevSecrets` | 同时控制两件安全行为：① 跳过默认密钥拒绝校验；② 允许本地 `http://` OAuth 端点和私网地址探测。生产必须为 `false` |

## 2. jobs-runner.yaml 字段说明

参考文件：`backend/etc/jobs-runner.yaml`。

```yaml
Name: jobs-runner
Host: 127.0.0.1           # 探针与指标 HTTP 服务监听地址（K3s 中改为 0.0.0.0）
Port: 8890
AllowDevSecrets: true

Database:
  Driver: postgres
  DataSource: postgres://dragz_app:password@127.0.0.1:5432/dragz?sslmode=disable
  PlatformDataSource: postgres://dragz_platform:password@127.0.0.1:5432/dragz?sslmode=disable

Redis:
  Host: 127.0.0.1:6379
  Type: node

Asynq:
  Concurrency: 10
  Queues:
    platform: 10          # 队列名 -> 消费权重；所有内置任务都进入 platform 队列
  Location: Asia/Shanghai # 五段式 Cron 的解析时区；留空则用进程本地时区 time.Local
  ShutdownTimeoutSeconds: 60  # K8s 优雅停机时等待在途任务完成的最长秒数

Metrics:
  Enabled: true           # jobs-runner 默认开启指标

Auth:
  AccessSecret: ...       # 校验配置一致性，需与 admin-api 相同
  AccessExpire: 900
  RefreshExpire: 604800
  Issuer: dragz-admin
  RefreshCookieName: ua_refresh_token

Bootstrap:
  AdminUsername: admin
  AdminPassword: ...

Security:
  ConfigMasterKey: ...    # 必须与 admin-api 完全一致（清理存储测试文件等任务需要解密 AK/SK）
```

### jobs-runner 特殊行为

- **它不做核心/插件 DDL 迁移**：代码注释明确写明 `jobs-runner` 必须在 `admin-api` 之后启动，依赖表结构已就绪。
- **内置 HTTP 端点**（监听 `Host:Port`）：
  - `/api/health`：进程存活返回 200；
  - `/api/ready`：检查运行状态、数据库 Ping 与 Redis Ping，200 时返回 `schedulerLeader`（是否当前 Leader）与 `timezone`；
  - `/api/metrics`：`Metrics.Enabled = true` 时输出任务执行、调度器 Leader、跳过重叠次数与 Asynq 队列深度指标，否则 404。

## 3. 生产密钥校验规则

`Config.Validate()` 在启动时执行（除非 `AllowDevSecrets: true`）：

1. `Database.Driver` 只能是 `postgres` / `postgresql`（无论 `AllowDevSecrets` 为何值都会检查）。
2. `Auth.AccessSecret` 不能为空、不能等于内置默认值 `development-only-replace-before-production-123456`，且长度至少 32 个字符。
3. `Security.ConfigMasterKey` 不能为空，也不能等于开发默认值 `MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=`。
4. `Bootstrap.AdminPassword` 不能等于代码中的默认占位值 `Admin12345!`（注意与本地 yaml 里的 `Dragz123` 是两个不同常量）。
5. 即使密钥校验通过，`NewContext` 还会检查 `Database.DataSource` 的角色属性：如果是 `BYPASSRLS` 或超级用户，生产模式下拒绝启动。

## 4. 如何生成安全的随机密钥

在 Linux / WSL2 中执行：

```bash
# JWT 签名密钥（>= 32 字符，推荐 48 字节随机 base64）
openssl rand -base64 48

# AES-256-GCM ConfigMasterKey（必须解码为恰好 32 字节）
openssl rand -base64 32

# 数据库密码 / Redis 密码
openssl rand -hex 24
```

:::danger 不要把 ConfigMasterKey 当作可随意轮换的普通配置
数据库中所有 `enc:v1:` 前缀的密文（SMTP 密码、社交 Secret、存储密钥）都用它加密。若必须更换，需先解密导出旧值，再用新密钥重新加密入库，否则会报 `encrypted secret ...` 或认证失败。`pluginapi` 打包、部署或升级 K3s 时也要确保两个进程同步更新。
:::

## 5. 业务运行期参数（数据库中的系统配置）

除了 YAML 文件，登录策略、验证码类型、密码最小长度、邀请有效期、日期格式、公告撤销窗口等运行期参数保存在数据库 `sys_config` 和 `sys_tenant_config` 表中，在后台「配置管理」和「租户设置」里修改后**立即生效，无需重启**。详见 [配置中心](/features/config)。
