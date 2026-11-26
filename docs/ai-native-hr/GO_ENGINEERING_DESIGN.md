# Go 工程初始化与运行约定

**文档编号：** ENG-001  
**文档版本：** V1.0  
**对应设计：** 系统总体架构、数据库、API、AI Agent  
**工程模式：** Go Monorepo，单 Go module，模块化单体优先

## 1. 初始化结果

仓库以一个根 `go.mod` 管理 Gateway、Worker 和共享内部包。MVP 保持一个依赖图和一个版本锁，业务边界通过内部模块与领域接口建立。没有业务实现的领域服务暂时不生成空目录，避免产生无法构建的伪服务。获得真实部署或协作边界后再拆分 Go module 或独立服务。

```text
apps/
  gateway-api/                 HTTP 服务入口
workers/
  event-worker/                事件 Worker 入口，等待消费者实现
internal/
  platform/
    audit/                     追加式审计写入
    config/                    环境配置读取与校验
    probes/                    依赖探针、HTTP 健康路由
    service/                   API / Worker 共享进程启动
    store/                     MySQL、Redis 客户端生命周期
    tenant/                    已验证租户上下文
  jobs/                        背景任务模块
  hr/                          HR 业务模块建立后新增
  ai/                          Agent、Tool、RAG、Memory 建立后新增
deployments/docker/            本地数据库账户初始化
docs/                          产品、领域、运行约定
migrations/                    现有 Schema 的增量变更
scripts/                       本地环境、检查辅助脚本
```

模块私有实现放在 `internal`，跨模块调用通过小型应用服务接口或受版本管理的 Protobuf / CloudEvents 契约完成。`pkg` 只放确实由多个独立 Go module 共享的公开协议，当前不创建空的公共工具包。

## 2. 版本与依赖

当前锁定 Go `1.27.4`、go-zero `v1.11.0`、GORM `v1.31.2`、MySQL 驱动 `v1.10.2`、go-redis `v9.24.0` 和 NATS Go Client `v1.56.0`。根 `go` 行指定最低工具链版本。开发环境启用 Go 自动工具链选择，较旧的系统 Go 会下载并切换至项目要求版本。

- 直接依赖必须提交精确版本和 `go.sum` 校验和。
- 新增依赖需要在 PR 中说明其用途、维护状态、许可证和可替代性。
- 定期运行 `go list -m -u all`、`go mod tidy` 和 `make security`，审查升级 diff 后提交锁定结果。
- 容器镜像固定版本与 registry digest。升级前确认目标架构、数据卷兼容和恢复办法。
- 禁止将 access token、云账户密钥、数据库转储或客户数据写入 Git。
- `example.com/aihr/hrms` 是当前工作区的保留域名模块路径。发布前将它替换为组织实际控制的模块域名，并统一更新 Go import。

## 3. 代码规范与检查

新增代码使用标准 `gofmt`，标识符遵循 Go 命名惯例。错误应添加足够的领域上下文，供 HTTP、gRPC 或 Worker 边界转换为稳定错误码。内部日志只包含错误类别和关联 ID，不能格式化原始 HR 请求、请求体、模型 Prompt、工具参数、工资和个人信息。

`golangci-lint` v2.15.0 配置使用 v2 格式与 Go 标准分析器，避免一次启用大量规则造成无法执行的基线。以下命令组成提交前检查：

```sh
make fmt
make vet
make test
make lint
make security
make build
```

`make fmt` 会格式化 Go 文件。CI 接入后应另行执行 `gofmt -l` 并在有输出时失败，避免把自动格式化当成静态检查。依赖漏洞报告需要结合是否可达、版本范围和可用修复版本评估，不应因为扫描工具的无条件升级建议自动修改锁文件。

## 4. 本地基础设施

`make init` 在本机生成权限为 `0600` 的随机凭据文件 `.env`。凭据和 S3 配置在 `.gitignore` 中排除。`make up` 将基础容器以前台外服务方式启动，并等待健康检查通过。

| 依赖 | 本地用途 | 本地端口 |
|---|---|---:|
| MySQL 8.4 | 载入 V1.2 数据库基线及 0002–0005 有序增量 | 13306 |
| Redis 7 | 缓存与限流基础设施 | 16379 |
| NATS JetStream 2.15 | 领域事件与后台任务 | 14222 |
| Qdrant 1.20 | AI 向量检索，`ai` Compose profile | 16333 |
| SeaweedFS 4.55 S3 Gateway | S3 API 兼容的本地对象存储，`storage` profile | 18333 |
| Jaeger 1.76 | OpenTelemetry OTLP gRPC 收集与本地 Trace 查看 | 14317 / 16686 |

