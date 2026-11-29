# AI Native HR SaaS 数据库设计

**文档编号：** DB-001  
**版本：** V1.5
**依据：** PRD V1.0、系统总体架构设计 V1.0  
**目标数据库：** MySQL 8.0.16+、InnoDB、utf8mb4  
**租户模式：** 共享数据库、共享 Schema、租户业务表包含 tenant_id

---

## 1. 设计范围与基线

数据库覆盖 SaaS/IAM、组织人事、招聘、考勤假勤、薪酬、绩效、培训、工作流、AI Agent、企业知识库、审计和异步事件。建表基线见 [DATABASE_SCHEMA.sql](DATABASE_SCHEMA.sql)，当前结构需按顺序应用 `migrations/0002_audit_context.sql` 至 `migrations/0008_lifecycle_workflow_start_error.sql`。

采用以下业务基线：

- 一个 SaaS 租户可以包含多个法人主体、部门和岗位。
- 一个登录用户可以加入多个租户，登录身份与企业成员关系分开保存。
- 员工表示自然人档案，用工关系表示员工与法人主体之间的劳动或合作关系，任职关系表示该用工关系在组织中的一段有效安排。
- 一个员工可以拥有多个历史或并行用工关系。任职关系按生效日期保存，不能通过覆盖当前部门和岗位来抹除历史。
- 候选人与员工分开建模。候选人入职后通过转换关系关联到员工档案，候选人资料不会自动与员工档案合并。
- 业务服务是人事、考勤和薪资事实的权威来源。AI 会话、记忆和检索索引不能替代业务数据。
- 流程定义采用版本化。已启动的流程实例固定绑定启动时使用的流程版本。
- 薪资核算结果保存输入快照、规则版本和计算器版本，后续规则修改不能改写已确认的历史结果。
- 考勤原始打卡只追加保存。计算结果和人工修正分别记录。
- 高影响人事决策由有权限的人员作出。数据库保存审批和操作证据，不把模型建议写成最终决策事实。

PRD 中多法人主体、并行任职等项目仍列为待业务确认。本设计为支持这些场景预留数据关系，具体首发产品规则仍需业务评审。

---

## 2. 概念关系

```mermaid
erDiagram
    TENANT ||--o{ TENANT_MEMBERSHIP : includes
    USER ||--o{ TENANT_MEMBERSHIP : joins
    TENANT ||--o{ LEGAL_ENTITY : owns
    TENANT ||--o{ DEPARTMENT : organizes
    TENANT ||--o{ POSITION : defines
    TENANT ||--o{ EMPLOYEE : records
    EMPLOYEE ||--o{ EMPLOYMENT : has
    LEGAL_ENTITY ||--o{ EMPLOYMENT : employs
    EMPLOYMENT ||--o{ JOB_ASSIGNMENT : assigned
    DEPARTMENT ||--o{ JOB_ASSIGNMENT : contains
    POSITION ||--o{ JOB_ASSIGNMENT : fills
    JOB_REQUISITION ||--o{ JOB_OPENING : publishes
    CANDIDATE ||--o{ APPLICATION : submits
    JOB_OPENING ||--o{ APPLICATION : receives
    APPLICATION ||--o{ INTERVIEW : schedules
    APPLICATION ||--o{ OFFER : may_receive
    EMPLOYMENT ||--o{ SHIFT_SCHEDULE : scheduled
    EMPLOYMENT ||--o{ LEAVE_ACCOUNT : accrues
    LEAVE_ACCOUNT ||--o{ LEAVE_LEDGER_ENTRY : changes
    LEAVE_APPLICATION ||--o{ LEAVE_APPLICATION_SEGMENT : contains
    PAYROLL_PERIOD ||--o{ PAYROLL_RUN : groups
    PAYROLL_RUN ||--o{ PAYROLL_RUN_EMPLOYEE : calculates
    PAYROLL_RUN_EMPLOYEE ||--o{ PAYROLL_RESULT_ITEM : itemizes
    PERFORMANCE_CYCLE ||--o{ PERFORMANCE_REVIEW : contains
    PERFORMANCE_REVIEW ||--o{ PERFORMANCE_GOAL : tracks
    WORKFLOW_DEFINITION ||--o{ WORKFLOW_VERSION : versions
    WORKFLOW_VERSION ||--o{ WORKFLOW_INSTANCE : starts
    WORKFLOW_INSTANCE ||--o{ WORKFLOW_TASK : creates
    AI_CONVERSATION ||--o{ AI_MESSAGE : contains
    AI_CONVERSATION ||--o{ AI_AGENT_RUN : invokes
    AI_AGENT_RUN ||--o{ AI_AGENT_RUN_STEP : records
    KNOWLEDGE_BASE ||--o{ KNOWLEDGE_DOCUMENT : contains
    KNOWLEDGE_DOCUMENT ||--o{ KNOWLEDGE_CHUNK : splits
```

