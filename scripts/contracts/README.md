# 契约源与校验（contracts / scripts/contracts）

本目录把 [API_DESIGN.md](../../docs/ai-native-hr/API_DESIGN.md) 中的 REST、gRPC 与事件草案固化为**可校验的契约源**，并提供零第三方依赖、无网络访问的校验脚本。契约源是接口评审与兼容性检查的基线，Go 代码、前端与集成方均以这里为准。

## 目录与文件

| 路径 | 内容 |
|---|---|
| `contracts/openapi.yaml` | OpenAPI 3.1.0 契约源，覆盖 API_DESIGN §3.1 路由总表（含 AI 19 条）与 §3.4 正文补充的只读路由 |
| `contracts/openapi.json` | 由 `openapi.yaml` 派生的生成物，供只读 JSON 工具消费；由校验脚本一致性检查，不得手工编辑 |
| `contracts/jsonschema/mvp.v1.schema.json` | API_DESIGN §5.3 全量 `$defs`（`cloudEventV1` 信封 + 23 个事件 payload） |
| `contracts/events/index.json` | 事件目录映射：`type` → 独立 Schema 文件、`$defs`、NATS subject、生产者/消费者 |
| `contracts/events/com.aihr.*.v1.json` | 每个 MVP 事件一个可独立引用的 CloudEvent 信封 Schema，`$id` 稳定，`data` 引用 `mvp.v1.schema.json` 的 `$defs` |
| `contracts/proto/hr/v1/{employee,attendance,workflow,knowledge}.proto` | 按服务拆分的 proto3 草案，`package aihr.v1`，字段号与文档 §4.3 一致 |
| `scripts/contracts/check.mjs` | 零依赖校验脚本 |
| `scripts/contracts/contract-manifest.json` | 从 API_DESIGN 提取的**冻结基线清单**（路由、事件、proto 服务/消息/字段号），校验脚本逐条比对 |

## 运行方式

要求 Node.js ≥ 18（仓库当前使用 Node 24），无 npm 依赖、无网络访问。

`~bash
# 全量校验（CI / 本地提交前）
node scripts/contracts/check.mjs

# 修改 openapi.yaml 后重新生成 openapi.json，再校验
node scripts/contracts/check.mjs --write-openapi-json

# 只输出失败与摘要
node scripts/contracts/check.mjs --quiet
`~

退出码：`0` 全部通过；`1` 存在失败项（逐条打印问题与定位）。

建议在根 `Makefile` 增加（本仓库根 Makefile 由维护者统一修改，此处仅给出建议）：

`~make
.PHONY: contracts-check
contracts-check:
	node scripts/contracts/check.mjs
`~

也可把 `contracts-check` 并入现有 `check` 目标，使契约漂移与 Go 静态检查同时失败。

## 校验内容

1. **OpenAPI**：YAML 可解析（内置最小 YAML 解析器，支持块映射/块序列/引号标量/行内标量数组）；`openapi 3.1.0`；`servers` 含 `https://api.aihr.example`；顶层与组件 `securitySchemes.BearerAuth`；路径数量与唯一性；`operationId` 全局唯一；本地 `$ref` 全部可解析（1595 处）；组件 schema 逐一按 JSON Schema 2020-12 结构校验；每操作必须具备 429/503（认证接口 401、资源路径 404、写操作 409、带请求体 422、带 `If-Match` 412）；每个操作必须声明 `X-Request-ID`、`traceparent` 与 `Idempotency-Key`/`If-Match`（按基线）；与 `openapi.json` 的路径、方法、operationId、响应状态、组件数量一致性。
2. **基线比对**：OpenAPI 操作集合、`operationId`、领域 `tag`、幂等/`If-Match` 声明、成功状态码逐条与 `contract-manifest.json` 一致；路由总数、§3.1 表路由数（110）与 §3.4 正文补充数（2）分别核对。
3. **JSON Schema**：draft 2020-12 结构合法（类型/必填/枚举/`$ref`/`$defs` 等关键字形状、禁止 `nullable` 旧关键字）；跨文件的 `$ref` 全部可解析（通过 `$id` 注册表或相对路径，无网络）；事件目录映射完整；每个基线事件都有独立 Schema，且 `type`/`source` const 与基线一致；未被任何事件引用的 `$defs` 会报错。
4. **Proto**：`syntax = "proto3"`、`package aihr.v1`、`go_package` 与文档一致；花括号平衡；消息/字段名唯一；字段号范围（1–536870911，排除 19000–19999）且消息内不重复；`optional`/`repeated` 标签合法；RPC 请求/响应消息均已定义；Timestamp 的 import 与使用匹配；服务、方法顺序与签名、消息字段名/类型/标签/字段号逐项与文档基线一致。
5. **规模核对**：路由数、事件数、proto 服务/RPC/消息数与基线一致。

## 覆盖清单

总计 **215 条路由**（165 条路径），由 `scripts/contracts/contract-manifest.json` 统一登记；路由与文档的一致性由 `check-web-api.mjs` 与 `check-api-doc.mjs` 双向校验。