本地服务仅绑定回环地址。容器标签及 digest 固定在 `compose.yaml`。MySQL 命名卷首次创建时按顺序导入 [数据库基线](DATABASE_SCHEMA.sql) 和 `migrations/0002_audit_context.sql` 至 `migrations/0005_job_assignment_primary_check.sql`。后续变更必须提供有序 SQL 增量并在发布前备份、验证和回滚；直接修改已初始化卷上的基线文件不会重新执行初始化脚本，MySQL 初始化脚本也不会自动应用到已有数据卷。

go-zero HTTP Trace 中间件和 OpenTelemetry OTLP gRPC 导出默认指向本地 Jaeger。非本机部署通过 `HR_OTEL_ENDPOINT` 配置采集器地址。应用 Trace 仅传递关联标识和低敏操作元数据，不在 span attribute 或事件中记录工资、证件号码、Prompt 或工具参数。

MinIO 镜像在本机的公开拉取路径要求注册表登录，因而本地开发使用 SeaweedFS 提供签名 S3 API。应用通过 S3 endpoint、bucket 和凭据配置，不依赖其管理界面或私有特性。生产应接入组织选择的兼容对象存储并自行管理生命周期、备份和密钥。

## 5. 多租户上下文和数据边界

`tenant.Context` 只接收认证和成员关系校验后的租户、用户、成员、策略版本及关联 ID。`tenant.FromContext` 对缺失租户或成员信息的请求失败关闭。HTTP 路由、模型返回或消息载荷中的 `tenant_id` 不可直接填入可信上下文。

领域 Repository 查询、写入、软删除和锁定都显式带 `tenant_id`。租户内联合主键和外键依据现有 SQL Schema 使用 `(tenant_id, id)`。高权限平台操作使用独立服务身份、用途校验和审计记录。新 Worker 从消息中读取租户键后，仍需验证事件来源、消费者权限和租户状态，不能复用原始用户身份。

进程启动时使用 GORM 静默 SQL 日志，避免 SQL 参数进入应用日志。go-zero 默认 HTTP 请求日志关闭，因为其错误响应日志会复制完整请求行、头部和受限长度的请求体。服务只记录启动、退出、依赖和不含请求数据的运行事件。后续请求日志应由显式脱敏中间件输出稳定路由名、状态码、耗时和关联 ID。连接池限制最大与空闲连接数，MySQL 会话使用 UTC。Redis 查询和缓存封装应统一在 key 中包含租户标识，不把缓存当作业务事实来源。

## 6. 审计、幂等和事件

### 6.1 审计写入

`internal/platform/audit.Store.Execute` 提供写操作边界。成功路径在一个显式 MySQL 事务中执行业务回调，再向 `audit_events` 插入同事务审计记录。任意一方失败均回滚。回滚后通过独立短时事务保存经过脱敏的 `failed` 或 `denied` 结果，不保存原始错误文本。

审计表与现有 Schema 对齐，包含租户、调用者成员、操作码、资源引用、Outcome、request / trace ID、策略版本以及可选的 AI Run / Tool Invocation 引用。敏感差异字段只能传入加密后的二进制数据；普通应用数据库用户仅有审计表 `INSERT` 权限，没有 `UPDATE` 或 `DELETE` 权限。数据库管理权限仍须纳入运维留痕与职责分离。

每个租户内审计 ID 由调用方注入的 ID 生成器分配，避免把单进程计数器错误地当作多实例安全的分布式 ID。应用接入鉴权中间件和领域 Repository 后，应要求所有有副作用的操作经过该事务边界。拒绝发生在业务事务外时，调用方需显式写入 `denied` 记录。

### 6.2 幂等与 Outbox

外部副作用和消息消费者沿用 [API 设计](API_DESIGN.md) 的稳定幂等键、CloudEvents `source + id`、Transactional Outbox 和持久 Inbox 约定。发布重试复用原事件 ID。消费者事务内写 Inbox 与业务状态。JetStream 去重窗口不能替代业务幂等记录。

审计、AI Run、工具调用和业务事件分别保存，互相使用关联 ID 追踪。普通事件不放工资、身份证、访问令牌、完整 Prompt 或工具原始参数。事件中只保留必要业务引用，消费者需要细节时通过当前权限校验的领域 API 查询。

### 6.3 保留和导出

保留期限需按数据分类、劳动争议处理、合同约定和法定留存义务经法律顾问确认，不能由基础骨架硬编码一个适用于全部 HR 数据的期限。销毁流程应同时考虑主库、备份、对象版本、检索向量、日志和第三方模型留存。数据导出需要记录操作者、租户、范围、用途、接收方和结果。

## 7. 合规落地边界

产品面向中国大陆企业。代码基线只提供可执行的最小控制点，是否适用任何许可、备案、告知、授权、跨境、安全评估或算法要求，应依据实际产品模式、处理角色和业务数据由法律顾问判断。

