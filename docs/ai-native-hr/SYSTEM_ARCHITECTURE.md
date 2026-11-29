# AI Native HR SaaS 系统总体架构设计

**文档编号：** ARCH-001  
**文档版本：** V1.0  
**关联文档：** PRD V1.0  
**技术栈：** Go + go-zero + MySQL + Redis + NATS + AI Agent  
**架构模式：** Domain-Driven Design + Modular Architecture + Event-Driven Architecture  
**部署模式：** Multi-Tenant SaaS

---

# 1. 架构设计目标

## 1.1 核心目标

构建一套面向 50～500 人规模企业的 AI Native HR SaaS 系统。

架构需要满足：

1. 支持多企业租户。
2. 支持完整 HR 业务。
3. 支持 AI Agent 自主理解和执行授权任务。
4. 支持企业自定义业务规则。
5. 支持工作流和人工审批。
6. 支持多模型供应商。
7. 支持业务服务独立演进。
8. 支持后续服务拆分和水平扩展。
9. 支持企业数据隔离及完整审计。
10. 支持 SaaS 平台商业化运营。

## 1.2 架构原则

| 原则 | 具体要求 |
|---|---|
| Domain First | 按业务领域组织代码和服务 |
| AI Decoupling | AI 与传统业务服务解耦 |
| Business Source of Truth | 业务服务是数据唯一可信来源 |
| Event Driven | 跨领域异步通信优先使用事件 |
| Tenant Isolation | 所有业务操作携带租户上下文 |
| Human in the Loop | 高风险操作必须人工授权 |
| Observability | 全链路日志、指标和追踪 |
| Evolutionary Architecture | 支持从模块化单体向微服务演进 |

---

# 2. 总体技术架构

## 2.1 架构分层

系统分为八个层次：

1. 用户交互层。
2. API 接入层。
3. 身份与权限层。
4. HR 业务服务层。
5. AI Agent 平台层。
6. 工作流与事件层。
7. 数据存储层。
8. 基础设施层。

## 2.2 总体架构图

```mermaid
flowchart TB
    subgraph Client["用户交互层"]
        Web["HR 管理后台 Web"]
        Mobile["员工移动端 H5"]
        AIUI["AI 工作台"]
        Admin["SaaS 平台管理端"]
    end

    subgraph Gateway["API 接入层"]
        GatewayAPI["API Gateway"]
        Auth["Authentication"]
        RateLimit["Rate Limiter"]
    end

    subgraph Core["业务服务层"]
        IAM["IAM / Tenant"]
        Org["Organization"]
        Employee["Employee"]
        Recruitment["Recruitment"]
        Attendance["Attendance"]
        Payroll["Payroll"]
        Performance["Performance"]
        Training["Training"]
        ESS["Employee Service"]
        Analytics["Analytics"]
    end

    subgraph AI["AI Agent 平台"]
        AgentRuntime["Agent Runtime"]
        ModelGateway["LLM Gateway"]
        Context["Context Builder"]
        ToolRegistry["Tool Registry"]
        RAG["RAG Engine"]
        Guardrail["Guardrails"]
        Audit["AI Audit"]
    end

    subgraph Workflow["流程与事件"]
        WF["Workflow Engine"]
        NATS["NATS JetStream"]
        Outbox["Transactional Outbox"]
        Worker["Background Workers"]
    end

    subgraph Data["数据层"]
        MySQL["MySQL"]
        Redis["Redis"]
        Vector["Vector DB"]
        Object["Object Storage"]
        Search["Search Index"]
    end

    subgraph Infra["基础设施"]
        OTel["OpenTelemetry"]
        Prom["Prometheus"]
        Grafana["Grafana"]
        Loki["Loki"]
    end

    Client --> Gateway
    Gateway --> Core
    Gateway --> AI

    AI --> Core
    AI --> Workflow

    Core --> MySQL
    Core --> Redis
    Core --> Outbox

    Outbox --> NATS
    NATS --> Worker
    Worker --> Core

    AI --> Vector
    AI --> Object
    AI --> Search

    Core --> OTel
    AI --> OTel
    Workflow --> OTel
    OTel --> Prom
    OTel --> Loki
    Prom --> Grafana
```

## 2.3 各层职责

### 用户交互层

负责：

- 企业 HR 管理。
- 员工自助服务。
- AI 对话。
- SaaS 平台运营。

### API 接入层

负责：

- 请求路由。
- 登录认证。
- Token 验证。
- 请求限流。
- 参数基础校验。
- Trace ID 生成。
- API 版本管理。

### 身份与权限层

负责：

- 用户身份。
- 企业租户。
- 角色权限。
- 数据范围。
- 字段权限。
- AI Tool 授权。

### HR 业务服务层

负责所有确定性的 HR 业务逻辑。

