# 运维手册（OPERATIONS）

本手册覆盖生产运行所需的可观测性、告警、备份恢复与常见故障处理。命令均基于仓库内的
`compose.yaml` 与 `Makefile`，可复现。

## 1. 运行拓扑

| 组件 | 作用 | compose 服务 |
| --- | --- | --- |
| gateway-api | REST 网关 + 全量路由 + 事件消费（`HR_CONSUMER_ROLE=worker` 时兼任消费者） | `api` |
| event-worker | 异步 Outbox 中继与事件消费者 | `worker` |
| MySQL 8.4 | 业务主库（显式 `tenant_id` 多租户隔离） | `mysql` |
| Redis | 缓存与会话 | `redis` |
| NATS JetStream | 事务性 Outbox → 事件总线的持久化传输 | `nats` |
| Qdrant | 知识库向量索引 | `qdrant` |
| SeaweedFS | 对象存储（知识库文件、员工附件） | `object-store` |
| Jaeger | 分布式追踪（OTLP gRPC 14317） | `jaeger` |

## 2. 可观测性

### 2.1 指标（Prometheus）

服务在独立端口暴露 go-zero 观测端点，**与业务端口分离**，避免业务流量与抓取互相影响：

| 端点 | 默认地址 | 说明 |
| --- | --- | --- |
| `/metrics` | `127.0.0.1:16060` | Prometheus 指标 |
| `/healthz` | `127.0.0.1:16060` | 观测服务器自身存活 |

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HR_METRICS_ENABLED` | `true` | 关闭后不启动观测服务器，也不记录请求指标 |
| `HR_METRICS_ADDR` | `127.0.0.1:16060` | 观测服务器监听地址，生产建议仅绑定内网 |
| `HR_SERVICE_MODE` | `dev` | go-zero 运行模式，生产应设为 `pro`；若同时启用 `HR_DEV_MAILBOX`，启动会直接失败 |
| `HR_OTEL_ENDPOINT` | `127.0.0.1:14317` | OTLP gRPC 追踪上报地址 |
| `HR_OTEL_SAMPLE_RATE` | `1` | 追踪采样率，生产建议 `0.1`～`0.3` |

可用指标包括：

- `http_server_requests_code_total{code,method,path}`：按路由与状态码的请求计数
- `http_server_requests_duration_ms_{count,sum,bucket}`：路由级延迟直方图
- `go_*`、`process_*`：Go 运行时与进程指标

抓取配置示例：

```yaml
scrape_configs:
  - job_name: aihr-gateway
    metrics_path: /metrics
    static_configs:
      - targets: ['api:16060']
  - job_name: aihr-worker
    metrics_path: /metrics
    static_configs:
      - targets: ['worker:16060']
```

### 2.2 追踪（OpenTelemetry）

服务通过 `HR_OTEL_ENDPOINT` 以 OTLP gRPC 上报追踪，中间件已开启 `Trace`，
跨域调用（REST → gRPC → 事件消费）共享同一 trace。Jaeger UI 默认在
`http://127.0.0.1:16686`。

### 2.3 健康检查

| 端点 | 用途 |
| --- | --- |
| `GET /healthz`（业务端口） | 存活探针：进程可响应即返回 |
| `GET /readyz`（业务端口） | 就绪探针：DB/Redis/NATS 依赖与消费者注册完成后才就绪 |

编排时应使用 `/readyz` 作为就绪探针、`/healthz` 作为存活探针：消费者在
`RunBackground` 之前同步注册，就绪检查在其后计算，避免 worker 过早报告就绪。

## 3. 告警建议

