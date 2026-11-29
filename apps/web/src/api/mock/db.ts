import type {
  AiConversation,
  Candidate,
  PayrollPeriod,
  PayrollRun,
  PerformanceReview,
  PerformanceCycle,
  RecruitmentApplication,
  JobOffer,
  RecruitmentInterview,
  Requisition,
  TrainingCourse,
  TrainingEnrollment,
  AiMemory,
  AiMessage,
  AiRun,
  AiRunEvent,
  AiTenantSettings,
  AuditEvent,
  Citation,
  Department,
  EmployeeProfile,
  KnowledgeBase,
  KnowledgeDocument,
  LeaveApplication,
  LeaveBalance,
  LeaveType,
  LifecycleCase,
  MaskedField,
  Member,
  NotificationItem,
  PermissionCatalogItem,
  PlatformTenant,
  PlatformUsage,
  Position,
  Role,
  WorkflowInstance,
  WorkflowTask,
} from '@/api/types'
import { createEntityId } from '@/utils/id'

/* ------------------------------ 类型定义 ------------------------------ */

export interface MockMembership {
  tenantId: string
  tenantName: string
  membershipId: string
  displayName: string
  status: 'active' | 'invited' | 'disabled'
  roleCodes: string[]
  capabilityCodes: string[]
  modules: string[]
  policyVersion: string
  employeeId: string | null
}

export interface MockUser {
  userId: string
  phone: string
  password: string
  displayName: string
  email: string
  isPlatformAdmin: boolean
  platformCapabilities: string[]
  memberships: MockMembership[]
}

export interface MockSession {
  token: string
  refreshToken: string
  userId: string
  activeTenantId: string | null
  expiresAt: string
  platform: boolean
}

export type MockRunScript = 'leave' | 'policy' | 'generic'

export interface MockLeaveDraft {
  leaveTypeCode: string
  leaveTypeName: string
  startAt: string
  endAt: string
  reason: string
  requestedDays: string
  employmentId: string | null
}

export interface MockRun {
  run: AiRun
  events: AiRunEvent[]
  script: MockRunScript
  terminal: boolean
  decision: 'none' | 'pending' | 'confirmed' | 'rejected'
  businessApplicationId: string | null
  confirmationDraft?: MockLeaveDraft | null
}

export interface EmployeeEmploymentRecord {
  employmentId: string
  employeeNumber: string
  legalEntityId: string
  legalEntityName: string
  status: 'probation' | 'active' | 'leaving' | 'terminated'
  hiredOn: string
  endedOn: string | null
  departmentId: string
  departmentName: string
  positionId: string
  positionName: string
}

export interface EmployeeRecord {
  employeeId: string
  displayName: string
  version: number
  employments: EmployeeEmploymentRecord[]
  contact: { phone: MaskedField; email: MaskedField; emergencyContact: MaskedField }
  sensitive: { idCardNumber: MaskedField; bankAccount: MaskedField; salaryBand: MaskedField }
  assignments: EmployeeProfile['assignments']
}

/** mock 内部任务投影：受派成员 ID 只用于服务端授权判断，不返回给前端 */
export interface MockWorkflowTask extends WorkflowTask {
  assigneeMembershipId: string
}

export interface TenantDataset {
  tenantId: string
  tenantName: string
  departments: Department[]
  positions: Position[]
  employees: EmployeeRecord[]
  leaveTypes: LeaveType[]
  leaveBalances: Map<string, LeaveBalance[]>
  leaveApplications: LeaveApplication[]
  leaveOwner: Map<string, string>
  workflowTasks: MockWorkflowTask[]
  workflowInstances: Map<string, WorkflowInstance>
  knowledgeBases: KnowledgeBase[]
  documents: KnowledgeDocument[]
  citations: Map<string, Citation & { revoked: boolean }>
  cases: LifecycleCase[]
  members: Member[]
  roles: Role[]
  aiSettings: AiTenantSettings
  auditEvents: AuditEvent[]
  conversations: AiConversation[]
  messages: Map<string, AiMessage[]>
  runs: Map<string, MockRun>
  memories: AiMemory[]
  notifications: NotificationItem[]
  requisitions?: Requisition[]
  candidates?: Candidate[]
  recruitmentApplications?: RecruitmentApplication[]
  recruitmentInterviews?: RecruitmentInterview[]
  recruitmentOffers?: JobOffer[]
  payrollPeriods?: PayrollPeriod[]
  payrollRuns?: Record<string, PayrollRun>
  performanceCycles?: PerformanceCycle[]
  performanceReviews?: PerformanceReview[]
  trainingCourses?: TrainingCourse[]
  trainingEnrollments?: TrainingEnrollment[]
  aiEvaluations?: { runId: string; suiteCode: string; datasetVersion: string; modelCode: string; status: string; metrics?: { caseCount?: number; passRate?: number; averageScore?: number }; createdAt: string }[]
  aiGuardrails?: { eventId: string; runId?: string; eventType: string; policyCode: string; decision: string; summary?: string; createdAt: string }[]
  aiUsage?: { occurredAt: string; inputTokens: number; outputTokens: number }[]
  notificationSettings?: Record<string, boolean>
  legalEntities?: { id: string; code: string; name: string; countryCode: string; status: string }[]
  jobLevels?: { id: string; code: string; name: string; rankOrder: number; status: string }[]
  leaveTypeConfigs?: { leaveTypeId: string; code: string; name: string; unitCode: string; paid: boolean; status: string; createdAt: string; updatedAt: string }[]
  contributionRules?: { ruleId: string; regionCode: string; ruleCode: string; versionNo: number; parameters: unknown; effectiveFrom: string; status: string }[]
  statutoryProfiles?: { profileId: string; employmentId: string; regionCode: string; baseAmount: string; housingFundBase: string; validFrom: string }[]
  trainingSessions?: { sessionId: string; courseId: string; courseTitle?: string; sessionCode: string; startsAt: string; endsAt: string; timezone: string; capacity?: number; enrolled: number; status: string; createdAt: string }[]
  certificateRequests?: {
    requestId: string
    employmentId: string
    certificateType: string
    purpose?: string
    status: string
    issuedNo?: string
    issuedAt?: string
    validFrom?: string
    validTo?: string
    rejectedReason?: string
    createdAt: string
  }[]
  performanceTemplates?: { templateId: string; code: string; name: string; versionNo: number; status: string; sections: unknown[]; createdAt: string }[]
  workflowTemplates?: Record<string, {
    templateCode: string
    name: string
    versionNo: number
    nodes: { code: string; name: string; assigneeType: string; permissionCode?: string; membershipId?: string; dueInHours?: number }[]
    allowedActions: string[]
  }>
  attendanceDailyResults?: {
    resultId: string
    employmentId: string
    workDate: string
    scheduledMinutes: number
    workedMinutes: number
    lateMinutes: number
    earlyLeaveMinutes: number
    absenceMinutes: number
    status: string
  }[]
  webhookSubscriptions?: {
    subscriptionId: string
    name: string
    targetUrl: string
    eventTypes: string[]
    status: string
    lastStatus?: string
    lastError?: string
    lastDeliveredAt?: string
    version: number
    createdAt: string
  }[]
  invoices?: {
    invoiceId: string
    tenantId: string
    invoiceNo: string
    periodStart: string
    periodEnd: string
    status: string
    planCode?: string
    planAmountCents: number
    aiRuns: number
    aiTokens: number
    aiAmountCents: number
    totalAmountCents: number
    currency: string
    issuedAt: string
    paidAt?: string
  }[]
  billingSubscription?: {
    subscriptionId: string
    tenantId: string
    planId: string
    planCode?: string
    planName?: string
    seatQuota?: number
    aiRunsPerMonth?: number
    aiTokenQuota?: number
    status: string
    startsOn: string
    endsOn?: string
    renewalMode: string
    version: number
    allowedActions: string[]
    createdAt: string
  }
  interviewNotes?: { noteId: string; reviewId: string; interviewedAt: string; summary: string; agreements: string; nextSteps: string; createdAt: string }[]
  performanceGoals?: { goalId: string; title: string; status: string; result?: string }[]
  shifts?: { shiftId: string; code: string; name: string; startLocalTime: string; endLocalTime: string; crossesMidnight: boolean; breakMinutes: number; timezone: string; status: string; workMinutes: number }[]
  shiftSchedules?: { scheduleId: string; employmentId: string; shiftId: string; workDate: string; slot: string; status: string }[]
  assignments?: { assignmentId: string; departmentName: string; positionName: string; managerName: string | null; effectiveFrom: string; effectiveTo: string | null }[]
  attendancePunches?: { punchId: string; employmentId: string; punchType: string; punchedAt: string; timezone: string; sourceCode: string }[]
  attendanceRecords?: { resultId: string; employmentId: string; workDate: string; scheduledMinutes: number; workedMinutes: number; lateMinutes: number; earlyLeaveMinutes: number; absenceMinutes: number; status: string; correctionNo: number; calculatedAt: string }[]
  employmentDocuments?: { documentId: string; employmentId: string; fileObjectId: string; documentType: string; documentNo?: string; signedOn?: string; validFrom?: string; validTo?: string; status: string; expiringSoon: boolean }[]
  payStructures?: { structureId: string; code: string; name: string; versionNo: number; status: string; effectiveFrom?: string; createdAt: string }[]
  compensationRecords?: { compensationId: string; employmentId: string; structureId: string; components: unknown[]; currency: string; validFrom: string; status: string; createdAt: string }[]
  attendancePolicies?: { policyId: string; code: string; name: string; status: string; currentVersion?: Record<string, unknown>; versions?: Record<string, unknown>[] }[]
  aiToolInvocations?: { invocationId: string; toolCode: string; permissionCode: string; permissionDecision: string; riskLevel: string; status: string; errorCode?: string; createdAt: string }[]
  aiFeedback?: { feedbackId: string; conversationId: string; messageId?: string; rating: number; comment?: string; createdAt: string }[]
}

export interface IdempotencyRecord {
  requestHash: string
  status: number
  body: unknown
  headers: Record<string, string>
}

/** mock 内部的套餐类型;字段与后端 billing_plans 视图一致。 */
export interface BillingPlan {
  planId: string
  planCode: string
  name: string
  description?: string
  monthlyPriceCents: number
  currency: string
  seatQuota?: number
  aiRunsPerMonth?: number
  aiTokenQuota?: number
  status: string
}