AI 不直接访问数据库，而是通过业务服务完成查询和操作。

### AI Agent 平台层

负责：

- 用户意图理解。
- Agent 路由。
- 上下文构建。
- 模型调用。
- Tool Calling。
- RAG。
- 风险判断。
- 人工确认。
- AI 执行审计。

### 流程与事件层

负责：

- 审批流程。
- 异步任务。
- 领域事件。
- 事件重试。
- 消息幂等。
- 后台任务执行。

### 数据层

负责：

- 业务关系数据。
- 缓存。
- 文件。
- 向量检索。
- 全文搜索。

---

# 3. 技术选型

## 3.1 后端技术栈

| 技术 | 选型 | 用途 |
|---|---|---|
| 编程语言 | Go | 核心业务服务 |
| 微服务框架 | go-zero | API、RPC 服务 |
| ORM | GORM v2 | MySQL 数据访问 |
| 数据库 | MySQL 8 | 业务数据 |
| 缓存 | Redis | 缓存、分布式锁、限流 |
| 消息队列 | NATS JetStream | 领域事件和异步任务 |
| RPC | gRPC | 内部服务通信 |
| API | RESTful | 前端接口 |
| API 文档 | Swagger / OpenAPI | 接口文档 |
| 日志 | zerolog / logx | 结构化日志 |
| 链路追踪 | OpenTelemetry | 全链路追踪 |
| 配置管理 | YAML + 环境变量 | 应用配置 |

建议统一 Go 版本和依赖版本，在项目初始化时建立版本锁定策略。

## 3.2 前端技术栈

| 技术 | 选型 | 用途 |
|---|---|---|
| 框架 | Vue 3 | Web 前端 |
| 语言 | TypeScript | 类型安全 |
| 构建工具 | Vite | 前端构建 |
| UI | Element Plus | 管理后台 |
| 状态管理 | Pinia | 全局状态 |
| 路由 | Vue Router | 页面路由 |
| HTTP | Axios | API 调用 |
| 图表 | ECharts | 数据分析 |
| Markdown | Markdown Renderer | AI 回复展示 |

员工端第一阶段使用响应式 H5，后续根据实际客户需求决定是否开发独立小程序。

## 3.3 AI 技术栈

| 技术 | 建议方案 | 用途 |
|---|---|---|
| Agent Runtime | Go 自研 | Agent 执行引擎 |
| LLM Gateway | Go 自研 | 模型统一接入 |
| 模型 | OpenAI / Claude / Gemini / 国产模型 | 大语言模型 |
| Embedding | 可替换模型服务 | 文本向量化 |
| Vector DB | Qdrant | 向量检索 |
| RAG | 自研检索编排 | 企业知识问答 |
| 文档解析 | Python Worker / 第三方服务 | PDF、DOCX 等 |
| Guardrails | 规则引擎 + 模型辅助 | 风险控制 |
| Evaluation | 离线评测集 + 自动化测试 | AI 质量评估 |

模型供应商通过统一接口接入，不能将业务逻辑绑定到某个模型。

## 3.4 基础设施

| 技术 | 用途 |
|---|---|
| Docker | 容器化 |
| Docker Compose | 本地开发环境 |
| Kubernetes | 后续规模化部署 |
| Nginx | 反向代理 |
| MinIO / S3 | 文件存储 |
| Prometheus | 指标采集 |
| Grafana | 监控面板 |
| Loki | 日志聚合 |
| Tempo | 链路追踪 |

---

# 4. 后端服务划分

## 4.1 服务拆分原则

按照业务领域划分服务，而不是按照数据库表划分服务。

每个业务服务拥有自己的业务逻辑和数据访问边界。

禁止：

- 服务 A 直接操作服务 B 的数据库表。
- AI Runtime 直接访问 HR 数据库。
- 一个服务随意修改其他服务的数据。
- 使用跨服务数据库事务维持业务一致性。

跨服务业务协作使用 RPC、领域事件或工作流。

## 4.2 核心服务清单

### 1. gateway-api

职责：

- 对外 HTTP API。
- 登录态校验。
- 路由转发。
- 请求限流。
- Trace 上下文。
- API 版本管理。

### 2. iam-rpc

职责：

- 用户管理。
- 企业租户管理。
- 角色管理。
- 权限管理。
- 数据范围管理。
- 登录认证。
- 企业成员关系。

### 3. org-rpc

职责：

- 公司主体。
- 组织架构。
- 部门。
- 岗位。
- 职级。
- 组织历史记录。

### 4. employee-rpc

职责：

- 员工档案。
- 入职。
- 转正。
- 调岗。
- 调薪。
- 离职。
- 合同。

### 5. recruitment-rpc

职责：

- 招聘需求。
- 招聘职位。
- 候选人。
- 简历。
- 面试。
- Offer。

