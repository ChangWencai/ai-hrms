/**
 * 与 docs/ai-native-hr/API_DESIGN.md 对齐的领域模型。
 * 所有 ID 为不透明字符串，日期为 YYYY-MM-DD，时间为 RFC 3339。
 */

export interface CursorPage<T> {
  items: T[]
  page: {
    pageSize: number
    nextCursor: string | null
  }
}

export interface ProblemDetails {
  type?: string
  title?: string
  status?: number
  detail?: string
  instance?: string
  code?: string
  traceId?: string
  errors?: { field: string; code: string; message: string }[]
  currentVersion?: string
}

/* ------------------------------- 身份与租户 ------------------------------- */

export type MembershipStatus = 'active' | 'invited' | 'disabled'

export interface TenantMembershipSummary {
  tenantId: string
  tenantName: string
  membershipId: string
  displayName: string
  status: MembershipStatus
}

export interface ActiveMembership extends TenantMembershipSummary {
  legalEntityName?: string | null
}

export interface PermissionSnapshot {
  capabilityCodes: string[]
  modules: string[]
  policyVersion: string
}

export interface SessionUser {
  userId: string
  displayName: string
  phone: string | null
  email: string | null
  isPlatformAdmin: boolean
  platformCapabilities: string[]
}

export interface SessionResponse {
  user: SessionUser
  activeMembership: ActiveMembership | null
  memberships: TenantMembershipSummary[]
  permissions: PermissionSnapshot
}

export interface AuthSession {
  accessToken: string
  refreshToken?: string
  expiresAt: string
  session: SessionResponse
}

export interface LoginRequest {
  phone: string
  password: string
}

export interface RegisterRequest {
  tenantName: string
  ownerName: string
  phone: string
  password: string
  verificationCode: string
}

export interface SwitchTenantResponse {
  accessToken: string
  expiresAt: string
  activeMembership: ActiveMembership
  permissions: PermissionSnapshot
}

/* --------------------------------- 组织 --------------------------------- */

export type RecordStatus = 'active' | 'disabled'

export interface Department {
  departmentId: string
  parentId: string | null
  name: string
  code: string
  managerName: string | null
  headcount: number | null
  status: RecordStatus
  path: string
  version: number
}

export interface DepartmentNode extends Department {
  children: DepartmentNode[]
}

export interface Position {
  positionId: string
  name: string
  code: string
  level: string | null
  headcount: number
  status: RecordStatus
  version: number
}

/* --------------------------------- 员工 --------------------------------- */

export type EmploymentStatus = 'probation' | 'active' | 'leaving' | 'terminated'

export interface EmployeeDirectoryItem {
  employeeId: string
  employmentId: string
  employeeNumber: string
  displayName: string
  legalEntityId: string
  legalEntityName: string
  departmentId: string | null
  departmentName: string | null
  positionId: string | null
  positionName: string | null
  employmentStatus: EmploymentStatus
  hiredOn: string
  /** 同一自然人出现多行时前端标明「姓名相同」 */
  duplicateName: boolean
}

export interface EmploymentSummary {
  employmentId: string
  employmentNumber: string
  legalEntityId: string
  legalEntityName: string
  status: EmploymentStatus
  hiredOn: string
  endedOn: string | null
}

export interface JobAssignment {
  assignmentId: string
  departmentName: string
  positionName: string
  managerName: string | null
  effectiveFrom: string
  effectiveTo: string | null
}

export interface MaskedField {
  /** null 表示当前视图不可见（隐藏字段无值） */
  value: string | null
  masked: boolean
}

export interface EmployeeProfile {
  employeeId: string
  displayName: string
  version: number
  /** 仅在显式选择用工关系后返回关系级字段 */
  selectedEmploymentId: string | null
  employments: EmploymentSummary[]
  employeeNumber: string | null
  legalEntityName: string | null
  departmentName: string | null
  positionName: string | null
  hiredOn: string | null
  contact: {
    phone: MaskedField
    email: MaskedField
    emergencyContact: MaskedField
  }
  sensitive: {
    idCardNumber: MaskedField
    bankAccount: MaskedField
    salaryBand: MaskedField
  }
  assignments: JobAssignment[]
}