export interface MockDb {
  users: MockUser[]
  sessions: Map<string, MockSession>
  idempotency: Map<string, IdempotencyRecord>
  datasets: Map<string, TenantDataset>
  billingPlans: BillingPlan[]
  platformTenants: PlatformTenant[]
  platformUsage: Map<string, PlatformUsage>
  permissionCatalog: PermissionCatalogItem[]
}

/* ------------------------------ 权限目录 ------------------------------ */

const SELF_CAPABILITIES = [
  'employee.self.read',
  'attendance.leave.read_self',
  'attendance.record.read_self',
  'attendance.leave.create_self',
  'ai.use',
  'ai.memory.manage',
  'workflow.task.read',
  'knowledge.document.read',
  'notification.read',
]

const HR_CAPABILITIES = [
  ...SELF_CAPABILITIES,
  'employee.profile.read',
  'employee.profile.read',
  'employee.contract.read',
  'employee.contract.write',
  'employee.profile.write',
  'employee.lifecycle.read',
  'employee.lifecycle.manage',
  'employee.document.read',
  'employee.document.write',
  'org.legal_entity.read',
  'org.legal_entity.write',
  'org.job_level.read',
  'org.job_level.write',
  'org.department.read',
  'org.department.write',
  'org.position.read',
  'org.position.write',
  'workflow.task.read',
  'workflow.instance.read',
  'attendance.leave.approve',
  'attendance.record.read',
  'attendance.policy.read',
  'attendance.policy.write',
  'attendance.leave_type.read',
  'attendance.leave_type.write',
  'knowledge.document.write',
  'tenant.member.write',
  'tenant.role.write',
  'tenant.ai_config.write',
  'ai.audit.read',
  'ai.evaluation.manage',
  'analytics.metric.read',
  'analytics.risk.read',
  'workflow.template.read',
  'workflow.template.write',
  'integration.webhook.read',
  'integration.webhook.write',
  'tenant.invoice.read',
  'tenant.subscription.read',
  'tenant.subscription.write',
  // 通知配置:后端 hr_admin 具备 settings.read,写权限属企业管理员;
  // mock 用同一能力集演示设置页,故一并授予读写。
  'tenant.settings.read',
  'tenant.settings.write',
  'recruitment.requisition.read',
  'recruitment.requisition.write',
  'recruitment.candidate.read',
  'recruitment.candidate.write',
  'payroll.payslip.read_self',
  'payroll.record.read',
  'payroll.manage',
  'performance.review.read',
  'performance.review.write',
  'training.course.read',
  'training.course.write',
  'ai.use',
]

const MANAGER_CAPABILITIES = [
  ...SELF_CAPABILITIES,
  'employee.profile.read',
  'employee.profile.read',
  'workflow.task.read',
  'workflow.task.act',
  'workflow.instance.read',
  'attendance.leave.approve',
]

const HR_SPECIALIST_CAPABILITIES = [
  ...SELF_CAPABILITIES,
  'employee.profile.read',
  'employee.profile.read',
  'employee.lifecycle.read',
  'employee.lifecycle.manage',
  'org.department.read',
  'org.position.read',
  'workflow.task.read',
  'workflow.instance.read',
  'knowledge.document.write',
]

export const PLATFORM_CAPABILITIES = [
  'platform.tenant.read',
  'platform.tenant.manage',
  'platform.usage.read',
  'platform.plan.read',
  'platform.plan.manage',
  'platform.subscription.manage',
  'platform.invoice.read',
  'platform.invoice.manage',
]

/* ------------------------------ 通用构造 ------------------------------ */

const masked = (value: string | null, masked = true): MaskedField => ({ value, masked })
const hidden = (): MaskedField => ({ value: null, masked: false })

function dept(init: {
  departmentId: string
  parentId: string | null
  name: string
  code: string
  managerName: string | null
  headcount: number
  path: string
  status?: 'active' | 'disabled'
  version?: number
}): Department {
  return {
    departmentId: init.departmentId,
    parentId: init.parentId,
    name: init.name,
    code: init.code,
    managerName: init.managerName,
    headcount: init.headcount,
    path: init.path,
    status: init.status ?? 'active',
    version: init.version ?? 1,
  }
}

function role(init: {
  roleId: string
  code: string
  name: string
  description: string
  system: boolean
  permissionCodes: string[]
  memberCount: number
}): Role {
  return { ...init, version: 1 }
}

function balance(
  leaveTypeCode: string,
  leaveTypeName: string,
  availableDays: string,
  tenantId: string,
): LeaveBalance {
  return {
    leaveTypeCode,
    leaveTypeName,
    availableDays,
    unit: 'day',
    policyVersion: `att-policy-${tenantId}-v4`,
    balanceVersion: `balv_${tenantId}_${leaveTypeCode}_01JDC8A6QJ6M9N8K5F4A3C2B1D`,
    asOf: '2026-11-26T02:00:00Z',
  }
}

const ATTENDANCE_POLICIES = [
  {
    policyId: 'ap_01',
    code: 'default',
    name: '默认考勤规则',
    status: 'active',
    currentVersion: {
      versionId: 'apv_01',
      versionNo: 1,
      rules: { timezone: 'Asia/Shanghai', workdays: [1, 2, 3, 4, 5], workStart: '09:00', workEnd: '18:00' },
      effectiveFrom: '2026-01-01',
    },
    versions: [
      {
        versionId: 'apv_01',
        versionNo: 1,
        rules: { timezone: 'Asia/Shanghai', workdays: [1, 2, 3, 4, 5], workStart: '09:00', workEnd: '18:00' },
        effectiveFrom: '2026-01-01',
      },
    ],
  },
]

export const LEAVE_TYPES: LeaveType[] = [
  { code: 'annual', name: '年假', unit: 'day' },
  { code: 'sick', name: '病假', unit: 'day' },
  { code: 'personal', name: '事假', unit: 'day' },
  { code: 'marriage', name: '婚假', unit: 'day' },
]

function leaveApplication(init: Partial<LeaveApplication> & {
  applicationId: string
  applicationNumber: string
  leaveTypeCode: string
  leaveTypeName: string
  startAt: string
  endAt: string
  requestedDays: string
  status: LeaveApplication['status']
  employeeId?: string
}): LeaveApplication {
  return {
    applicationId: init.applicationId,
    applicationNumber: init.applicationNumber,
    leaveTypeCode: init.leaveTypeCode,
    leaveTypeName: init.leaveTypeName,
    startAt: init.startAt,
    endAt: init.endAt,
    requestedDays: init.requestedDays,
    reason: init.reason ?? '个人事务',
    status: init.status,
    workflowInstanceId: init.workflowInstanceId ?? null,
    workflowStartStatus: init.workflowStartStatus ?? 'started',
    workflowStartErrorCode: init.workflowStartErrorCode ?? null,
    workflowStartErrorHint: init.workflowStartErrorHint ?? null,
    version: init.version ?? 1,
    createdAt: init.createdAt ?? '2026-11-25T08:30:00Z',
    allowedActions: init.allowedActions ?? [],
    approvalSteps: init.approvalSteps ?? [],
    businessResult: init.businessResult ?? null,
  }
}

function pendingSteps(managerName: string, hrName: string): LeaveApplication['approvalSteps'] {
  return [
    {
      nodeCode: 'direct_manager',
      nodeName: '直属上级审批',
      assigneeName: managerName,
      status: 'pending',
      decidedAt: null,
      comment: null,
    },
    {
      nodeCode: 'hr_approver',
      nodeName: '人事审批',
      assigneeName: hrName,
      status: 'waiting',
      decidedAt: null,
      comment: null,
    },
  ]
}

function completedSteps(managerName: string, hrName: string, approvedAt: string): LeaveApplication['approvalSteps'] {
  return [
    {
      nodeCode: 'direct_manager',
      nodeName: '直属上级审批',
      assigneeName: managerName,
      status: 'approved',
      decidedAt: approvedAt,
      comment: '同意，注意交接。',
    },
    {
      nodeCode: 'hr_approver',
      nodeName: '人事审批',
      assigneeName: hrName,
      status: 'approved',
      decidedAt: approvedAt,
      comment: null,
    },
  ]
}

function directoryRecord(init: {
  employeeId: string
  displayName: string
  employments: EmployeeEmploymentRecord[]
  phone?: string
  email?: string
  emergencyContact?: string
  idCard?: string
  bankAccount?: string
  version?: number
}): EmployeeRecord {
  return {
    employeeId: init.employeeId,
    displayName: init.displayName,
    version: init.version ?? 1,
    employments: init.employments,
    contact: {
      phone: masked(init.phone ?? '138****0000'),
      email: masked(init.email ?? 'user@example.com'),
      emergencyContact: masked(init.emergencyContact ?? '139****0000'),
    },
    sensitive: {
      idCardNumber: masked(init.idCard ?? '110101********1234'),
      bankAccount: masked(init.bankAccount ?? '6222**** **** 8888'),
      salaryBand: hidden(),
    },
    assignments: init.employments.map((employment, index) => ({
      assignmentId: `asg_${init.employeeId}_${index + 1}`,
      departmentName: employment.departmentName,
      positionName: employment.positionName,
      managerName: index === 0 ? '陈志远' : '韩梅梅',
      effectiveFrom: employment.hiredOn,
      effectiveTo: employment.endedOn,
    })),
  }
}

function employmentRecord(init: {
  employmentId: string
  employeeNumber: string
  legalEntityId: string
  legalEntityName: string
  status: EmployeeEmploymentRecord['status']
  hiredOn: string
  endedOn?: string | null
  departmentId: string
  departmentName: string
  positionId: string
  positionName: string
}): EmployeeEmploymentRecord {
  return { ...init, endedOn: init.endedOn ?? null }
}