### 6. attendance-rpc

职责：

- 考勤规则。
- 班次。
- 排班。
- 打卡。
- 请假。
- 加班。
- 考勤月结。

### 7. payroll-rpc

职责：

- 薪资档案。
- 薪酬结构。
- 工资项目。
- 薪酬规则。
- 工资核算。
- 工资单。

### 8. performance-rpc

职责：

- 绩效周期。
- 绩效目标。
- 绩效模板。
- 绩效评价。
- 绩效结果。

### 9. training-rpc

职责：

- 培训课程。
- 培训计划。
- 培训报名。
- 学习记录。
- 考试。

### 10. workflow-rpc

职责：

- 流程定义。
- 流程版本。
- 流程实例。
- 审批任务。
- 审批记录。
- 流程状态。

### 11. ai-rpc

职责：

- AI Chat。
- Agent Runtime。
- 模型网关。
- Tool Registry。
- Context Builder。
- RAG。
- AI 任务管理。
- AI 审计。

### 12. notification-rpc

职责：

- 站内消息。
- 邮件通知。
- 短信通知。
- 待办提醒。
- 审批通知。

### 13. analytics-rpc

职责：

- 指标查询。
- 人力资源统计。
- 数据聚合。
- BI 查询。
- 分析报告。

### 14. platform-rpc

职责：

- SaaS 套餐。
- 订阅。
- 账单。
- 租户资源配额。
- 平台运营。
- 模型用量统计。

## 4.3 Worker 服务

Worker 负责异步执行任务。

建议拆分：

| Worker | 职责 |
|---|---|
| ai-worker | Agent 异步任务、文档处理 |
| event-worker | 领域事件消费 |
| notification-worker | 通知发送 |
| payroll-worker | 工资批量核算 |
| attendance-worker | 考勤月结 |
| analytics-worker | 统计任务 |

Worker 与业务服务之间通过 RPC 和事件协作。

## 4.4 MVP 部署建议

虽然逻辑上划分为多个服务，但 MVP 阶段不建议全部独立部署。

建议分三个部署单元：

**第一阶段：**

- gateway-api
- core-api（内部按领域模块划分）
- ai-service
- worker

**第二阶段：**

将高频变化和资源消耗明显的模块拆成独立服务，例如：

- attendance-service
- payroll-service
- recruitment-service
- ai-service

**第三阶段：**

根据客户规模、吞吐量、团队协作边界继续拆分。

注意：即使第一阶段采用模块化单体，也应保持模块接口、领域边界和数据访问边界清晰。

---

# 5. AI Agent 平台架构

## 5.1 核心架构

AI 平台由以下组件构成：

1. Agent Runtime。
2. Agent Router。
3. Context Builder。
4. LLM Gateway。
5. Tool Registry。
6. Tool Executor。
7. RAG Engine。
8. Guardrails。
9. Approval Manager。
10. Memory Manager。
11. Audit Manager。
12. Evaluation Engine。

## 5.2 Agent 执行流程

```mermaid
flowchart TD
    A["用户输入"] --> B["身份认证"]
    B --> C["构建租户与用户上下文"]
    C --> D["Context Builder"]
    D --> E["Agent Router"]
    E --> F["LLM Gateway"]
    F --> G{"是否需要调用 Tool"}
    G -->|否| H["生成自然语言回答"]
    G -->|是| I["Tool 参数校验"]
    I --> J["权限校验"]
    J --> K["风险等级判断"]
    K --> L{"是否需要人工确认"}
    L -->|是| M["展示执行预览"]
    M --> N["用户确认"]
    N --> O["重新校验权限和参数"]
    O --> P["Tool Executor"]
    L -->|否| P
    P --> Q["业务 RPC"]
    Q --> R["业务结果"]
    R --> S["审计记录"]
    S --> T["LLM 组织结果"]
    T --> U["返回用户"]
```

## 5.3 Agent Runtime

负责：

- 接收用户输入。
- 管理会话。
- 维护任务状态。
- 调用模型。
- 管理 Tool Calling。
- 处理人工确认。
- 控制执行次数。
- 控制 Token 消耗。
- 控制超时。
- 保存执行快照。

Agent Runtime 不直接实现 HR 业务规则。

## 5.4 LLM Gateway

统一模型接口：

```go
type ModelRequest struct {
    Model        string
    Messages     []Message
    Tools        []ToolDefinition
    Temperature  float64
    MaxTokens    int
    TenantID     int64
    UserID       int64
}

type ModelResponse struct {
    Content      string
    ToolCalls    []ToolCall
    InputTokens  int
    OutputTokens int
    FinishReason string
}

type ModelProvider interface {
    Chat(ctx context.Context, req ModelRequest) (*ModelResponse, error)
}
```

