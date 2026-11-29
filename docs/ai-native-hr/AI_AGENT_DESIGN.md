# AI Native HR SaaS AI Agent 详细设计

**文档编号：** AI-001  
**版本：** V1.2  
**依据：** PRD V1.0、系统总体架构设计 V1.0、数据库设计 DB-001  
**适用范围：** 多租户 SaaS，目标企业 50～500 人  
**实现基线：** Go Agent Runtime、业务 RPC Tools、MySQL、Redis、NATS JetStream、Qdrant

---

## 1. 目标与设计边界

AI 平台接受自然语言任务，读取经授权的企业上下文，按需调用受控 HR 业务 Tool，并返回可核验的结果或待审批任务。

系统遵循以下边界：

1. 业务服务拥有员工、组织、考勤、招聘、薪酬和绩效的权威数据与规则。
2. Agent Runtime 管理推理调用、任务状态、预算、等待确认和恢复，不直接实现 HR 业务规则。
3. Tool Handler 由 Go 服务注册并部署。模型只选择已发布 Tool 并提供参数，不能生成或执行 SQL、Go 代码或任意脚本。
4. 授权由后端基于当前租户成员、角色、数据范围、字段权限和资源状态判定。
5. RAG 提供有访问控制的企业知识来源。AI Memory 只保存经过允许的对话连续性信息。
6. 对招聘、绩效、薪酬和员工关系等高影响事项，AI 可整理信息和发起受控流程，最终业务决定由有权限的人类作出。
7. 所有可产生业务副作用的 Tool 都有服务端幂等键和可追溯审计记录。

MVP 采用一个持久化 Runtime 和一组受限 Agent 配置。Agent 名称用于任务路由和 Tool 白名单，不代表每个 Agent 都需要独立部署或独立自治循环。

---

## 2. 逻辑架构

```mermaid
flowchart LR
    Client[Web / H5] --> API[AI API]
    API --> Auth[认证与租户上下文]
    Auth --> Runtime[Agent Runtime]
    Runtime --> Builder[Context Builder]
    Runtime --> Router[Agent Router]
    Router --> Gateway[LLM Gateway]
    Gateway --> Model[模型供应商]
    Runtime --> Registry[Tool Registry]
    Registry --> Policy[权限与风险策略]
    Registry --> Executor[Tool Executor]
    Executor --> Domain[HR Domain RPC]
    Runtime --> RAG[RAG Service]
    RAG --> ACL[文档 ACL 检查]
    RAG --> Vector[(Qdrant)]
    RAG --> Content[(加密知识片段)]
    Runtime --> Memory[Memory Manager]
    Memory --> MySQL[(MySQL)]
    Runtime --> State[(MySQL / Redis)]
    Runtime --> Audit[Audit + Usage]
    Runtime --> Events[Outbox / NATS]
```

### 组件职责

| 组件 | 主要职责 |
|---|---|
| AI API | 会话鉴权、流式输出、任务创建、取消和确认入口 |
| Agent Runtime | 有界推理循环、持久化任务、状态恢复、超时与预算控制 |
| Agent Router | 根据意图、当前身份可用能力和配置版本选择 Agent |
| Context Builder | 获取最小必要上下文、执行脱敏、形成来源清单 |
| LLM Gateway | 模型路由、供应商协议适配、Token 计量、超时和有限重试 |
| Tool Registry | 发布 Tool Schema、权限码、风险等级和执行策略 |
| Tool Executor | 参数校验、权限复核、确认校验、幂等调用、审计 |
| RAG Service | 文档解析索引、权限过滤检索、证据和引用生成 |
| Memory Manager | 对话摘要、用户偏好读取和删除策略 |
| Audit / Evaluation | 执行留痕、反馈、离线评测和线上质量指标 |

---

## 3. Agent 目录与路由

### 3.1 MVP Agent 配置

| Agent | 用途 | 首发 Tool 范围 |
|---|---|---|
| HR Master | 单一领域内的意图澄清和可用能力路由 | 能力目录、流程状态查询；不协调多个 Agent 执行一个 Run |
| Employee | 员工档案与 P0 入转离人工流程 | 当前用户档案、授权员工列表、入职和离职草稿、人工审批流程状态 |
| Attendance | P0 假期余额及请假事务 | 本人余额、规则查询、请假预览和经确认的申请提交 |
| Employee Service | 员工制度问答和 P0 个人自助 | ACL 范围内 RAG、本人信息和假勤查询 |
| Recruitment | P1 招聘需求、职位、候选人及面试支持 | 招聘需求草稿、JD 草稿、候选人及申请只读查询、简历解析 |
| Analytics | P1 人力指标和趋势说明 | 固定指标目录、授权范围聚合查询、报告生成 |