跨领域关系以租户内业务 ID 关联，避免在数据库层建立跨服务外键。每个服务负责校验其拥有的数据。各表仍使用 tenant_id 组合主键，并在同一领域内使用组合外键防止误连其他租户的数据。

---

## 3. 关系模型与表清单

### 3.1 SaaS 与身份权限

| 表 | 用途 |
|---|---|
| saas_plans | 平台套餐定义 |
| tenants | SaaS 客户空间 |
| tenant_settings | 租户区域、时区、语言和配置 |
| tenant_subscriptions | 租户订阅周期、状态和套餐 |
| tenant_usage_monthly | 按月汇总的员工、AI、文档与存储用量 |
| users | 全局登录用户 |
| auth_identities | 密码、手机号或外部身份提供方登录凭据 |
| tenant_memberships | 用户加入租户的成员关系 |
| tenant_invitations | 邀请和接受状态 |
| roles | 租户自定义角色 |
| platform_roles / platform_user_roles | SaaS 平台运营角色及全局用户授予 |
| permissions | 平台维护的权限目录 |
| role_permissions / platform_role_permissions | 租户角色与平台角色的权限关系 |
| membership_roles | 租户成员角色关系 |
| data_scope_rules | 角色的数据范围策略 |

用户身份全局唯一，授权必须通过租户成员关系和角色授予。employee_id 是可空的业务关联，登录用户可以是外部 HR 顾问，也可以暂时没有员工档案。

邀请可预绑定 `employee_id`，新增字段和 `tenant_memberships` 的每租户单员工唯一约束由 `migrations/0004_invitation_employee_link.sql` 提供。IAM 在创建邀请和接受邀请时通过 Employee RPC 验证用工档案与已验证收件邮箱；租户成员只有在接受后才获得该 employee_id 关联。邮箱身份和手机号登录身份都属于全局 User。外部 HR 顾问邀请不绑定 employee_id。租户成员与员工属于不同领域，因此不对该跨域引用添加数据库外键。

### 3.2 组织与员工生命周期

| 表 | 用途 |
|---|---|
| legal_entities | 租户下的法人或用工主体 |
| departments | 支持父子关系的组织部门 |
| job_levels | 职级目录 |
| positions | 岗位定义 |
| employees | 稳定的自然人档案 |
| employee_private_profiles | 加密存放的敏感个人信息 |
| employments | 员工与法人主体之间的用工关系 |
| job_assignments | 有效期管理的部门、岗位、职级和汇报关系 |
| employment_events | 入职、转正、调动、离职等业务事件 |
| employment_documents | 与用工关系关联的合同和文件元数据 |
| certificate_requests | 在职/收入等证明申请、开具编号、有效期与驳回原因（迁移 0009） |
| onboarding_cases / onboarding_tasks | 入职流程实例和可分配的入职事项 |
| probation_reviews | 试用期评价、决策和审批引用 |
| offboarding_cases | 离职申请、交接清单、并发版本和完成状态 |