| 告警 | 表达式 | 阈值建议 |
| --- | --- | --- |
| 5xx 比例过高 | `sum(rate(http_server_requests_code_total{code=~"5.."}[5m])) / sum(rate(http_server_requests_code_total[5m]))` | > 1% 持续 5 分钟 |
| 路由延迟劣化 | `histogram_quantile(0.99, sum(rate(http_server_requests_duration_ms_bucket[5m])) by (le,path))` | > 1000ms 持续 5 分钟 |
| 依赖不可用 | `/readyz` 连续失败 | 连续 3 次 |
| 事件积压 | JetStream consumer pending | > 1000 持续 10 分钟 |
| 进程内存异常 | `process_resident_memory_bytes` | 超过容器限额 80% |

## 4. 备份与恢复

### 4.1 一键备份与恢复

备份与恢复脚本会同时处理数据库与对象存储，并记录迁移版本与 SHA-256 校验值：

```bash
# 备份到 .local/backups/<UTC 时间戳>/
make backup

# 恢复到正式库（交互确认；先停止 api 与 worker）
make restore BACKUP=.local/backups/<时间戳>

# 恢复到临时库演练，不影响正式数据
make restore BACKUP=.local/backups/<时间戳> DATABASE=hrms_restore_check
```

备份产物包含：

| 文件 | 内容 |
| --- | --- |
| `hrms.sql` | 业务库一致性快照（`--single-transaction`，不锁表） |
| `object-store.tar` | 对象存储数据卷（与数据库成对恢复） |
| `manifest.txt` | 时间戳、基线表数、迁移清单与两个文件的 SHA-256 |

恢复会先比对 `hrms.sql` 的 SHA-256，校验失败即中止，避免用损坏的备份覆盖数据。
数据库名会参与 SQL 拼接，脚本只接受字母、数字与下划线，防止注入。

### 4.2 备份验证演练

定期（建议每月）用临时库演练一次，确认备份可用：

```bash
make backup
make restore BACKUP=.local/backups/<时间戳> DATABASE=hrms_restore_check

# 比对表数量与关键表行数，确认一致后清理
docker compose exec -T mysql sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N -e \
  "SELECT (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='"'"'hrms'"'"'), \
          (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='"'"'hrms_restore_check'"'"');"'

docker compose exec -T mysql sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "DROP DATABASE hrms_restore_check;"'
```

实测结果：恢复到临时库后表数量 112/112 一致，租户 37/37、员工 21/21、
审计事件 252/252 完全一致。

### 4.3 对象存储

SeaweedFS 保存知识库文件与员工附件；数据库只保存元数据与校验值。二者必须
**成对恢复**，否则会出现元数据存在而文件缺失。建议挂载独立卷并做卷级快照。

### 4.4 向量索引

Qdrant 索引可由业务数据重建：服务内置后台对账任务每 30 秒调用
`ReconcileVectors`，把缺失/失败的文档重新索引。因此 Qdrant 损坏时可清空后
依靠对账重建，无需单独备份。

### 4.5 多副本部署约定

服务支持多实例运行，但需要遵守以下约定，否则会出现重复处理或主键冲突。

| 事项 | 约定 | 原因 |
| --- | --- | --- |
| Snowflake 节点号 | API 用 `HR_NODE_ID`（默认 1），worker 用 `HR_WORKER_NODE_ID`（默认 2）；扩容时每个副本必须使用**唯一**节点号 | 生成器有 10 位节点号字段，两个进程共用节点号会在同一毫秒生成相同主键 |
| AI Run 执行 | 每个实例都会轮询队列，执行前用条件更新抢占（`status='queued' → 'running'`），抢占失败即跳过 | 避免同一 Run 被两次执行导致重复模型调用与重复计费 |
| 卡死 Run 恢复 | 运行中的 Run 超过 2 分钟未更新才会被其他实例接管 | 进程崩溃时不至于永久卡住，同时避免正常执行被抢走 |
| Outbox 中继 | 多个实例可能重复投递同一事件；消费端以 Inbox 按事件 ID 去重 | 事件总线语义为「至少一次」，消费端必须幂等 |
| Outbox 持续失败 | 无死信队列，失败事件按偏移量一直重试 | 每次失败累加 `publish_attempts` 并记录 `last_error_code`；前 4 次记 info 日志，第 5 次起升级为 warn（`outbox event keeps failing`）。应以该 warn 日志配置告警：出现即说明存在无法投递的事件，需人工介入修复或跳过 |
| 向量对账 | 每个实例都会周期性对账；同步是 upsert，幂等 | 重复对账只增加负载，不改变结果 |
| 消费者角色 | 用 `HR_CONSUMER_ROLE` 决定哪个进程消费事件：`worker` 表示消费，其他值仅靠中继 | 避免 API 与 worker 双重订阅造成重复消费 |