function task(init: Partial<WorkflowTask> & {
  taskId: string
  instanceId: string
  subjectType: string
  subjectId: string
  subjectTitle: string
  nodeName: string
  applicantName: string
  status: WorkflowTask['status']
  assigneeMembershipId: string
}): MockWorkflowTask {
  return {
    assigneeMembershipId: init.assigneeMembershipId,
    taskId: init.taskId,
    instanceId: init.instanceId,
    subjectType: init.subjectType,
    subjectId: init.subjectId,
    subjectTitle: init.subjectTitle,
    nodeName: init.nodeName,
    applicantName: init.applicantName,
    status: init.status,
    dueAt: init.dueAt ?? '2026-11-28T10:00:00Z',
    createdAt: init.createdAt ?? '2026-11-25T09:00:00Z',
    version: init.version ?? 1,
    allowedActions: init.allowedActions ?? (init.status === 'pending' ? ['approve', 'reject'] : []),
    summaryFields: init.summaryFields ?? [],
  }
}

function instance(init: Partial<WorkflowInstance> & {
  instanceId: string
  subjectType: string
  subjectId: string
  subjectTitle: string
  applicantName: string
  status: WorkflowInstance['status']
  nodes: WorkflowInstance['nodes']
}): WorkflowInstance {
  return {
    instanceId: init.instanceId,
    subjectType: init.subjectType,
    subjectId: init.subjectId,
    subjectTitle: init.subjectTitle,
    applicantName: init.applicantName,
    status: init.status,
    currentNodeName: init.currentNodeName ?? '直属上级审批',
    version: init.version ?? 1,
    startedAt: init.startedAt ?? '2026-11-25T09:00:00Z',
    nodes: init.nodes,
    allowedActions: init.allowedActions ?? [],
    summaryFields: init.summaryFields ?? [],
  }
}

function doc(init: Partial<KnowledgeDocument> & {
  documentId: string
  knowledgeBaseId: string
  knowledgeBaseName: string
  title: string
}): KnowledgeDocument {
  return {
    documentId: init.documentId,
    knowledgeBaseId: init.knowledgeBaseId,
    knowledgeBaseName: init.knowledgeBaseName,
    title: init.title,
    version: init.version ?? 1,
    status: init.status ?? 'ready',
    indexStatus: init.indexStatus ?? 'ready',
    aclSummary: init.aclSummary ?? '全员可见',
    effectiveFrom: init.effectiveFrom ?? '2026-01-01',
    effectiveTo: init.effectiveTo ?? null,
    updatedAt: init.updatedAt ?? '2026-11-20T06:00:00Z',
    failureReason: init.failureReason ?? null,
    allowedActions: init.allowedActions ?? ['replace_acl', 'upload_version'],
    fileObjectId: init.fileObjectId ?? `obj_${init.documentId}`,
    uploadUrl: null,
  }
}

function docReadyActions(): string[] {
  return ['replace_acl', 'upload_version', 'disable']
}

function auditEvent(init: Partial<AuditEvent> & {
  eventId: string
  occurredAt: string
  actorName: string
  actionCode: string
  actionLabel: string
  outcome: AuditEvent['outcome']
  summary: string
}): AuditEvent {
  return {
    eventId: init.eventId,
    occurredAt: init.occurredAt,
    actorName: init.actorName,
    actorRole: init.actorRole ?? 'HR 管理员',
    actionCode: init.actionCode,
    actionLabel: init.actionLabel,
    outcome: init.outcome,
    category: init.category ?? 'ai',
    resourceLabel: init.resourceLabel ?? '—',
    traceId: init.traceId ?? createEntityId('trace'),
    summary: init.summary,
  }
}

/* ------------------------------ 租户一：星海科技 ------------------------------ */

