import type {
  AiRunStatus,
  CaseStatus,
  DocumentStatus,
  EmploymentStatus,
  IndexStatus,
  LeaveStatus,
  PlatformTenantStatus,
  WorkflowStartStatus,
} from '@/api/types'

export type StatusTone = 'primary' | 'success' | 'warning' | 'danger' | 'info' | 'neutral'

export type StatusIcon =
  | 'clock'
  | 'check'
  | 'close'
  | 'warning'
  | 'info'
  | 'loading'
  | 'edit'
  | 'document'
  | 'lock'
  | 'bell'
  | 'calendar'
  | 'promotion'
  | 'remove'

export interface StatusMeta {
  label: string
  tone: StatusTone
  icon: StatusIcon
}

export const AI_RUN_STATUS_META: Record<AiRunStatus, StatusMeta> = {
  queued: { label: '已排队', tone: 'info', icon: 'clock' },
  running: { label: '执行中', tone: 'primary', icon: 'loading' },
  awaiting_confirmation: { label: '待我确认', tone: 'warning', icon: 'bell' },
  awaiting_approval: { label: '已送审', tone: 'warning', icon: 'promotion' },
  succeeded: { label: '已完成', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
  failed: { label: '技术失败', tone: 'danger', icon: 'warning' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
  timed_out: { label: '已超时', tone: 'neutral', icon: 'clock' },
  unknown: { label: '状态更新中', tone: 'info', icon: 'loading' },
}

export const LEAVE_STATUS_META: Record<LeaveStatus, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  submitted: { label: '已提交 · 正在启动审批', tone: 'info', icon: 'clock' },
  pending_approval: { label: '待审批', tone: 'warning', icon: 'clock' },
  approved: { label: '已生效', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
  withdrawn: { label: '已撤回', tone: 'neutral', icon: 'remove' },
}

export const ATTENDANCE_REQUEST_STATUS_META: Record<string, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  submitted: { label: '审批启动中', tone: 'info', icon: 'loading' },
  pending: { label: '待审批', tone: 'warning', icon: 'clock' },
  pending_approval: { label: '待审批', tone: 'warning', icon: 'clock' },
  approved: { label: '已通过', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
  withdrawn: { label: '已撤回', tone: 'neutral', icon: 'remove' },
  cancelled: { label: '已撤回', tone: 'neutral', icon: 'remove' },
}

export const ATTENDANCE_STATUS_META: Record<string, StatusMeta> = {
  active: { label: '启用', tone: 'success', icon: 'check' },
  inactive: { label: '已停用', tone: 'neutral', icon: 'remove' },
  closed: { label: '已汇总', tone: 'success', icon: 'check' },
  scheduled: { label: '已排班', tone: 'info', icon: 'calendar' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
  normal: { label: '正常', tone: 'success', icon: 'check' },
  late: { label: '迟到', tone: 'warning', icon: 'clock' },
  early_leave: { label: '早退', tone: 'warning', icon: 'clock' },
  absent: { label: '缺勤', tone: 'danger', icon: 'warning' },
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
}

export const WORKFLOW_START_META: Record<WorkflowStartStatus, StatusMeta> = {
  pending: { label: '正在启动审批', tone: 'info', icon: 'loading' },
  started: { label: '审批已启动', tone: 'success', icon: 'check' },
  blocked: { label: '审批流程待管理员处理', tone: 'danger', icon: 'warning' },
}

export const CASE_STATUS_META: Record<CaseStatus, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  submitted: { label: '已提交 · 正在启动审批', tone: 'info', icon: 'clock' },
  pending_approval: { label: '待审批', tone: 'warning', icon: 'clock' },
  blocked: { label: '审批流程待管理员处理', tone: 'danger', icon: 'warning' },
  approved: { label: '已通过', tone: 'success', icon: 'check' },
  completed: { label: '已完成', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
}

export const DOCUMENT_STATUS_META: Record<DocumentStatus, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  uploading: { label: '传输中', tone: 'info', icon: 'loading' },
  queued: { label: '已排队', tone: 'info', icon: 'clock' },
  processing: { label: '解析中', tone: 'info', icon: 'loading' },
  ready: { label: '可检索', tone: 'success', icon: 'check' },
  failed: { label: '处理失败', tone: 'danger', icon: 'warning' },
}

export const INDEX_STATUS_META: Record<IndexStatus, StatusMeta> = {
  pending: { label: '待索引', tone: 'neutral', icon: 'clock' },
  indexing: { label: '索引中', tone: 'info', icon: 'loading' },
  ready: { label: '可检索', tone: 'success', icon: 'check' },
  failed: { label: '索引失败', tone: 'danger', icon: 'warning' },
}

export const EMPLOYMENT_STATUS_META: Record<EmploymentStatus, StatusMeta> = {
  probation: { label: '试用期', tone: 'info', icon: 'clock' },
  active: { label: '在职', tone: 'success', icon: 'check' },
  leaving: { label: '离职办理中', tone: 'warning', icon: 'clock' },
  terminated: { label: '已离职', tone: 'neutral', icon: 'remove' },
}

export const TASK_STATUS_META: Record<string, StatusMeta> = {
  pending: { label: '待处理', tone: 'warning', icon: 'clock' },
  approved: { label: '已同意', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
}

export const NODE_STATE_META: Record<string, StatusMeta> = {
  waiting: { label: '未开始', tone: 'neutral', icon: 'clock' },
  pending: { label: '待审批', tone: 'warning', icon: 'clock' },
  approved: { label: '已同意', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
}

export const INSTANCE_STATUS_META: Record<string, StatusMeta> = {
  running: { label: '审批中', tone: 'warning', icon: 'loading' },
  completed: { label: '已完成', tone: 'success', icon: 'check' },
  rejected: { label: '已驳回', tone: 'danger', icon: 'close' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
  blocked: { label: '流程待处理', tone: 'danger', icon: 'warning' },
}

export const OUTCOME_META: Record<string, StatusMeta> = {
  success: { label: '成功', tone: 'success', icon: 'check' },
  denied: { label: '拒绝', tone: 'warning', icon: 'lock' },
  failed: { label: '失败', tone: 'danger', icon: 'warning' },
}

export const TOOL_INVOCATION_STATUS_META: Record<string, StatusMeta> = {
  awaiting_confirmation: { label: '待我确认', tone: 'warning', icon: 'bell' },
  succeeded: { label: '已完成', tone: 'success', icon: 'check' },
  completed: { label: '已完成', tone: 'success', icon: 'check' },
  rejected: { label: '已拒绝', tone: 'danger', icon: 'close' },
  failed: { label: '执行失败', tone: 'danger', icon: 'warning' },
}

export const PLATFORM_TENANT_STATUS_META: Record<PlatformTenantStatus, StatusMeta> = {
  active: { label: '正常', tone: 'success', icon: 'check' },
  trial: { label: '试用中', tone: 'info', icon: 'clock' },
  suspended: { label: '已暂停', tone: 'danger', icon: 'lock' },
}

export const BILLING_PLAN_STATUS_META: Record<string, StatusMeta> = {
  active: { label: '销售中', tone: 'success', icon: 'check' },
  retired: { label: '已停用', tone: 'neutral', icon: 'remove' },
}

export const BILLING_INVOICE_STATUS_META: Record<string, StatusMeta> = {
  issued: { label: '待支付', tone: 'warning', icon: 'clock' },
  paid: { label: '已支付', tone: 'success', icon: 'check' },
  void: { label: '已作废', tone: 'neutral', icon: 'remove' },
}

export const PAYROLL_STATUS_META: Record<string, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  open: { label: '进行中', tone: 'info', icon: 'clock' },
  closed: { label: '已关闭', tone: 'neutral', icon: 'lock' },
  active: { label: '生效中', tone: 'success', icon: 'check' },
  inactive: { label: '已停用', tone: 'neutral', icon: 'remove' },
  expired: { label: '已失效', tone: 'neutral', icon: 'clock' },
  queued: { label: '排队中', tone: 'info', icon: 'loading' },
  calculated: { label: '待审批', tone: 'warning', icon: 'clock' },
  approved: { label: '已发布', tone: 'success', icon: 'check' },
  failed: { label: '核算失败', tone: 'danger', icon: 'warning' },
  generated: { label: '已生成', tone: 'info', icon: 'document' },
  published: { label: '已发布', tone: 'success', icon: 'check' },
}

export const RECRUITMENT_STATUS_META: Record<string, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  open: { label: '招聘中', tone: 'primary', icon: 'promotion' },
  closed: { label: '已关闭', tone: 'neutral', icon: 'lock' },
  active: { label: '进行中', tone: 'info', icon: 'clock' },
  hired: { label: '已录用', tone: 'success', icon: 'check' },
  archived: { label: '已归档', tone: 'neutral', icon: 'remove' },
  rejected: { label: '已拒绝', tone: 'danger', icon: 'close' },
  scheduled: { label: '已安排', tone: 'info', icon: 'calendar' },
  completed: { label: '已完成', tone: 'success', icon: 'check' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
}

export const RECRUITMENT_OFFER_STATUS_META: Record<string, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  pending_approval: { label: '待审批', tone: 'warning', icon: 'clock' },
  approved: { label: '审批通过', tone: 'success', icon: 'check' },
  rejected: { label: '审批驳回', tone: 'danger', icon: 'close' },
  issued: { label: '已发放', tone: 'primary', icon: 'document' },
  accepted: { label: '已接受', tone: 'success', icon: 'check' },
  declined: { label: '候选人已拒绝', tone: 'danger', icon: 'close' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
}

export const TRAINING_STATUS_META: Record<string, StatusMeta> = {
  draft: { label: '未发布', tone: 'neutral', icon: 'edit' },
  active: { label: '已发布', tone: 'success', icon: 'check' },
  closed: { label: '已关闭', tone: 'neutral', icon: 'lock' },
  scheduled: { label: '已安排', tone: 'info', icon: 'calendar' },
  completed: { label: '已完成', tone: 'success', icon: 'check' },
  cancelled: { label: '已取消', tone: 'neutral', icon: 'remove' },
  enrolled: { label: '已报名', tone: 'primary', icon: 'check' },
}

export const PERFORMANCE_STATUS_META: Record<string, StatusMeta> = {
  draft: { label: '草稿', tone: 'neutral', icon: 'edit' },
  open: { label: '进行中', tone: 'primary', icon: 'clock' },
  closed: { label: '已归档', tone: 'neutral', icon: 'lock' },
  submitted: { label: '待确认', tone: 'warning', icon: 'clock' },
  acknowledged: { label: '已确认', tone: 'success', icon: 'check' },
  confirmed: { label: '已确认', tone: 'success', icon: 'check' },
  completed: { label: '已完成', tone: 'success', icon: 'check' },
  not_achieved: { label: '未达成', tone: 'warning', icon: 'warning' },
  active: { label: '启用中', tone: 'success', icon: 'check' },
  inactive: { label: '已停用', tone: 'neutral', icon: 'remove' },
}

export const ORGANIZATION_STATUS_META: Record<string, StatusMeta> = {
  active: { label: '启用中', tone: 'success', icon: 'check' },
  inactive: { label: '已停用', tone: 'neutral', icon: 'remove' },
  archived: { label: '已归档', tone: 'neutral', icon: 'remove' },
}

export function metaOf(map: Record<string, StatusMeta>, key: string | null | undefined): StatusMeta {
  if (key && map[key]) return map[key]
  return { label: key ? key : '—', tone: 'neutral', icon: 'info' }
}

export function attendanceRequestStatusMeta(status: string | null | undefined): StatusMeta {
  if (status && ATTENDANCE_REQUEST_STATUS_META[status]) return ATTENDANCE_REQUEST_STATUS_META[status]
  return { label: status ? '状态更新中' : '—', tone: 'info', icon: 'loading' }
}