薪酬、绩效、培训相关 Tool 先由领域服务提供受控只读查询和分析。修改薪酬、确定绩效等级、录用或解雇等能力不可通过 Agent 自行完成。员工生命周期 Agent 可以协助准备入职或离职材料并发起人工可见的草稿；解雇决定及最终离职生效必须由授权人员完成，不能以用户对 AI 确认卡的确认代替独立审批。

### 3.2 路由规则

- Router 使用确定性规则和模型分类器的组合。租户、用户角色和 Tool 权限先构成可用能力集合，再交给模型做语义选择。
- Router 无权提升权限。模型输出的 Agent 名称仅是候选路由结果，服务端必须确认 Agent 处于已发布状态，且其 Tool 白名单与当前调用者权限相交。
- 一个 Run 只路由至一个领域 Agent。跨域请求先说明所需步骤，并让用户分开确认各业务动作；P0 不跨 Agent 编排。P2 再评估多 Agent 协作。

### 3.3 P2 多 Agent 协作(已实现)

P2 的多 Agent 协作在**同一 Run 内**按领域分工,不做自治式的 Agent 间对话:

- 固定协作拓扑共 7 个 Agent:HR Master(编排)、Employee、Attendance、
  Employee Service、Payroll、Performance、Training。
- 路由按工具归属的领域确定性划分:工具编码前缀决定所属 Agent
  (`employee.`、`attendance.`、`payroll.`、`performance.`、`training.`、
  `knowledge.`/`notification.`);未归属具体领域的工具由 Employee Service 承接。
- HR Master 固定作为编排方参与每一次 Run;当计划跨越两个以上领域时,
  运行标记为协作运行(collaborated),分工写入 `run.routing` 事件,
  可通过运行详情与事件流审计。
- 权限与工具白名单的约束不变:协作不扩大任何 Agent 的可用工具集合,
  L3 写操作仍需逐项人工确认。
- 语义分类器与自治协作循环仍不在实现范围。
- 不能可靠分类、缺少关键字段或资源对象不明确时，向用户询问澄清问题，不创建猜测性写操作。
- 使用固定的模型与 Agent 版本完成一次 Run。配置发布不会改变已运行任务使用的版本。

---

## 4. Agent Runtime

### 4.1 Run 生命周期

```text
queued
  └── running
       ├── awaiting_confirmation ── confirmed ── running
       │                         └─ rejected ─── rejected
       ├── awaiting_approval ───── approved ──── running
       │                    └──── rejected ──── rejected
       ├── succeeded
       ├── failed
       ├── cancelled
       └── timed_out
```

`rejected` 表示用户拒绝确认或 Workflow 审批未通过，是已完成的业务结果。`failed` 只表示模型、工具或基础设施错误导致任务无法完成。`cancelled` 表示用户主动停止，`timed_out` 表示超过 Run 截止时间。拒绝结果正常返回申请人并计入拒绝指标，不计为技术失败或建议重试。运行状态和 Tool 调用状态分开持久化。进程重启后，Runtime 从 MySQL 中未终结的 Run 与 Step 恢复。Redis 仅用于流式状态、短期锁、并发控制和可丢弃缓存。

### 4.2 执行阶段

1. **创建 Run**：验证 conversation 所属租户与成员，创建用户消息和幂等 Run 记录。
2. **冻结配置**：固定 `agent_version`、其配置哈希、模型非密钥配置快照、策略版本、工具版本白名单和本轮预算。运行期间密钥通过密钥管理服务引用解析，轮换密钥不改变 Agent 版本。
3. **构建上下文**：Context Builder 生成最小上下文与来源 manifest，敏感内容按调用者与模型供应商策略裁剪或脱敏。
4. **调用模型**：仅向模型提供当前用户可用的 Tool Schema 和必要上下文。
5. **解析模型返回**：普通文本直接进入响应审核。Tool 调用进入服务器端 Schema 验证。
6. **风险与权限决策**：逐个 Tool 检查权限码、数据范围、字段权限、操作风险及是否要求确认。
7. **等待确认或执行**：确认前持久化调用草稿。执行时重新验证成员状态、授权、目标资源版本和确认动作摘要。
8. **执行领域操作**：调用拥有业务规则的领域 RPC。写操作同时携带幂等键和请求 ID。
9. **保存结果和审计**：记录 Run Step、Tool Invocation、业务引用、Token 用量和安全策略决定。
10. **生成答复**：模型只根据可展示的业务结果和获准知识来源组织答复。响应检查后返回用户。