不同模型适配器实现统一接口。

支持：

- OpenAI 兼容接口。
- Claude。
- Gemini。
- 国产模型。
- 企业自定义模型服务。

需要注意：实际接入时应按供应商协议处理不同的工具调用、流式响应和多模态能力，不能假设所有模型接口完全一致。

## 5.5 Tool Registry

统一管理 AI 可调用的业务工具。

示例：

| Tool | 所属服务 | 风险 |
|---|---|---|
| employee.get | employee | L1 |
| employee.list | employee | L1 |
| employee.create | employee | L3 |
| attendance.get | attendance | L1 |
| leave.create | attendance | L3 |
| payroll.get | payroll | L4 |
| payroll.calculate | payroll | L4 |
| workflow.start | workflow | L3 |
| analytics.query | analytics | L1 |

每次 Tool 调用必须：

1. 验证 Tool 是否注册。
2. 校验参数 Schema。
3. 校验用户权限。
4. 校验租户范围。
5. 校验数据范围。
6. 检查风险等级。
7. 执行人工确认策略。
8. 调用业务服务。
9. 记录审计。

## 5.6 Context Builder

负责构建模型需要的上下文。

上下文包含：

- User Context。
- Tenant Context。
- Organization Context。
- Business Context。
- Knowledge Context。
- Task Context。

敏感字段在进入模型前需要按策略脱敏。

## 5.7 Memory Manager

分为：

- Session Memory：当前对话上下文。
- User Preference：用户主动设置的偏好。
- Enterprise Knowledge：企业知识库。

业务事实必须从 HR 业务服务读取，不能使用 AI Memory 替代业务数据。

---

# 6. 工作流架构

## 6.1 工作流引擎定位

工作流引擎负责管理确定性业务流程。

AI 负责理解和辅助创建任务，Workflow 负责状态和业务执行。

## 6.2 工作流架构

```mermaid
flowchart TB
    User["用户 / AI Agent"]
    API["Workflow API"]
    Engine["Workflow Engine"]
    Definition["流程定义与版本"]
    Instance["流程实例"]
    Task["审批任务"]
    Event["领域事件"]
    NATS["NATS"]
    Business["HR 业务服务"]

    User --> API
    API --> Engine
    Engine --> Definition
    Engine --> Instance
    Engine --> Task
    Engine --> Event
    Event --> NATS
    NATS --> Business
    Business --> Engine
```

## 6.3 技术选型

候选方案：

- MVP：持久化状态机。
- 复杂长流程：Temporal。

建议先实现明确的业务状态机。

当出现复杂长事务、长时间等待、跨服务补偿、流程版本升级等需求时，再评估 Temporal。

## 6.4 工作流必须支持

- 流程版本。
- 实例状态。
- 节点状态。
- 审批记录。
- 超时。
- 重试。
- 幂等。
- 补偿。
- 流程暂停。
- 流程终止。

## 6.5 工作流运行与恢复

### 责任边界

- Workflow Service 是流程版本、实例、待办和审批动作的唯一写入方。业务领域服务是员工、用工关系、请假申请及额度账本的唯一写入方。共享数据库部署不改变所有权，生产服务不得直接读写其他领域的表。
- MVP 用持久化顺序审批状态机执行请假、入职、转正和离职模板。请假默认模板依次设置直属上级、人事两个必审节点。直属上级由申请人所选用工关系在流程启动时有效的主任职关系解析；人事审批人由租户模板配置解析，且必须是具有 `leave.approve` 权限的有效成员。审批动作仍须通过 Workflow 受派任务校验。招聘需求及加班审批接入列为 P1。每个节点在流程模板中依序定义节点码、审批人解析方式及可选截止时间。P0 不开放任意脚本、模型生成条件分支或可视化流程设计器。
- 流程启动时固定已发布的 `workflow_version_id`、业务单据引用、必要变量快照及审批人解析结果，后续组织任职或流程配置变更不改写已启动流程的节点和受派人。已启动实例继续执行原版本。任何必需节点无法解析出合格审批人时，流程启动进入 `blocked`，保留申请并通知有权配置流程的租户管理员，修复后按原事件幂等恢复。

### 状态与动作

| 对象 | 状态 | 迁移和结果 |
|---|---|---|
| Instance | `running`、`completed`、`rejected`、`cancelled` | 全部必需节点获批后变为 `completed`；任一节点驳回后变为 `rejected` 并取消其余待办；满足业务撤回条件时变为 `cancelled`。终态不可恢复修改 |
| Task | `pending`、`approved`、`rejected`、`cancelled` | 有效受派人可执行 `approve` 或 `reject`。通过后按顺序创建下一待办，最后一个通过时完成实例；驳回会结束实例并取消剩余待办 |

