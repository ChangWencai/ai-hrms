# AI Native HR SaaS API 设计

**文档编号：** API-001  
**版本：** V1.0  
**关联文档：** PRD V1.0、系统总体架构设计 ARCH-001、数据库设计 DB-001、AI Agent 设计 AI-001  
**接口基线：** 外部 REST/JSON、内部 gRPC/Protocol Buffers、NATS JetStream/CloudEvents

---

## 1. 设计范围

本设计定义前端及集成方可调用的 HTTP 接口、服务间同步 RPC 和异步事件契约。API Gateway 负责认证、租户成员校验、限流和请求追踪。领域服务负责业务规则与数据授权。AI Runtime 只能通过领域接口访问 HR 事实和发起受控业务动作。

MVP 对外提供租户与成员上下文、组织员工、考勤假勤、工作流、知识库和 AI 助手接口。招聘、薪酬、绩效、培训和分析沿用同一契约规范，按产品里程碑逐域开放。

```mermaid
flowchart LR
    Web[Web / H5 / Integration] --> REST[REST API Gateway]
    REST --> IAM[IAM and Policy]
    REST --> Domain[HR Domain Services]
    REST --> AI[AI Runtime]
    AI -->|gRPC delegated identity| Domain
    Domain --> Outbox[Transactional Outbox]
    AI --> Outbox
    Outbox --> NATS[NATS JetStream / CloudEvents]
    NATS --> Consumers[Workflow / Notification / Analytics]
```

## 2. 通用契约

### 2.1 路径、身份与租户

- 外部 API 使用 `/v1` 路径版本。业务资源统一位于 `/v1/tenants/{tenantId}` 下。
- 企业平台运营接口统一位于 `/v1/platform` 下，只允许平台身份调用，不携带企业成员访问令牌。
- `tenantId` 必须与已认证访问令牌中的当前成员租户匹配。路径值用于明确资源作用域，不能用于提升或切换权限。
- 多租户用户通过 `POST /v1/session/tenant` 切换活动成员关系。服务端验证该用户确实加入目标租户，再签发绑定新成员关系的访问令牌。
- HTTP 请求使用 `Authorization: Bearer <access-token>`。平台管理员身份与企业租户成员身份分离。
- 服务身份不得冒充用户。需要代表发起者执行的内部调用使用短时、受众受限的委托令牌，领域服务按当前成员权限重新授权。

### 2.2 编码与基础类型

| 内容 | 约定 |
|---|---|
| 请求与响应 | UTF-8 JSON，字段使用 lowerCamelCase |
| ID | JSON 中使用不透明字符串，底层可对应 BIGINT UNSIGNED |
| 时间 | RFC 3339 UTC 时间，例如 `2026-11-26T08:30:00Z` |
| 日期 | 业务日期使用 `YYYY-MM-DD`，由租户时区解释 |
| 金额 | 十进制字符串，附带 currency，例如 `{"amount":"12500.00","currency":"CNY"}` |
| 枚举 | 稳定的小写 `snake_case` 字符串。客户端需容忍未知值 |
| 空值 | `null` 表示明确为空，省略字段表示未请求或未修改 |
| 集合 | 默认返回 `items` 和 `page`，不返回无限集合 |

客户端不得将员工、成员、租户或业务资源 ID 当作授权凭据。所有字段级访问和数据范围均由服务端判定。

### 2.3 请求追踪与幂等

| Header | 规则 |
|---|---|
| `Authorization` | 所有非公开接口必填 |
| `Idempotency-Key` | 创建或执行有副作用的请求必填，建议 UUID v4 |
| `If-Match` | 更新带版本资源时必填，避免覆盖并发修改 |
| `traceparent` | 接受 W3C Trace Context。缺省时由 Gateway 生成 |
| `X-Request-ID` | 可由客户端传入受格式约束的追踪 ID，否则由 Gateway 生成并在响应回传 |

幂等记录按租户、操作代码和幂等键唯一。相同键和相同规范化请求哈希返回首次结果，相同键但请求体不同返回 `409 IDEMPOTENCY_KEY_REUSED`。HTTP 幂等记录建议至少保留 24 小时。业务副作用还需由领域服务使用业务唯一键或持久化幂等记录防止超期重放。

### 2.4 分页、筛选与并发

列表接口分两种形态。**游标分页**用于可能持续增长、需要稳定翻页的集合:目前是成员列表(`GET /memberships`)、审计事件(`GET /audit/events`)与平台租户(`GET /v1/platform/tenants`),这三个接口默认 `pageSize=50`、最大 `pageSize=200`。**其余列表接口**返回有上限的 `items`,用 `limit` 控制条数(1 到 200,缺省 50),超出范围返回 400;这类接口不返回 `nextCursor`,需要更多数据时按筛选条件(时间区间、状态)分批查询。`nextCursor` 是 base64 编码的偏移量，客户端应原样回传而不解析或构造；服务端接受 0 到 100000 的偏移，超出或格式不符返回 400。游标**不是权限边界**：越权访问由查询自身的租户与数据范围条件保证，构造出的游标只能在调用者本就有权访问的结果集内移动。默认稳定排序为 `createdAt DESC, id DESC`。

```json
{
  "items": [],
  "page": {
    "pageSize": 50,
    "nextCursor": null
  }
}
```

支持更新的资源返回 `version`。更新时发送 `If-Match: "{version}"`，版本不匹配返回 `412 PRECONDITION_FAILED`，当前版本通过安全错误响应提供。

### 2.5 错误响应

错误使用 RFC 9457 Problem Details 的 JSON 表示，并扩展稳定的 `code`、`traceId` 和字段级错误。`detail` 仅用于面向用户的安全说明，不包含堆栈、SQL、密钥或越权资源存在性信息。[RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html)

```json
{
  "type": "https://api.aihr.example/problems/validation-error",
  "title": "Request validation failed",
  "status": 422,
  "detail": "请检查标记的字段后重试。",
  "instance": "/v1/tenants/t_01/attendance/leave-applications",
  "code": "VALIDATION_FAILED",
  "traceId": "01JDC8A6QJ6M9N8K5F4A3C2B1D",
  "errors": [
    {"field": "startAt", "code": "MUST_BE_BEFORE_END", "message": "开始时间必须早于结束时间。"}
  ]
}
```

| HTTP 状态 | 适用情况 |
|---:|---|
| 400 | JSON、路径、查询参数格式错误 |
| 401 | 缺少、过期或无效认证凭据 |
| 403 | 已认证但权限不足 |
| 404 | 资源不存在或当前调用者不可见 |
| 409 | 状态冲突、业务唯一键冲突或幂等键内容冲突 |
| 412 | `If-Match` 资源版本不匹配 |
| 422 | 参数格式正确但业务校验未通过 |
| 429 | 租户或用户限流，响应含 `Retry-After` |
| 503 | 暂时不可用的依赖服务 |

核心错误代码包括 `AUTHENTICATION_REQUIRED`、`PERMISSION_DENIED`、`RESOURCE_NOT_FOUND`、`VALIDATION_FAILED`、`PAYLOAD_TOO_LARGE`、`RESOURCE_VERSION_CONFLICT`、`IDEMPOTENCY_KEY_REUSED`、`APPROVAL_REQUIRED`、`RATE_LIMITED`、`DEPENDENCY_UNAVAILABLE` 和 `INTERNAL_ERROR`。

请求体上限为 1 MiB。超过上限返回 `413` 与 `PAYLOAD_TOO_LARGE`，客户端应缩短内容或改用附件上传接口，而不是重试同一请求。

## 3. REST API

### 3.1 资源路由总表

租户业务接口统一位于 `/v1/tenants/{tenantId}` 下。`/v1/session`、`/v1/session/tenant` 和 email 身份验证接口是全局身份接口，不带租户路径。仅列出 MVP 基线及完整产品所需的主要资源动作，字段级请求体以本文示例和对应领域 DTO 为准。