| API_DESIGN §3.1 领域 | 路由数 |
|---|---:|
| 当前身份 | 1 |
| 企业注册与认证 | 4 |
| 身份验证 | 2 |
| 租户切换 | 1 |
| 成员 | 3 |
| 角色与权限 | 8 |
| 租户设置 | 4 |
| 审计 | 1 |
| 通知 | 2 |
| 平台运营 | 3 |
| 组织 | 4 |
| 岗位 | 4 |
| 员工 | 4 |
| 用工关系 | 3 |
| 入职 | 6 |
| 转正 | 6 |
| 离职 | 6 |
| 招聘 | 6 |
| 考勤 | 2 |
| 假勤 | 7 |
| 薪酬 | 2 |
| 绩效 | 4 |
| 培训 | 3 |
| Workflow | 3 |
| 知识库 | 6（+2 条 §3.4 正文路由，共 8） |
| AI | 13 |
| 分析 | 2 |
| **合计（§3.1 表）** | **110（+2）** |

其中 AI 19 条：`GET /ai/runs`、`POST/GET /ai/conversations`、`GET /ai/conversations/{conversationId}/messages`、`POST /ai/conversations/{conversationId}/runs`、`GET /ai/runs/{runId}`、`GET /ai/runs/{runId}/events`、`POST /ai/runs/{runId}:cancel`、`POST /ai/runs/{runId}/confirmations/{requestId}:decide`、`GET/POST /ai/memory`、`PATCH/DELETE /ai/memory/{memoryId}`、`GET /ai/guardrails`、`GET /ai/tool-invocations`、`POST /ai/conversations/{conversationId}/feedback`、`GET/POST /ai/evaluations`、`POST /ai/evaluations:run`。

通用响应覆盖 `ProblemDetail`（`application/problem+json`）、`CursorPage` 结构（`items + page{pageSize,nextCursor}`）、400/401/403/404/409/412/422/429/503；429 带 `Retry-After`、响应回传 `X-Request-ID`、版本资源成功响应带 `ETag`、创建响应带 `Location`。

### 事件（15）

| CloudEvent type | Schema | $defs |
|---|---|---|
| com.aihr.attendance.leave_application.submitted.v1 | `contracts/events/com.aihr.attendance.leave_application.submitted.v1.json` | leaveApplicationSubmittedV1 |
| com.aihr.attendance.leave_application.withdrawn.v1 | `contracts/events/com.aihr.attendance.leave_application.withdrawn.v1.json` | leaveApplicationWithdrawnV1 |
| com.aihr.workflow.instance.started.v1 | `contracts/events/com.aihr.workflow.instance.started.v1.json` | workflowInstanceStartedV1 |
| com.aihr.workflow.instance.completed.v1 | `contracts/events/com.aihr.workflow.instance.completed.v1.json` | workflowInstanceCompletedV1 |
| com.aihr.workflow.instance.rejected.v1 | `contracts/events/com.aihr.workflow.instance.rejected.v1.json` | workflowInstanceRejectedV1 |
| com.aihr.workflow.task.assigned.v1 | `contracts/events/com.aihr.workflow.task.assigned.v1.json` | workflowTaskAssignedV1 |
| com.aihr.workflow.task.completed.v1 | `contracts/events/com.aihr.workflow.task.completed.v1.json` | workflowTaskCompletedV1 |
| com.aihr.employee.employment.started.v1 | `contracts/events/com.aihr.employee.employment.started.v1.json` | employmentStartedV1 |
| com.aihr.employee.employment.ended.v1 | `contracts/events/com.aihr.employee.employment.ended.v1.json` | employmentEndedV1 |
| com.aihr.ai.run.awaiting_confirmation.v1 | `contracts/events/com.aihr.ai.run.awaiting_confirmation.v1.json` | aiRunAwaitingConfirmationV1 |
| com.aihr.ai.run.completed.v1 | `contracts/events/com.aihr.ai.run.completed.v1.json` | aiRunCompletedV1 |
| com.aihr.ai.run.rejected.v1 | `contracts/events/com.aihr.ai.run.rejected.v1.json` | aiRunRejectedV1 |
| com.aihr.ai.run.failed.v1 | `contracts/events/com.aihr.ai.run.failed.v1.json` | aiRunFailedV1 |
| com.aihr.knowledge.document.indexed.v1 | `contracts/events/com.aihr.knowledge.document.indexed.v1.json` | knowledgeDocumentIndexedV1 |
| com.aihr.knowledge.document.access_revoked.v1 | `contracts/events/com.aihr.knowledge.document.access_revoked.v1.json` | knowledgeDocumentAccessRevokedV1 |

### Proto（4 文件 / 4 服务 / 11 RPC / 23 消息）

| 文件 | 服务 | RPC |
|---|---|---|
| `employee.proto` | EmployeeService | GetSelfProfile、GetEmployee、ListEmployees |
| `attendance.proto` | AttendanceService | GetLeaveBalance、PreviewLeaveApplication、SubmitLeaveApplication |
| `workflow.proto` | WorkflowService | GetInstance、ListTasks、ActOnTask |
| `knowledge.proto` | KnowledgeService | SearchKnowledge、GetCitation |