决策者必须是任务受派成员或经策略明确授权的代理成员。MVP 的任务动作是 `approve`、`reject`，驳回必须提供可给申请人查看的理由。每次动作带任务和实例预期版本及幂等键。服务在同一 Workflow 本地事务中锁定并校验版本、操作者、状态和有效成员关系，追加 `workflow_actions`，更新 Task/Instance 并写 Outbox。并发重复动作返回第一次处理结果，版本冲突返回重新读取任务的错误。

P0 默认禁止申请人与审批人相同，AI 发起者确认 Tool 参数也不能替代 Workflow 指定审批人的独立决定。若部门规模导致必须由同一人处理，租户负责人须通过明确的人工流程批准例外并形成审计记录；首版模板不开放此例外设置。

### 发起、业务生效与事件闭环

1. 业务服务本地事务保存草稿提交状态及 `...submitted.v1` Outbox 事件，立即返回 `submitted`。该状态表示提交已持久化，审批任务尚可能未生成。
2. Workflow 消费事件并以 `source + id` 去重，按单据类型选择租户已发布模板，并经受限领域 API 核验该单据仍处于可启动状态。以业务单据引用执行启动幂等。创建实例、首个 Task、动作记录和 `workflow.instance.started.v1` Outbox 事件在 Workflow 本地事务提交。若撤回事件先于延迟的启动事件到达，服务记录已结束单据引用，之后不得补建流程。初始化重试复用相同请求引用，只产生一个活动实例。
3. 通知和 AI Run 通过 Workflow 事件显示待办及 `awaiting_approval`。事件只含租户、流程和单据不透明 ID、状态、受派成员引用及关联 ID。AI Runtime 记录等待状态；Workflow 的任务决策仍是审批结果的权威记录。
4. Workflow 完成或驳回时写入 `workflow.task.completed.v1` 和实例结果事件。业务服务按 Inbox 幂等消费，在自己的本地事务更新申请状态及账本，写领域事件和 Outbox。请假获批后将额度预占转为已使用，驳回或合法撤回时释放预占。Workflow 决策和业务生效因此是两个可追踪状态，接口及页面不得将“已审批”提前表示为“已生效”。
5. 事件通知可能重复或延迟。消费者先写 Inbox，再提交本地投影或业务变更。顺序通过聚合版本检查。缺少事件、版本有缺口或不可恢复的业务冲突进入告警与隔离队列；对账任务按流程及单据 ID 查询权威服务并安全重试，不直接篡改其他服务数据。临时没有匹配流程模板或节点负责人时，保留申请和额度预占，暴露 `workflowStartStatus: blocked` 及安全原因码，通知有权处理的租户管理员；配置修复后以原事件 ID 重放。处理前再次核验申请状态。

当前共库部署中，Offer 提交作为同步特例：Recruitment 和 Workflow 在同一事务提交 Offer 关联、流程实例、首个待办（如可分派）与 Workflow Outbox，不另发提交事件。Workflow 仍独占审批决策，Recruitment 核验已提交的终态并在其 Inbox 事务内更新 Offer；只有审批结果已同步的 Offer 才能发放。

### 截止、重试与人工恢复

- Task `due_at` 用于待办逾期展示和通知。MVP 到期只触发可重试提醒与运营监控，不自动批准、驳回或变更受派人。后续配置升级规则时须由新版流程定义明确批准人和适用条件。
- HTTP/gRPC 调用显式设置 Deadline。超时后先按稳定幂等键读取操作结果，再决定是否重试。只有暂态错误使用有上限的指数退避；参数、权限、版本或状态错误进入人工可处理错误。
- 服务重启时扫描未完成的 Outbox、Inbox 和 `running` 流程，按持久状态恢复。不要靠进程内计时器作为唯一任务状态来源。取消或撤回必须经业务服务验证单据状态，再由 Workflow 关闭待办。
- 跨服务失败采用各服务所有权内的重试、事件对账和显式补偿，不使用跨服务数据库事务。不可逆业务变化不以删除记录回滚，使用新的补偿事件和账本流水表达。

MVP 状态和表映射分别复用 `workflow_instances.status`、`workflow_tasks.status`、`workflow_actions.action_code`、`workflow_versions.definition_json`、`outbox_events` 和消费者 `event_inbox`。实例通过 `(subject_type, subject_id)` 关联领域单据；该引用不建立跨域外键。具体 HTTP 操作和事件载荷以[API 设计](API_DESIGN.md)为准。

---

# 7. 数据架构

## 7.1 数据存储选型

