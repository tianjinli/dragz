# 文件与存储

文件模块负责租户内的文件上传、元数据管理、引用追踪与配额扣减；底层支持**本地磁盘（`local`）**和 **S3 兼容对象存储（`s3`）**两种 Provider（`minio-go/v7` 驱动，因此 MinIO、腾讯云 COS、AWS S3 均可接入）。

## 1. 存储配置（平台超管）

- **页面入口**：平台管理 → 配置管理 → 存储配置标签页（`/platform/config?tab=storage`，按钮权限挂在隐藏菜单 `system_config_storage` 下）
- **数据表**：`sys_storage_config`
- **配置实体接口**：全部带 `Platform: true`

### 1.1 存储参数说明（`filestore.Config`）

| 字段 | 适用类型 | 说明 |
| --- | --- | --- |
| `Type` | 全部 | `"local"` 或 `"s3"`，其它值返回 `unsupported storage type` |
| `BasePath` | `local` 必填 | 本地根目录；Provider 会转成绝对路径并做**目录穿越防护**（拒绝 `..` 逃逸出根目录的 key） |
| `Endpoint` | `s3` 必填 | 对象存储端点（如 `http://minio:9000` 或 COS 域名；内部会自动去掉 scheme 取 host） |
| `Bucket` | `s3` 必填 | 桶名 |
| `Region` | `s3` | 地域 |
| `AccessKey` / `SecretKey` | `s3` | 访问凭证，敏感字段加密/脱敏处理 |
| `BasePath`（对象前缀） | 通用 | 对象 key 的前缀目录 |
| `UseHTTPS` | `s3` | 是否使用 HTTPS 连接（`Secure`） |
| `PathStyle` | `s3` | `true` 强制路径风格 `endpoint/bucket/key`（**MinIO 必须设为 true**）；`false` 使用 DNS/虚拟主机风格（腾讯云 COS、AWS S3 使用） |

### 1.2 默认配置与启停约束

- 存储配置支持设为**默认**（`default`）和测试连通性（`test`）。与邮件允许 0 默认不同，系统保持默认存储可用性约束；上传大小上限（`GET /api/system/upload-limit`，单位 MiB）取自默认存储配置。
- 文件记录中的存储元数据区分 `storage_bytes` 配额消耗；租户存储配额记录在套餐权益 `sys_plan_entitlement` 中。

### 1.3 存储接口清单

| 操作 | 方法 | 路径 | 权限码（均含 `Platform: true`） |
| --- | --- | --- | --- |
| 存储配置列表 | GET | `/api/system/storage-configs` | `system:config:storage` |
| 新增存储配置 | POST | `/api/system/storage-configs` | `system:config:storage:create` |
| 修改存储配置 | PUT | `/api/system/storage-configs/:id` | `system:config:storage:update` |
| 启停存储配置 | PUT | `/api/system/storage-configs/:id/enabled` | `system:config:storage:status` |
| 设为默认 | PUT | `/api/system/storage-configs/:id/default` | `system:config:storage:default` |
| 删除配置 | DELETE | `/api/system/storage-configs/:id` | `system:config:storage:delete` |
| 连通性测试 | POST | `/api/system/storage-configs/:id/test` | `system:config:storage:test`（审计动作 `execute`） |

测试时会写入 `_storage-test/` 前缀的探针文件；残留的测试文件由定时任务 **`cleanup.storage_test_files`**（默认 `retentionHours` 种子为 1 小时，代码默认 24，最大 168 小时）定期清理，见 [定时任务全解](/backend/jobs)。

## 2. 文件管理与引用机制

- **菜单**：租户中心 → 文件管理（code：`system_file`，`route_path = /settings/files`，组件 `/system/file/index`）
- **数据表**：`sys_file`（文件元数据）、`sys_file_reference`（文件被哪个业务对象引用的关联表）

### 2.1 业务规则

1. **上传方式**：支持浏览器 `multipart/form-data` 直接上传（`POST /api/system/files/upload`）和提交远程 URL 由服务端拉取上传（`POST /api/system/files/upload-url`）。
2. **公开内容读取（`/content`）**：`GET /api/system/files/:id/content` 是 `Public: true` 路由，用于头像、富文本插图等需要直接渲染 URL 的场景。**注意它是公开的，敏感文件不应依赖该地址做隐私保护**；受控下载请使用 `GET /api/system/files/:id/download`（需 `system:file:download` 权限）。
3. **头像上传独立通道**：个人中心修改头像走 `POST /api/auth/avatar`（登录即可、无需 `system:file:upload` 权限），这样普通成员修改头像不会被文件上传按钮权限挡住。
4. **引用计数与删除安全**：业务记录（如富文本封面、附件绑定）可通过 `POST /api/system/files/:id/references` 添加引用，移除引用用 `DELETE /api/system/file-references/:id`。删除文件时引用关系保护文件不被误删。
5. **配额**：上传会校验并扣减租户存储配额，超限时返回配额错误；清理失败上传（`cleanup.failed_uploads`）和孤儿文件（`cleanup.orphan_files`，按 `graceDays` 7 天、`recycleDays` 30 天及 `maxFiles` 上限执行）由 jobs-runner 处理。

### 2.2 文件接口清单

| 操作 | 方法 | 路径 | 权限要求 |
| --- | --- | --- | --- |
| 文件分页列表 | GET | `/api/system/files` | `system:file:query` |
| 文件详情 | GET | `/api/system/files/:id` | `system:file:detail` |
| 表单上传文件 | POST | `/api/system/files/upload` | `system:file:upload` |
| URL 拉取上传 | POST | `/api/system/files/upload-url` | `system:file:upload-url` |
| 重命名 | PUT | `/api/system/files/:id/name` | `system:file:rename`（审计动作 `update`） |
| 下载文件 | GET | `/api/system/files/:id/download` | `system:file:download` |
| 删除文件 | DELETE | `/api/system/files/:id` | `system:file:delete` |
| 新增引用 | POST | `/api/system/files/:id/references` | `system:file:reference` |
| 删除引用 | DELETE | `/api/system/file-references/:id` | `system:file:delete-reference` |
| 公开内容访问 | GET | `/api/system/files/:id/content` | 公开（Public） |

## 3. 清理孤儿文件与回收站参数

`cleanup.orphan_files` 任务的配置参数结构：

- `maxFiles`：单次最多处理文件数，代码上限 `5000`，种子默认 `1000`。
- `graceDays`：文件落盘后的宽限天数（默认 `7` 天），防止把刚上传还没绑定业务引用的文件误判为孤儿。
- `recycleDays`：回收保留天数（默认 `30` 天），超过该期限再物理清理。

这些清理器统一进入 Asynq 的 `platform` 队列，由 `jobs-runner` 消费执行。