编排建议：API 与 worker 分开部署；每类进程至少一个副本但节点号互不重复；
就绪探针使用 `/readyz`（消费者注册完成后才就绪），存活探针使用 `/healthz`。

### 4.6 镜像构建

仓库根目录的 `Dockerfile` 用多阶段构建产出运行镜像，通过 `BUILD_TARGET` 选择产物：

```sh
make image-build          # 生产 API 镜像 aihr/hrms-gateway-api
make image-build-worker   # worker 镜像 aihr/hrms-event-worker
```

网关运行层含解析 PDF/DOCX/XLSX 所需的 Bubblewrap、`prlimit`、Poppler 及字体，
并以 root 所有、不可由服务账号写入的 `/usr/local/bin/hr-document-parser` 提供解析。
服务仍以 UID 10001 运行。worker 和迁移镜像不安装这些工具或 helper。首次构建需要
拉取 Go 基础镜像并编译全部依赖，建议为 Docker 分配至少 4 GB 内存。

隔离解析依赖容器运行时允许 Bubblewrap 创建用户命名空间。默认 seccomp 拒绝相关调用时，
二进制文件仍可正常提供普通 API 和文本知识文件处理，二进制文档解析会失败关闭。不要以
privileged、增加 Linux capabilities、关闭 seccomp 或 unconfined 配置运行服务。打包验证
命令为 `make image-test-parser`，它使用 `--cap-drop ALL`、`no-new-privileges`、只读根文件
系统和无网络容器。只有目标平台的安全负责人批准了具体 seccomp 配置后，才可用
`PARSER_SECCOMP_PROFILE` 显式测试该配置。当前验证过的 seccomp 配置仅是本机 Docker
诊断配置，不作为通用生产配置发布。Kubernetes 集群不可用，尚未验证 Kubernetes namespace
策略，因此不能据此宣称 Kubernetes 上的隔离解析已受支持。

容器化部署时，API 需通过环境变量注入 `HR_JWT_SIGNING_KEY`、`HR_ENCRYPTION_KEY`、`HR_LOOKUP_HMAC_KEY`、数据库口令等（见 `scripts/init-env.sh` 生成的 `.env`）；这些密钥不得写入镜像。

## 5. 迁移与升级

1. 备份数据库（见 4.1）。
2. 按[部署指南](DEPLOYMENT.md)运行迁移 Job。迁移程序为初始结构和每个增量版本登记校验和，已应用且内容一致的版本直接跳过。没有迁移历史的旧库，用 `-baseline-through` 指定并核验实际已安装的最后版本。若 DDL 中途失败，先核对失败语句、现有结构和迁移历史，确认修复方案后再运行。
3. 部署新版本二进制或镜像。
4. 等待 `/readyz` 就绪，观察 5xx 比例与事件积压。

`-dry-run` 可列出待应用版本，无须写入迁移台账。以 `schema_migrations` 为发布核对依据。

迁移必须递增编号、以分号结尾，且只能引用基线中存在的表；`make db-check`
会静态校验这些规则。


## 6. 权限演进与回填

权限码是跨前后端的契约，新增或调整时必须五步走完，任何一步遗漏都会造成
"接口对所有人 403"或"菜单永久不可见"这类不报错的静默故障。

### 7.1 新增一个权限码