function seedXinghai(): TenantDataset {
  const tenantId = 't_01'
  const tenantName = '星海科技'
  const legalEntityId = 'le_01'
  const legalEntityName = '星海科技（北京）有限公司'
  const shanghaiEntityId = 'le_02'

  const departments: Department[] = [
    dept({ departmentId: 'dep_101', parentId: null, name: '总部', code: 'HQ', managerName: '王敏', headcount: 10, path: '总部' }),
    dept({ departmentId: 'dep_102', parentId: 'dep_101', name: '研发中心', code: 'RD', managerName: '陈志远', headcount: 5, path: '总部 / 研发中心' }),
    dept({ departmentId: 'dep_106', parentId: 'dep_102', name: '前端组', code: 'RD-FE', managerName: '周凯', headcount: 2, path: '总部 / 研发中心 / 前端组' }),
    dept({ departmentId: 'dep_107', parentId: 'dep_102', name: '后端组', code: 'RD-BE', managerName: '高翔', headcount: 3, path: '总部 / 研发中心 / 后端组' }),
    dept({ departmentId: 'dep_103', parentId: 'dep_101', name: '产品部', code: 'PD', managerName: '韩梅梅', headcount: 1, path: '总部 / 产品部' }),
    dept({ departmentId: 'dep_104', parentId: 'dep_101', name: '人力资源部', code: 'HR', managerName: '王敏', headcount: 2, path: '总部 / 人力资源部' }),
    dept({ departmentId: 'dep_105', parentId: 'dep_101', name: '财务部', code: 'FIN', managerName: '孙倩', headcount: 1, path: '总部 / 财务部' }),
  ]

  const positions: Position[] = [
    { positionId: 'pos_101', name: '前端工程师', code: 'FE', level: 'P5', headcount: 1, status: 'active', version: 1 },
    { positionId: 'pos_102', name: '后端工程师', code: 'BE', level: 'P6', headcount: 3, status: 'active', version: 1 },
    { positionId: 'pos_103', name: '产品经理', code: 'PM', level: 'P6', headcount: 1, status: 'active', version: 1 },
    { positionId: 'pos_104', name: 'HR 经理', code: 'HRM', level: 'M1', headcount: 1, status: 'active', version: 1 },
    { positionId: 'pos_105', name: '财务经理', code: 'FINM', level: 'M1', headcount: 1, status: 'active', version: 1 },
    { positionId: 'pos_106', name: '研发总监', code: 'RDD', level: 'M2', headcount: 1, status: 'active', version: 1 },
    { positionId: 'pos_107', name: 'HR 专员', code: 'HRS', level: 'P4', headcount: 1, status: 'active', version: 1 },
  ]

  const employees: EmployeeRecord[] = [
    directoryRecord({
      employeeId: 'emp_101',
      displayName: '王敏',
      phone: '13800000000',
      email: 'wangmin@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_101',
          employeeNumber: 'XH0001',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2023-05-10',
          departmentId: 'dep_104',
          departmentName: '人力资源部',
          positionId: 'pos_104',
          positionName: 'HR 经理',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_102',
      displayName: '李雷',
      phone: '13900000000',
      email: 'lilei@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_102',
          employeeNumber: 'XH0002',
          legalEntityId,
          legalEntityName,
          status: 'probation',
          hiredOn: '2026-09-01',
          departmentId: 'dep_107',
          departmentName: '后端组',
          positionId: 'pos_102',
          positionName: '后端工程师',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_103',
      displayName: '韩梅梅',
      phone: '13500000003',
      email: 'hanmeimei@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_103',
          employeeNumber: 'XH0003',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2024-02-19',
          departmentId: 'dep_103',
          departmentName: '产品部',
          positionId: 'pos_103',
          positionName: '产品经理',
        }),
        employmentRecord({
          employmentId: 'empl_103b',
          employeeNumber: 'XH-SH0003',
          legalEntityId: shanghaiEntityId,
          legalEntityName: '星海科技（上海）有限公司',
          status: 'active',
          hiredOn: '2025-03-01',
          departmentId: 'dep_103',
          departmentName: '产品部',
          positionId: 'pos_103',
          positionName: '产品经理',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_104',
      displayName: '张伟',
      phone: '13600000004',
      email: 'zhangwei1@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_104',
          employeeNumber: 'XH0004',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2024-07-01',
          departmentId: 'dep_106',
          departmentName: '前端组',
          positionId: 'pos_101',
          positionName: '前端工程师',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_105',
      displayName: '张伟',
      phone: '13700000005',
      email: 'zhangwei2@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_105',
          employeeNumber: 'XH0005',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2025-01-15',
          departmentId: 'dep_107',
          departmentName: '后端组',
          positionId: 'pos_102',
          positionName: '后端工程师',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_106',
      displayName: '陈志远',
      phone: '13700000000',
      email: 'chenzhiyuan@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_106',
          employeeNumber: 'XH0006',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2022-11-01',
          departmentId: 'dep_102',
          departmentName: '研发中心',
          positionId: 'pos_106',
          positionName: '研发总监',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_107',
      displayName: '周凯',
      phone: '13500000007',
      email: 'zhoukai@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_107',
          employeeNumber: 'XH0007',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2023-03-20',
          departmentId: 'dep_106',
          departmentName: '前端组',
          positionId: 'pos_101',
          positionName: '前端工程师',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_108',
      displayName: '孙倩',
      phone: '13500000008',
      email: 'sunqian@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_108',
          employeeNumber: 'XH0008',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2023-12-04',
          departmentId: 'dep_105',
          departmentName: '财务部',
          positionId: 'pos_105',
          positionName: '财务经理',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_109',
      displayName: '林晓',
      phone: '13500000009',
      email: 'linxiao@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_109',
          employeeNumber: 'XH0009',
          legalEntityId,
          legalEntityName,
          status: 'active',
          hiredOn: '2025-06-16',
          departmentId: 'dep_104',
          departmentName: '人力资源部',
          positionId: 'pos_107',
          positionName: 'HR 专员',
        }),
      ],
    }),
    directoryRecord({
      employeeId: 'emp_110',
      displayName: '高翔',
      phone: '13500000010',
      email: 'gaoxiang@xinghai.example',
      employments: [
        employmentRecord({
          employmentId: 'empl_110',
          employeeNumber: 'XH0010',
          legalEntityId,
          legalEntityName,
          status: 'leaving',
          hiredOn: '2023-08-01',
          endedOn: '2026-12-31',
          departmentId: 'dep_107',
          departmentName: '后端组',
          positionId: 'pos_102',
          positionName: '后端工程师',
        }),
      ],
    }),
  ]

  const leaveBalances = new Map<string, LeaveBalance[]>()
  for (const employee of employees) {
    leaveBalances.set(employee.employeeId, [
      balance('annual', '年假', employee.employeeId === 'emp_102' ? '8.00' : '12.00', tenantId),
      balance('sick', '病假', '5.00', tenantId),
      balance('personal', '事假', '3.00', tenantId),
      balance('marriage', '婚假', '10.00', tenantId),
    ])
  }

  const leaveApplications: LeaveApplication[] = [
    leaveApplication({
      applicationId: 'la_101',
      applicationNumber: 'LA-2026-0101',
      leaveTypeCode: 'annual',
      leaveTypeName: '年假',
      startAt: '2026-12-01T09:00:00+08:00',
      endAt: '2026-12-02T18:00:00+08:00',
      requestedDays: '2.00',
      reason: '家中有事',
      status: 'pending_approval',
      workflowInstanceId: 'wfi_101',
      createdAt: '2026-11-24T08:30:00Z',
      approvalSteps: pendingSteps('周凯', '王敏'),
      allowedActions: ['withdraw'],
    }),
    leaveApplication({
      applicationId: 'la_102',
      applicationNumber: 'LA-2026-0095',
      leaveTypeCode: 'sick',
      leaveTypeName: '病假',
      startAt: '2026-10-12T09:00:00+08:00',
      endAt: '2026-10-12T18:00:00+08:00',
      requestedDays: '1.00',
      reason: '感冒就医',
      status: 'approved',
      workflowInstanceId: 'wfi_102',
      createdAt: '2026-10-11T02:00:00Z',
      approvalSteps: completedSteps('周凯', '王敏', '2026-10-11T06:00:00Z'),
      businessResult: {
        effectiveStatus: 'approved',
        balanceUpdated: true,
        message: '已批准，余额已更新。',
      },
    }),
    leaveApplication({
      applicationId: 'la_103',
      applicationNumber: 'LA-2026-0082',
      leaveTypeCode: 'personal',
      leaveTypeName: '事假',
      startAt: '2026-09-20T09:00:00+08:00',
      endAt: '2026-09-20T18:00:00+08:00',
      requestedDays: '1.00',
      reason: '办理证件',
      status: 'rejected',
      workflowInstanceId: 'wfi_103',
      createdAt: '2026-09-18T09:00:00Z',
      approvalSteps: [
        {
          nodeCode: 'direct_manager',
          nodeName: '直属上级审批',
          assigneeName: '周凯',
          status: 'rejected',
          decidedAt: '2026-09-19T01:00:00Z',
          comment: '本周版本发布，建议改期。',
        },
        {
          nodeCode: 'hr_approver',
          nodeName: '人事审批',
          assigneeName: '王敏',
          status: 'waiting',
          decidedAt: null,
          comment: null,
        },
      ],
      businessResult: { effectiveStatus: 'rejected', balanceUpdated: false, message: '审批未通过，未占用额度。' },
    }),
    leaveApplication({
      applicationId: 'la_104',
      applicationNumber: 'LA-2026-0104',
      leaveTypeCode: 'annual',
      leaveTypeName: '年假',
      startAt: '2026-12-15T09:00:00+08:00',
      endAt: '2026-12-15T18:00:00+08:00',
      requestedDays: '1.00',
      reason: '个人事务',
      status: 'submitted',
      workflowInstanceId: null,
      workflowStartStatus: 'pending',
      createdAt: '2026-11-26T01:10:00Z',
      approvalSteps: [],
      allowedActions: ['withdraw'],
    }),
    leaveApplication({
      applicationId: 'la_105',
      applicationNumber: 'LA-2026-0102',
      leaveTypeCode: 'annual',
      leaveTypeName: '年假',
      startAt: '2026-12-08T09:00:00+08:00',
      endAt: '2026-12-09T18:00:00+08:00',
      requestedDays: '2.00',
      reason: '陪同家人就医',
      status: 'pending_approval',
      workflowInstanceId: 'wfi_105',
      createdAt: '2026-11-25T02:00:00Z',
      approvalSteps: pendingSteps('韩梅梅', '王敏'),
      allowedActions: [],
    }),
    leaveApplication({
      applicationId: 'la_106',
      applicationNumber: 'LA-2026-0076',
      leaveTypeCode: 'personal',
      leaveTypeName: '事假',
      startAt: '2026-09-01T09:00:00+08:00',
      endAt: '2026-09-01T18:00:00+08:00',
      requestedDays: '1.00',
      reason: '搬家',
      status: 'approved',
      workflowInstanceId: 'wfi_106',
      createdAt: '2026-08-30T02:00:00Z',
      approvalSteps: completedSteps('陈志远', '王敏', '2026-08-31T02:00:00Z'),
      businessResult: { effectiveStatus: 'approved', balanceUpdated: true, message: '已批准，余额已更新。' },
    }),
  ]

  const leaveOwner = new Map<string, string>([
    ['la_101', 'emp_102'],
    ['la_102', 'emp_102'],
    ['la_103', 'emp_102'],
    ['la_104', 'emp_102'],
    ['la_105', 'emp_109'],
    ['la_106', 'emp_104'],
  ])

  const workflowTasks: MockWorkflowTask[] = [
    task({
      taskId: 'wft_101',
      assigneeMembershipId: 'mem_102_mgr',
      instanceId: 'wfi_101',
      subjectType: 'leave_application',
      subjectId: 'la_101',
      subjectTitle: '李雷 · 年假 2026-12-01 至 2026-12-02',
      nodeName: '直属上级审批',
      applicantName: '李雷',
      status: 'pending',
      summaryFields: [
        { label: '假种', value: '年假' },
        { label: '期间', value: '2026-12-01 至 2026-12-02' },
        { label: '时长', value: '2.00 天' },
        { label: '可用余额', value: '8.00 天' },
      ],
    }),
    task({
      taskId: 'wft_102',
      assigneeMembershipId: 'mem_101_hr',
      instanceId: 'wfi_105',
      subjectType: 'leave_application',
      subjectId: 'la_105',
      subjectTitle: '林晓 · 年假 2026-12-08 至 2026-12-09',
      nodeName: '人事审批',
      applicantName: '林晓',
      status: 'pending',
      summaryFields: [
        { label: '假种', value: '年假' },
        { label: '期间', value: '2026-12-08 至 2026-12-09' },
        { label: '时长', value: '2.00 天' },
        { label: '直属上级', value: '韩梅梅（已同意）' },
      ],
    }),
    task({
      taskId: 'wft_103',
      assigneeMembershipId: 'mem_101_hr',
      instanceId: 'wfi_107',
      subjectType: 'onboarding_case',
      subjectId: 'case_onb_101',
      subjectTitle: '吴迪 · 入职办理 2026-12-01',
      nodeName: 'HR 审批',
      applicantName: '林晓',
      status: 'pending',
      summaryFields: [
        { label: '入职日', value: '2026-12-01' },
        { label: '法人主体', value: legalEntityName },
        { label: '部门 / 岗位', value: '产品部 / 产品经理' },
        { label: '缺件', value: '2 项' },
      ],
    }),
    task({
      taskId: 'wft_104',
      assigneeMembershipId: 'mem_102_mgr',
      instanceId: 'wfi_108',
      subjectType: 'probation_review',
      subjectId: 'case_prb_101',
      subjectTitle: '李雷 · 转正评价 2026-11-20',
      nodeName: '部门经理评价',
      applicantName: '王敏',
      status: 'approved',
      summaryFields: [
        { label: '入职日', value: '2026-09-01' },
        { label: '转正日', value: '2026-12-01' },
      ],
    }),
    task({
      taskId: 'wft_105',
      assigneeMembershipId: 'mem_102_mgr',
      instanceId: 'wfi_106',
      subjectType: 'leave_application',
      subjectId: 'la_106',
      subjectTitle: '张伟 · 事假 2026-09-01',
      nodeName: '直属上级审批',
      applicantName: '张伟',
      status: 'approved',
      summaryFields: [{ label: '期间', value: '2026-09-01' }],
    }),
    task({
      taskId: 'wft_106',
      assigneeMembershipId: 'mem_101_hr',
      instanceId: 'wfi_109',
      subjectType: 'offboarding_case',
      subjectId: 'case_off_101',
      subjectTitle: '高翔 · 离职办理 2026-12-31',
      nodeName: 'HR 审批',
      applicantName: '陈志远',
      status: 'pending',
      summaryFields: [
        { label: '离职日', value: '2026-12-31' },
        { label: '原因', value: '个人发展' },
        { label: '交接人', value: '周凯' },
      ],
    }),
  ]

  const workflowInstances = new Map<string, WorkflowInstance>([
    [
      'wfi_101',
      instance({
        instanceId: 'wfi_101',
        subjectType: 'leave_application',
        subjectId: 'la_101',
        subjectTitle: '李雷 · 年假 2026-12-01 至 2026-12-02',
        applicantName: '李雷',
        status: 'running',
        nodes: [
          { nodeCode: 'direct_manager', nodeName: '直属上级审批', state: 'pending', assigneeName: '周凯', decidedAt: null, comment: null },
          { nodeCode: 'hr_approver', nodeName: '人事审批', state: 'waiting', assigneeName: '王敏', decidedAt: null, comment: null },
        ],
        summaryFields: [
          { label: '假种', value: '年假' },
          { label: '期间', value: '2026-12-01 至 2026-12-02' },
          { label: '时长', value: '2.00 天' },
        ],
      }),
    ],
    [
      'wfi_102',
      instance({
        instanceId: 'wfi_102',
        subjectType: 'leave_application',
        subjectId: 'la_102',
        subjectTitle: '李雷 · 病假 2026-10-12',
        applicantName: '李雷',
        status: 'completed',
        currentNodeName: '已完成',
        nodes: [
          { nodeCode: 'direct_manager', nodeName: '直属上级审批', state: 'approved', assigneeName: '周凯', decidedAt: '2026-10-11T06:00:00Z', comment: '同意' },
          { nodeCode: 'hr_approver', nodeName: '人事审批', state: 'approved', assigneeName: '王敏', decidedAt: '2026-10-11T07:00:00Z', comment: null },
        ],
      }),
    ],
    [
      'wfi_103',
      instance({
        instanceId: 'wfi_103',
        subjectType: 'leave_application',
        subjectId: 'la_103',
        subjectTitle: '李雷 · 事假 2026-09-20',
        applicantName: '李雷',
        status: 'rejected',
        currentNodeName: '已驳回',
        nodes: [
          { nodeCode: 'direct_manager', nodeName: '直属上级审批', state: 'rejected', assigneeName: '周凯', decidedAt: '2026-09-19T01:00:00Z', comment: '本周版本发布，建议改期。' },
          { nodeCode: 'hr_approver', nodeName: '人事审批', state: 'waiting', assigneeName: '王敏', decidedAt: null, comment: null },
        ],
      }),
    ],
    [
      'wfi_105',
      instance({
        instanceId: 'wfi_105',
        subjectType: 'leave_application',
        subjectId: 'la_105',
        subjectTitle: '林晓 · 年假 2026-12-08 至 2026-12-09',
        applicantName: '林晓',
        status: 'running',
        currentNodeName: '人事审批',
        nodes: [
          { nodeCode: 'direct_manager', nodeName: '直属上级审批', state: 'approved', assigneeName: '韩梅梅', decidedAt: '2026-11-25T06:00:00Z', comment: '同意' },
          { nodeCode: 'hr_approver', nodeName: '人事审批', state: 'pending', assigneeName: '王敏', decidedAt: null, comment: null },
        ],
        summaryFields: [
          { label: '假种', value: '年假' },
          { label: '期间', value: '2026-12-08 至 2026-12-09' },
          { label: '时长', value: '2.00 天' },
        ],
      }),
    ],
    [
      'wfi_106',
      instance({
        instanceId: 'wfi_106',
        subjectType: 'leave_application',
        subjectId: 'la_106',
        subjectTitle: '张伟 · 事假 2026-09-01',
        applicantName: '张伟',
        status: 'completed',
        nodes: [
          { nodeCode: 'direct_manager', nodeName: '直属上级审批', state: 'approved', assigneeName: '陈志远', decidedAt: '2026-08-31T02:00:00Z', comment: null },
          { nodeCode: 'hr_approver', nodeName: '人事审批', state: 'approved', assigneeName: '王敏', decidedAt: '2026-08-31T03:00:00Z', comment: null },
        ],
      }),
    ],
    [
      'wfi_107',
      instance({
        instanceId: 'wfi_107',
        subjectType: 'onboarding_case',
        subjectId: 'case_onb_101',
        subjectTitle: '吴迪 · 入职办理 2026-12-01',
        applicantName: '林晓',
        status: 'running',
        currentNodeName: 'HR 审批',
        nodes: [
          { nodeCode: 'hr_approval', nodeName: 'HR 审批', state: 'pending', assigneeName: '王敏', decidedAt: null, comment: null },
        ],
        summaryFields: [{ label: '入职日', value: '2026-12-01' }],
      }),
    ],
    [
      'wfi_108',
      instance({
        instanceId: 'wfi_108',
        subjectType: 'probation_review',
        subjectId: 'case_prb_101',
        subjectTitle: '李雷 · 转正评价 2026-11-20',
        applicantName: '王敏',
        status: 'completed',
        nodes: [
          { nodeCode: 'manager_review', nodeName: '部门经理评价', state: 'approved', assigneeName: '陈志远', decidedAt: '2026-11-21T02:00:00Z', comment: '评价通过' },
          { nodeCode: 'hr_review', nodeName: 'HR 复核', state: 'approved', assigneeName: '王敏', decidedAt: '2026-11-21T03:00:00Z', comment: null },
        ],
      }),
    ],
    [
      'wfi_109',
      instance({
        instanceId: 'wfi_109',
        subjectType: 'offboarding_case',
        subjectId: 'case_off_101',
        subjectTitle: '高翔 · 离职办理 2026-12-31',
        applicantName: '陈志远',
        status: 'running',
        currentNodeName: 'HR 审批',
        nodes: [
          { nodeCode: 'manager_review', nodeName: '部门经理确认', state: 'approved', assigneeName: '陈志远', decidedAt: '2026-11-20T02:00:00Z', comment: null },
          { nodeCode: 'hr_approval', nodeName: 'HR 审批', state: 'pending', assigneeName: '王敏', decidedAt: null, comment: null },
        ],
      }),
    ],
  ])

  const knowledgeBases: KnowledgeBase[] = [
    { knowledgeBaseId: 'kb_101', name: '人力资源制度', description: '员工手册、假勤与薪酬制度', documentCount: 3, visibility: '全员' },
    { knowledgeBaseId: 'kb_102', name: '考勤与假期', description: '年假、病假、调休规则', documentCount: 2, visibility: '全员' },
    { knowledgeBaseId: 'kb_103', name: 'IT 指南', description: '账号、设备与安全规范', documentCount: 1, visibility: 'IT 与技术部门' },
  ]

  const documents: KnowledgeDocument[] = [
    doc({
      documentId: 'doc_101',
      knowledgeBaseId: 'kb_101',
      knowledgeBaseName: '人力资源制度',
      title: '员工手册 2026 版',
      version: 3,
      status: 'ready',
      indexStatus: 'ready',
      aclSummary: '全员可见',
      effectiveFrom: '2026-01-01',
      updatedAt: '2026-11-18T06:00:00Z',
      allowedActions: docReadyActions(),
    }),
    doc({
      documentId: 'doc_102',
      knowledgeBaseId: 'kb_102',
      knowledgeBaseName: '考勤与假期',
      title: '年假与调休管理办法',
      version: 2,
      status: 'processing',
      indexStatus: 'indexing',
      aclSummary: '全员可见',
      effectiveFrom: '2026-12-01',
      updatedAt: '2026-11-26T01:00:00Z',
      allowedActions: ['replace_acl', 'disable'],
    }),
    doc({
      documentId: 'doc_103',
      knowledgeBaseId: 'kb_101',
      knowledgeBaseName: '人力资源制度',
      title: '差旅报销制度',
      version: 1,
      status: 'failed',
      indexStatus: 'failed',
      aclSummary: '财务部、HR 可见',
      effectiveFrom: '2026-11-01',
      updatedAt: '2026-11-22T03:00:00Z',
      failureReason: '文件已加密，无法解析文本内容。',
      allowedActions: ['retry', 'replace_acl'],
    }),
    doc({
      documentId: 'doc_104',
      knowledgeBaseId: 'kb_102',
      knowledgeBaseName: '考勤与假期',
      title: '请假操作指引',
      version: 1,
      status: 'ready',
      indexStatus: 'ready',
      aclSummary: '全员可见',
      effectiveFrom: '2026-06-01',
      updatedAt: '2026-11-10T08:00:00Z',
      allowedActions: docReadyActions(),
    }),
    doc({
      documentId: 'doc_105',
      knowledgeBaseId: 'kb_101',
      knowledgeBaseName: '人力资源制度',
      title: '薪酬保密制度',
      version: 1,
      status: 'queued',
      indexStatus: 'pending',
      aclSummary: 'HR 与部门经理可见',
      effectiveFrom: '2026-12-15',
      updatedAt: '2026-11-26T02:00:00Z',
      allowedActions: ['replace_acl'],
    }),
  ]

  const citations = new Map<string, Citation & { revoked: boolean }>()
  const cite = (citation: Citation, revoked = false): [string, Citation & { revoked: boolean }] => [
    citation.citationId,
    { ...citation, revoked },
  ]
  citations.set(
    ...cite({
      citationId: 'cite_101',
      documentId: 'doc_101',
      documentVersion: 3,
      title: '员工手册 2026 版',
      section: '4.2 年假与结转',
      page: 18,
      excerpt: '员工年假当年度未休完的部分，可在次年 3 月 31 日前结转使用，逾期未使用部分自动失效。',
      effectiveFrom: '2026-01-01',
    }),
  )
  citations.set(
    ...cite({
      citationId: 'cite_102',
      documentId: 'doc_104',
      documentVersion: 1,
      title: '请假操作指引',
      section: '提交与审批',
      page: 3,
      excerpt: '请假申请需先预览时长与余额，确认后提交；直属上级审批通过后转人事审批。',
      effectiveFrom: '2026-06-01',
    }),
  )
  citations.set(
    ...cite(
      {
        citationId: 'cite_103',
        documentId: 'doc_103',
        documentVersion: 1,
        title: '差旅报销制度',
        section: '3.1 报销时限',
        page: 6,
        excerpt: '差旅费用应在出差结束后 15 个工作日内提交报销申请。',
        effectiveFrom: '2026-11-01',
      },
      true,
    ),
  )

  const cases: LifecycleCase[] = [
    {
      caseId: 'case_onb_101',
      caseType: 'onboarding',
      status: 'pending_approval',
      employeeId: 'emp_111',
      employeeName: '吴迪',
      effectiveOn: '2026-12-01',
      ownerName: '林晓',
      workflowInstanceId: 'wfi_107',
      missingItems: ['身份证复印件', '学历证明'],
      checklist: [
        { code: 'profile', label: '员工档案已建立', done: true, required: true },
        { code: 'employment', label: '用工关系已录入', done: true, required: true },
        { code: 'assignment', label: '任职关系已录入', done: true, required: true },
        { code: 'id_card', label: '身份证复印件', done: false, required: true },
        { code: 'education', label: '学历证明', done: false, required: true },
        { code: 'contract', label: '劳动合同已签署', done: true, required: true },
      ],
      updatedAt: '2026-11-25T09:00:00Z',
      version: 2,
      allowedActions: ['update_case', 'submit_workflow'],
      summaryFields: [
        { label: '法人主体', value: legalEntityName },
        { label: '部门 / 岗位', value: '产品部 / 产品经理' },
        { label: '经办人', value: '林晓' },
      ],
    },
    {
      caseId: 'case_prb_101',
      caseType: 'probation',
      status: 'approved',
      employeeId: 'emp_102',
      employeeName: '李雷',
      effectiveOn: '2026-12-01',
      ownerName: '陈志远',
      workflowInstanceId: 'wfi_108',
      missingItems: [],
      checklist: [
        { code: 'self_review', label: '本人述职已提交', done: true, required: true },
        { code: 'manager_review', label: '部门经理评价', done: true, required: true },
        { code: 'hr_review', label: 'HR 复核', done: true, required: true },
      ],
      updatedAt: '2026-11-21T03:00:00Z',
      version: 3,
      allowedActions: ['complete_case'],
      summaryFields: [
        { label: '入职日', value: '2026-09-01' },
        { label: '转正日', value: '2026-12-01' },
        { label: '部门 / 岗位', value: '后端组 / 后端工程师' },
      ],
    },
    {
      caseId: 'case_off_101',
      caseType: 'offboarding',
      status: 'pending_approval',
      employeeId: 'emp_110',
      employeeName: '高翔',
      effectiveOn: '2026-12-31',
      ownerName: '王敏',
      workflowInstanceId: 'wfi_109',
      missingItems: ['工作交接清单'],
      checklist: [
        { code: 'handover', label: '工作交接清单', done: false, required: true },
        { code: 'assets', label: '设备归还', done: true, required: true },
        { code: 'account', label: '账号回收', done: false, required: true },
      ],
      updatedAt: '2026-11-24T02:00:00Z',
      version: 1,
      allowedActions: ['update_case'],
      summaryFields: [
        { label: '离职日', value: '2026-12-31' },
        { label: '原因', value: '个人发展' },
        { label: '交接人', value: '周凯' },
      ],
    },
    {
      caseId: 'case_onb_102',
      caseType: 'onboarding',
      status: 'draft',
      employeeId: 'emp_112',
      employeeName: '郑好',
      effectiveOn: '2026-12-15',
      ownerName: '林晓',
      workflowInstanceId: null,
      missingItems: ['员工档案', '用工关系', '任职关系', '劳动合同'],
      checklist: [
        { code: 'profile', label: '员工档案已建立', done: false, required: true },
        { code: 'employment', label: '用工关系已录入', done: false, required: true },
        { code: 'assignment', label: '任职关系已录入', done: false, required: true },
        { code: 'contract', label: '劳动合同已签署', done: false, required: true },
      ],
      updatedAt: '2026-11-25T08:00:00Z',
      version: 1,
      allowedActions: ['update_case', 'submit_workflow'],
      summaryFields: [
        { label: '法人主体', value: legalEntityName },
        { label: '部门 / 岗位', value: '前端组 / 前端工程师' },
      ],
    },
    {
      caseId: 'case_off_102',
      caseType: 'offboarding',
      status: 'blocked',
      employeeId: 'emp_104',
      employeeName: '张伟',
      effectiveOn: '2027-01-15',
      ownerName: '王敏',
      workflowInstanceId: null,
      missingItems: ['审批人配置'],
      checklist: [
        { code: 'handover', label: '工作交接清单', done: true, required: true },
        { code: 'assets', label: '设备归还', done: false, required: true },
      ],
      updatedAt: '2026-11-23T02:00:00Z',
      version: 1,
      allowedActions: ['update_case'],
      summaryFields: [
        { label: '离职日', value: '2027-01-15' },
        { label: '阻塞原因', value: '直属上级未配置，流程无法启动' },
      ],
    },
  ]

  const members: Member[] = [
    {
      membershipId: 'mem_101_hr',
      displayName: '王敏',
      phone: masked('138****0000'),
      email: masked('wangmin@xinghai.example'),
      roles: [{ roleId: 'role_hr_admin', name: 'HR 管理员' }],
      status: 'active',
      employeeId: 'emp_101',
      joinedAt: '2023-05-10',
      version: 1,
    },
    {
      membershipId: 'mem_102_mgr',
      displayName: '陈志远',
      phone: masked('137****0000'),
      email: masked('chenzhiyuan@xinghai.example'),
      roles: [{ roleId: 'role_manager', name: '部门经理' }],
      status: 'active',
      employeeId: 'emp_106',
      joinedAt: '2022-11-01',
      version: 1,
    },
    {
      membershipId: 'mem_103_emp',
      displayName: '李雷',
      phone: masked('139****0000'),
      email: masked('lilei@xinghai.example'),
      roles: [{ roleId: 'role_employee', name: '普通员工' }],
      status: 'active',
      employeeId: 'emp_102',
      joinedAt: '2026-09-01',
      version: 1,
    },
    {
      membershipId: 'mem_104_hrs',
      displayName: '林晓',
      phone: masked('135****0009'),
      email: masked('linxiao@xinghai.example'),
      roles: [{ roleId: 'role_hr_specialist', name: 'HR 专员' }],
      status: 'active',
      employeeId: 'emp_109',
      joinedAt: '2025-06-16',
      version: 1,
    },
    {
      membershipId: 'mem_105_fin',
      displayName: '孙倩',
      phone: masked('135****0008'),
      email: masked('sunqian@xinghai.example'),
      roles: [{ roleId: 'role_employee', name: '普通员工' }],
      status: 'active',
      employeeId: 'emp_108',
      joinedAt: '2023-12-04',
      version: 1,
    },
    {
      membershipId: 'mem_106_invited',
      displayName: '韩梅梅',
      phone: masked('135****0003'),
      email: masked('hanmeimei@xinghai.example'),
      roles: [{ roleId: 'role_employee', name: '普通员工' }],
      status: 'invited',
      employeeId: 'emp_103',
      joinedAt: '2026-11-20',
      version: 1,
    },
  ]

  const roles: Role[] = [
    role({
      roleId: 'role_owner',
      code: 'sys_owner',
      name: '企业所有者',
      description: '企业配置、订阅与授权经营指标',
      system: true,
      permissionCodes: HR_CAPABILITIES,
      memberCount: 0,
    }),
    role({
      roleId: 'role_admin',
      code: 'sys_admin',
      name: '企业管理员',
      description: '组织设置、成员、角色与流程配置',
      system: true,
      permissionCodes: HR_CAPABILITIES,
      memberCount: 0,
    }),
    role({
      roleId: 'role_hr_admin',
      code: 'sys_hr_admin',
      name: 'HR 管理员',
      description: '负责授权业务域与人事审批',
      system: true,
      permissionCodes: HR_CAPABILITIES,
      memberCount: 1,
    }),
    role({
      roleId: 'role_manager',
      code: 'sys_manager',
      name: '部门经理',
      description: '授权团队人员与分配给自己的审批',
      system: true,
      permissionCodes: MANAGER_CAPABILITIES,
      memberCount: 1,
    }),
    role({
      roleId: 'role_employee',
      code: 'sys_employee',
      name: '普通员工',
      description: '本人档案、假勤与可见制度',
      system: true,
      permissionCodes: SELF_CAPABILITIES,
      memberCount: 3,
    }),
    role({
      roleId: 'role_hr_specialist',
      code: 'sys_hr_specialist',
      name: 'HR 专员',
      description: '按分配职责办理人事业务',
      system: false,
      permissionCodes: HR_SPECIALIST_CAPABILITIES,
      memberCount: 1,
    }),
  ]

  const aiSettings: AiTenantSettings = {
    modelConfigId: 'model_cfg_approved_01',
    modelName: '已批准模型 · 企业版',
    features: [
      { code: 'policy_qa', name: '制度问答（RAG）', enabled: true },
      { code: 'business_query', name: '本人业务查询', enabled: true },
      { code: 'leave_draft', name: '请假草稿与确认提交', enabled: true },
      { code: 'approval_assist', name: '审批辅助摘要', enabled: false },
    ],
    allowedDataCategories: ['public_policy', 'leave_balance', 'org_directory'],
    version: 4,
  }

  const auditEvents: AuditEvent[] = [
    auditEvent({
      eventId: 'aud_101',
      occurredAt: '2026-11-26T02:10:00Z',
      actorName: '李雷',
      actorRole: '普通员工',
      actionCode: 'ai.run.completed',
      actionLabel: 'AI Run 完成',
      outcome: 'success',
      category: 'ai',
      resourceLabel: 'run_101',
      summary: '查询年假余额并预览 12 月 1-2 日请假，返回余额 8.00 天。',
    }),
    auditEvent({
      eventId: 'aud_102',
      occurredAt: '2026-11-26T01:30:00Z',
      actorName: '李雷',
      actorRole: '普通员工',
      actionCode: 'ai.confirmation.required',
      actionLabel: 'AI 动作待确认',
      outcome: 'success',
      category: 'ai',
      resourceLabel: 'run_102',
      summary: '生成请假提交确认卡，数据范围：本人假期余额。',
    }),
    auditEvent({
      eventId: 'aud_103',
      occurredAt: '2026-11-25T09:12:00Z',
      actorName: '王敏',
      actorRole: 'HR 管理员',
      actionCode: 'workflow.task.approved',
      actionLabel: '审批通过',
      outcome: 'success',
      category: 'workflow',
      resourceLabel: 'wft_102',
      summary: '人事审批通过林晓的年假申请，结论已回写考勤领域。',
    }),
    auditEvent({
      eventId: 'aud_104',
      occurredAt: '2026-11-25T06:02:00Z',
      actorName: '周凯',
      actorRole: '部门经理',
      actionCode: 'workflow.task.rejected',
      actionLabel: '审批驳回',
      outcome: 'success',
      category: 'workflow',
      resourceLabel: 'wft_103',
      summary: '驳回入职办理：缺少学历证明。',
    }),
    auditEvent({
      eventId: 'aud_105',
      occurredAt: '2026-11-24T11:40:00Z',
      actorName: '林晓',
      actorRole: 'HR 专员',
      actionCode: 'knowledge.document.upload',
      actionLabel: '知识文档上传',
      outcome: 'success',
      category: 'knowledge',
      resourceLabel: 'doc_101',
      summary: '上传《员工手册 V3》，等待解析、切片与索引完成。',
    }),
    auditEvent({
      eventId: 'aud_106',
      occurredAt: '2026-11-24T09:05:00Z',
      actorName: '李雷',
      actorRole: '普通员工',
      actionCode: 'employee.sensitive.read',
      actionLabel: '敏感字段读取被拒绝',
      outcome: 'denied',
      category: 'employee',
      resourceLabel: 'emp_104',
      summary: '越权读取他人档案字段被服务端拒绝。',
    }),
  ]

  const conversations: AiConversation[] = [
    {
      conversationId: 'conv_101',
      title: '查询年假余额并预览请假',
      updatedAt: '2026-11-26T02:10:00Z',
      runCount: 1,
    },
  ]

  const messages = new Map<string, AiMessage[]>([
    [
      'conv_101',
      [
        {
          messageId: 'msg_101',
          role: 'user',
          content: '查询我的年假余额，并预览下周一到周二的请假申请。',
          createdAt: '2026-11-26T02:09:00Z',
        },
        {
          messageId: 'msg_102',
          role: 'assistant',
          content: '你的年假当前可用 8.00 天。已生成 12 月 1 日到 12 月 2 日的请假预览，请确认后提交。',
          createdAt: '2026-11-26T02:10:00Z',
        },
      ],
    ],
  ])

  const runs = new Map<string, MockRun>()
  const memories: AiMemory[] = [
    {
      memoryId: 'mem_pref_101',
      key: 'report_language',
      value: 'zh-CN',
      consentedAt: '2026-11-01T02:00:00Z',
      updatedAt: '2026-11-01T02:00:00Z',
    },
  ]

  return {
    tenantId,
    tenantName,
    departments,
    positions,
    employees,
    leaveTypes: LEAVE_TYPES,
    attendancePolicies: ATTENDANCE_POLICIES,
    leaveBalances,
    leaveApplications,
    leaveOwner,
    workflowTasks,
    workflowInstances,
    knowledgeBases,
    documents,
    citations,
    cases,
    members,
    roles,
    aiSettings,
    auditEvents,
    conversations,
    messages,
    runs,
    memories,
    requisitions: [
      {
        requisitionId: 'req_seed_01',
        requisitionNo: 'REQ-2026-001',
        departmentId: 'dept_101',
        departmentName: '研发中心',
        headcount: 2,
        targetStartOn: '2026-12-01',
        salaryRange: '20000 - 30000',
        currency: 'CNY',
        requirements: '五年以上后端经验',
        status: 'open',
        allowedActions: [],
        createdAt: '2026-11-01T02:00:00Z',
      },
    ],
    candidates: [
      {
        candidateId: 'cand_seed_01',
        candidateNo: 'CAND-2026-001',
        fullName: '张三',
        phone: '13800001234',
        email: 'zhangsan@example.com',
        currentCompany: '某科技',
        currentTitle: '后端工程师',
        sourceCode: 'referral',
        status: 'active',
        createdAt: '2026-11-02T02:00:00Z',
      },
    ],
    recruitmentApplications: [
      {
        applicationId: 'app_seed_01',
        applicationNo: 'APP-2026-001',
        candidateId: 'cand_seed_01',
        candidateName: '张三',
        requisitionId: 'req_seed_01',
        openingId: 'job_seed_01',
        stage: 'interview',
        status: 'active',
        appliedAt: '2026-11-03T02:00:00Z',
        allowedActions: ['advance:offer', 'advance:rejected'],
        createdAt: '2026-11-03T02:00:00Z',
      },
    ],
    payrollPeriods: [
      {
        periodId: 'pp_seed_01',
        year: 2026,
        month: 11,
        periodStart: '2026-11-01',
        periodEnd: '2026-11-30',
        payDate: null,
        status: 'open',
        latestRunId: null,
        createdAt: '2026-11-15T02:00:00Z',
      },
    ],
    performanceCycles: [
      {
        cycleId: 'pcy_seed_01',
        code: '2026Q4',
        name: '2026 年第四季度',
        cycleType: 'quarterly',
        startsOn: '2026-10-01',
        endsOn: '2026-12-31',
        status: 'open',
        reviewCount: 1,
        allowedActions: [],
        createdAt: '2026-10-01T02:00:00Z',
      },
    ],
    trainingCourses: [
      {
        courseId: 'trn_seed_01',
        courseCode: 'SEC101',
        title: '信息安全基础',
        description: '全员必修',
        deliveryType: 'online',
        durationMinutes: 90,
        status: 'active',
        sessionCount: 1,
        allowedActions: [],
        createdAt: '2026-11-10T02:00:00Z',
      },
    ],
    notifications: [
      {
        notificationId: 'ntf_seed_01',
        templateCode: 'workflow.task.assigned',
        title: '你有新的审批待办',
        body: '有一笔请假申请等待你审批，请及时处理。',
        status: 'sent',
        businessRefType: 'workflow_task',
        businessRefId: 'wtask_seed_01',
        deepLink: null,
        readAt: null,
        createdAt: '2026-11-26T02:00:00Z',
      },
    ],
    performanceGoals: [
      { goalId: 'pgoal_1', title: '交付招聘系统核心流程', status: 'draft' },
      { goalId: 'pgoal_2', title: '单元测试覆盖率提升到 70%', status: 'draft' },
    ],
    attendanceDailyResults: [
      {
        resultId: 'adr_seed_01',
        employmentId: 'empl_101',
        workDate: '2026-11-25',
        scheduledMinutes: 480,
        workedMinutes: 475,
        lateMinutes: 5,
        earlyLeaveMinutes: 0,
        absenceMinutes: 0,
        status: 'late',
      },
      {
        resultId: 'adr_seed_02',
        employmentId: 'empl_101',
        workDate: '2026-11-26',
        scheduledMinutes: 480,
        workedMinutes: 480,
        lateMinutes: 0,
        earlyLeaveMinutes: 0,
        absenceMinutes: 0,
        status: 'normal',
      },
    ],
    invoices: [
      {
        invoiceId: 'inv_seed_01',
        tenantId: 't_01',
        invoiceNo: 'INV-202611-1',
        periodStart: '2026-11-01',
        periodEnd: '2026-11-30',
        status: 'issued',
        planCode: 'pro',
        planAmountCents: 29900,
        aiRuns: 42,
        aiTokens: 1200000,
        aiAmountCents: 400,
        totalAmountCents: 30300,
        currency: 'CNY',
        issuedAt: '2026-12-01T00:00:00Z',
      },
    ],
    workflowTemplates: {
      leave_application: {
        templateCode: 'leave_application',
        name: '请假审批',
        versionNo: 1,
        nodes: [
          { code: 'direct_manager', name: '直属上级审批', assigneeType: 'direct_manager', dueInHours: 48 },
          { code: 'hr_approver', name: '人事审批', assigneeType: 'permission', permissionCode: 'attendance.leave.approve', dueInHours: 48 },
        ],
        allowedActions: ['configure'],
      },
    },
    billingSubscription: {
      subscriptionId: 'sub_seed_01',
      tenantId: 't_01',
      planId: 'plan_2',
      planCode: 'pro',
      planName: '专业版',
      seatQuota: 100,
      aiRunsPerMonth: 2000,
      aiTokenQuota: 5000000,
      status: 'active',
      startsOn: '2026-01-01',
      endsOn: '2026-12-31',
      renewalMode: 'manual',
      version: 1,
      allowedActions: ['renew'],
      createdAt: '2026-01-01T00:00:00Z',
    },
  }
}