/* ------------------------------- 生命周期 ------------------------------- */

export type CaseType = 'onboarding' | 'probation' | 'offboarding'
export type CaseStatus =
  | 'draft'
  | 'submitted'
  | 'pending_approval'
  | 'blocked'
  | 'approved'
  | 'completed'
  | 'rejected'

export interface CaseChecklistItem {
  code: string
  label: string
  done: boolean
  required: boolean
}

export interface LifecycleCase {
  caseId: string
  caseType: CaseType
  status: CaseStatus
  employeeId: string
  employeeName: string
  effectiveOn: string
  ownerName: string
  workflowInstanceId: string | null
  /** 异步流程启动状态：pending / started / blocked（服务端返回） */
  workflowStartStatus?: string
  /** 启动受阻时的安全原因码 */
  workflowStartErrorCode?: string | null
  missingItems: string[]
  checklist: CaseChecklistItem[]
  updatedAt: string
  version: number
  allowedActions: string[]
  summaryFields: { label: string; value: string }[]
}

/* --------------------------------- 假勤 --------------------------------- */

export type LeaveStatus =
  | 'draft'
  | 'submitted'
  | 'pending_approval'
  | 'approved'
  | 'rejected'
  | 'withdrawn'

export type WorkflowStartStatus = 'pending' | 'started' | 'blocked'

export interface LeaveType {
  code: string
  name: string
  unit: string
}

export interface LeaveBalance {
  leaveTypeCode: string
  leaveTypeName: string
  availableDays: string
  unit: string
  policyVersion: string
  balanceVersion: string
  asOf: string
}

export interface LeaveAccountsResponse {
  items: LeaveBalance[]
  leaveTypes: LeaveType[]
}

export interface LeavePreviewRequest {
  leaveTypeCode: string
  startAt: string
  endAt: string
  reason?: string
  employmentId?: string
}

export interface LeavePreview {
  leaveTypeCode: string
  requestedDays: string
  availableDays: string
  balanceVersion: string
  policyVersion: string
  warnings: string[]
}

export interface LeaveApprovalStep {
  nodeCode: string
  nodeName: string
  assigneeName: string | null
  status: 'waiting' | 'pending' | 'approved' | 'rejected'
  decidedAt: string | null
  comment: string | null
}

export interface LeaveBusinessResult {
  effectiveStatus: 'pending' | 'approved' | 'rejected'
  balanceUpdated: boolean
  message: string
}

export interface LeaveApplication {
  applicationId: string
  applicationNumber: string
  leaveTypeCode: string
  leaveTypeName: string
  startAt: string
  endAt: string
  requestedDays: string
  reason: string
  status: LeaveStatus
  workflowInstanceId: string | null
  workflowStartStatus: WorkflowStartStatus
  workflowStartErrorCode: string | null
  workflowStartErrorHint: string | null
  version: number
  createdAt: string
  allowedActions: string[]
  approvalSteps: LeaveApprovalStep[]
  businessResult: LeaveBusinessResult | null
}

export interface SubmitLeaveRequest extends LeavePreviewRequest {
  expectedBalanceVersion: string
  expectedPolicyVersion: string
}

/* -------------------------------- 工作流 -------------------------------- */

export interface WorkflowSummaryField {
  label: string
  value: string
}

export interface WorkflowTask {
  taskId: string
  instanceId: string
  subjectType: string
  subjectId: string
  subjectTitle: string
  nodeName: string
  applicantName: string
  status: 'pending' | 'approved' | 'rejected' | 'cancelled'
  dueAt: string | null
  createdAt: string
  version: number
  allowedActions: string[]
  summaryFields: WorkflowSummaryField[]
}

export interface WorkflowTimelineNode {
  nodeCode: string
  nodeName: string
  state: 'waiting' | 'pending' | 'approved' | 'rejected'
  assigneeName: string | null
  decidedAt: string | null
  comment: string | null
}

export interface WorkflowInstance {
  instanceId: string
  subjectType: string
  subjectId: string
  subjectTitle: string
  applicantName: string
  status: 'running' | 'completed' | 'rejected' | 'cancelled' | 'blocked'
  currentNodeName: string
  version: number
  startedAt: string
  nodes: WorkflowTimelineNode[]
  allowedActions: string[]
  summaryFields: WorkflowSummaryField[]
}