1. **登记目录**：在 `internal/platform/permission/catalog.go` 增加 `Code` 常量
   与 `Catalog` 定义行（含资源、动作、描述、是否租户可授权）。
2. **授予模板**：在 `RoleTemplates` 中把新码加到应具备该能力的角色模板；
   新建租户会自动获得。
3. **存量回填**：在 `ReconciliationGrants` 增加一条 `Source → Granted` 规则。
   角色模板只在租户创建时应用，`Bootstrap` 只幂等插入权限码行，**不会**给
   已有租户的角色补授权。缺少回填会让所有存量客户在部署瞬间失去能力。
4. **处理器校验**：写接口必须校验写权限，不能复用读权限；自助场景才用
   `read` 打底 + `write` 区分代他人办理。
5. **前端门控**：路由、菜单、按钮的 `capability` 必须使用第 1 步的码。

### 7.2 自动检查

`make contracts-check` 会执行三项权限相关检查，任何一项失败都不应合并：

| 检查 | 作用 |
| --- | --- |
| `check-permissions.mjs` | 处理器校验的码必须存在；目录中的码必须被引用 |
| `check-api-doc.mjs` | 契约中的路由必须写进 API_DESIGN，文档中的路径必须真实存在 |
| `check-web-capabilities.mjs` | 前端门控码必须存在于后端目录 |
| `check-web-routes.mjs` | 视图必须被路由引用；菜单必须指向真实路由 |

回填规则有机器可验证的证据：启动日志出现
`backfilled permission grants` 且 `count` 等于需要补齐的授权条数。
核对存量数据是否补齐可用：

```sql
SELECT COUNT(*) AS roles_with_read,
       SUM(CASE WHEN act_grant.permission_id IS NULL THEN 1 ELSE 0 END) AS missing_act
FROM (SELECT rp.tenant_id, rp.role_id FROM role_permissions rp
      JOIN permissions p ON p.id = rp.permission_id
      WHERE p.code = 'workflow.task.read') read_grant
LEFT JOIN (SELECT rp.tenant_id, rp.role_id, rp.permission_id FROM role_permissions rp
           JOIN permissions p ON p.id = rp.permission_id
           WHERE p.code = 'workflow.task.act') act_grant
  ON act_grant.tenant_id = read_grant.tenant_id AND act_grant.role_id = read_grant.role_id;
```

`missing_act` 必须为 0，否则说明回填未生效，需要检查启动流程是否在
`Bootstrap` 之后调用了 `ReconcileRolePermissions`。

### 7.3 保留码

`platform.tenant.read`、`platform.tenant.manage`、`platform.usage.read` 由平台
身份域（`platformScoped` 中间件）控制，不进入租户权限校验；
`workflow.template.write` 暂无模板写入接口。四项在检查脚本中作为保留码
白名单列出，新增保留码需同步更新该白名单并说明原因。

## 7. 数据保留与到期清理

数据库设计第 5 节要求「到期清理按数据类别配置」。服务在 worker 进程内周期性
执行清理，周期由 `HR_RETENTION_INTERVAL` 控制（默认 600 秒，即 10 分钟），
每批最多处理 500 行。

| 数据 | 判定条件 | 处理方式 |
| --- | --- | --- |
| `idempotency_records` | `expires_at < now`（默认 24 小时窗口） | 直接删除 |
| `ai_run_events` | `expires_at < now` | 直接删除（SSE 续传缓冲） |
| `ai_memory_items` | `expires_at < now` | 直接删除（记忆 TTL） |
| `ai_messages` / `ai_conversations` | `retention_until < now` | 先删消息再删会话（消息正文是敏感内容） |

**刻意不清理**的数据：

- `offers`、`ai_approval_requests` 的 `expires_at` 表示「不再可操作」，
  属于业务记录，不因过期删除。