`employees` 保存稳定的人员身份。工号保存在 `employments.employment_no`，因为员工可在不同法人主体下拥有多段用工关系。员工目录按用工关系展示员工编号、法人主体、部门和岗位，同时返回 `employee_id` 与 `employment_id`；聚合人员详情不虚构默认工号或组织归属。存在多个有效关系时，HR 资料展示关系选择器，本人业务要求明确选择，不能从姓名、最近登录记录或模型推测。当前部门、岗位、职级和汇报关系先按所选 `employment_id`，再从请求时点有效的 `job_assignments` 读取，不复制成员工静态字段。

`job_assignments.assignment_type` 和 `is_primary` 表示同一主次关系。当前 V1.5 约束要求类型只能为 `primary`、`secondary` 或 `acting`，且 `is_primary` 必须与类型相符；历史数据库通过 0005 迁移补上该约束。每段用工关系在任何有效日期至多有一个 `primary` 任职，MySQL 不以普通唯一索引保证半开日期区间不重叠。Employee 服务更新任职前锁定对应 employment 行，并在事务内查询与拟变更区间重叠的现存主任职，发现冲突时拒绝写入；辅助兼任任职可使用 `secondary` 或 `acting` 类型。

PRD 中的性别字段保存在 `employee_private_profiles.gender_code_ciphertext`。它按受限个人档案字段处理，API 只有在字段授权通过后才返回。合同文件存放于对象存储，数据库保存文件对象 ID、合同类型、签订和生效日期、到期日期及状态。合同续签形成新记录，不覆盖旧合同。

### 3.3 招聘

| 表 | 用途 |
|---|---|
| job_requisitions | 招聘需求、预算和审批引用 |
| job_openings | 对外或内部发布的招聘职位 |
| candidates | 候选人基础记录 |
| candidate_private_profiles | 加密的联系方式及身份资料 |
| candidate_documents | 简历等候选人文件 |
| applications | 候选人对招聘职位的申请及阶段 |
| interviews | 面试日程与状态 |
| interview_feedback | 面试官反馈和证据 |
| offers | Offer 内容、审批和接受状态 |
| resume_parse_results | 结构化解析结果、证据片段和模型版本 |

Offer 审批复用 `offers.status` 和 `offers.workflow_instance_id`：提交关联实例并写入 `pending_approval`，Workflow 结果把它改为 `approved`、`rejected` 或 `cancelled`。已有字段可存储这些值，无需迁移或回填历史行；新租户预置 `offer` 模板，存量租户首次提交时仅在模板不存在时补建。

AI 简历解析结果保留原文证据位置和模型版本。匹配得分不能单独作为淘汰或录用结论。受保护或敏感属性不得用于不合理筛选。

### 3.4 考勤与假勤

| 表 | 用途 |
|---|---|
| attendance_policies | 考勤规则主体 |
| attendance_policy_versions | 生效期内不可变的规则版本 |
| shifts | 班次定义 |
| shift_schedules | 员工逐日排班 |
| attendance_punches | 不可变的原始打卡事件 |
| attendance_adjustments | 补卡或打卡修正申请及审批 |
| attendance_daily_results | 按规则版本计算的日结果 |
| attendance_monthly_summaries | 月度结算汇总 |
| leave_types | 企业假期类型 |
| leave_accounts | 假期账户当前余额和并发控制版本 |
| leave_ledger_entries | 假期额度、预占、使用和撤销流水 |
| leave_applications | 请假申请和流程状态 |
| leave_application_segments | 跨工作日申请拆分后的分钟数 |
| overtime_applications | 加班申请及结果 |
| business_trip_applications | 出差申请、行程和流程状态 |