/* ------------------------------ 租户二：云杉医疗 ------------------------------ */

function seedYunfan(): TenantDataset {
  const tenantId = 't_02'
  const tenantName = '云杉医疗'

  const departments: Department[] = [
    { departmentId: 'dep_root', parentId: null, name: '总部', code: 'HQ', managerName: '赵海', headcount: 3, path: '总部', status: 'active', version: 1 },
    { departmentId: 'dep_ops', parentId: 'dep_root', name: '运营部', code: 'OPS', managerName: '赵海', headcount: 2, path: '总部 / 运营部', status: 'active', version: 1 },
  ]

  const positions: Position[] = [
    { positionId: 'pos_201', name: '运营主管', code: 'OPS-01', level: 'P5', headcount: 1, status: 'active', version: 1 },
  ]

  const employees: EmployeeRecord[] = [
    {
      employeeId: 'emp_201',
      displayName: '赵海',
      version: 1,
      employments: [
        {
          employmentId: 'empl_201',
          employeeNumber: 'YF-0001',
          legalEntityId: 'le_201',
          legalEntityName: '云杉医疗（上海）有限公司',
          status: 'active',
          hiredOn: '2024-03-01',
          endedOn: null,
          departmentId: 'dep_ops',
          departmentName: '运营部',
          positionId: 'pos_201',
          positionName: '运营主管',
        },
      ],
      contact: {
        phone: masked('136****0001'),
        email: masked('zhaohai@yunshan.example'),
        emergencyContact: masked('136****0002'),
      },
      sensitive: {
        idCardNumber: masked('310***********0000'),
        bankAccount: masked('6222********0000'),
        salaryBand: { value: '未授权', masked: true },
      },
      assignments: [],
    },
  ]

  const leaveBalances = new Map<string, LeaveBalance[]>()
  for (const employee of employees) {
    leaveBalances.set(employee.employeeId, [
      balance('annual', '年假', '10.00', tenantId),
      balance('sick', '病假', '5.00', tenantId),
      balance('personal', '事假', '3.00', tenantId),
    ])
  }

  const roles: Role[] = [
    role({ roleId: 'role_owner', code: 'sys_owner', name: '企业所有者', description: '企业配置、订阅与授权经营指标', system: true, permissionCodes: HR_CAPABILITIES, memberCount: 1 }),
    role({ roleId: 'role_admin', code: 'sys_admin', name: '企业管理员', description: '组织设置、成员、角色与流程配置', system: true, permissionCodes: HR_CAPABILITIES, memberCount: 0 }),
    role({ roleId: 'role_hr_admin', code: 'sys_hr_admin', name: 'HR 管理员', description: '负责授权业务域与人事审批', system: true, permissionCodes: HR_CAPABILITIES, memberCount: 0 }),
    role({ roleId: 'role_manager', code: 'sys_manager', name: '部门经理', description: '授权团队人员与分配给自己的审批', system: true, permissionCodes: MANAGER_CAPABILITIES, memberCount: 0 }),
    role({ roleId: 'role_employee', code: 'sys_employee', name: '普通员工', description: '本人档案、假勤与可见制度', system: true, permissionCodes: SELF_CAPABILITIES, memberCount: 1 }),
  ]

  const members: Member[] = [
    {
      membershipId: 'mem_201_owner',
      displayName: '赵海',
      phone: masked('136****0001'),
      email: masked('zhaohai@yunshan.example'),
      roles: [{ roleId: 'role_owner', name: '企业所有者' }],
      status: 'active',
      employeeId: 'emp_201',
      joinedAt: '2024-03-01',
      version: 1,
    },
  ]

  return {
    tenantId,
    tenantName,
    departments,
    positions,
    employees,
    leaveTypes: LEAVE_TYPES,
    attendancePolicies: ATTENDANCE_POLICIES,
    leaveBalances,
    leaveApplications: [],
    leaveOwner: new Map(),
    workflowTasks: [],
    workflowInstances: new Map(),
    knowledgeBases: [],
    documents: [],
    citations: new Map(),
    cases: [],
    members,
    roles,
    aiSettings: {
      modelConfigId: 'model_cfg_approved_01',
      modelName: '已批准模型 · 企业版',
      features: [
        { code: 'policy_qa', name: '制度问答（RAG）', enabled: true },
        { code: 'business_query', name: '本人业务查询', enabled: true },
      ],
      allowedDataCategories: ['public_policy', 'org_directory'],
      version: 1,
    },
    auditEvents: [],
    conversations: [],
    messages: new Map(),
    runs: new Map(),
    memories: [],
    notifications: [],
  }
}