| 域 | 方法与路径 | 用途 |
|---|---|---|
| 当前身份 | `GET /v1/session` | 查看当前用户与活动成员关系 |
| 企业注册与认证 | `POST /v1/tenant-registrations`、`POST /v1/user-registrations`、`POST /v1/session/login`、`POST /v1/session/refresh`、`POST /v1/session/logout` | 创建租户及首位所有者、个人开户、登录、刷新和退出 |
| 身份验证 | `POST /v1/session/phone-verifications`、`POST /v1/session/email-verifications`、`POST /v1/session/email-verifications:confirm` | 手机验证码，以及登录后验证并绑定受邀邮箱身份 |
| 租户切换 | `POST /v1/session/tenant` | 切换并验证活动租户成员关系 |
| 成员 | `GET /memberships`、`POST /invitations`、`POST /v1/invitations/{invitationId}/actions/accept` | 查询成员、邀请并接受邀请 |
| 角色与权限 | `GET /permissions`、`GET/POST /roles`、`GET/PATCH /roles/{roleId}`、`PUT /roles/{roleId}/permissions`、`PUT /roles/{roleId}/data-scopes`、`PUT /memberships/{membershipId}/roles` | 查看权限目录、维护租户角色、数据范围并分配成员角色 |
| 租户设置 | `GET/PATCH /settings`、`GET/PATCH /settings/ai` | 维护租户名称、时区、语言和已批准模型选择 |
| 通知配置 | `GET/PATCH /settings/notifications` | 按分类开关站内通知投递 |
| 审计 | `GET /audit/events` | 按时间、操作者、动作、结果和类别查询授权范围内的脱敏记录 |
| 通知 | `GET /notifications`、`POST /notifications/{notificationId}/actions/mark-read`、`POST /notifications/actions/mark-all-read` | 查询当前成员通知、未读计数与已读标记 |
| 平台运营 | `GET /v1/platform/tenants`、`GET /v1/platform/tenants/{tenantId}`、`GET /v1/platform/tenants/{tenantId}/usage` | 以独立平台身份查看租户状态和基础用量 |
| 套餐与订阅 | `GET/POST /v1/platform/plans`、`PATCH /v1/platform/plans/{planId}`、`PUT /v1/platform/tenants/{tenantId}/subscription`、`GET /v1/platform/subscriptions:expiring`、`GET /subscription`、`GET /subscription/history`、`POST /subscription/actions/renew` | 套餐目录维护（席位、每月 AI Run 次数与 Token 额度分别配置）、租户订阅设置与续费、到期订阅查询，历史订阅期保留 |
| SaaS 账单 | `GET /invoices`、`GET /v1/platform/tenants/{tenantId}/invoices`、`POST /v1/platform/tenants/{tenantId}/invoices` | 租户查看本人账单；平台按租户出账与查询 |
| 外部集成 | `GET/POST /webhook-subscriptions`、`DELETE /webhook-subscriptions/{subscriptionId}` | 出站 Webhook 订阅维护（HMAC 签名投递） |

| 组织 | `GET/POST /departments`、`GET/PATCH /departments/{id}` | 部门管理 |
| 法人主体 | `GET/POST /legal-entities`、`PATCH /legal-entities/{entityId}` | 用工关系挂靠的法人主体维护 |
| 职级 | `GET/POST /job-levels`、`PATCH /job-levels/{jobLevelId}` | 职级目录维护 |
| 岗位 | `GET/POST /positions`、`GET/PATCH /positions/{id}` | 岗位目录管理 |
| 员工 | `GET/POST /employees`、`GET /employees/self`、`GET/PATCH /employees/{id}`、`GET /employees/export`、`GET/POST /certificate-requests`、`POST /certificate-requests/{requestId}/actions/issue`、`POST /certificate-requests/{requestId}/actions/reject` | 员工档案管理；在职证明等证明申请、开具与驳回 |
| 用工关系 | `GET/POST /employments`、`GET /employments/{id}`、`POST /employments/{employmentId}/assignments` | 入职与用工关系查询；办理任职变动 |
| 入职 | `GET/POST /onboarding-cases`、`GET/PATCH /onboarding-cases/{caseId}`、`POST /onboarding-cases/{caseId}/actions/submit`、`POST /onboarding-cases/{caseId}/actions/complete`、`POST /onboarding-cases/{caseId}/actions/retry-workflow-start` | 创建、补充、提交和完成入职办理；流程启动失败后可重试 |
| 转正 | `GET/POST /probation-reviews`、`GET/PATCH /probation-reviews/{reviewId}`、`POST /probation-reviews/{reviewId}/actions/submit`、`POST /probation-reviews/{reviewId}/actions/complete` | 记录试用期评价、审批结果和生效决定 |
| 离职 | `GET/POST /offboarding-cases`、`GET/PATCH /offboarding-cases/{caseId}`、`PATCH /offboarding-cases/{caseId}/checklist`、`POST /offboarding-cases/{caseId}/actions/submit`、`POST /offboarding-cases/{caseId}/actions/complete` | 创建、提交离职办理，审批通过后按版本更新交接清单，必需项完成后办结 |
| 招聘 | `GET/POST /requisitions`、`GET /requisitions/{requisitionId}`、`POST /requisitions/{requisitionId}/actions/submit`、`GET/POST /candidates`、`GET /candidates/{candidateId}`、`GET/POST /applications`、`GET /applications/{applicationId}`、`POST /applications/{applicationId}/actions/advance`、`GET/POST /applications/{applicationId}/interviews`、`POST /interviews/{interviewId}/feedback`、`GET/POST /applications/{applicationId}/offers`、`POST /offers/{offerId}/actions/submit`、`POST /offers/{offerId}/actions/issue`、`POST /offers/{offerId}/actions/respond`、`GET/POST /candidates/{candidateId}/documents`、`GET/POST /employment-documents`、`GET /employment-documents:expiring`、`POST /employment-documents/{documentId}/actions/renew`、`GET/POST /resume-parses`、`POST /resume-parses/{parseId}/actions/review` | 招聘需求与发布、候选人（联系方式加密）、申请阶段流转、面试与评价、Offer 审批、发放与答复；候选人附件、员工档案附件（含到期提醒）与简历解析复核 |
| 考勤 | `GET /attendance/records`、`POST /attendance/punches`、`GET /attendance/policies` | 打卡流水查询、本人打卡与适用规则查询 |
| 假勤 | `GET /leave-accounts`、`GET /leave-applications`、`GET /leave-applications/{applicationId}`、`POST /leave-applications:preview`、`POST /leave-applications`、`POST /leave-applications/{applicationId}:withdraw`、`POST /leave-applications/{applicationId}:retry-workflow-start`、`GET /overtime-applications`、`GET /overtime-applications/{applicationId}`、`POST /overtime-applications`、`GET /business-trip-applications`、`GET /business-trip-applications/{applicationId}`、`POST /business-trip-applications`、`GET /attendance-adjustments`、`GET /attendance-adjustments/{adjustmentId}`、`POST /attendance-adjustments`、`GET /shifts`、`POST /shifts`、`GET /shift-schedules`、`POST /shift-schedules`、`GET /attendance/daily-results`、`POST /attendance/daily-results:calculate`、`GET /attendance/monthly-summaries`、`POST /attendance/monthly-summaries:calculate` | 余额、申请预览、提交、查询、撤回及授权的流程启动恢复；加班、出差与补卡申请的提交、查询与审批联动；班次定义、批量排班、日考勤结果与月度汇总 |
| 薪酬 | `GET/POST /payroll/pay-structures`、`POST /payroll/pay-structures/{structureId}/actions/activate`、`GET/POST /payroll/compensation-records`、`GET/POST /payroll/periods`、`POST /payroll/periods/{periodId}/actions/run`、`GET /payroll/runs/{runId}`、`POST /payroll/runs/{runId}/actions/approve`、`GET /payroll/payslips`、`GET /payroll/payslips/{payslipId}`、`GET/POST /payroll/contribution-rules`、`POST /payroll/statutory-profiles`、`GET /payroll/statutory-profiles:effective`、`POST /payroll/contributions:calculate` | 薪酬结构与版本、有效期薪酬档案（金额密文）、核算批次与结果项、审批后发布工资单、本人工资单查询；地区法定缴费规则版本、员工法定缴费档案（密文）与当月法定缴费计算 |
| 绩效 | `GET/POST /performance/cycles`、`POST /performance/cycles/{cycleId}/actions/open`、`POST /performance/cycles/{cycleId}/actions/close`、`GET /performance/cycles/{cycleId}/distribution`、`GET/POST /performance/templates`、`GET/POST /performance/reviews`、`GET /performance/reviews/{reviewId}`、`POST /performance/reviews/{reviewId}/actions/submit`、`POST /performance/reviews/{reviewId}/actions/acknowledge`、`POST /performance/reviews/{reviewId}/goals`、`PATCH /performance/goals/{goalId}`、`POST /performance/goals/{goalId}/actions/confirm`、`GET/POST /performance/reviews/{reviewId}/interview-notes` | 绩效周期、评价模板与维度、自评/他评、目标、提交确认与等级分布 |
| 培训 | `GET/POST /training/courses`、`POST /training/courses/{courseId}/actions/publish`、`GET/POST /training/courses/{courseId}/sessions`、`GET /training/enrollments`、`POST /training/sessions/{sessionId}/enrollments`、`POST /training/enrollments/{enrollmentId}/actions/complete` | 课程与发布、场次安排（容量/时区）、本人报名与完成（成绩密文） |
| Workflow | `GET /workflows/instances/{id}`、`GET /workflows/instances/{id}/actions`、`GET /workflows/tasks`、`POST /workflows/tasks/{id}:act`、`GET /workflows/templates`、`GET/PUT /workflows/templates/{templateCode}`、`POST /workflows/instances/actions/retry-start` | 查询流程、审批动作历史并处理待办；查看与配置审批模板（保存即发布新版本）并重试流程启动 |
| 知识库 | `GET/POST /knowledge/bases`、`GET /knowledge/documents`、`POST /knowledge/documents:upload`、`POST /knowledge/documents/{documentId}/actions/finalize`、`POST /knowledge/documents/{documentId}/actions/retry`、`GET /knowledge/documents/{documentId}`、`PUT /knowledge/documents/{documentId}/acl`、`POST /knowledge/search`、`GET /knowledge/citations/{citationId}`、`PUT /files/{fileObjectId}/content` | 知识库、上传与定稿、ACL、生效与权限内检索 |
| AI | `GET/POST /ai/conversations`、`GET /ai/conversations/{conversationId}/messages`、`POST /ai/conversations/{conversationId}/runs`、`GET /ai/runs`、`GET /ai/runs/{runId}`、`GET /ai/runs/{runId}/events`、`POST /ai/runs/{runId}/actions/cancel`、`POST /ai/runs/{runId}/confirmations/{requestId}/actions/decide`、`GET/POST /ai/memory`、`PATCH/DELETE /ai/memory/{memoryId}`、`GET /ai/guardrails`、`GET /ai/tool-invocations`、`POST /ai/conversations/{conversationId}/feedback`、`GET/POST /ai/evaluations`、`POST /ai/evaluations:run` | 会话、异步 Run、可续传事件流、确认与用户偏好记忆；护栏事件与工具调用审计；回答反馈与评测记录 |
| 分析 | `GET /analytics/catalog`、`POST /analytics/queries` | 固定指标目录及授权范围聚合；查询返回 `from`/`to`、每个指标的 `total`、`points`（维度键、标签、数值与单位）、`calculatedFrom` 数据来源和 `caliber` 口径说明。`payroll.cost` 按月返回已发布工资单应发总额；`payroll.cost_by_department` 按部门与币种返回授权聚合，不同币种不得合并为单一金额 |
| 风险提醒 | `GET /risk/insights` | 主动风险提醒：离职率异常与考勤异常集中，每项附证据与不确定性说明 |