| 数据类型 | 存储 | 说明 |
|---|---|---|
| 企业数据 | MySQL | 核心业务数据 |
| 用户数据 | MySQL | IAM |
| 员工数据 | MySQL | HR 主数据 |
| 会话数据 | MySQL / Redis | 持久化与缓存 |
| 缓存 | Redis | 高频读取 |
| 异步消息 | NATS JetStream | 领域事件 |
| 企业文件 | S3 / MinIO | 文档和附件 |
| 向量数据 | Qdrant | RAG |
| 全文检索 | MySQL / 搜索引擎 | 文档检索 |

## 7.2 MySQL

第一阶段采用共享数据库、共享 Schema。

所有租户业务数据必须携带 tenant_id。

核心约束：

- tenant_id 不允许由用户请求随意指定。
- tenant_id 从认证后的服务端上下文获取。
- 唯一索引包含 tenant_id。
- 查询必须自动附加租户条件。
- 更新和删除必须同时校验租户。
- 跨租户查询只能通过经过授权的平台级服务执行。

## 7.3 Redis

Key 必须具有租户前缀。

示例：

```text
hr:{tenant_id}:user:{user_id}
hr:{tenant_id}:employee:{employee_id}
hr:{tenant_id}:session:{session_id}
hr:{tenant_id}:rate_limit:{user_id}
```

不要把 Redis 当作业务数据唯一存储。

## 7.4 NATS JetStream

主要用途：

- EmployeeCreated。
- EmployeeResigned。
- LeaveApproved。
- AttendanceClosed。
- PayrollCalculated。
- CandidateHired。
- WorkflowCompleted。

事件需要包含：

```go
type EventEnvelope struct {
    EventID       string
    EventType     string
    TenantID      int64
    AggregateID   string
    AggregateType string
    Version       int64
    OccurredAt    time.Time
    TraceID       string
    Payload       json.RawMessage
}
```

消费者必须幂等。

## 7.5 Transactional Outbox

业务数据和待发布事件必须在同一个本地数据库事务内写入。

由后台 Worker 将 Outbox 事件投递至 NATS。

避免出现：

业务事务成功，但事件发布失败，导致下游数据不一致。

---

# 8. 多租户架构

## 8.1 租户模型

需要区分：

- Tenant：SaaS 客户空间。
- Legal Entity：企业法人主体。
- Organization：组织。
- Department：部门。
- Employee：自然人员工。
- Employment：用工关系。
- Job Assignment：任职关系。

不能简单把租户、企业主体和部门设计成同一个概念。

## 8.2 用户与租户关系

一个用户可以加入多个企业。

关系：

```text
users
    |
    | N:M
    |
tenant_memberships
    |
    |
tenants
```

用户切换企业后，需要重新生成或刷新租户上下文。

## 8.3 租户上下文

每个业务请求必须携带：

```go
type TenantContext struct {
    TenantID   int64
    UserID     int64
    Roles      []string
    Permissions []string
    DataScopes []DataScope
    TraceID    string
}
```

TenantID 必须来自已验证的身份与成员关系，不能信任请求参数或模型输出。

## 8.4 数据隔离策略

所有服务统一执行：

- 租户校验。
- 用户校验。
- 角色校验。
- 数据范围校验。
- 字段权限校验。

AI Tool 也必须遵守相同规则。

---

# 9. 安全架构

## 9.1 身份认证

支持：

- 账号密码登录。
- 手机号验证码。
- 企业邀请。
- 多企业切换。
- 登录状态管理。

后续支持企业 SSO。

## 9.2 权限架构

采用 RBAC + ABAC。

RBAC 决定用户可以做什么。

ABAC 决定用户可以操作哪些数据。

例如：

部门经理可以查看本部门员工，但不能查看其他部门员工的薪资。

## 9.3 敏感信息保护

重点保护：

- 身份证。
- 手机号。
- 银行卡。
- 工资。
- 合同。
- 医疗相关信息。

使用字段级权限、加密和脱敏。

## 9.4 AI 安全

必须实施：

1. RAG 检索前权限过滤。
2. Tool 执行前权限校验。
3. 敏感信息进入模型前脱敏。
4. 模型输出后的敏感信息检查。
5. Prompt Injection 防护。
6. 高风险任务人工确认。
7. AI 操作审计。

---

# 10. 可观测性架构

## 10.1 日志

统一 JSON 结构化日志。

至少包含：

- timestamp。
- level。
- service。
- tenant_id（注意日志访问权限）。
- user_id。
- trace_id。
- request_id。
- operation。
- error。

## 10.2 Metrics

业务指标：

- API 请求量。
- API 错误率。
- RPC 延迟。
- 数据库连接池。
- Redis 命中率。
- NATS 消费延迟。
- Worker 任务成功率。

AI 指标：

- Token 使用量。
- 模型响应时间。
- 模型错误率。
- Tool 调用次数。
- Agent 任务成功率。
- RAG 命中率。
- 人工确认比例。
- 单租户 AI 成本。

## 10.3 Trace

通过 OpenTelemetry 实现：