## 基线维护

`contract-manifest.json` 是 API_DESIGN 的冻结投影：路由条目取自 §3.1 两张路由表（相对路径统一补 `/v1/tenants/{tenantId}` 前缀），事件取自 §5.2 表格，proto 服务/消息/字段号取自 §4.3 代码块。它**不是**从 contracts 反向生成的，因此能发现契约与文档的漂移。

变更流程：

1. 先改 [API_DESIGN.md](../../docs/ai-native-hr/API_DESIGN.md)（或确认文档已是目标状态）。
2. 同步更新 `contracts/` 下对应契约源，并在同一变更中更新 `contract-manifest.json` 的相应条目；新增路由/事件必须同时补齐 schema、事件文件和计数。
3. 运行 `node scripts/contracts/check.mjs --write-openapi-json`，确认退出码 0。
4. 不要为了让校验通过而删除检查项或放宽基线；不兼容变更须按 API_DESIGN §3.5 升主版本或提供迁移窗口。

## 已知文档不一致与缺口（已按最小惊讶原则处理）

1. **AI 路由数量**：任务说明写“AI 11 条”，API_DESIGN §3.1 的 AI 详细路由表实际列出 **13 条**（`GET /ai/runs` 与 `GET /ai/conversations` 常被合并计数）。契约按文档 13 条落地。
2. **§3.1 总表缺两条知识库只读路由**：§3.4 正文要求 `GET /knowledge/documents/{documentId}` 与 `GET /knowledge/citations/{citationId}`，但 §3.1 路由总表未列。契约已纳入，并用 `x-doc-source: "API_DESIGN.md §3.4 知识文档上传和引用"` 与总表路由区分；基线中标记为 `source: "prose"`。
3. **§3.1 AI 行只有通配路径**：`/ai/conversations`、`/ai/runs`、`/ai/memory` 未给方法与具体动作，须以下方详细表为准。
4. **路径参数命名不统一**：总表同一语义混用 `{id}`（departments/positions/employees/employments/payslips/workflows.instances/workflows.tasks）与 `{caseId}`、`{roleId}`、`{applicationId}`、`{documentId}` 等。契约保留表内字面命名，未擅自改名。
5. **相对/绝对路径混用**：总表多数条目省略 `/v1/tenants/{tenantId}` 前缀，平台运营与全局身份接口为绝对路径。契约已统一补全，未改变语义。
6. **“金额”与“天数”表示**：§2.2 只规定金额为十进制字符串 + currency；假勤天数（`availableDays`、`requestedDays`、proto `available_days`）同为十进制字符串但无 currency。契约按文档分别建模（REST 金额用 `Money`，天数用字符串）。
7. **文档建议的目录与任务要求不同**：§5.3 建议事件 Schema 放 `docs/ai-native-hr/contracts/events/`，§4.3 建议 proto 放 `api/proto/hr/v1/`；本仓库按任务要求落在 `contracts/`、`contracts/proto/hr/v1/`，§4.3 的 `go_package` 保持不变（与 `go.mod` 的 `example.com/aihr/hrms` 模块一致）。生成代码目录 `api/gen` 尚未创建，属实施待办。
8. **事件 `source` 表示**：§5.1 示例为 `urn:aihr:attendance`，§5.2 表格 Source 列只写领域名（Attendance/Workflow/AI Runtime 等）。事件 Schema 与 `index.json` 统一使用 `urn:aihr:<domain>`；基线清单保留该 URN。
9. **事件日期格式**：`employment.started.v1` / `employment.ended.v1` 的 `effectiveAt` 为 `date`（YYYY-MM-DD），其余事件时间为 `date-time`；按文档保留（业务生效日 vs 业务事务时间）。
10. **动作接口状态码未规定**：文档未规定 `:cancel`、`:mark-read`、`:submit`、`:complete`、`:act`、`:decide`、`:withdraw`、`:retry-workflow-start` 等动作的成功码。契约对返回资源状态的动作用 `200`，`logout` 与删除记忆用 `204`，创建用 `201`，异步 Run 创建与 finalize 用 `202`。
11. **错误表未列 500**：§2.5 分类只到 503，但核心错误代码含 `INTERNAL_ERROR`。契约不再重复声明 500，统一以 503 表达依赖不可用，内部错误由网关兜底。
12. **响应头补齐**：文档未规定 `Location`/`ETag` 的具体传递方式；契约按 §2.4“版本 + If-Match”约定在 201 响应补 `Location`、在版本资源响应补 `ETag`，作为 `If-Match` 的取值来源。

## 兼容性规则

- 契约新增可选字段/新资源不升主版本；删除字段、改语义、收窄枚举、改状态机属于不兼容变更，须发布 `/v2` 或给出迁移窗口（API_DESIGN §3.5）。
- 事件 Schema 发布后不得对已发布版本做不兼容修改；需要时发布新的事件 `type` 主版本并双发（API_DESIGN §5.4）。
- 校验脚本只做静态一致性检查，不替代运行时鉴权、租户隔离与幂等实现。