除本人自助 API 外，含员工、候选人和薪酬资源的接口都执行对象级与字段级权限校验。列表接口不能通过任意员工 ID 参数绕过服务端数据范围。

离职清单由案件创建时的快照初始化，包含必需的工作交接及可选的资产归还、账号停用。`PATCH /offboarding-cases/{caseId}/checklist` 请求体为 `{"code":"handover","done":true}`，必须携带 `If-Match`，仅审批通过的案件可更新；只有工作交接完成后才允许办结。

**私有简历附件与自动提取（REC-004）。** `POST /candidates/{candidateId}/documents` 保留关联既有文件的 JSON 请求，同时接受以原始文件为请求体的 `application/pdf`、`application/vnd.openxmlformats-officedocument.wordprocessingml.document` 和 UTF-8 `text/plain`，最大 10 MiB（还受部署配置限制）。原件加密存储并绑定租户和候选人，不发布到知识库。随后向 `POST /resume-parses` 发送 `{"candidateDocumentId":"cdoc_…"}`，从该原件本地提取可核对字段；`parsedData` 和 `evidence` 是 JSON 字符串，后者提供字段、分段、行号及适用时的 PDF 页码。相同附件及解析器版本重试返回同一条记录。解析不调用外部模型、不猜测缺失字段、不更新候选人档案；招聘人员通过复核接口确认结果。扫描件须先转换为可搜索文本，旧附件和显式人工导入仍保留原有流程。

薪酬档案查询和创建、法定缴费档案设置和查询、当月法定缴费计算，均按 `employmentId` 对应员工校验数据范围。查询和计算需要 `payroll.record.read`，创建或设置需要 `payroll.manage`。用工关系不存在、属于其他租户或超出当前员工数据范围时统一返回 `404 RESOURCE_NOT_FOUND`。

**自定义动作路径的实现说明。** 表中 `{id}:action` 形式表示对资源执行受控动作。当前 Go 路由框架只支持路径段开头的参数，因此当动作跟在参数段之后时，实现统一使用 `/{id}/actions/{action}` 形式，例如 `POST /v1/tenants/{tenantId}/leave-applications/{applicationId}/actions/withdraw`、`POST /v1/tenants/{tenantId}/knowledge/documents/{documentId}/actions/finalize`、`POST /v1/tenants/{tenantId}/workflows/tasks/{taskId}/actions/act`、`POST /v1/tenants/{tenantId}/ai/runs/{runId}/actions/cancel`、`POST /v1/tenants/{tenantId}/ai/runs/{runId}/confirmations/{requestId}/actions/decide`、`POST /v1/tenants/{tenantId}/notifications/{notificationId}/actions/mark-read`。动作语义、请求体、幂等与版本校验要求与表中定义一致；路径段内为静态资源名的动作（例如 `/leave-applications:preview`）保持原形式。

**敏感业务对象权限。** 评价列表、正文和面谈记录仅向评价对象和指定评价人开放。指定评价人负责提交评价和录入面谈；指定的主管评价人确认目标，评价对象确认最终结果。工资单自助只列出、读取本人已发布的工资单，未发布和非本人的单据不改变阅读状态。合同续签要求 `employee.contract.write`，并校验旧合同所属用工关系的数据范围；已被续签的合同不能再次续签。

**知识库上传。** `POST /knowledge/documents:upload` 接收 `mimeType` 和 `byteSize`，返回短时会话，包含 `uploadUrl`、`requiredHeaders` 和 `expiresAt`。按响应 `PUT` 文件字节；API 文件服务使用 `X-Upload-Token`。上传成功后才调用 `/knowledge/documents/{documentId}/actions/finalize`，提交实际计算的十六进制 `contentSha256`、`mimeType` 和 `byteSize`。当前已验证 UTF-8 的 TXT、Markdown、CSV。

**出站 Webhook。** 仅允许平台通过 `HR_WEBHOOK_ALLOWED_ORIGINS` 配置的公开 HTTPS 来源，并要求签名密钥。发送方不跟随跳转；消费进程按发布顺序和事件 ID 推进投递游标，暂时失败保留游标供后续重试。接收方验证 `X-Webhook-Signature`，并按 `X-Webhook-Id` 去重。

员工档案以 `employeeId` 标识自然人，不能隐式选取“主用工关系”。个人级详情 `GET /employees/{employeeId}` 返回人员资料和有效用工关系列表；员工编号、法人主体、部门、岗位及入职日期等关系级字段只在请求带 `employmentId` 时返回，例如 `GET /employees/{employeeId}?employmentId={employmentId}`。`GET /employees` 的目录行以用工关系为单位，同一自然人可能对应多行，每行携带 `employeeId` 与 `employmentId`。员工有多个有效用工关系时，自助业务在提交前要求本人选择，用于审批的经理关系也从所选用工关系的有效主任职记录解析。`EmploymentSummary.isPrimary` 不属于数据库字段，响应不暴露该字段。日期字段使用 `YYYY-MM-DD`，`hiredOn` 对应 `employments.hired_on`，不转成时间戳。`genderCode` 是可选字段，只有字段授权通过时才返回。

AI API 的完整 MVP 路由如下。它们都相对于 `/v1/tenants/{tenantId}`。

| 方法与路径 | 用途 |
|---|---|
| `GET /ai/runs` | 列出当前成员可访问的近期 Run，支持游标、状态和会话筛选 |
| `POST /ai/conversations` | 创建会话 |
| `GET /ai/conversations` | 列出当前成员可访问的会话 |
| `GET /ai/conversations/{conversationId}/messages` | 读取会话消息 |
| `POST /ai/conversations/{conversationId}/runs` | 创建异步 Run |
| `GET /ai/runs/{runId}` | 查询 Run 状态和可展示结果 |
| `GET /ai/runs/{runId}/events` | 读取可续传 SSE 事件流 |
| `POST /ai/runs/{runId}:cancel` | 取消未完成 Run |
| `POST /ai/runs/{runId}/confirmations/{requestId}:decide` | 确认或拒绝待执行动作 |
| `GET /ai/memory` | 查看当前成员可管理的偏好记忆 |
| `POST /ai/memory` | 在明确授权后创建偏好记忆 |
| `PATCH /ai/memory/{memoryId}` | 修改偏好记忆 |
| `DELETE /ai/memory/{memoryId}` | 删除偏好记忆 |

`POST /v1/session/tenant` 接收 `{"tenantId":"t_01"}`，服务端验证用户成员状态后返回新的 `accessToken`、`expiresAt` 和 `activeMembership`。之后租户资源请求的路径 `tenantId` 必须与令牌声明相符。

#### P0 身份与租户开通

企业注册页先调用 `POST /v1/session/phone-verifications`，请求体为 `{"phone":"13800001111","purpose":"tenant_registration"}`。`202` 表示已受理；受邀人个人开户使用 `user_registration` 用途。

`POST /v1/tenant-registrations` 接收 `tenantName`、`ownerName`、`phone`、`password` 和 `verificationCode`。服务端先验证手机号验证码，再在单一事务中创建租户、首个法人主体、全局用户、租户成员关系、默认角色及订阅试用记录。创建失败时不得留下部分租户数据。`201` 响应中 `user`、`memberships`、`activeMembership`、`permissions` 与 `accessToken`、`refreshToken`、`expiresAt` 同级，没有 `session` 包装；`tenantId`、`membershipId` 从 `activeMembership` 读取。手机号重复时用原账号登录，不重复开户。