余额表用于快速读取，流水表是额度、预占、使用和释放变化的审计依据。可用分钟数按 `granted_minutes - used_minutes - reserved_minutes` 计算。请假提交时，Attendance 在本地事务内锁定相关假期账户、重新校验余额并增加 `reserved_minutes`，同时写入 `reserve` 流水及 Workflow 启动 Outbox 事件；只有接到 Workflow 实例启动事件后，申请才进入 `pending_approval`。多个待审批申请不会重复占用同一余额。Workflow 审批结果事件由 Attendance 以 Inbox 去重，并在一个本地事务内更新申请、账本和业务 Outbox。审批通过时，将预占转为已使用并写入 `consume` 流水；申请被拒绝或合法撤回时释放预占并写入 `release` 流水。跨服务审批决定和考勤记账不使用分布式事务。每个本地状态迁移以应用单据 ID 和动作类型生成唯一幂等键。`balance_after_minutes` 表示该笔流水提交后的可用分钟数；`delta_minutes` 表示本次对可用余额的影响，预占为负数，释放和额度授予为正数，预占转实际使用为零。

### 3.5 薪酬

| 表 | 用途 |
|---|---|
| pay_components | 工资项目目录 |
| pay_structures | 薪酬结构 |
| pay_structure_components | 结构与工资项目关系 |
| payroll_rule_sets | 可版本化的确定性薪酬规则 |
| compensation_records | 员工生效期薪酬档案 |
| employee_statutory_profiles | 加密的社保及个税所需个人资料 |
| regional_contribution_rules | 地区政策参数及生效版本 |
| payroll_periods | 薪酬核算周期 |
| payroll_runs | 核算任务、规则与计算器版本 |
| payroll_run_employees | 每位员工的输入快照与核算状态 |
| payroll_result_items | 应发、扣款、雇主成本等明细 |
| payslips | 工资单生成记录与文件引用 |

薪酬计算使用十进制定点数，不使用浮点数。员工薪酬档案和核算金额以加密的精确十进制表示持久化，规则参数中的小数也以十进制字符串表达。规则引擎仅接受受控、可版本化的规则表示，不执行用户提供的 SQL 或任意脚本。工资核算由确定性服务完成，AI 只可做异常提示、差异说明和报告生成。

### 3.6 绩效与培训

绩效由 performance_cycles、performance_templates、performance_template_sections、performance_reviews、performance_goals 和 performance_ratings 管理。评价结果必须保留评价人、评价对象、周期、模板版本和提交状态。

培训由 training_courses、training_sessions 和 training_enrollments 管理。员工参与记录保存报名、出席、完成状态和结果，课程更新不改写已完成记录。

### 3.7 Workflow

| 表 | 用途 |
|---|---|
| workflow_definitions | 租户流程定义 |
| workflow_versions | 不可变流程版本 |
| workflow_instances | 绑定版本的流程实例 |
| workflow_tasks | 人工待办和任务分配 |
| workflow_actions | 审批、退回、转交和系统动作记录 |

业务单据用 subject_type 与 subject_id 引用，避免工作流服务持有各业务域的表外键。尚未能选定已发布版本的阻塞实例允许 `workflow_version_id` 为 `NULL`；恢复沿用原实例 ID 和动作历史，成功启动时设置并固定版本（迁移 `0017`）。

### 3.8 AI、模型与知识库

| 表 | 用途 |
|---|---|
| model_providers | 平台支持的模型供应商目录 |
| tenant_model_configs | 租户启用的模型及密钥引用 |
| ai_agents / ai_agent_versions | Agent 定义、模型配置快照和带配置哈希的不可变执行版本 |
| ai_tools / ai_agent_tools | 带契约版本及 Handler 构建引用的工具目录、风险等级和 Agent 绑定关系 |
| ai_conversations / ai_messages | 会话与消息 |
| ai_agent_runs / ai_agent_run_steps / ai_run_events | 有状态任务、加密上下文来源清单、逐步执行快照和可续传 SSE 事件 |
| ai_tool_invocations | 参数摘要、权限检查、结果摘要和重试状态 |
| ai_approval_requests | 绑定动作哈希的用户确认或 Workflow 审批等待状态 |
| ai_memory_items | 经明确授权、有范围和留存策略的可选记忆 |
| knowledge_bases | 知识库及默认可见范围 |
| knowledge_documents | 文件、版本、解析状态和分类 |
| knowledge_document_acl | 文档到成员、角色或部门主体的授权 |
| knowledge_chunks | 加密文本切片、来源位置和外部向量 ID |
| ai_usage_records / ai_feedback | 模型用量、时长、成本计量和用户反馈 |
| ai_evaluation_runs / ai_evaluation_cases | Agent、模型和工具行为的评测批次及样本结果 |
| ai_guardrail_events | 安全策略拦截和人工复核记录 |