/* ------------------------------ 权限目录与初始数据库 ------------------------------ */

const ALL_TENANT_CAPABILITIES = [...new Set([...HR_CAPABILITIES, ...MANAGER_CAPABILITIES, ...HR_SPECIALIST_CAPABILITIES])]

const CAPABILITY_LABELS: Record<string, string> = {
  'employee.self.read': '查看本人档案',
  'attendance.leave.read_self': '查看本人假期余额',
  'attendance.leave.create_self': '预览与提交本人请假',
  'ai.use': '使用 AI 工作台',
  'ai.memory.manage': '管理本人偏好记忆',
  'workflow.task.read': '查看待办任务',
  'knowledge.document.read': '阅读授权制度文档',
  'employee.profile.read': '查看员工目录',
  'employee.profile.write': '维护员工档案',
  'employee.lifecycle.read': '查看入转离办理',
  'employee.lifecycle.manage': '办理入转离',
  'org.department.read': '查看组织部门',
  'org.department.write': '维护组织部门',
  'org.position.read': '查看岗位目录',
  'org.position.write': '维护岗位目录',
  'workflow.instance.read': '查看流程实例',
  'attendance.leave.approve': '审批请假',
  'knowledge.document.write': '上传与撤权制度文档',
  'tenant.member.write': '管理企业成员',
  'tenant.role.write': '管理角色与数据范围',
  'tenant.ai_config.write': '管理 AI 配置',
  'ai.audit.read': '查看脱敏审计',
  'platform.tenant.read': '查看租户状态',
  'platform.usage.read': '查看用量指标',
}