`POST /v1/session/login` 接收 `{"phone":"...","password":"..."}`，返回同一会话令牌结构和可切换成员摘要。`POST /v1/session/refresh` 使用轮换的 refresh token 更新令牌，旧 refresh token 立即失效。`POST /v1/session/logout` 撤销当前 refresh token，重复调用成功返回。访问令牌不写入普通日志或审计详情。

`GET /v1/session` 返回 `user`、`activeMembership`、当前用户可切换的 `memberships` 和活动成员的权限摘要。每个成员项包含 `tenantId`、`membershipId`、显示名称和状态。租户权限摘要使用 `permissions.codes` 和 `permissions.policyVersion`，只供界面门控和缓存失效使用；无活动成员时可不返回权限摘要。平台身份仅返回平台身份和平台能力，不合并租户成员权限。

#### P0 权限、租户设置与审计

- `GET /permissions` 返回平台发布的权限目录。租户角色只可授予目录中允许租户管理员管理的权限。
- `POST /roles` 创建自定义角色，字段为 `code`、`name`、`description` 和 `permissionCodes`。`PATCH /roles/{roleId}` 更新名称和描述，`PUT /roles/{roleId}/permissions` 完整替换该角色授权集合。系统角色不可删除或改写固定权限。
- `PUT /memberships/{membershipId}/roles` 完整替换成员角色集合。提交后递增租户策略版本，使旧能力快照、缓存和未执行的 AI Tool 在下一次授权时失效。
- `PUT /roles/{roleId}/data-scopes` 完整替换该角色的数据范围规则，使用 `resourceCode`、`scopeType` 和受控 `scopeConfig`。`scopeType` 仅允许 `self`、`department`、`organization` 或 `tenant`。客户端不能提交 SQL、任意过滤表达式或字段列表来扩大范围。
- 字段权限由平台维护的权限目录表达，例如 `employee.phone.read`。首版不支持企业自定义任意字段策略。服务端按权限和数据范围裁剪响应字段，前端能力快照只用于显示，不构成授权凭据。
- `GET/PATCH /settings` 只读写租户名称、时区、语言和日期格式等常规设置。`GET/PATCH /settings/ai` 返回和设置 `modelConfigId`、允许的数据分类及 AI 功能开关，不返回供应商密钥或 `secret_ref`。
- `GET /audit/events` 支持 `from`、`to`、`actorMembershipId`、`actionCode`、`outcome`、`category` 和游标筛选。`from`/`to` 需为 RFC 3339，且 `from` 不能晚于 `to`；`outcome` 取值为 `succeeded`、`failed`、`denied`；`actionCode` 精确匹配，`category` 按动作码前缀匹配（如 `employee` 匹配 `employee.*`），因此 `category` 传入未出现过的前缀会返回空列表而非报错。分页用 `pageSize`（1 到 200）与 `cursor`，`limit` 参数不被该接口识别。响应仅含有权限的脱敏摘要、资源引用、时间和关联 ID，不返回密文、完整 Prompt 或工具原始参数。
- 通知列表只返回当前活动成员的通知，响应包含安全摘要和不透明业务深链。平台租户及用量接口仅接受平台身份，不通过租户成员令牌访问。

#### P0 员工生命周期办理

入职、转正和离职写入均先创建业务草稿，再调用 `:submit` 发出绑定已发布模板版本的流程启动请求。业务领域先在本地事务保存提交状态与 Outbox 事件，由 Workflow 服务幂等消费并创建流程；提交回执初始状态为 `submitted`，流程建成后才显示 `pending_approval`。`GET/PATCH` 只允许编辑草稿或被退回的字段。Workflow 决策由 `POST /workflows/tasks/{taskId}:act` 完成。`:complete` 仅在审批通过且必要清单完成后由授权 HR 调用，领域服务在自身事务内写入员工/用工关系状态、业务事件及 Outbox。所有创建、提交和完成请求要求 `Idempotency-Key`。

入职请求至少包含 `employee`（已有员工 ID 或新建人员资料）、`employment`（法人主体、工号、用工类型、入职日期）和 `primaryAssignment`（部门、岗位、生效日）。转正请求包含 `employmentId`、评价人、截止日期及受控的评价内容。离职请求包含 `employmentId`、申请离职日、原因代码和受限原因说明。详情返回案件状态、Workflow 引用、当前允许动作和缺失清单，不以内嵌自由 JSON 作为审批授权依据。

#### AI Run 列表

`GET /v1/tenants/{tenantId}/ai/runs` 默认返回当前成员拥有或被明确授权查看的 Run，支持 `status`、`conversationId`、`createdAfter`、`pageSize` 和 `cursor`。游标绑定租户、成员、过滤条件和稳定排序。列表响应只返回 Run ID、会话引用、状态、任务摘要、更新时间和允许的动作，不返回 Prompt、工具参数或未经当前授权的结果。

邀请由租户管理员调用 `POST /v1/tenants/{tenantId}/invitations` 创建，提交收件邮箱、角色以及可选 `employeeId`。绑定员工档案时，IAM 服务通过 Employee RPC 验证员工处于可邀请状态、邮箱与档案工作邮箱相符，并且没有其他活动成员身份占用该员工。邀请令牌只存哈希，通过邮件发送给收件人。

受邀人先调用 `POST /v1/user-registrations`（`displayName`、`phone`、`password`、`verificationCode`）用本人手机号注册个人账号，或直接登录已有账号；该接口只创建全局用户与手机凭据，不建立租户成员身份，因此返回体不含令牌。随后调用 `POST /v1/session/email-verifications` 请求对受邀邮箱发送一次性验证码，并用 `POST /v1/session/email-verifications:confirm` 验证后将邮箱绑定为该 User 的已验证身份。验证码只存哈希并设置短有效期。随后调用 `POST /v1/invitations/{invitationId}/actions/accept`，提供邀请令牌。IAM 在一个本地事务内再次验证邀请状态、邮箱身份与 `email_lookup_hash` 一致、有效期和目标员工未被关联，建立 Tenant Membership 并绑定邀请中的 `employeeId`、授予邀请角色、标记邀请已接受。无 `employeeId` 的邀请建立不关联员工档案的外部成员。接受失败不产生部分成员或角色数据，邀请令牌不可重复使用。

### 3.2 假勤申请示例

#### 预览申请

`POST /v1/tenants/{tenantId}/leave-applications:preview`

预览不创建业务单据。服务器从已认证成员映射员工和用工关系，读取当前假期余额及规则版本。

```json
{
  "leaveTypeCode": "annual",
  "startAt": "2026-12-01T09:00:00+08:00",
  "endAt": "2026-12-02T18:00:00+08:00",
  "reason": "个人事务"
}
```

`200 OK`

```json
{
  "leaveTypeCode": "annual",
  "requestedDays": "2.00",
  "availableDays": "8.00",
  "balanceVersion": "balv_01JDC8A6QJ6M9N8K5F4A3C2B1D",
  "policyVersion": "att-policy-v4",
  "warnings": []
}
```

`balanceVersion` 是服务端生成的不透明余额快照版本，覆盖本次申请涉及的账户和计提规则。`availableDays` 已扣除其他待审批申请的预占额度。

#### 提交申请

`POST /v1/tenants/{tenantId}/leave-applications`，请求头含 `Idempotency-Key`。

```json
{
  "leaveTypeCode": "annual",
  "startAt": "2026-12-01T09:00:00+08:00",
  "endAt": "2026-12-02T18:00:00+08:00",
  "reason": "个人事务",
  "expectedBalanceVersion": "balv_01JDC8A6QJ6M9N8K5F4A3C2B1D",
  "expectedPolicyVersion": "att-policy-v4"
}
```

`POST /leave-applications:preview` 和提交请求可带 `employmentId`。服务端仅接受与当前成员关联且符合业务条件的用工关系；只有一个符合条件的关系时可默认使用它，多个时必须先由本人选择。`201 Created` 返回 `Location: /v1/tenants/{tenantId}/leave-applications/{applicationId}`，初始申请状态为 `submitted`，并带 `workflowStartStatus: pending`。服务端再次检查余额、适用规则、成员状态和申请人权限，并在考勤领域本地事务内锁定账户、创建申请、预占额度并写入 `leave_application.submitted.v1` Outbox 事件。Workflow 服务随后幂等启动流程。Workflow 实例建成并发出启动事件后，申请状态才变为 `pending_approval`，`workflowStartStatus` 变为 `started`。`expectedPolicyVersion` 或 `expectedBalanceVersion` 已变化时返回 `409 PREVIEW_STALE`，余额不足时返回 `422 LEAVE_BALANCE_INSUFFICIENT`。Preview 仅用于展示，提交仍由业务服务按当前事实重新校验。