模型密钥只保存 secrets manager 引用，不保存明文密钥。向量库只保存向量和最小化权限元数据，MySQL 以应用层密文保存知识片段正文。检索必须同时过滤 tenant_id 和文档权限范围。需要关键词检索时，使用能执行同等租户与 ACL 过滤的专用索引，并评估其明文处理与保留策略。

已发布的 `ai_agent_versions` 与 `ai_tools` 记录按应用规则不可原地修改。Agent 版本保存非密钥模型配置快照和 `configuration_hash`。工具记录按 `tool_code`、`version_no` 版本化，并保存 Handler 构建引用及 `definition_hash`。每个 Run 固定引用 Agent 版本和配置哈希，并加密保存本次 Context Manifest。Memory 记录包含授权时间与授权策略版本，便于实现用户查看、更新、撤回和到期删除。

### 3.9 通用基础表

| 表 | 用途 |
|---|---|
| file_objects | 对象存储元数据和校验信息 |
| notifications | 站内通知及发送状态 |
| audit_events | 业务和 AI 安全审计事件 |
| outbox_events / event_inbox | 与业务事务原子提交的版本化待发布事件、消费者去重记录 |
| idempotency_records | API 和异步操作幂等记录 |

---

## 4. 主键、租户隔离和约束

### 4.1 租户表

所有租户业务表以 `(tenant_id, id)` 作为组合主键。ID 由应用使用全局唯一的 Snowflake 类生成器分配，数据库不使用 AUTO_INCREMENT。GORM 模型必须将 tenant_id 和 id 均配置为主键字段。

组合主键带来以下约束：

- 同一业务表内的行天然以租户范围组织。
- 同域组合外键使用 `(tenant_id, referenced_id)`，无法误引用另一个租户的记录。
- 租户条件同时进入所有读取、更新和删除语句。
- 外键以外的跨服务关系由服务 API 校验，不允许直接跨域写表。

每个租户的所有查询都必须从认证后的服务端上下文读取 tenant_id。客户端请求、LLM 输出、消息 payload 均不得自行决定有效 tenant_id。

### 4.2 唯一键和索引

唯一业务键均以 tenant_id 开头，例如部门编码、员工用工编号、招聘职位编号、假期流水幂等键和同一月份的工资核算批次。

索引遵循实际过滤和排序路径：

- 先按 tenant_id 过滤，再按状态、日期、员工或业务编号过滤。
- 工作流待办使用 tenant_id、assignee_member_id、status、created_at。
- 考勤查询使用 tenant_id、employment_id、work_date。
- 薪酬批次使用 tenant_id、payroll_period_id、status。
- AI 执行查询使用 tenant_id、conversation_id 或 run_id、created_at。
- 审计和用量表按 tenant_id 与发生时间建立复合索引，后续按月份归档。

对外支持条件更新的部门、岗位、员工、任职、假勤申请和 Workflow 实例/任务维护单调递增的 `version`。HTTP 使用 ETag/`If-Match`，gRPC 请求携带预期版本。领域服务在事务中检查并递增版本，冲突时返回并发冲突，不以 `updated_at` 精度替代版本校验。

不要为所有列预先建索引。上线后按慢查询、执行计划和生产数据分布调整。

### 4.3 外键策略

同领域、同一数据库拥有的强关系使用组合外键。跨服务关系只保存对方的 tenant-scoped ID，并在 RPC 边界验证存在性和租户归属。这样可防止在服务拆分后出现跨服务数据库事务或直接读写。

高吞吐不可变日志表、审计表和 outbox 不建立到业务主表的级联删除外键。业务资料归档或删除不能级联删除审计证据。