```text
HTTP Request
    |
    v
Gateway
    |
    v
AI Runtime
    |
    v
LLM Gateway
    |
    v
Tool Executor
    |
    v
Employee RPC
    |
    v
MySQL
```

Trace ID 需要通过 HTTP、gRPC 和消息事件传播。

不得将完整工资、身份证等敏感内容写入普通日志。

---

# 11. 部署架构

## 11.1 开发环境

Docker Compose：

```text
ai-native-hr-saas/
├── deployments/
│   ├── docker/
│   │   ├── docker-compose.yml
│   │   ├── mysql/
│   │   ├── redis/
│   │   ├── nats/
│   │   ├── qdrant/
│   │   ├── minio/
│   │   └── observability/
│   └── environments/
│       ├── local/
│       ├── test/
│       └── production/
```

## 11.2 生产环境

第一阶段：

- Nginx。
- API 服务。
- AI 服务。
- Worker。
- MySQL。
- Redis。
- NATS。
- 对象存储。

根据负载逐步引入：

- Kubernetes。
- MySQL 高可用。
- Redis 高可用。
- 消息集群。
- 多可用区部署。

## 11.3 环境隔离

至少提供：

- local。
- dev。
- test。
- staging。
- production。

生产环境密钥不能提交到代码仓库。

---

# 12. Go 项目工程结构

建议使用 Monorepo。

```text
ai-native-hr-saas/
├── apps/
│   ├── gateway-api/
│   ├── iam/
│   ├── org/
│   ├── employee/
│   ├── recruitment/
│   ├── attendance/
│   ├── payroll/
│   ├── performance/
│   ├── training/
│   ├── workflow/
│   ├── ai/
│   ├── notification/
│   ├── analytics/
│   └── platform/
│
├── workers/
│   ├── ai-worker/
│   ├── event-worker/
│   ├── notification-worker/
│   ├── payroll-worker/
│   └── attendance-worker/
│
├── internal/
│   ├── platform/
│   │   ├── auth/
│   │   ├── tenant/
│   │   ├── permission/
│   │   ├── database/
│   │   ├── redis/
│   │   ├── messaging/
│   │   ├── logging/
│   │   ├── tracing/
│   │   └── config/
│   │
│   ├── ai/
│   │   ├── agent/
│   │   ├── model/
│   │   ├── tool/
│   │   ├── context/
│   │   ├── rag/
│   │   ├── memory/
│   │   ├── guardrail/
│   │   └── evaluation/
│   │
│   ├── workflow/
│   └── shared/
│
├── pkg/
│   ├── response/
│   ├── errors/
│   ├── utils/
│   └── pagination/
│
├── proto/
│   ├── iam/
│   ├── employee/
│   ├── attendance/
│   └── workflow/
│
├── migrations/
│   ├── iam/
│   ├── org/
│   ├── employee/
│   └── attendance/
│
├── deployments/
├── scripts/
├── docs/
└── go.work
```

## 12.1 服务内部结构

以 employee 服务为例：

```text
apps/employee/
├── api/
│   └── employee.api
├── rpc/
│   ├── employee.proto
│   └── internal/
│       ├── config/
│       ├── logic/
│       ├── server/
│       ├── svc/
│       └── types/
├── domain/
│   ├── entity/
│   ├── repository/
│   └── service/
├── infrastructure/
│   ├── persistence/
│   └── messaging/
├── application/
│   ├── command/
│   └── query/
└── migrations/
```

职责：

- Domain：业务实体和领域规则。
- Application：业务用例编排。
- Infrastructure：数据库、缓存、消息实现。
- API/RPC：外部访问接口。

---

# 13. 服务间通信规范

## 13.1 同步调用

适合：

- 用户登录。
- 查询员工信息。
- 获取考勤余额。
- 创建业务申请。
- 查询流程状态。

使用 RESTful 或 gRPC。

## 13.2 异步调用

适合：

- 员工入职后发送通知。
- 候选人入职后创建员工记录。
- 工资核算完成后生成工资单。
- 考勤月结后触发工资核算。
- AI 文档解析。
- 报表生成。

使用 NATS JetStream。

## 13.3 事件规范

事件名称采用：

```text
domain.aggregate.action
```

例如：

```text
employee.created
employee.resigned
attendance.closed
leave.approved
payroll.calculated
workflow.completed
```

事件应具备版本管理和兼容策略。

---

# 14. 关键业务链路

## 14.1 AI 创建请假申请

```text
员工
 |
 v
AI 工作台
 |
 v
Agent Runtime
 |
 v
获取用户上下文
 |
 v
识别请假意图
 |
 v
查询年假余额
 |
 v
检查请假规则
 |
 v
生成申请草稿
 |
 v
员工确认
 |
 v
Tool Executor
 |
 v
Attendance Service
 |
 v
Workflow Service
 |
 v
通知审批人
 |
 v
返回申请编号
```