请假默认绑定租户已发布的 P0 顺序模板，依次由申请人所选用工关系对应的直属上级和企业配置的人事审批人审批，两节点均通过后流程才完成。Workflow 在启动时解析并固定两个节点的受派人。人事节点须解析到具有 `leave.approve` 权限的有效租户成员，审批动作还须通过 Workflow 受派任务校验。缺少有效直属上级或合格人事成员时，流程启动为 `blocked`，详情返回安全原因码及管理员恢复动作；不自动跳过审批节点或改派给 AI。

`workflowStartStatus` 仅用于描述异步流程启动：`pending`、`started` 或 `blocked`。暂态依赖故障由 Outbox 自动重试；缺少已发布流程模板或合格审批人时为 `blocked`。在申请详情返回安全 `workflowStartErrorCode`、管理员允许动作和下一步提示，不暴露流程内部变量。配置修复后，具备 `workflow.start.recover` 权限的管理员调用 `POST /leave-applications/{applicationId}/actions/retry-workflow-start`，带 `Idempotency-Key` 与 `If-Match`。服务校验申请仍为 `submitted` 且启动为 `blocked` 后，安排重放原 Outbox 事件 ID，不创建新申请或新幂等键。申请人在启动成功前可按业务规则撤回；Workflow 启动处理必须重新校验最新申请状态，因此迟到的提交事件不能复活已撤回申请。

Workflow 完成或驳回时，考勤服务消费带有业务单据引用的实例结果事件，并在本领域事务更新申请与额度账本。审批通过时将预占额度转为已使用，申请置为 `approved`；拒绝或合法撤回时释放预占。对账本的 `reserve`、`consume`、`release` 操作按申请和动作幂等。Workflow 事件处理可延迟，客户端按领域 API 返回的最新状态区分 `submitted`、`pending_approval`、`approved`、`rejected` 与 `withdrawn`，不得把审批结论直接当成额度更新成功。

`GET /leave-applications` 支持 `status`、`employmentId`、`from`、`to` 筛选,单次最多返回 50 条,按创建时间倒序；**该接口当前不接受 `pageSize` 与 `cursor`,响应只含 `items`**,需要更多数据时按时间区间分批查询。`GET /leave-applications/{applicationId}` 返回申请期间、分钟数、展示用天数、状态、Workflow 引用、业务生效结果和服务端计算的 `allowedActions`。本人查询由当前成员映射员工和用工关系，不能通过传入其他员工 ID 扩大范围。

`POST /leave-applications/{applicationId}/actions/withdraw` 只允许申请人在流程允许撤回且尚未终结时调用。请求需要 `Idempotency-Key` 和 `If-Match`。成功后在同一事务中撤回申请、释放预占额度并写入 Outbox 事件。已被审批或已生效的申请返回 `409 INVALID_STATE_TRANSITION`，不尝试反向修改已记账的假期流水。

#### 假勤配置与余额接口

P0 除申请链路外还开放以下配置与查询接口，均相对于 `/v1/tenants/{tenantId}`：

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| `GET /attendance/records` | `attendance.record.read` | 原始打卡流水，按 `employmentId` 与日期区间查询；未指定用工关系返回 422 |
| `POST /attendance/punches` | `attendance.punch.create_self` | 本人上班/下班打卡，写入原始打卡记录；同一时刻同一类型的重复提交幂等收敛为一条 |
| `GET /attendance/daily-results` | `attendance.record.read` 或 `attendance.record.read_self` | 日考勤结果；仅有本人权限时强制收敛到调用者本人用工关系，防止越权读取同事结果 |
| `GET /attendance/policies` | `attendance.policy.read` | 返回考勤规则及其版本，`currentVersion.rules` 含时区、工作日、上下班与休息时段 |
| `POST /attendance/policies/{policyId}/versions` | `attendance.policy.write` | 发布新的不可变规则版本，`effectiveFrom` 为 `YYYY-MM-DD` |
| `GET /leave-types`、`POST /leave-types`、`PATCH /leave-types/{leaveTypeId}` | `attendance.leave_type.read`/`write` | 假期类型目录；注册时预置年假、事假、病假、婚假、产假、丧假 |
| `GET /leave-accounts` | `attendance.leave.read` 或 `attendance.leave.read_self` | 假期余额；无 `attendance.leave.read` 时只能查看本人用工关系 |
| `POST /leave-accounts` | `attendance.leave.balance.manage` | 授予额度，按 `employmentId`、`leaveTypeCode`、`grantedMinutes` 与账期写入 `grant` 流水 |
| `GET /leave-accounts/{accountId}/ledger` | 同上 | 返回追加式额度流水，`deltaMinutes` 表示对可用余额的影响 |

分钟计算以生效规则版本为准：工作日窗口内、扣除休息时段，按自然日拆分为 `segments`。预览返回 `balanceVersion` 与 `policyVersion` 两个不透明令牌，提交时用于 `PREVIEW_STALE` 检测；重复时段的申请返回 `LEAVE_APPLICATION_OVERLAP`。自助接口要求成员已关联员工档案，未关联时返回 `403 PERMISSION_DENIED`，避免以他人身份发起申请。

### 3.3 AI 会话与 Run

#### 创建会话

`POST /v1/tenants/{tenantId}/ai/conversations`

```json
{"channel": "web"}
```

返回 `201 Created` 和 `conversationId`。会话默认仅其拥有者可读取。组织共享会话需要单独的资源授权。

#### 创建 Run

`POST /v1/tenants/{tenantId}/ai/conversations/{conversationId}/runs`

请求头含 `Idempotency-Key`。

```json
{
  "message": "查询我的年假余额，并预览下周一到周二的请假申请。",
  "options": {"responseLanguage": "zh-CN"}
}
```

P0 Run 不接受通用聊天附件。知识库文件必须通过独立知识库上传流程创建并按文档 ACL 检索。

返回 `202 Accepted`。HTTP 请求只负责持久化消息和排队 Run，不等待模型执行结束。

```json
{
  "runId": "run_01JDC8A6QJ6M9N8K5F4A3C2B1D",
  "status": "queued",
  "statusUrl": "/v1/tenants/t_01/ai/runs/run_01JDC8A6QJ6M9N8K5F4A3C2B1D",
  "eventsUrl": "/v1/tenants/t_01/ai/runs/run_01JDC8A6QJ6M9N8K5F4A3C2B1D/events"
}
```

#### 查询和取消 Run

`GET /v1/tenants/{tenantId}/ai/runs/{runId}` 返回状态、消息引用、可展示结果、等待确认摘要或安全错误。该接口不返回内部提示词、工具凭据、模型思维链或未授权业务字段。

Run 状态为 `queued`、`running`、`awaiting_confirmation`、`awaiting_approval`、`succeeded`、`rejected`、`failed`、`cancelled` 或 `timed_out`。`failed` 仅表示技术错误；用户拒绝确认或审批拒绝使用 `rejected`。`cancelled` 仅表示用户主动取消，`timed_out` 表示达到 Run 截止时间。

`POST /v1/tenants/{tenantId}/ai/runs/{runId}:cancel` 请求体可包含 `reasonCode`。取消是幂等操作。已经提交给领域服务的事务按领域服务最终结果处理。

#### 用户确认

`POST /v1/tenants/{tenantId}/ai/runs/{runId}/confirmations/{requestId}:decide`

```json
{
  "decision": "confirmed",
  "confirmationToken": "one-time-secret",
  "expectedActionHash": "base64url-sha256"
}
```

`decision` 为 `confirmed` 或 `rejected`。令牌只在创建确认请求的响应中返回，数据库只存其哈希。服务端确认当前成员可作出该确认，再校验动作哈希、参数、资源版本、成员状态和有效期。用户拒绝或 Workflow 审批未通过时，Run 以 `rejected` 结束并返回业务结果，不使用 `failed` 表示拒绝。

`pendingConfirmation.toolCode` 标识原注册工具。确认接口按原工具派发，重新校验当前权限和工具绑定；提交 `expectedActionHash` 时还会检查客户端显示的动作是否与持久化动作一致。请假和补卡确认都只授权提交申请，业务审批仍由 Workflow 负责。

独立 Workflow 审批通过 Workflow API 完成。审批结果以内部事件返回 Runtime，不允许此确认接口代替审批人执行 Workflow 决策。

#### Run SSE 事件流

`GET /v1/tenants/{tenantId}/ai/runs/{runId}/events` 返回 `text/event-stream`。使用 `Last-Event-ID` 从持久化 Run 事件序号继续读取。重新连接可重放已存储事件，重复事件由客户端按 ID 去重。

```text
id: 17
event: run.status
data: {"runId":"run_01...","status":"running","occurredAt":"2026-11-26T08:30:00Z"}

id: 18
event: message.delta
data: {"messageId":"msg_01...","delta":"你的年假余额为 8 天。"}

id: 19
event: confirmation.required
data: {"requestId":"apr_01...","confirmationToken":"one-time-secret","actionHash":"base64url-sha256","expiresAt":"2026-11-26T09:00:00Z"}
```