export interface ActOnTaskRequest {
  actionCode: 'approve' | 'reject'
  comment?: string
  expectedInstanceVersion: number
  expectedTaskVersion: number
}

/* -------------------------------- 知识库 -------------------------------- */

export type DocumentStatus =
  | 'draft'
  | 'uploading'
  | 'queued'
  | 'processing'
  | 'ready'
  | 'failed'
export type IndexStatus = 'pending' | 'indexing' | 'ready' | 'failed'

export interface KnowledgeBase {
  knowledgeBaseId: string
  name: string
  description: string
  documentCount: number
  visibility: string
}

export interface KnowledgeDocument {
  documentId: string
  knowledgeBaseId: string
  knowledgeBaseName: string
  title: string
  version: number
  status: DocumentStatus
  indexStatus: IndexStatus
  visibility?: 'tenant' | 'restricted'
  aclSummary: string
  effectiveFrom: string
  effectiveTo: string | null
  updatedAt: string
  failureReason: string | null
  allowedActions: string[]
  fileObjectId: string | null
  uploadUrl: string | null
}

export interface UploadDocumentRequest {
  knowledgeBaseId: string
  title: string
  byteSize: number
  mimeType: string
  visibility: 'tenant' | 'restricted'
  effectiveFrom: string
}

export interface UploadDocumentResponse {
  documentId: string
  fileObjectId: string
  uploadUrl: string
  expiresAt: string
  requiredHeaders: Record<string, string>
}

export interface Citation {
  citationId: string
  documentId: string
  documentVersion: number
  title: string
  section: string | null
  page: number | null
  excerpt: string
  effectiveFrom: string | null
}

export interface CitationDetail extends Citation {
  canView: boolean
  reason: string | null
}

export interface KnowledgeSearchRequest {
  query: string
  knowledgeBaseIds?: string[]
  topK?: number
}

/* ---------------------------------- AI --------------------------------- */

export type AiRunStatus =
  | 'queued'
  | 'running'
  | 'awaiting_confirmation'
  | 'awaiting_approval'
  | 'succeeded'
  | 'rejected'
  | 'failed'
  | 'cancelled'
  | 'timed_out'
  | 'unknown'

export interface AiSubjectRef {
  type: string
  id: string
  label: string
}

export interface AiMessage {
  messageId: string
  role: 'user' | 'assistant'
  content: string
  createdAt: string
}

export interface AiToolStep {
  stepId: string
  label: string
  status: 'running' | 'succeeded' | 'failed'
  updatedAt: string
}

export interface AiConfirmation {
  requestId: string
  runId: string
  title: string
  toolName: string
  summary: string
  impact: string
  parameters: { label: string; value: string }[]
  expiresAt: string
  confirmationToken: string
  actionHash: string
  expired: boolean
}

export interface AiRunResult {
  message: string
  subjectRef: AiSubjectRef | null
}

export interface AiRunSummary {
  runId: string
  conversationId: string
  title: string
  status: AiRunStatus
  updatedAt: string
  allowedActions: string[]
  subjectRef: AiSubjectRef | null
}

export interface AiRun extends AiRunSummary {
  statusUrl: string
  eventsUrl: string
  messages: AiMessage[]
  toolSteps: AiToolStep[]
  citations: Citation[]
  confirmation: AiConfirmation | null
  error: { code: string; message: string } | null
  result: AiRunResult | null
}

export interface AiConversation {
  conversationId: string
  title: string
  updatedAt: string
  runCount: number
}

export interface AiMemory {
  memoryId: string
  key: string
  value: string
  consentedAt: string
  updatedAt: string
}

export interface CreateRunRequest {
  message: string
  options?: { responseLanguage?: string }
}

export interface CreateRunResponse {
  runId: string
  status: AiRunStatus
  statusUrl: string
  eventsUrl: string
}

/* AI Run 事件使用可辨识联合，便于状态归并和测试 */
export interface AiRunEventBase {
  id: string
}