- 依据个人信息保护法评估处理目的、最小必要、敏感个人信息、员工告知和合法性基础。人力资源管理所需处理应与依法制定的劳动规章制度或依法签订的集体合同等具体条件对应评估。
- 按修订后自 2026 年 1 月 1 日施行的网络安全法复核网络运营安全控制和 AI 风险治理。将适用要求映射到责任人、控制措施与审计证据，再根据真实 SaaS 运营模式确认义务边界。
- 依据 2025 年 5 月 1 日施行的个人信息保护合规审计管理办法，保留处理活动、控制措施及合规审计证据，并根据实际处理者角色、规模和触发条件判定审计安排。
- 评估人事、招聘和绩效场景是否构成自动化决策，按实际影响配置解释、异议、人工复核和公平性测试。
- 生成式 AI 管理办法是否适用，取决于具体服务对象和服务方式。面向境内公众提供生成式 AI 服务与企业内部研发或使用场景的适用条件不同。
- 模型、存储或运维涉及境外主体时，依据实际出境数据类别、主体及处理场景，评估数据出境规则和跨境人力资源处理安排。
- 数据保留、重大个人信息处理、权限撤销、账户关闭、泄露响应和第三方委托处理均需形成可操作的控制与证据。

参考官方文本：

- [《中华人民共和国个人信息保护法》](https://www.cac.gov.cn/2021-08/20/c_1631050028355286.htm)
- [修订后的《中华人民共和国网络安全法》](https://www.cac.gov.cn/2025-12/29/c_1768735112911946.htm)
- [《个人信息保护合规审计管理办法》](https://www.cac.gov.cn/2025-02/14/c_1741233507681519.htm)
- [《生成式人工智能服务管理暂行办法》](https://www.cac.gov.cn/2023-07/13/c_1690898327029107.htm)
- [《促进和规范数据跨境流动规定》](https://www.cac.gov.cn/2024-03/22/c_1712776611775634.htm)

以上是工程实现与产品待办边界，不构成法律意见或合规认证。

## 8. 运行入口与当前范围

```sh
make init       # 创建本地随机密钥
make up         # 启动基础设施并等待健康检查
make run-api    # 启动 API 骨架
make run-worker # 启动未接入消费者的 Worker 骨架
make check      # 格式化、静态分析、测试和 lint
make security   # 检查 Go 依赖漏洞
make build      # 构建两个入口
```

API 提供 `/healthz` 和检查数据库、Redis、NATS 连接的 `/readyz`。Worker 目前仅启动和探测基础依赖。没有消费者注册时，`/readyz` 明确返回不可用，避免被调度到尚未实现的消息工作。

### 8.1 内嵌本地配置

在没有 Docker 的开发机上，进程支持一组内嵌依赖开关，用于本地运行与自动化测试：

| 环境变量 | 取值 | 说明 |
|---|---|---|
| `HR_DB_DRIVER` | `mysql`（默认）/ `sqlite` | `sqlite` 使用 `HR_SQLITE_PATH`，仅用于本地开发和测试；生产仍使用 MySQL 与有序 SQL 迁移 |
| `HR_CACHE_DRIVER` | `redis`（默认）/ `memory` | `memory` 提供进程内刷新会话与验证码存储 |
| `HR_BROKER_DRIVER` | `nats`（默认）/ `memory` | `memory` 提供进程内领域事件投递 |
| `HR_DEV_MAILBOX` | `0`（默认）/ `1` | 开发模式将邀请与验证码写入 WARN 日志；生产必须关闭 |
| `HR_DEV_VERIFICATION_CODE` | 6–8 位字符串 | 开发模式固定手机验证码；生产不得设置 |
| `HR_SQLITE_PATH` | 路径 | 内嵌数据库文件，默认 `.local/hrms.db` |

`make run-api-dev` 组合上述开关启动 API，因此无需外部依赖即可联调 REST、租户、成员与角色接口；`make dev-reset` 清理内嵌数据库。内嵌配置使用 GORM AutoMigrate 仅创建本地结构，不能替代生产迁移。

### 8.2 已实现范围

当前代码已实现：租户注册、手机号登录/刷新/退出、租户切换、邮箱验证与邀请接受、成员与角色权限（含数据范围）、租户设置与 AI 设置、脱敏审计查询、平台租户与用量查询、事务性 Outbox/Inbox 与幂等记录基础、内嵌配置下的完整 HTTP 链路与集成测试。组织人事、假勤、工作流、知识库与 AI Runtime 正在按数据库设计第 8 节顺序实现。

业务身份认证、RBAC / ABAC、HR Repository、业务 REST / gRPC 方法、事件消费者、NATS Stream 与 durable consumer、Outbox Relay、迁移协调器、密钥 KMS、S3 bucket 权限和生产部署均需对应业务阶段实现。它们不由健康检查骨架宣称已完成。