`confirmationToken` 仅通过经过成员鉴权的 SSE 连接返回给会话拥有者。它在 `ai_run_events` 中以加密载荷保存至过期，不写入 NATS 事件或应用日志。支持的事件类型为 `run.status`、`message.delta`、`tool.status`、`confirmation.required`、`citation.added`、`run.completed`、`run.rejected` 和 `run.error`。`run.error` 仅用于技术失败，用户停止和超时以 `run.status` 的终态分别表示为 `cancelled` 和 `timed_out`。心跳使用 SSE 注释帧，不产生业务事件 ID。敏感工具入参和原始 HR 查询结果不会通过事件推送。

### 3.4 知识文档上传和引用

大文件使用对象存储直传流程。`POST /knowledge/documents:upload` 接收 `knowledgeBaseId`、标题、可见范围、分类、生效日期和文件元数据，创建文档草稿及上传会话。响应同时返回 `documentId`、`fileObjectId`、短时上传 URL、过期时间和必需请求头。客户端直传对象存储后调用 `POST /knowledge/documents/{documentId}:finalize`，提交内容 SHA-256、MIME 类型和大小。服务端校验文件元数据与对象内容一致后，将文档置为 `queued` 并启动隔离解析和索引任务，返回 `202 Accepted`。失败的 finalize 可用同一幂等键安全重试。

文档 ACL 通过 `PUT /knowledge/documents/{documentId}/acl` 完整替换，主体为成员、角色或部门及只读权限。更新 ACL 时增加权限版本并立即使旧引用失效。`GET /knowledge/documents/{documentId}` 返回文档版本、处理状态、生效期和当前用户可用动作。

内嵌开发配置没有对象存储，上传地址指回 API 自身的 `PUT /files/{fileObjectId}/content`：上传会话在 `requiredHeaders` 中返回短时 `X-Upload-Token`，服务端校验令牌、大小与内容哈希后才落盘，`finalize` 再次校验哈希、MIME 与大小一致。P0 在 `finalize` 请求内同步完成文本切分、加密与索引（返回 `202` 与 `processingStatus=indexed`），解析失败返回明确错误码；接入隔离解析 Worker 后改为异步索引。

`POST /knowledge/search` 接收 `query`、可选 `knowledgeBaseIds` 和 `topK`。租户、成员 ACL、文档状态、生效期和分类过滤由服务端强制追加。返回内容含 `citationId`、文档标题、版本、页码及有限的引用片段。打开引用需调用 `GET /knowledge/citations/{citationId}`，服务端再次授权。

#### Offer 审批与发放

- `GET /applications/{applicationId}/offers` 需要 `recruitment.candidate.read`，返回 `{ "items": [...] }`，最多 50 条并按创建时间、ID 倒序排列。申请存在但没有 Offer 时返回空数组；申请不存在或不属于当前租户时返回 `404`。列表包含当前 Offer 状态、可用动作和已关联的流程标识，不包含薪资或附件引用。
- `POST /offers/{offerId}/actions/submit` 不需要请求体，需要 `recruitment.candidate.write`。首次提交返回 `200`，响应包括 `status: pending_approval`、`workflowInstanceId`；重复提交返回同一 Offer 的当前状态和流程引用，不生成新的审批实例。Offer 必须关联仍处于 Offer 阶段的活动申请。
- 根据租户的 `offer` 模板分派审批。默认审批人必须是非提交者的有效租户成员，且具备 `recruitment.requisition.write` 和 `workflow.task.act`。没有合格成员时流程进入 `blocked`；修复配置后用现有流程恢复操作重试同一实例。受派成员通过 Workflow 待办执行批准或驳回，驳回必须填写理由。
- Recruitment 核验并消费已提交的 Workflow 结果，将 Offer 从 `pending_approval` 变为 `approved`、`rejected` 或 `cancelled`。审批通过后、结果同步前仍不能发放。`POST /offers/{offerId}/actions/issue` 只允许首次发放 `approved` Offer；不符合状态返回 `409`。`allowedActions` 分别为草稿 `submit`、审批通过 `issue`、已发放 `respond`，其余状态无动作。
- `POST /offers/{offerId}/actions/respond` 仅登记已发放 Offer 的答复；重复登记同一答复返回当前状态。接受时申请和接受事件同时提交，并异步创建入职草稿。申请不能通过通用阶段推进直接进入 `hired`。升级前已发放的 Offer 仍可登记答复。

### 3.5 REST 版本和兼容性

- `/v1` 表示外部 HTTP 主版本。新增可选字段和新资源不升主版本。
- 删除字段、改变字段含义、缩窄枚举或改变既有状态机属于不兼容变更，发布 `/v2` 或提供明确的迁移窗口。
- 弃用接口通过 `Deprecation` 和 `Sunset` 响应头公布日期。
- 客户端忽略未知响应字段和未知枚举值。服务端拒绝影响安全或写入含义的未知请求字段。
- 业务错误代码稳定，文案可本地化，不作为客户端分支依据。

## 4. gRPC 内部接口

### 4.1 通信约束