export type AiRunEvent =
  | (AiRunEventBase & {
      event: 'run.status'
      data: { status: AiRunStatus; occurredAt?: string }
    })
  | (AiRunEventBase & {
      event: 'message.delta'
      data: { messageId: string; delta: string }
    })
  | (AiRunEventBase & {
      event: 'tool.status'
      data: { stepId: string; label: string; status: AiToolStep['status'] }
    })
  | (AiRunEventBase & {
      event: 'confirmation.required'
      data: AiConfirmation
    })
  | (AiRunEventBase & {
      event: 'citation.added'
      data: Citation
    })
  | (AiRunEventBase & {
      event: 'run.completed'
      data: { status: 'succeeded'; result: AiRunResult }
    })
  | (AiRunEventBase & {
      event: 'run.rejected'
      data: { decisionType: 'user_confirmation' | 'workflow_approval'; message: string }
    })
  | (AiRunEventBase & {
      event: 'run.error'
      data: { code: string; message: string }
    })

/* ------------------------------- 设置与审计 ------------------------------ */

export interface Member {
  membershipId: string
  displayName: string
  phone: MaskedField
  email: MaskedField
  roles: { roleId: string; name: string }[]
  status: MembershipStatus
  employeeId: string | null
  joinedAt: string
  version: number
}

export interface Role {
  roleId: string
  code: string
  name: string
  description: string
  system: boolean
  permissionCodes: string[]
  memberCount: number
  version: number
}

export interface PermissionCatalogItem {
  code: string
  name: string
  category: string
  grantable: boolean
}

export interface DataScopeRule {
  resourceCode: string
  resourceName: string
  scopeType: 'self' | 'department' | 'organization' | 'tenant'
  scopeConfig: string[]
}

export interface AiFeatureToggle {
  code: string
  name: string
  enabled: boolean
}

export interface AiTenantSettings {
  modelConfigId: string
  modelName: string
  features: AiFeatureToggle[]
  allowedDataCategories: string[]
  version: number
}

export interface AuditEvent {
  eventId: string
  occurredAt: string
  actorName: string
  actorRole: string
  actionCode: string
  actionLabel: string
  outcome: 'success' | 'denied' | 'failed'
  category: string
  resourceLabel: string
  traceId: string
  summary: string
}

/* --------------------------------- 平台 --------------------------------- */

export type PlatformTenantStatus = 'active' | 'trial' | 'suspended'

export interface PlatformTenant {
  tenantId: string
  name: string
  plan: string | null
  status: string
  createdAt: string
  memberCount: number
  employeeCount: number | null
  trialEndsOn: string | null
}

export interface PlatformUsageMetric {
  metric: string
  label: string
  used: number
  limit: number | null
  unit: string
}

export interface PlatformUsage {
  tenantId: string
  tenantName: string | null
  period: string | null
  capturedAt: string | null
  metrics: PlatformUsageMetric[]
  series: { label: string; value: number }[]
}

/** 通知中心 */
export interface NotificationItem {
  notificationId: string
  templateCode?: string | null
  title: string
  body: string
  status: 'queued' | 'sent'
  businessRefType?: string | null
  businessRefId?: string | null
  deepLink?: string | null
  readAt?: string | null
  createdAt: string
}

export interface NotificationInbox {
  items: NotificationItem[]
  unreadCount: number
}


/** 分析报表 */
export interface AnalyticsMetricPoint {
  dimension: string
  dimensionLabel: string
  value: string
  unit: string
}

export interface AnalyticsMetricResult {
  code: string
  name: string
  unit: string
  dimension: 'department' | 'month' | 'leave_type' | 'none'
  total: string
  points: AnalyticsMetricPoint[]
  calculatedFrom: string
  caliber: string
}

export interface AnalyticsMetricDefinition {
  code: string
  name: string
  description: string
  unit: string
  dimension: string
  source: string
  permission: string
}

export interface AnalyticsQueryResult {
  from: string
  to: string
  results: AnalyticsMetricResult[]
}


/** 招聘 */
export interface Requisition {
  requisitionId: string
  requisitionNo: string
  departmentId: string
  departmentName: string
  positionId?: string | null
  headcount: number
  targetStartOn?: string | null
  salaryRange?: string | null
  currency: string
  requirements?: string
  status: string
  openingId?: string | null
  allowedActions: string[]
  createdAt: string
}