function capabilityItem(code: string, category: string, grantable: boolean): PermissionCatalogItem {
  return { code, name: CAPABILITY_LABELS[code] ?? code, category, grantable }
}

const PERMISSION_CATALOG: PermissionCatalogItem[] = [
  ...SELF_CAPABILITIES.map((code) => capabilityItem(code, '员工自助', false)),
  ...ALL_TENANT_CAPABILITIES.filter((code) => !SELF_CAPABILITIES.includes(code)).map((code) =>
    capabilityItem(code, '企业管理', true),
  ),
  ...PLATFORM_CAPABILITIES.map((code) => capabilityItem(code, '平台运营', false)),
]

function tenantMembership(init: {
  tenantId: string
  tenantName: string
  membershipId: string
  displayName: string
  roleCodes: string[]
  capabilityCodes: string[]
  employeeId: string | null
}): MockMembership {
  return {
    ...init,
    status: 'active',
    modules: ['ai', 'people', 'workflow', 'knowledge', 'settings'],
    policyVersion: 'policy-' + init.tenantId + '-v4',
  }
}

const USERS: MockUser[] = [
  {
    userId: 'user_hr',
    phone: '13800000000',
    password: 'aihr-demo',
    displayName: '王敏',
    email: 'wangmin@xinghai.example',
    isPlatformAdmin: false,
    platformCapabilities: [],
    memberships: [
      tenantMembership({ tenantId: 't_01', tenantName: '星海科技', membershipId: 'mem_101_hr', displayName: '王敏 · HR 管理员', roleCodes: ['sys_hr_admin'], capabilityCodes: [...HR_CAPABILITIES], employeeId: 'emp_101' }),
      tenantMembership({ tenantId: 't_02', tenantName: '云杉医疗', membershipId: 'mem_202_hr', displayName: '王敏 · 企业管理员', roleCodes: ['sys_admin'], capabilityCodes: [...HR_CAPABILITIES], employeeId: null }),
    ],
  },
  {
    userId: 'user_employee',
    phone: '13900000000',
    password: 'aihr-demo',
    displayName: '李雷',
    email: 'lilei@xinghai.example',
    isPlatformAdmin: false,
    platformCapabilities: [],
    memberships: [
      tenantMembership({ tenantId: 't_01', tenantName: '星海科技', membershipId: 'mem_103_emp', displayName: '李雷 · 普通员工', roleCodes: ['sys_employee'], capabilityCodes: [...SELF_CAPABILITIES], employeeId: 'emp_102' }),
    ],
  },
  {
    userId: 'user_manager',
    phone: '13700000000',
    password: 'aihr-demo',
    displayName: '陈志远',
    email: 'chenzhiyuan@xinghai.example',
    isPlatformAdmin: false,
    platformCapabilities: [],
    memberships: [
      tenantMembership({ tenantId: 't_01', tenantName: '星海科技', membershipId: 'mem_102_mgr', displayName: '陈志远 · 部门经理', roleCodes: ['sys_manager'], capabilityCodes: [...MANAGER_CAPABILITIES], employeeId: 'emp_106' }),
    ],
  },
  {
    userId: 'user_hrs',
    phone: '13500000009',
    password: 'aihr-demo',
    displayName: '林晓',
    email: 'linxiao@xinghai.example',
    isPlatformAdmin: false,
    platformCapabilities: [],
    memberships: [
      tenantMembership({
        tenantId: 't_01',
        tenantName: '星海科技',
        membershipId: 'mem_104_hrs',
        displayName: '林晓 · HR 专员',
        roleCodes: ['sys_hr_specialist'],
        capabilityCodes: [
          ...SELF_CAPABILITIES,
          'employee.profile.read',
          'employee.lifecycle.read',
          'org.department.read',
          'org.position.read',
          'knowledge.document.write',
        ],
        employeeId: 'emp_109',
      }),
    ],
  },
  {
    userId: 'user_platform',
    phone: '13600000000',
    password: 'aihr-demo',
    displayName: '平台运营',
    email: 'ops@aihr.example',
    isPlatformAdmin: true,
    platformCapabilities: [...PLATFORM_CAPABILITIES],
    memberships: [],
  },
]