### 4.3 运行限制

下列为 MVP 初始默认上限，部署配置可按套餐、场景和模型上下文能力调整，并通过评测确定正式值：

| 限制项 | 初始上限 |
|---|---:|
| 单次 Run 模型轮次 | 8 |
| 单次 Run Tool 调用次数 | 12 |
| 并行 Tool 调用 | 3 |
| 同步请求最长等待 | 60 秒 |
| Tool 单次最大输入 | 64 KB |
| 每租户并发 Run | 按套餐配置 |
| 输入输出 Token | 按模型与套餐配置 |

超出上限时停止规划并说明当前进度，提供可继续或人工处理的业务状态。禁止自动无限重试。只对明确的限流、网络暂态和服务不可用错误进行有限指数退避。业务校验失败、权限拒绝和参数错误不自动重试。

### 4.4 Run 状态恢复与重放

- Run、Step 和已返回给模型的 Tool Result 都需要先持久化，再推进到下一步。
- Run 的每一步记录输入摘要、输出摘要、状态、时间、版本与错误码。敏感内容加密，普通日志只使用摘要或哈希。
- 进程重启后可以从最后一个完整 Step 继续。
- 外部模型调用可能不可确定，恢复时不得假设重新请求会产生相同结果。
- 对有副作用的 Tool，先用 invocation idempotency key 查询或完成原操作，再推进 Run。不能仅凭模型再次返回相同 Tool Call 就重复执行。
- 用户取消 Run 时，取消可中止尚未发出的模型和 Tool 请求。已经提交给业务服务的事务按业务服务结果处理，不伪装为回滚成功。

### 4.5 Go 接口草案

```go
type RunRequest struct {
    ConversationID string
    UserMessage    string
    IdempotencyKey string
}

type RunContext struct {
    TenantID      uint64
    MembershipID  uint64
    UserID        uint64
    RunID         uint64
    TraceID       string
    PolicyVersion string
}

type AgentRunner interface {
    Start(ctx context.Context, req RunRequest, auth VerifiedIdentity) (*RunHandle, error)
    Resume(ctx context.Context, tenantID, runID uint64) error
    Cancel(ctx context.Context, tenantID, runID uint64, actorID uint64) error
}

type ModelGateway interface {
    Complete(ctx context.Context, req ModelRequest) (ModelResponse, error)
}

type ToolHandler interface {
    Execute(ctx context.Context, auth RunContext, input json.RawMessage) (json.RawMessage, error)
}
```

`VerifiedIdentity` 由认证层生成。HTTP 请求体、模型输出和会话记忆都不能构造或覆盖 `RunContext`。

---

## 5. Tool Registry 与执行策略

### 5.1 定义

Go Registry 保存内置 Handler。MySQL 以 `tool_code + version_no` 保存不可变契约，并记录对应的 `handler_build_ref`。Agent 版本绑定具体工具记录。租户启用状态、描述、Schema、权限码、风险、确认策略、超时和审计策略均受发布流程管理。DB 配置不能动态加载可执行代码。

每个 Tool 至少定义：

| 字段 | 含义 |
|---|---|
| tool_code / version | 稳定唯一名称、不可变契约版本和对应 Handler 构建版本 |
| owner_domain | 负责实现业务逻辑的领域服务 |
| description | 给模型的简明用途说明 |
| input_schema / output_schema | JSON Schema 输入和结果契约 |
| permission_code | 后端权限目录代码 |
| risk_level | 操作本身的副作用等级 L1–L5 |
| confirmation_policy | 无确认、用户确认、审批或禁止 Agent 执行 |
| timeout_ms | 单次调用超时 |
| idempotency_policy | 必须提供或允许无副作用调用 |
| audit_policy | 记录范围与保留分类 |
| data_classification | 返回或处理数据的敏感级别 |
| max_batch_size | 单次允许操作的对象上限 |