export interface Candidate {
  candidateId: string
  candidateNo: string
  fullName: string
  phone?: string | null
  email?: string | null
  currentCompany?: string | null
  currentTitle?: string | null
  sourceCode?: string | null
  status: string
  createdAt: string
}

export interface RecruitmentApplication {
  applicationId: string
  applicationNo: string
  candidateId: string
  candidateName: string
  requisitionId: string
  openingId: string
  stage: string
  status: string
  appliedAt: string
  allowedActions: string[]
  createdAt: string
}

/** 薪酬 */
export interface PayrollPeriod {
  periodId: string
  year: number
  month: number
  periodStart: string
  periodEnd: string
  payDate?: string | null
  status: string
  latestRunId?: string | null
  createdAt: string
}

export interface PayrollRunEmployee {
  employmentId: string
  employeeName?: string
  status: string
  gross: string
  deductions: string
  net: string
  currency: string
  payslipId?: string | null
}

export interface PayrollRun {
  runId: string
  periodId: string
  runNo: number
  status: string
  employeeCount: number
  totalGross: string
  totalNet: string
  currency: string
  allowedActions: string[]
  employees: PayrollRunEmployee[]
  createdAt: string
}

export interface Payslip {
  payslipId: string
  employmentId: string
  status: string
  components: { code: string; name: string; type: string; amount: string }[]
  gross: string
  deductions: string
  net: string
  currency: string
  generatedAt: string
  publishedAt?: string | null
  viewedAt?: string | null
}

/** 绩效 */
export interface PerformanceCycle {
  cycleId: string
  code: string
  name: string
  cycleType: string
  startsOn: string
  endsOn: string
  status: string
  reviewCount: number
  allowedActions: string[]
  createdAt: string
}

export interface PerformanceReview {
  reviewId: string
  cycleId: string
  templateId: string
  subjectEmploymentId: string
  subjectName?: string
  reviewerMembershipId: string
  reviewType: string
  status: string
  overallRating?: string
  ratings: { sectionId: string; sectionCode: string; title: string; rating?: string; comments?: string }[]
  goals: { goalId: string; title: string; status: string }[]
  allowedActions: string[]
  createdAt: string
}

/** 培训 */
export interface TrainingCourse {
  courseId: string
  courseCode: string
  title: string
  description?: string
  deliveryType: string
  durationMinutes?: number | null
  instructorName?: string
  status: string
  sessionCount: number
  allowedActions: string[]
  createdAt: string
}

export interface TrainingEnrollment {
  enrollmentId: string
  sessionId: string
  courseId: string
  courseTitle?: string
  employmentId: string
  status: string
  result?: string
  learnedMinutes?: number | null
  completedAt?: string | null
  allowedActions: string[]
  createdAt: string
}

/** AI 护栏事件 */
export interface GuardrailEvent {
  eventId: string
  runId?: string
  eventType: string
  policyCode: string
  decision: string
  summary?: string
  createdAt: string
}

/** 招聘面试 */
export interface RecruitmentInterview {
  interviewId: string
  applicationId: string
  round: number
  type: string
  scheduledStart: string
  scheduledEnd: string
  timezone: string
  status: string
  feedback: { interviewerMembershipId: string; recommendation?: string; feedback?: string; submittedAt?: string }[]
  createdAt: string
}

/** 录用 Offer */
export interface JobOffer {
  offerId: string
  offerNo: string
  applicationId: string
  workflowInstanceId?: string
  status: string
  compensation?: string
  currency: string
  issuedAt?: string
  expiresAt?: string
  respondedAt?: string
  allowedActions: string[]
  createdAt: string
}


/** 评测运行记录 */
export interface AiEvaluationRun {
  runId: string
  suiteCode: string
  datasetVersion: string
  modelCode: string
  status: string
  metrics?: { caseCount?: number; passRate?: number; averageScore?: number }
  createdAt: string
}