## 14.2 员工入职

```text
招聘服务
 |
 v
候选人接受 Offer
 |
 v
创建入职任务
 |
 v
工作流审批
 |
 v
Employee Service
 |
 v
创建员工及用工关系
 |
 v
发布 EmployeeCreated
 |
 +----> IAM 创建账号或发送邀请
 |
 +----> Notification 发送欢迎通知
 |
 +----> Analytics 更新人员统计
```

具体跨服务操作通过幂等、事件和补偿机制保障，不假设跨服务数据库事务。

## 14.3 工资核算

```text
Payroll Period
 |
 v
读取薪资档案
 |
 v
读取考勤汇总
 |
 v
读取绩效数据
 |
 v
执行薪酬规则引擎
 |
 v
生成工资核算结果
 |
 v
异常检查
 |
 v
HR 审核
 |
 v
授权人员确认
 |
 v
生成工资单
```

LLM 只负责辅助分析和解释，不负责最终金额计算。

---

# 15. 容量规划与扩展策略

## 15.1 初始容量假设

MVP 以少量试点企业为目标。

建议首期压测基线：

- 10～20 家试点企业。
- 单租户 50～500 名员工。
- 总员工数约 1,000～10,000。
- AI 对话支持异步任务。
- 批量工资核算和考勤月结使用 Worker。

以上为规划假设，不代表已经验证的系统承载能力。

## 15.2 扩展方式

| 瓶颈 | 扩展方案 |
|---|---|
| API 请求增加 | API 水平扩展 |
| AI 请求增加 | AI Worker 水平扩展 |
| 数据库压力增加 | 索引优化、读写分离、归档 |
| 消息堆积 | 增加消费者 |
| 文档解析慢 | 独立文档 Worker |
| 向量检索慢 | 向量索引和资源扩展 |
| 单租户资源占用高 | 限流、配额和任务隔离 |

## 15.3 SaaS 资源配额

每个租户配置：

- 最大员工数。
- 最大管理员数。
- AI Token 额度。
- AI 任务并发数。
- 文档存储容量。
- 知识库容量。
- API 调用额度。

---

# 16. 架构风险与技术决策

| 风险 | 应对 |
|---|---|
| 过早微服务化 | MVP 先模块化部署 |
| AI 与业务耦合 | 统一 Tool Registry |
| 多租户数据泄漏 | 多层租户校验 |
| 事件丢失 | Transactional Outbox |
| 重复消费 | 消费者幂等 |
| AI 成本失控 | Token 配额和模型路由 |
| 工作流不可恢复 | 持久化状态机 |
| 数据库耦合 | 服务拥有数据边界 |
| 模型供应商锁定 | LLM Gateway |
| 复杂薪酬错误 | 确定性规则引擎 |

---

# 17. 技术决策记录（ADR）

| 编号 | 决策 | 当前结论 |
|---|---|---|
| ADR-001 | 后端语言 | Go |
| ADR-002 | 微服务框架 | go-zero |
| ADR-003 | 数据库 | MySQL 8 |
| ADR-004 | ORM | GORM v2 |
| ADR-005 | 缓存 | Redis |
| ADR-006 | 消息系统 | NATS JetStream |
| ADR-007 | 前端 | Vue 3 + TypeScript |
| ADR-008 | 向量数据库 | Qdrant |
| ADR-009 | 文件存储 | S3 / MinIO |
| ADR-010 | 多租户 | Shared Schema |
| ADR-011 | AI Runtime | Go 自研 |
| ADR-012 | 工作流 | MVP 状态机，后续评估 Temporal |
| ADR-013 | 工程结构 | Monorepo |
| ADR-014 | MVP 部署 | 模块化部署，按需拆分服务 |

---

# 18. 设计基线与待补工作

当前设计基线包括 [PRD](PRD.md)、[数据库设计](DATABASE_DESIGN.md) 与 [Schema](DATABASE_SCHEMA.sql)、[AI Agent 设计](AI_AGENT_DESIGN.md)、[API 设计](API_DESIGN.md)、[前端设计](FRONTEND_DESIGN.md) 和 [Go 工程约定](GO_ENGINEERING_DESIGN.md)。这些文件定义目标和接口约定，不能据此推断尚未实现的功能已经可用。

当前实现状态与尚未验收的工作以 [验收报告](ACCEPTANCE.md) 为准。代码库已包含 HR、Agent、Workflow、REST、契约源和 Web 应用，不能再按早期骨架阶段描述。发布前仍需完成目标环境验证，包括密钥轮换、备份恢复、数据导出与删除流程，以及验收报告中列出的产品规则和外部依赖。

---

**文档结束**

