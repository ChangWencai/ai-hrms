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
| `HR_SERVICE_MODE` | `dev` | go-zero 运行模式，生产应设为 `pro` |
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

### 4.1 MySQL

需要备份的对象：业务库 `hrms`（含租户数据、审计、Outbox/Inbox、幂等记录）。

```bash
# 备份（推荐在低峰期，使用一致性快照）
docker compose exec -T mysql sh -c 'mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" \
  --single-transaction --routines --triggers hrms' > backup-hrms-$(date +%Y%m%d%H%M).sql

# 恢复（先停止 api 与 worker，避免恢复期间继续写入）
docker compose stop api worker
docker compose exec -T mysql sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" hrms' < backup-hrms-YYYYMMDDHHMM.sql
docker compose start api worker
```

恢复后必须校验：`make db-check`（结构）、迁移版本（`migrations/` 已全部应用）、
以及 `GET /readyz` 返回就绪。

### 4.2 对象存储

SeaweedFS 保存知识库文件与员工附件；数据库只保存元数据与校验值。二者必须
**成对恢复**，否则会出现元数据存在而文件缺失。建议挂载独立卷并做卷级快照。

### 4.3 向量索引

Qdrant 索引可由业务数据重建：服务内置后台对账任务每 30 秒调用
`ReconcileVectors`，把缺失/失败的文档重新索引。因此 Qdrant 损坏时可清空后
依靠对账重建，无需单独备份。

## 5. 迁移与升级

1. 备份数据库（见 4.1）。
2. 按编号顺序应用 `migrations/` 中未执行的 SQL（迁移只允许新增列/表，必须保持幂等可重放）。
3. 部署新版本二进制或镜像。
4. 等待 `/readyz` 就绪，观察 5xx 比例与事件积压。

迁移必须递增编号、以分号结尾，且只能引用基线中存在的表；`make db-check`
会静态校验这些规则。

## 6. 常见故障

| 现象 | 排查方向 |
| --- | --- |
| `/readyz` 不就绪 | 检查 DB/Redis/NATS 连通性与凭据；查看启动日志中的依赖错误 |
| 事件未消费、审批不流转 | 确认 `HR_CONSUMER_ROLE` 已设置（避免 API 与 worker 双重订阅）、JetStream consumer pending 是否堆积 |
| 全站 403 | 检查权限目录与角色模板是否包含对应权限码；`make db-check` 的权限目录一致性测试会拦截此类缺陷 |
| 搜索无结果 | 检查 Qdrant 连通性与向量对账日志；确认文档已定稿（索引只处理定稿文档） |
| 上传失败 | 检查 SeaweedFS Admin 与卷容量（`-volume.max`）、S3 凭据 |