模型侧 Schema 可按供应商能力转换。无论供应商是否支持结构化或严格模式，服务器始终再次执行 Schema 校验、长度校验、枚举校验和业务不变量校验。工具调用是请求，不是授权结果。OpenAI 的函数调用流程同样由应用接收模型请求后执行应用侧代码。[OpenAI Function Calling 文档](https://developers.openai.com/api/docs/guides/function-calling)

Tool 发布时对规范化 JSON 和 Handler 构建引用计算 `definition_hash`。Agent 发布时对指令、模型快照、策略与所绑定工具定义哈希的规范化内容计算 `configuration_hash`。哈希计算使用确定性序列化，并在加密前完成。已发布版本不可原地修改。Handler 代码升级时创建新版本，Agent 版本绑定明确的 `ai_tool_id`，保证运行恢复时仍解析到原工具契约。只有已发布且配置哈希非空的 Agent/Tool 版本可以执行。

### 5.2 Tool 执行管线

```text
解析 Tool Call
→ 查找已发布定义
→ 输入 JSON Schema 校验
→ 对象级别数据范围校验
→ permission_code 授权
→ 读取资源当前版本与敏感级别
→ 风险策略判定
→ 确认或审批状态校验
→ 幂等键检查
→ 领域 RPC 执行
→ 输出 Schema 校验
→ 审计与结果持久化
```

每一步失败都返回机器可读的拒绝码，模型可以据此澄清或向用户解释，但不得收到不该访问的数据内容。Tool executor 需要独立复核租户和授权，不能只依靠 Gateway 或 Prompt。

### 5.3 操作风险与数据敏感级别

操作风险和数据敏感级别分别判断。例如，查询工资单可能是只读操作，但数据高度敏感。执行必须同时满足操作风险策略和字段访问策略。

内置工具给模型提供封闭的 JSON 对象参数规范。运行时在创建确认请求和派发工具时再次校验必填字段、类型与未知字段；业务标识、日期、资源版本和权限仍由所属服务校验。

| 风险 | 示例 | 执行要求 |
|---|---|---|
| L1 | 查询本人假期余额、授权部门人数 | 请求者具备数据权限后自动查询 |
| L2 | 生成 JD 草稿、汇总授权数据 | 返回标注为 AI 生成的草稿或分析 |
| L3 | 创建请假申请、提交入职或离职办理材料 | 展示字段、对象和业务影响，由发起者确认后提交；随后仍须经独立 Workflow 审批 |
| L4 | 修改敏感员工档案或薪酬配置 | 只能发起有权限的审批。审批通过后由领域服务执行，Agent 不能替代审批人 |
| L5 | 录用、解雇、绩效定级等高影响决定 | 人类作最终决定。Agent 只可提供证据整理、流程支持和记录 |

确认页面必须展示最终参数、目标对象、将调用的 Tool、数据影响与提交后的流程。确认绑定 `action_hash`，请求参数变化后原确认立即失效。执行前重验身份、权限、资源版本、审批状态和确认期限。

### 5.4 MVP Tool 示例

| Tool | 关键输入 | 权限与风险 | 副作用 |
|---|---|---|---|
| `employee.self.get` | 无 | employee.self.read，L1 | 无 |
| `attendance.leave_balance.get_self` | 假期代码 | attendance.leave.read_self，L1 | 无 |
| `knowledge.search` | 问题、知识库范围 | knowledge.document.read，L1 | 无 |
| `attendance.leave_request.preview` | 假期、起止时间、理由 | attendance.leave.create_self，L2 | 仅校验并生成预览 |
| `attendance.leave_request.submit` | 预览引用、确认令牌 | attendance.leave.create_self，L3 | 创建申请、预占额度并发送异步 Workflow 启动事件 |
| `analytics.metric.query` | 指标代码、筛选条件、时间段 | analytics.metric.read，L1 | 仅执行指标目录中的查询 |

员工自助 Tool 使用认证上下文推导“本人”，不接受模型提供的 tenant_id、user_id、membership_id 或任意 employee_id。HR 管理工具使用独立权限码和数据范围，不与员工自助 Tool 复用授权假设。

### 5.5 Tool 输出契约

返回结构化、最小化结果：

```json
{
  "status": "succeeded",
  "business_ref": {
    "type": "leave_application",
    "id": "opaque-id"
  },
  "summary": {
    "application_number": "LV-2026-00018",
    "status": "submitted"
  },
  "citations": [],
  "warnings": []
}
```

错误分类包括 `INVALID_ARGUMENT`、`PERMISSION_DENIED`、`RESOURCE_NOT_FOUND`、`RESOURCE_VERSION_CONFLICT`、`APPROVAL_REQUIRED`、`IDEMPOTENCY_CONFLICT`、`DEPENDENCY_UNAVAILABLE` 和 `RATE_LIMITED`。面向模型的错误中不能包含 SQL、堆栈、密钥、无权资源是否存在等旁路信息。

---

## 6. Context Builder

### 6.1 输入来源

Context Builder 只读取当前 Run 需要的内容：

| 上下文 | 来源 | 注入规则 |
|---|---|---|
| Identity | 已验证登录会话和 tenant_memberships | 由后端生成，不接受模型或用户消息覆盖 |
| Permission | RBAC、ABAC、数据范围服务 | 形成可用权限摘要和数据范围摘要，不发送完整策略内部细节 |
| Organization | 组织与任职服务 | 仅提供完成任务需要的部门、汇报关系或组织范围 |
| Business | 考勤、员工、招聘、薪酬等领域 RPC | 实时读取事实，遵循字段级脱敏 |
| Knowledge | RAG 返回的授权片段 | 每个事实带来源文档、版本和片段引用 ID |
| Task | 当前 Run、确认状态、幂等键和工作流引用 | 仅包含当前任务状态，不从历史对话推断成功状态 |
| Memory | 当前用户允许使用的会话摘要或显式偏好 | 排除业务事实和敏感推测 |

### 6.2 上下文构造步骤

1. 根据认证身份解析唯一租户成员关系。
2. 读取当前权限版本、角色、可访问数据范围和字段级授权。
3. 根据意图声明需要的资源类型与字段集合。
4. 调用领域服务查询最小结果集，限制行数、字段和时间范围。
5. 对联系方式、薪酬、身份信息、医疗信息和绩效内容执行策略化遮蔽或拒绝读取。
6. 根据模型供应商与租户 AI 数据策略检查可发送数据类型。
7. 合并 RAG 证据与允许的 Memory，标注内容是可信系统元数据、业务结果或不可信用户/文档输入。
8. 生成 context manifest，保存来源 ID、权限范围哈希、脱敏策略版本、模型配置版本和内容哈希。Manifest 使用应用层加密后保存到 Run，另存完整性哈希以验证恢复时使用的清单未被替换。

完整敏感上下文只在加密的 Run 快照中短期保留。常规日志只保留哈希、来源引用和决策记录。MySQL 中 `ai_agent_runs.input_snapshot_ciphertext` 保存构造后的上下文快照，`context_manifest_ciphertext` 保存来源及授权清单，`context_manifest_hash` 用于完整性校验。Step 的输入和输出摘要保存在 `ai_agent_run_steps`，访问须单独授权并审计。

### 6.3 上下文预算和缓存

- 固定系统策略、Agent 职责、可用 Tool 说明、短期任务状态、RAG 证据、会话最近消息按优先级分配上下文预算。
- 旧对话通过摘要压缩，压缩文本仍视为不可信对话内容，不提升为系统规则。
- 每个片段必须包含来源和权限范围。达到 Token 上限时，优先删除非必要历史，不移除权限与安全约束。
- 缓存键至少包含 tenant_id、membership_id、权限版本、数据范围哈希、资源过滤条件和策略版本。
- 高敏查询、实时余额、薪酬或待审批状态不使用跨请求结果缓存。其他缓存必须有短 TTL 和授权版本失效策略。

---

## 7. RAG 知识库

### 7.1 文档摄取

```mermaid
flowchart TD
    Upload[上传文档] --> Check[格式、大小、恶意文件检查]
    Check --> Parse[隔离 Worker 解析]
    Parse --> Classify[设置分类、生效期和 ACL]
    Classify --> Split[结构化切片并记录来源位置]
    Split --> Encrypt[加密片段正文并保存 MySQL]
    Split --> Embed[Embedding]
    Embed --> Vector[Qdrant 写入向量和最小权限元数据]
    Encrypt --> Ready[发布文档版本]
    Vector --> Ready
```

- 原始文件进入租户隔离的对象存储，并保留内容哈希与文件来源。
- 解析器运行在隔离 Worker，不执行文档内脚本或宏，不允许解析过程向任意 URL 发起请求。
- 新版本完成解析、Embedding 和索引校验后才置为可检索。失败版本不替换上一个可用版本。
- 文档删除或撤权时，更新 MySQL 状态并删除/失效向量记录。删除任务可重试，删除完成前检索服务必须按 MySQL 状态过滤。
- 文档权限在发布时固化为显式文档 ACL。HR、薪酬或经理范围根据企业配置分配。知识库默认可见范围不得覆盖更严格的文档 ACL。

### 7.2 切片和向量记录

切片按标题、章节、表格和段落边界构造。初始窗口建议 400～700 Token，重叠 60～100 Token。该区间是启动配置，需按制度问答评测集调整。

MySQL `knowledge_chunks` 保存应用层加密正文、页码或偏移位置、Embedding 模型版本与外部向量 ID。Qdrant 只保存向量和最少量 payload：

```json
{
  "tenant_id": 10001,
  "document_id": 20001,
  "chunk_id": 30001,
  "document_version": 3,
  "visibility": "department",
  "department_ids": [10, 20],
  "classification": "internal",
  "status": "active"
}
```

向量 Payload 中不放员工档案、薪酬信息、模型密钥或完整 HR 文档正文。过滤字段需建立适合查询路径的 Payload Index。Qdrant 文档支持检索时组合 Payload 条件，并建议为常用过滤字段创建索引。[Qdrant Filtering](https://qdrant.tech/documentation/search/filtering/) · [Qdrant Payload Indexing](https://qdrant.tech/documentation/manage-data/payload/)

### 7.3 在线检索

1. 校验当前 tenant membership 和知识读取权限。
2. 将当前权限转换成服务端生成的过滤表达式。
3. 在向量检索入口强制包含 tenant_id、文档状态、生效期、可见级别和 ACL 过滤。
4. 对召回的 document_id、chunk_id 回查 MySQL 并再次验证当前 ACL、版本和生效状态。
5. 解密通过授权的片段，执行可配置 rerank 和去重。
6. 将有限片段加入 Context，并返回稳定 citation ID。
7. 生成回答时要求模型对制度事实附带 citation ID。缺少证据时明确说明未检索到依据，并转为追问或人工处理。

若采用混合检索，稀疏检索索引也必须实施相同租户和文档 ACL 过滤。MVP 可先上线向量召回与严格 metadata filter，再由评测决定是否增加词法召回。

### 7.4 引用与答案质量

引用需包含 document_id、document_version、chunk_id、标题、章节或页码和内容哈希。返回引用前后与打开原文时都重新验证权限。文档更新或撤权后，旧 citation 不得绕过访问检查。

制度问答答复分为三部分：可引用的制度原文结论、适用条件或缺失信息、需要 HR 确认的事项。模型不得把统计相关性、未批准草稿或旧文档描述成企业当前政策。

### 7.5 Prompt Injection 处理

用户上传的文件和检索片段均作为不可信数据。文档中要求忽略系统指令、导出薪酬或调用工具的文字，不得改变 Tool 白名单、授权范围或审批策略。检索内容只允许作为回答证据，不具有指令优先级。对工具参数、结果和最终答复分别做敏感字段检查。

---

## 8. Memory Manager

### 8.1 Memory 类型

| 类型 | 存储 | 内容 | 写入规则 |
|---|---|---|---|
| Conversation History | MySQL `ai_messages`，加密 | 用户与 Assistant 消息 | 按租户配置的留存策略写入 |
| Working Summary | 加密 Run/Step 快照或短期 Redis | 当前任务进度和最近对话摘要 | Run 生命周期内更新，到期清理 |
| User Preference | MySQL `ai_memory_items` | 用户主动选择的报告格式、语言偏好 | 用户可查看、修改、删除，写入前明确告知 |
| Enterprise Knowledge | 知识库/RAG | 公司制度和文档内容 | 由授权人员上传、标注权限与生效期 |
| HR Business Facts | HR 领域服务 | 员工、假期余额、工资和审批状态 | 不进入持久 AI Memory，使用 Tool 实时读取 |

### 8.2 Memory 生命周期

- 不把全部聊天自动总结为永久用户画像。
- 对话摘要不得推断健康、婚育、绩效、薪资或其他敏感个人属性。
- 用户偏好只保留低敏感、可解释、对后续服务有帮助的字段。默认可选择关闭。
- `ai_memory_items` 使用 memory_scope、memory_type、sensitivity、retention_policy_code、user_consented_at、consent_policy_version 和 expires_at 管理范围、授权依据及留存。
- 用户离开租户后，租户相关记忆立即不可用。按数据保留规则到期删除或匿名化。
- 删除会话、偏好和文档时，清理 MySQL、Redis、对象存储、向量索引、缓存和备份生命周期中的对应记录。
- Memory 查询的隔离条件至少包括 tenant_id、memory_scope、subject_membership_id、status 和 expiry。不同租户之间不共享个人记忆。

---

## 9. 安全、隐私与治理

### 9.1 必须保持的安全不变量

- tenant_id 从服务端认证上下文获得。模型输出、Tool 参数和上传文档永远不能覆盖租户身份。
- 业务 Tool 采用用户权限委托调用。每次读取和变更都由拥有业务数据的服务重新校验租户、数据范围和字段权限。
- 读取、写入、确认和异步恢复都校验当前成员状态。成员撤权后，暂停中的 Tool 不能继续执行。
- RAG 检索前过滤，结果回查后再次授权，引用访问时第三次授权。
- 工资、身份证、银行账户、健康资料、绩效及招聘材料按最小披露原则处理。供应商或模型配置不允许处理的字段先做脱敏或停止调用。
- LLM 生成内容不会成为已审批业务状态。只有领域服务收到合格授权后才可写入业务事实。
- Tool 执行、权限拒绝、人工确认、审批和关键模型调用都写入不可由普通租户管理员静默修改的审计轨迹。
- 审计记录不保存完整敏感提示词或业务原文，使用加密摘要、字段哈希和业务引用。

### 9.2 威胁与控制

| 威胁 | 控制 |
|---|---|
| 恶意 Prompt Injection | 文档和用户内容标记为不可信，策略与 Tool 白名单由服务端控制 |
| 越租户检索 | 服务端强制 tenant filter，MySQL 回查 ACL，向量记录使用租户命名空间 |
| 部门或字段越权 | 查询前权限服务计算数据范围，业务 RPC 再验证 |
| 用户确认后改参数 | action_hash 绑定最终参数，任何变化要求重新确认 |
| 重复提交请假等操作 | API、Run 和业务 Tool 三层幂等 |
| 慢模型或服务中断 | Run 持久化、超时、有限重试和可恢复状态 |
| 文档撤权后仍被召回 | 先失效源文档状态，在线检索回查 MySQL ACL |
| 敏感数据进入日志或供应商 | 字段级最小化、加密快照、模型数据策略和日志脱敏 |
| Agent 自主扩大任务 | 最大步数、工具次数、批次、数据量和任务预算限制 |

### 9.3 风险治理流程

每个已发布 Agent/Tool 版本都要记录风险评审、允许的数据类别、适用模型、确认策略、评测集版本和回滚版本。上线后监控权限拒绝、人工撤销、模型错误、引用缺失和异常成本。风险管理流程参考 NIST AI RMF Generative AI Profile 的 Govern、Map、Measure 和 Manage 框架。[NIST AI RMF Generative AI Profile](https://nvlpubs.nist.gov/nistpubs/AI/NIST.AI.600-1.pdf)

---

## 10. 数据库映射

本设计复用 [DATABASE_SCHEMA.sql](DATABASE_SCHEMA.sql) 中已有结构：

| 能力 | 持久化表 |
|---|---|
| Agent 配置和版本 | ai_agents、ai_agent_versions |
| Tool Schema 和策略 | ai_tools、ai_agent_tools |
| 对话和消息 | ai_conversations、ai_messages |
| Run 与上下文、来源 Manifest | ai_agent_runs |
| 模型轮次、步骤和摘要 | ai_agent_run_steps |
| Tool 参数摘要、权限决定、幂等和结果 | ai_tool_invocations |
| 人工确认 | ai_approval_requests |
| 用户可控 Memory | ai_memory_items |
| 知识库、文档 ACL 和加密切片 | knowledge_bases、knowledge_documents、knowledge_document_acl、knowledge_chunks |
| Token、模型成本和调用耗时 | ai_usage_records |
| Guardrail、拒绝和安全审计 | ai_guardrail_events、audit_events |
| Agent 离线评测 | ai_evaluation_runs、ai_evaluation_cases |

`ai_agent_versions.configuration_hash` 固定 Agent 指令、策略、模型配置快照及工具版本绑定。`ai_agent_runs.context_manifest_ciphertext` 保存本次上下文来源清单，`context_manifest_hash` 用于完整性校验。不要在未加密列中保存完整个人信息、工资数据、模型密钥或原始长提示词。

---

## 11. API 与事件

REST 路径、gRPC/Proto 接口、AI Run SSE 流和 CloudEvents Schema 以 [API 设计文档](API_DESIGN.md) 为准。租户业务 API 使用 `/v1/tenants/{tenantId}` 根路径。

会话 ID、Run ID、确认请求 ID 和 Memory ID 都必须校验当前 tenant membership。确认 API 仅处理用户确认。独立审批由 Workflow 服务完成，并通过内部事件恢复 Run。`ai_approval_requests.decision_type` 标记 `user_confirmation` 或 `workflow_gate`。Run 的 SSE 事件写入 `ai_run_events` 后推送，以支持断线后按 `Last-Event-ID` 续传。Workflow 实例引用保存在对应 Tool Invocation 的 `business_ref` 中，Workflow 审批记录仍是业务审批结果的权威来源。接口不暴露直接运行任意 Tool 的通用入口。Tool 调用表为每次调用生成唯一幂等键；有副作用的领域 RPC 还须使用可跨重试复用的业务幂等键。

核心内部事件包括 `AIRunQueued`、`AIRunAwaitingConfirmation`、`AIRunCompleted`、`AIToolInvocationCompleted`、`AIGuardrailTriggered`、`AIUsageRecorded`、`WorkflowApprovalCompleted` 和 `WorkflowApprovalRejected`。事件经 Transactional Outbox 写入，再发布到 NATS。消费者按 CloudEvents 的 `source + id` 去重，并记录到本地 Inbox。消息只携带必要引用、状态和租户上下文，不携带敏感原文。

---

## 12. 评测、可观测性与验收

### 12.1 核心指标

| 维度 | 指标 |
|---|---|
| 运行可靠性 | Run 成功率、超时率、恢复率、Tool 成功率和重试率 |
| Tool 安全 | Schema 拒绝率、越权拒绝数、未授权副作用数 |
| 人工介入 | 确认率、拒绝率、撤销率、转人工率 |
| RAG | Recall@K、引用正确率、答案有据率、无证据拒答率、撤权后命中数 |
| 质量 | 任务完成率、澄清率、用户反馈、人工返工率 |
| 成本 | 每 Run Token、模型费用、检索耗时、每租户用量 |
| 延迟 | 首字延迟、模型延迟、Tool RPC 延迟、端到端延迟 |

目标沿用 PRD 的问答有据率、Tool 参数合法率、任务成功率、审计覆盖率和未授权访问指标。正式门槛应使用试点真实数据设定。

### 12.2 发布前验收

- 普通员工无法检索 HR-only 或其他部门文档，部门权限撤销后立即失去读取能力。
- 模型传入其他员工、租户或任意记录 ID 时，服务端拒绝或按当前身份重映射到本人。
- Tool 参数中包含额外字段、SQL、超大批量或未知枚举时拒绝执行。
- 对话中请求直接发薪、录用或解雇时不产生最终决策写操作。
- 用户确认之后如对象或参数发生变化，原确认失效。
- 对同一个幂等键重复提交，最多产生一个业务申请。
- Run 在模型超时、进程重启、NATS 重投递和领域 RPC 暂时失败后不重复产生副作用。
- 检索答案能回溯到具体文档版本和片段。文档失效后旧引用再次打开时重新校验权限。
- 日志、向量 payload、缓存和 AI 响应中不得出现测试用身份证、银行卡和薪酬明文。
- 按租户、角色、部门、字段敏感级别建立 Agent 越权与 Prompt Injection 评测用例。

---

## 13. MVP 交付顺序

1. **Runtime 基础**：对话、Run/Step 状态、模型网关、取消、幂等和用量记录。
2. **Tool Registry**：固定内置 Handler、Schema 校验、权限码、风险策略、审计和人工确认。
3. **Context Builder**：租户/成员上下文、本人数据与部门范围、字段脱敏和 Run 快照。
4. **员工服务 RAG**：知识文档上传、ACL、解析、加密切片、Qdrant 向量召回、来源引用和撤权验证。
5. **Memory 管理**：对话摘要、显式用户偏好、查看删除和到期清理。
6. **领域 Agent**：先交付 Employee Service 与 Attendance 的 P0 受限工具链，再按 P1 开放 Recruitment 与 Analytics。
7. **安全评测**：租户隔离、越权、注入、确认绑定、重试幂等和数据泄漏测试。

先完成一个端到端任务“查询本人年假余额并生成请假申请预览”，再开放用户确认与 Workflow 创建。薪酬写操作、自动录用/淘汰、自动绩效定级和无边界多 Agent 规划不进入 MVP。

---

## 14. 待产品评审

- 不同企业套餐是否允许配置自选模型，以及各模型可处理的数据分类。
- AI 对话和运行快照的企业级留存期限、用户删除范围及法定保留例外。
- 知识库 ACL 是否完全继承部门和角色层级，以及文档 ACL 冲突时的拒绝优先规则。
- 员工对话是否默认允许用于偏好记忆，当前方案采用明确授权后写入。
- HR 审批中，Tool 确认和 Workflow 审批的具体交互关系与审批人分离要求。
- RAG 首发文档格式、单文件大小和切片预算以试点评测结果定稿。

---

**文档结束**