/** AI 工具调用记录（治理审计） */
export interface ToolInvocation {
  invocationId: string
  toolCode: string
  permissionCode: string
  permissionDecision: string
  riskLevel: string
  status: string
  businessRefType?: string
  businessRefId?: string
  errorCode?: string
  startedAt?: string
  completedAt?: string
  createdAt: string
}

/** 法人主体 */
export interface LegalEntity {
  id: string
  code: string
  name: string
  countryCode: string
  status: string
}

/** 职级 */
export interface JobLevel {
  id: string
  code: string
  name: string
  rankOrder: number
  status: string
}

/** 假期类型(配置) */
export interface LeaveTypeConfig {
  leaveTypeId: string
  code: string
  name: string
  unitCode: string
  paid: boolean
  status: string
  createdAt: string
  updatedAt: string
}


/** 考勤规则文档 */
export interface AttendancePolicyRules {
  timezone: string
  workdays: number[]
  workStart: string
  workEnd: string
  breakStart?: string
  breakEnd?: string
}

/** 考勤规则版本 */
export interface AttendancePolicyVersion {
  versionId: string
  versionNo: number
  rules: AttendancePolicyRules
  effectiveFrom: string
  effectiveTo?: string
  publishedAt?: string
}

/** 考勤规则 */
export interface AttendancePolicy {
  policyId: string
  code: string
  name: string
  status: string
  currentVersion?: AttendancePolicyVersion
  versions: AttendancePolicyVersion[]
}


/** 薪资结构 */
export interface PayStructure {
  structureId: string
  code: string
  name: string
  versionNo: number
  status: string
  effectiveFrom?: string
  effectiveTo?: string
  createdAt: string
}

/** 薪酬构成项 */
export interface CompensationComponent {
  code: string
  name: string
  type: string
  amount: string
}

/** 员工薪酬档案 */
export interface CompensationRecord {
  compensationId: string
  employmentId: string
  structureId: string
  components: CompensationComponent[]
  currency: string
  validFrom: string
  validTo?: string
  status: string
  createdAt: string
}


/** 缴费比例 */
export interface ContributionRate {
  employeeRate: string
  employerRate: string
}

/** 地区社保参数 */
export interface ContributionParameters {
  baseMin: string
  baseMax: string
  pension: ContributionRate
  medical: ContributionRate
  unemployment: ContributionRate
  housingFund: ContributionRate
}

/** 地区社保规则 */
export interface RegionalContributionRule {
  ruleId: string
  regionCode: string
  ruleCode: string
  versionNo: number
  parameters: ContributionParameters
  effectiveFrom: string
  effectiveTo?: string
  status: string
}

/** 员工社保档案 */
export interface StatutoryProfile {
  profileId: string
  employmentId: string
  regionCode: string
  baseAmount: string
  housingFundBase: string
  validFrom: string
  validTo?: string
}


/** 员工材料(合同/证明) */
export interface EmploymentDocument {
  documentId: string
  employmentId: string
  fileObjectId: string
  documentType: string
  documentNo?: string
  signedOn?: string
  validFrom?: string
  validTo?: string
  status: string
  expiringSoon: boolean
}


/** 打卡流水（/attendance/records 与 /attendance/punches 返回） */
export interface AttendancePunch {
  punchId: string
  employmentId: string
  punchType: string
  punchedAt: string
  timezone: string
  sourceCode: string
}

/** 考勤日结果 */
export interface AttendanceDailyResult {
  resultId: string
  employmentId: string
  workDate: string
  scheduledMinutes: number
  workedMinutes: number
  lateMinutes: number
  earlyLeaveMinutes: number
  absenceMinutes: number
  status: string
  correctionNo: number
  calculatedAt: string
}


/** 绩效模板评分项 */
export interface PerformanceSection {
  sectionId: string
  code: string
  title: string
  sectionType: string
  weight?: number
  sortOrder: number
}

/** 绩效模板 */
export interface PerformanceTemplate {
  templateId: string
  code: string
  name: string
  versionNo: number
  status: string
  sections: PerformanceSection[]
  createdAt: string
}


/** 培训场次 */
export interface TrainingSession {
  sessionId: string
  courseId: string
  sessionCode: string
  startsAt: string
  endsAt: string
  timezone: string
  capacity?: number
  enrolled: number
  status: string
  createdAt: string
}