const PLATFORM_PLANS: BillingPlan[] = [
  { planId: 'plan_1', planCode: 'starter', name: '入门版', description: '适合 20 人以内团队', monthlyPriceCents: 9900, currency: 'CNY', seatQuota: 20, aiRunsPerMonth: 500, aiTokenQuota: 1000000, status: 'active' },
  { planId: 'plan_2', planCode: 'pro', name: '专业版', description: '适合成长型企业', monthlyPriceCents: 29900, currency: 'CNY', seatQuota: 100, aiRunsPerMonth: 2000, aiTokenQuota: 5000000, status: 'active' },
]

const PLATFORM_TENANTS: PlatformTenant[] = [
  { tenantId: 't_01', name: '星海科技', plan: '试用版', status: 'active', createdAt: '2023-05-10T02:00:00Z', memberCount: 5, employeeCount: 9, trialEndsOn: '2026-12-10' },
  { tenantId: 't_02', name: '云杉医疗', plan: '标准版', status: 'trial', createdAt: '2024-03-01T02:00:00Z', memberCount: 1, employeeCount: 1, trialEndsOn: '2026-12-20' },
]

const PLATFORM_USAGE: Map<string, PlatformUsage> = new Map([
  [
    't_01',
    {
      tenantId: 't_01',
      tenantName: '星海科技',
      period: '2026-11',
      capturedAt: '2026-11-26T02:00:00Z',
      metrics: [
        { metric: 'active_employees', label: '在职员工', used: 9, limit: 50, unit: '人' },
        { metric: 'ai_runs', label: 'AI 任务', used: 128, limit: 200, unit: '次' },
        { metric: 'ai_input_tokens', label: '输入 Token', used: 186000, limit: 400000, unit: 'token' },
        { metric: 'ai_output_tokens', label: '输出 Token', used: 42000, limit: 100000, unit: 'token' },
        { metric: 'file_bytes', label: '知识库存储', used: 264000000, limit: 1073741824, unit: 'byte' },
      ],
      series: [
        { label: '09 月', value: 72 },
        { label: '10 月', value: 96 },
        { label: '11 月', value: 128 },
      ],
    },
  ],
  [
    't_02',
    {
      tenantId: 't_02',
      tenantName: '云杉医疗',
      period: '2026-11',
      capturedAt: '2026-11-26T02:00:00Z',
      metrics: [
        { metric: 'active_employees', label: '在职员工', used: 1, limit: 50, unit: '人' },
        { metric: 'ai_runs', label: 'AI 任务', used: 12, limit: 200, unit: '次' },
      ],
      series: [{ label: '11 月', value: 12 }],
    },
  ],
])

function createMockDb(): MockDb {
  const datasets = new Map<string, TenantDataset>()
  datasets.set('t_01', seedXinghai())
  datasets.set('t_02', seedYunfan())
  return {
    users: USERS.map((user) => ({ ...user, memberships: user.memberships.map((membership) => ({ ...membership })) })),
    sessions: new Map<string, MockSession>(),
    idempotency: new Map<string, IdempotencyRecord>(),
    datasets,
    billingPlans: PLATFORM_PLANS,
    platformTenants: PLATFORM_TENANTS,
    platformUsage: PLATFORM_USAGE,
    permissionCatalog: PERMISSION_CATALOG,
  }
}

let activeMockDb: MockDb | null = null

/** 返回进程内 mock 数据库；重置后重新播种。 */
export function getMockDb(): MockDb {
  if (!activeMockDb) activeMockDb = createMockDb()
  return activeMockDb
}

/** 清空 mock 数据库，使下一个用例从初始种子开始。 */
export function resetMockDb(): void {
  activeMockDb = null
}

/** mock 响应延迟（毫秒），测试保持 0 以避免等待。 */
export function mockLatencyMs(): number {
  return 0
}