- 工资、绩效、审计、原始打卡等记录按合规要求长期保留。
- 租户成员软删除不级联清除工资、绩效与审计数据。

清理失败只记录告警日志，不中断循环；下一次周期会重试。运维侧可观察
`purged expired ai data` 与 `purged expired idempotency records` 日志判断
清理是否正常运行。

需要调整保留窗口时：

- 会话保留期由 `HR_AI_CONVERSATION_RETENTION_DAYS` 控制（默认 180 天），
  创建会话时自动写入 `retention_until`；设为 0 表示不自动过期。
  该值需由业务负责人与法律顾问确认后调整。
- 幂等记录与 AI 事件的过期时间由创建它们的服务写入，窗口长度见各域配置。


## 8. 审计数据的保留与容量

审计事件是合规证据，**不会自动清理**。数据保留章节里的到期清理只作用于幂等记录、
AI 运行事件、记忆条目与超期会话，审计表不在其中，也不得配置自动删除策略。

### 8.1 写入来源

| 来源 | 动作码形态 | 说明 |
| --- | --- | --- |
| 写操作审计中间件 | `http:<METHOD>:<path>` | 所有 2xx 的 POST/PATCH/PUT/DELETE |
| 服务层审计 | 业务语义码，如 `employee.export` | 关键动作，含资源 ID 与语义 |

服务层已覆盖的动作在中间件跳过列表中，避免一次操作两条记录；新增此类接口时
需要同步该列表（见 `internal/app/app.go` 中 `httpx.AuditWrites` 的跳过参数）。

### 8.2 容量估算

每条审计行约 200–400 字节（不含加密差异字段）。按每租户每天 200 次写操作估算：

| 规模 | 日增行数 | 年增行数 | 年增数据量 |
| --- | --- | --- | --- |
| 10 租户 | 2,000 | 约 73 万 | 约 200 MB |
| 100 租户 | 20,000 | 约 730 万 | 约 2 GB |
| 1,000 租户 | 200,000 | 约 7,300 万 | 约 20 GB |

实际值应以上线后一周的真实写入量为准。

### 8.3 索引与查询

审计表按 `(tenant_id, occurred_at)` 建立索引，租户内按时间倒序分页查询；
另有动作码与资源索引支持按动作筛选。查询必须带租户条件，否则会退化为全表扫描。

### 8.4 归档建议

单表超过约 5,000 万行时应考虑归档，可选方式：

1. **按月分区**：以 `occurred_at` 做范围分区，历史分区可整体迁移到归档库。
2. **导出后保留摘要**：将超过保留期的明细导出到对象存储（加密），数据库只保留
   汇总与其校验值，导出文件路径登记在案以便合规审计时调阅。

无论采用哪种方式，**归档不得删除审计内容**，只能迁移存储位置，并保留可检索的
索引信息。任何删除操作都需要法务与合规负责人书面确认。

### 8.5 只写不删的约束

数据库账号对 `audit_events` 只应有 `INSERT` 与 `SELECT` 权限，不授予 `UPDATE`
与 `DELETE`。应用层未提供任何删除或修改审计记录的接口；如发现此类能力，
应视为缺陷处理。

## 9. 常见故障

| 现象 | 排查方向 |
| --- | --- |
| `/readyz` 不就绪 | 检查 DB/Redis/NATS 连通性与凭据；查看启动日志中的依赖错误 |
| 事件未消费、审批不流转 | 确认 `HR_CONSUMER_ROLE` 已设置（避免 API 与 worker 双重订阅）、JetStream consumer pending 是否堆积 |
| 全站 403 | 检查权限目录与角色模板是否包含对应权限码；`make db-check` 的权限目录一致性测试会拦截此类缺陷 |
| 搜索无结果 | 检查 Qdrant 连通性与向量对账日志；确认文档已定稿（索引只处理定稿文档） |
| 上传失败 | 检查 SeaweedFS Admin 与卷容量（`-volume.max`）、S3 凭据 |