- gRPC 仅供服务间调用，通过 mTLS 和服务身份认证，不直接暴露给浏览器。
- 每个 RPC 设置明确 Deadline。调用下游时传播剩余 Deadline。gRPC 默认不会自动为调用设置有限 Deadline。[gRPC Deadlines](https://grpc.io/docs/guides/deadlines/)
- 只对明确的暂态错误配置有限重试。所有写 RPC 必须可用 `idempotency_key` 去重。gRPC 重试策略会重放调用历史，因此不能仅依赖客户端假设请求未到达服务端。[gRPC Retry](https://grpc.io/docs/guides/retry/)
- Protobuf 标量字段需要区分“未提供”和零值时使用 `optional`。枚举零值使用 `*_UNSPECIFIED`。已有字段号永久保留，不复用被删除的字段号。[Protocol Buffers Field Presence](https://protobuf.dev/programming-guides/field_presence/)
- 请求字段不传租户权限作为普通业务输入。内部拦截器验证短时委托令牌，再创建不可变 `VerifiedCallContext`，包含 tenant、actor、数据范围摘要、请求 ID 和 delegation policy。

### 4.2 通用状态码映射

| gRPC 状态 | 语义 | 是否可重试 |
|---|---|---|
| `INVALID_ARGUMENT` | 请求格式或参数非法 | 否 |
| `UNAUTHENTICATED` | 服务身份或委托凭据无效 | 刷新凭据后按调用方逻辑 |
| `PERMISSION_DENIED` | 当前身份无权限 | 否 |
| `NOT_FOUND` | 资源不存在或不可见 | 否 |
| `ALREADY_EXISTS` | 唯一业务对象已存在 | 否 |
| `FAILED_PRECONDITION` | 业务状态不允许当前动作 | 修复业务状态后重试 |
| `ABORTED` | 并发版本冲突 | 重新读取后重试整个操作 |
| `RESOURCE_EXHAUSTED` | 配额或限流 | 遵守 `RetryInfo` |
| `DEADLINE_EXCEEDED` | 超过调用 Deadline | 先用幂等键查询结果，不盲目重放写操作 |
| `UNAVAILABLE` | 下游暂时不可用 | 仅对安全、幂等请求有限退避 |

错误使用 `google.rpc.Status` 与 `ErrorInfo`、`RetryInfo`、`PreconditionFailure` 等结构化详情。调用方不得依赖自然语言错误文本。通用状态使用 gRPC 标准错误模型。[gRPC Error Handling](https://grpc.io/docs/guides/error/)

### 4.3 核心 Proto 草案

以下 Proto 展示 AI Runtime 到领域服务的稳定调用面。服务可以在 MVP 以 go-zero RPC 暴露 gRPC 兼容接口。IDL 源文件建议置于 `api/proto/hr/v1/`，生成代码不手工编辑。

```proto
syntax = "proto3";

package aihr.v1;

option go_package = "example.com/aihr/hrms/api/gen/go/aihr/v1;aihrv1";

import "google/protobuf/timestamp.proto";

service EmployeeService {
  rpc GetSelfProfile(GetSelfProfileRequest) returns (EmployeeProfile);
  rpc GetEmployee(GetEmployeeRequest) returns (EmployeeProfile);
  rpc ListEmployees(ListEmployeesRequest) returns (ListEmployeesResponse);
}

service AttendanceService {
  rpc GetLeaveBalance(GetLeaveBalanceRequest) returns (LeaveBalance);
  rpc PreviewLeaveApplication(PreviewLeaveApplicationRequest)
      returns (LeaveApplicationPreview);
  rpc SubmitLeaveApplication(SubmitLeaveApplicationRequest)
      returns (LeaveApplication);
}

service WorkflowService {
  rpc GetInstance(GetWorkflowInstanceRequest) returns (WorkflowInstance);
  rpc ListTasks(ListWorkflowTasksRequest) returns (ListWorkflowTasksResponse);
  rpc ActOnTask(ActOnWorkflowTaskRequest) returns (WorkflowTask);
}

service KnowledgeService {
  rpc SearchKnowledge(SearchKnowledgeRequest) returns (SearchKnowledgeResponse);
  rpc GetCitation(GetCitationRequest) returns (Citation);
}

message GetSelfProfileRequest {}

message GetEmployeeRequest {
  string employee_id = 1;
  repeated string requested_fields = 2;
  optional string employment_id = 3;
}

message ListEmployeesRequest {
  string page_token = 1;
  uint32 page_size = 2;
  optional string department_id = 3;
  optional string status = 4;
  // Directory rows are employment-scoped. The response still includes employee_id.
  optional string employment_id = 5;
}

message ListEmployeesResponse {
  repeated EmployeeDirectoryItem items = 1;
  string next_page_token = 2;
}

message EmployeeDirectoryItem {
  string employee_id = 1;
  string employment_id = 2;
  string employee_number = 3;
  string display_name = 4;
  optional string legal_entity_id = 5;
  optional string department_id = 6;
  optional string department_name = 7;
  optional string position_id = 8;
  string employment_status = 9;
}

message EmployeeProfile {
  string employee_id = 1;
  // Present only when employment_id identifies the employment context.
  optional string employee_number = 2;
  string display_name = 3;
  optional string department_id = 4;
  optional string department_name = 5;
  optional string position_id = 6;
  // Calendar date in YYYY-MM-DD form, mapped from employments.hired_on.
  optional string hired_on = 7;
  uint64 version = 8;
  optional string gender_code = 9;
  repeated EmploymentSummary employments = 10;
}

message EmploymentSummary {
  string employment_id = 1;
  string employment_number = 2;
  string legal_entity_id = 3;
  string status = 4;
  string hired_on = 5;
}

message GetLeaveBalanceRequest {
  optional string leave_type_code = 1;
  optional string employment_id = 2;
}

message LeaveBalance {
  string leave_type_code = 1;
  string available_days = 2;
  string unit = 3;
  google.protobuf.Timestamp as_of = 4;
  string policy_version = 5;
  string balance_version = 6;
}

message PreviewLeaveApplicationRequest {
  string leave_type_code = 1;
  google.protobuf.Timestamp start_at = 2;
  google.protobuf.Timestamp end_at = 3;
  string reason = 4;
  optional string employment_id = 5;
}

message LeaveApplicationPreview {
  string requested_days = 1;
  string available_days = 2;
  string policy_version = 3;
  string balance_version = 4;
  repeated string warnings = 5;
}

message SubmitLeaveApplicationRequest {
  string leave_type_code = 1;
  google.protobuf.Timestamp start_at = 2;
  google.protobuf.Timestamp end_at = 3;
  string reason = 4;
  string expected_policy_version = 5;
  string idempotency_key = 6;
  string expected_balance_version = 7;
}

message LeaveApplication {
  string application_id = 1;
  string application_number = 2;
  string status = 3;
  optional string workflow_instance_id = 4;
  uint64 version = 5;
}

message GetWorkflowInstanceRequest { string instance_id = 1; }
message ListWorkflowTasksRequest {
  string page_token = 1;
  uint32 page_size = 2;
  optional string status = 3;
}
message ListWorkflowTasksResponse {
  repeated WorkflowTask items = 1;
  string next_page_token = 2;
}
message ActOnWorkflowTaskRequest {
  string task_id = 1;
  string action_code = 2;
  optional string comment = 3;
  string idempotency_key = 4;
  uint64 expected_instance_version = 5;
  uint64 expected_task_version = 6;
}
message WorkflowInstance {
  string instance_id = 1;
  string status = 2;
  optional string current_node_code = 3;
  uint64 version = 4;
}
message WorkflowTask {
  string task_id = 1;
  string instance_id = 2;
  string status = 3;
  google.protobuf.Timestamp due_at = 4;
  uint64 version = 5;
}

message SearchKnowledgeRequest {
  string query = 1;
  repeated string knowledge_base_ids = 2;
  uint32 top_k = 3;
}
message SearchKnowledgeResponse { repeated Citation citations = 1; }
message GetCitationRequest { string citation_id = 1; }
message Citation {
  string citation_id = 1;
  string document_id = 2;
  uint32 document_version = 3;
  string title = 4;
  optional string section = 5;
  optional uint32 page = 6;
  string excerpt = 7;
  bytes content_hash = 8;
}
```

Tool Handler 以小而稳定的领域 RPC 为 Adapter。AI Runtime 负责任务编排、Schema 校验、风险决策和恢复。领域 RPC 不接收模型生成的租户 ID、用户 ID 或可绕过数据范围的任意查询表达式。

## 5. 事件 Schema

### 5.1 信封与主题

NATS JetStream 传输 UTF-8 CloudEvents JSON。CloudEvents 标准属性负责识别事件，业务 payload 放在 `data`。`source + id` 唯一标识一次事件，重复投递复用同一 ID。[CloudEvents 1.0 Specification](https://github.com/cloudevents/spec/blob/v1.0.2/cloudevents/spec.md)

| 属性 | 必需 | 约定 |
|---|---:|---|
| `specversion` | 是 | 固定 `1.0` |
| `id` | 是 | Outbox 生成的 UUID，重投递不改变 |
| `source` | 是 | 生产领域，例如 `urn:aihr:attendance` |
| `type` | 是 | 稳定事件名并带主版本，例如 `com.aihr.attendance.leave_application.submitted.v1` |
| `subject` | 建议 | 租户内聚合资源引用，例如 `leave-applications/{id}` |
| `time` | 是 | 业务事务提交时间，UTC RFC 3339 |
| `datacontenttype` | 是 | `application/json` |
| `tenantid` | 是，扩展属性 | 不透明租户标识，不包含企业名称或个人信息 |
| `correlationid` | 建议 | 同一业务流程关联 ID |
| `causationid` | 建议 | 触发本事件的前置事件 ID |
| `aggregateversion` | 是，扩展属性 | 聚合单调递增版本，用于乱序检测 |
| `eventversion` | 是，扩展属性 | 当前 payload Schema 整数版本，初始为 `1` |

NATS subject 使用低基数名称，例如 `hr.v1.attendance.leave_application.submitted`、`hr.v1.workflow.task.completed`、`hr.v1.ai.run.awaiting_confirmation`。租户 ID 不拼入 Subject，消费者按 CloudEvent 的 `tenantid` 执行授权与隔离。

```json
{
  "specversion": "1.0",
  "id": "01935f4d-7b32-7c48-a2fb-1d6d44813a7e",
  "source": "urn:aihr:attendance",
  "type": "com.aihr.attendance.leave_application.submitted.v1",
  "subject": "leave-applications/la_01JDC8A6QJ6M9N8K5F4A3C2B1D",
  "time": "2026-11-26T08:30:00Z",
  "datacontenttype": "application/json",
  "tenantid": "t_01",
  "correlationid": "01935f4d-7000-7000-8000-000000000001",
  "causationid": "01935f4d-7111-7111-8111-000000000001",
  "aggregateversion": 3,
  "eventversion": 1,
  "data": {
    "leaveApplicationId": "la_01JDC8A6QJ6M9N8K5F4A3C2B1D",
    "employeeId": "emp_01JDC8A6QJ6M9N8K5F4A3C2B1D",
    "status": "pending_approval",
    "workflowInstanceId": "wf_01JDC8A6QJ6M9N8K5F4A3C2B1D",
    "submittedAt": "2026-11-26T08:30:00Z"
  }
}
```

### 5.2 MVP 事件目录

| CloudEvent `type` | Source | Schema `$defs` | 生产者 | 主要消费者 | Payload 要点 |
|---|---|---|---|---|---|
| `com.aihr.attendance.leave_application.submitted.v1` | Attendance | `leaveApplicationSubmittedV1` | Attendance | Workflow、Notification、AI Runtime | 申请 ID、员工 ID、`submitted` 状态；流程实例尚未创建 |
| `com.aihr.attendance.leave_application.withdrawn.v1` | Attendance | `leaveApplicationWithdrawnV1` | Attendance | Workflow、Notification | 申请 ID、撤回人引用、状态 |
| `com.aihr.workflow.instance.started.v1` | Workflow | `workflowInstanceStartedV1` | Workflow | 业务域、Notification、AI Runtime | 实例 ID、单据类型与引用、状态、所选模板版本 |
| `com.aihr.workflow.instance.completed.v1` | Workflow | `workflowInstanceCompletedV1` | Workflow | 业务域、Notification、AI Runtime | 实例 ID、单据引用、完成状态与时间 |
| `com.aihr.workflow.instance.rejected.v1` | Workflow | `workflowInstanceRejectedV1` | Workflow | 业务域、Notification、AI Runtime | 实例 ID、单据引用、拒绝状态与时间 |
| `com.aihr.workflow.task.assigned.v1` | Workflow | `workflowTaskAssignedV1` | Workflow | Notification、AI Runtime | Task ID、Instance ID、受理成员引用、截止时间 |
| `com.aihr.workflow.task.completed.v1` | Workflow | `workflowTaskCompletedV1` | Workflow | Notification、AI Runtime 与任务界面投影 | Task ID、Instance ID、动作代码及当前 Instance 状态；业务域只消费 Instance 终态事件 |
| `com.aihr.employee.employment.started.v1` | Employee | `employmentStartedV1` | Employee | Payroll、Attendance、Notification | Employee ID、Employment ID、生效日 |
| `com.aihr.employee.employment.ended.v1` | Employee | `employmentEndedV1` | Employee | Payroll、Attendance、IAM | Employee ID、Employment ID、离职生效日 |
| `com.aihr.recruitment.offer.accepted.v1` | Recruitment | `offerAcceptedV1` | Recruitment | Recruitment | 已接受的 Offer ID、登记成员引用；消费方请求 Employee 创建入职草稿 |
| `com.aihr.ai.run.awaiting_confirmation.v1` | AI Runtime | `aiRunAwaitingConfirmationV1` | AI Runtime | Notification、AI UI gateway | Run ID、请求 ID、过期时间 |
| `com.aihr.ai.run.completed.v1` | AI Runtime | `aiRunCompletedV1` | AI Runtime | AI UI gateway、Usage | Run ID、结果消息 ID、最终状态 |
| `com.aihr.ai.run.rejected.v1` | AI Runtime | `aiRunRejectedV1` | AI Runtime | AI UI gateway、Usage | Run ID、拒绝类型、结果消息 ID |
| `com.aihr.ai.run.failed.v1` | AI Runtime | `aiRunFailedV1` | AI Runtime | AI UI gateway、Operations | Run ID、安全错误代码 |
| `com.aihr.knowledge.document.indexed.v1` | Knowledge | `knowledgeDocumentIndexedV1` | Knowledge | AI Runtime、Search | Document ID、版本、索引状态 |
| `com.aihr.knowledge.document.access_revoked.v1` | Knowledge | `knowledgeDocumentAccessRevokedV1` | Knowledge | AI Runtime、Search、Vector cleanup | Document ID、版本、权限版本 |

事件只表示已提交的业务事实。命令和请求使用同步 gRPC 或 REST，不使用事件名伪装 RPC。对薪酬、绩效、候选人和员工关系事件，仅发布完成功能所需的引用、状态与日期，不发布明文个人资料、工资金额、评价内容或文档正文。消费者需要详情时必须通过有身份校验的领域 RPC 查询。

### 5.3 JSON Schema

所有日期时间使用 RFC 3339 格式。以下集中定义 MVP 事件 `data` 载荷。生产 Schema 文件建议拆分至 `docs/ai-native-hr/contracts/events/`，并与事件类型主版本绑定。

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://schemas.aihr.example/events/mvp.v1.schema.json",
  "$defs": {
    "cloudEventV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["specversion", "id", "source", "type", "time", "datacontenttype", "tenantid", "aggregateversion", "eventversion", "data"],
      "properties": {
        "specversion": {"const": "1.0"},
        "id": {"type": "string", "minLength": 1},
        "source": {"type": "string", "minLength": 1},
        "type": {"type": "string", "minLength": 1},
        "subject": {"type": "string"},
        "time": {"type": "string", "format": "date-time"},
        "datacontenttype": {"const": "application/json"},
        "tenantid": {"type": "string", "minLength": 1},
        "correlationid": {"type": "string"},
        "causationid": {"type": "string"},
        "aggregateversion": {"type": "integer", "minimum": 1},
        "eventversion": {"const": 1},
        "data": {"type": "object"}
      }
    },
    "leaveApplicationSubmittedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["leaveApplicationId", "employeeId", "status", "submittedAt"],
      "properties": {
        "leaveApplicationId": {"type": "string", "minLength": 1},
        "employeeId": {"type": "string", "minLength": 1},
        "status": {"const": "submitted"},
        "submittedAt": {"type": "string", "format": "date-time"}
      }
    },
    "workflowInstanceStartedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["workflowInstanceId", "subjectType", "subjectId", "workflowVersionId", "status", "startedAt"],
      "properties": {
        "workflowInstanceId": {"type": "string", "minLength": 1},
        "subjectType": {"type": "string", "minLength": 1},
        "subjectId": {"type": "string", "minLength": 1},
        "workflowVersionId": {"type": "string", "minLength": 1},
        "status": {"const": "running"},
        "startedAt": {"type": "string", "format": "date-time"}
      }
    },
    "workflowTaskAssignedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["taskId", "workflowInstanceId", "assigneeMembershipId", "assignedAt"],
      "properties": {
        "taskId": {"type": "string", "minLength": 1},
        "workflowInstanceId": {"type": "string", "minLength": 1},
        "assigneeMembershipId": {"type": "string", "minLength": 1},
        "dueAt": {"type": "string", "format": "date-time"},
        "assignedAt": {"type": "string", "format": "date-time"}
      }
    },
    "workflowTaskCompletedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["taskId", "workflowInstanceId", "actionCode", "taskStatus", "instanceStatus", "completedAt"],
      "properties": {
        "taskId": {"type": "string", "minLength": 1},
        "workflowInstanceId": {"type": "string", "minLength": 1},
        "actionCode": {"enum": ["approve", "reject"]},
        "taskStatus": {"enum": ["approved", "rejected"]},
        "instanceStatus": {"enum": ["running", "completed", "rejected", "cancelled"]},
        "completedAt": {"type": "string", "format": "date-time"}
      }
    },
    "workflowInstanceCompletedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["workflowInstanceId", "subjectType", "subjectId", "status", "completedAt"],
      "properties": {
        "workflowInstanceId": {"type": "string", "minLength": 1},
        "subjectType": {"type": "string", "minLength": 1},
        "subjectId": {"type": "string", "minLength": 1},
        "status": {"const": "completed"},
        "completedAt": {"type": "string", "format": "date-time"}
      }
    },
    "workflowInstanceRejectedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["workflowInstanceId", "subjectType", "subjectId", "status", "rejectedAt"],
      "properties": {
        "workflowInstanceId": {"type": "string", "minLength": 1},
        "subjectType": {"type": "string", "minLength": 1},
        "subjectId": {"type": "string", "minLength": 1},
        "status": {"const": "rejected"},
        "rejectedAt": {"type": "string", "format": "date-time"}
      }
    },
    "leaveApplicationWithdrawnV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["leaveApplicationId", "withdrawnByMembershipId", "status", "withdrawnAt"],
      "properties": {
        "leaveApplicationId": {"type": "string"},
        "withdrawnByMembershipId": {"type": "string"},
        "status": {"const": "withdrawn"},
        "withdrawnAt": {"type": "string", "format": "date-time"}
      }
    },
    "employmentStartedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["employeeId", "employmentId", "effectiveAt"],
      "properties": {
        "employeeId": {"type": "string"},
        "employmentId": {"type": "string"},
        "effectiveAt": {"type": "string", "format": "date"}
      }
    },
    "employmentEndedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["employeeId", "employmentId", "effectiveAt"],
      "properties": {
        "employeeId": {"type": "string"},
        "employmentId": {"type": "string"},
        "effectiveAt": {"type": "string", "format": "date"}
      }
    },
    "aiRunAwaitingConfirmationV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["runId", "requestId", "expiresAt"],
      "properties": {
        "runId": {"type": "string"},
        "requestId": {"type": "string"},
        "expiresAt": {"type": "string", "format": "date-time"}
      }
    },
    "aiRunCompletedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["runId", "resultMessageId", "status", "completedAt"],
      "properties": {
        "runId": {"type": "string"},
        "resultMessageId": {"type": "string"},
        "status": {"const": "succeeded"},
        "completedAt": {"type": "string", "format": "date-time"}
      }
    },
    "aiRunRejectedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["runId", "decisionType", "rejectedAt"],
      "properties": {
        "runId": {"type": "string"},
        "decisionType": {"enum": ["user_confirmation", "workflow_approval"]},
        "resultMessageId": {"type": "string"},
        "rejectedAt": {"type": "string", "format": "date-time"}
      }
    },
    "aiRunFailedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["runId", "errorCode", "failedAt"],
      "properties": {
        "runId": {"type": "string"},
        "errorCode": {"type": "string"},
        "failedAt": {"type": "string", "format": "date-time"}
      }
    },
    "knowledgeDocumentIndexedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["documentId", "documentVersion", "indexStatus", "indexedAt"],
      "properties": {
        "documentId": {"type": "string"},
        "documentVersion": {"type": "integer", "minimum": 1},
        "indexStatus": {"const": "ready"},
        "indexedAt": {"type": "string", "format": "date-time"}
      }
    },
    "knowledgeDocumentAccessRevokedV1": {
      "type": "object",
      "additionalProperties": true,
      "required": ["documentId", "documentVersion", "permissionVersion", "revokedAt"],
      "properties": {
        "documentId": {"type": "string"},
        "documentVersion": {"type": "integer", "minimum": 1},
        "permissionVersion": {"type": "string"},
        "revokedAt": {"type": "string", "format": "date-time"}
      }
    }
  }
}
```

CloudEvents 信封用 `#/$defs/cloudEventV1` 校验。消费者按 `type` 选择对应 `$defs` 对象校验 `data`，并忽略不认识的新增字段。事件 Schema 发布后不可对已发布版本作不兼容修改。

### 5.4 Outbox、投递与消费

1. 领域服务在业务事务中同时写业务数据和 Outbox 记录。业务提交成功后，Relay 才向 JetStream 发布。