### 4.4 状态与历史

状态使用 VARCHAR 编码并由 Go 常量统一定义，避免 MySQL ENUM 变更造成部署耦合。流程定义、考勤规则、薪酬规则、Agent、Tool 和知识文档均有版本或修订记录。

有效期采用 `valid_from` 和可空 `valid_to` 半开区间，应用使用 `valid_from <= t AND (valid_to IS NULL OR t < valid_to)` 读取某时点有效记录。日期使用 DATE，事件时间统一使用 UTC DATETIME(3)。

---

## 5. 敏感数据和保留策略

- 身份证件号、个人手机号、地址、银行账号、社保资料、候选人资料、薪酬数据和绩效评价内容使用应用层 envelope encryption。密钥由 KMS 管理，数据库只存密文、密钥版本及受控检索所需的 HMAC 摘要。
- 不得将敏感明文写入普通应用日志、AI 会话、向量库、事件 payload 或审计 diff。
- 员工普通资料、薪酬档案、工资核算结果和工资单采用不同的权限资源，按最小权限授权。
- AI 上下文只取完成当前任务所需字段。消息、工具参数和结果摘要须应用留存周期与敏感信息策略。招聘解析结果、证据和反馈不得以明文写入通用日志。
- 工资、绩效和审计数据不得因为用户软删除而级联清除。
- 文件对象保存内容哈希、MIME 类型、大小、加密状态和对象存储 key。对象存储路径按租户隔离，下载使用短期授权 URL。
- 到期清理按数据类别、合同义务和适用法律配置。业务负责人和法律顾问需确认具体期限。

---

## 6. 事务、一致性和并发

- 同一业务服务内通过本地 MySQL 事务完成业务变更和 outbox 事件写入。
- 消息消费方以 event_id 或业务幂等键去重。失败重试不得重复创建请假余额流水、工资核算结果或通知。
- 请假提交时用行锁或乐观锁校验并预占余额。审批通过时将预占转为使用，拒绝、撤回或过期时释放预占。每次账户更新、申请状态迁移和对应账本流水在同一事务内提交，并以持久幂等键避免重复记账。
- 工资核算按 payroll_run_employee 隔离员工结果。核算任务可重试，但每个 run、employee 和计算版本组合必须幂等。
- 避免跨领域长事务。通过 workflow 状态、领域事件和补偿动作完成最终一致性。
- 原始打卡、审计事件、审批动作和模型工具调用按追加方式记录，修正通过新记录表达。

---

## 7. Go / GORM 接入约定

- 每个请求在认证中间件中构建不可变 TenantContext，Repository 层只接受 TenantContext，不接受任意客户端 tenant_id。
- 查询条件始终包含 tenant_id。更新和删除语句也必须包含 tenant_id 与业务 ID。
- 组合主键模型同时绑定 tenant_id 和 id。创建数据时由共享 ID 生成器分配 id。
- 每个领域 Repository 只访问本领域拥有的表。跨域读取通过领域 RPC，跨域变更通过 RPC 或事件。
- 数据库时间以 UTC 写入。按租户时区计算工作日期与工资期间，结果日期和所用时区需写入计算快照。
- GORM 自动迁移不用于生产结构变更。生产迁移使用有序版本文件，部署前检查 DDL 锁表风险并提供回滚或前向修复方案。

---

## 8. MVP 实施顺序

1. SaaS/IAM、租户成员关系、角色权限。
2. 法人主体、部门、岗位、员工、用工关系和任职历史。
3. Workflow、审批任务、审计和 Outbox。
4. AI 会话、Agent 执行、Tool 调用、人工确认和知识库元数据。
5. 考勤排班、打卡、请假余额账本和审批联动。
6. 招聘候选人、职位、申请、面试和 Offer。
7. 薪酬结构、有效期薪酬档案、核算快照和工资单。
8. 绩效、培训和分析所需的汇总数据。

每个阶段先完成数据库迁移、领域 API、租户隔离测试和审计，再开放 AI Tool 写入能力。
