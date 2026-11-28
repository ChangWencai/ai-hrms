import { apiGet, apiPatch, apiPost, tenantPath } from './client'
import type { AttendancePunch, AttendancePolicy, AttendancePolicyRules, LeaveTypeConfig } from './types'
import { createIdempotencyKey } from '@/utils/id'

export interface OvertimeApplication {
  applicationId: string
  applicationNo: string
  employmentId: string
  startsAt: string
  endsAt: string
  timezone: string
  requestedMinutes: number
  approvedMinutes?: number
  compensationType: string
  reason?: string
  status: string
  allowedActions: string[]
  createdAt: string
}

export interface SubmitOvertimeRequest {
  employmentId?: string
  startsAt: string
  endsAt: string
  compensationType?: string
  reason?: string
}

export function listOvertime(tenantId: string, status?: string): Promise<{ items: OvertimeApplication[] }> {
  return apiGet<{ items: OvertimeApplication[] }>(tenantPath(tenantId, '/overtime-applications'), {
    params: { status },
  })
}

export function submitOvertime(
  tenantId: string,
  body: SubmitOvertimeRequest,
  idempotencyKey: string,
): Promise<OvertimeApplication> {
  return apiPost<OvertimeApplication>(tenantPath(tenantId, '/overtime-applications'), body, { idempotencyKey })
}

export interface BusinessTripApplication {
  applicationId: string
  applicationNo: string
  employmentId: string
  destination?: string
  startsAt: string
  endsAt: string
  timezone: string
  purpose?: string
  status: string
  allowedActions: string[]
  createdAt: string
}

export interface SubmitBusinessTripRequest {
  employmentId?: string
  destination: string
  startsAt: string
  endsAt: string
  purpose?: string
}

export function listBusinessTrips(tenantId: string, status?: string): Promise<{ items: BusinessTripApplication[] }> {
  return apiGet<{ items: BusinessTripApplication[] }>(tenantPath(tenantId, '/business-trip-applications'), {
    params: { status },
  })
}

export function submitBusinessTrip(
  tenantId: string,
  body: SubmitBusinessTripRequest,
  idempotencyKey: string,
): Promise<BusinessTripApplication> {
  return apiPost<BusinessTripApplication>(tenantPath(tenantId, '/business-trip-applications'), body, { idempotencyKey })
}

export interface AttendanceAdjustment {
  adjustmentId: string
  employmentId: string
  originalPunchId?: string
  requestedPunchType: string
  requestedPunchAt: string
  reason?: string
  status: string
  allowedActions: string[]
  createdAt: string
}

export interface SubmitAdjustmentRequest {
  employmentId?: string
  originalPunchId?: string
  punchType: string
  punchAt: string
  reason?: string
}

export function listAdjustments(
  tenantId: string,
  status?: string,
): Promise<{ items: AttendanceAdjustment[] }> {
  return apiGet<{ items: AttendanceAdjustment[] }>(tenantPath(tenantId, '/attendance-adjustments'), {
    params: { status },
  })
}

export function submitAdjustment(
  tenantId: string,
  body: SubmitAdjustmentRequest,
  idempotencyKey: string,
): Promise<AttendanceAdjustment> {
  return apiPost<AttendanceAdjustment>(tenantPath(tenantId, '/attendance-adjustments'), body, { idempotencyKey })
}

export interface Shift {
  shiftId: string
  code: string
  name: string
  startLocalTime: string
  endLocalTime: string
  crossesMidnight: boolean
  breakMinutes: number
  timezone: string
  status: string
  workMinutes: number
}

export interface CreateShiftRequest {
  code: string
  name: string
  startLocalTime: string
  endLocalTime: string
  breakMinutes?: number
  timezone?: string
}

export function listShifts(tenantId: string, status?: string): Promise<{ items: Shift[] }> {
  return apiGet<{ items: Shift[] }>(tenantPath(tenantId, '/shifts'), { params: { status } })
}

export function createShift(tenantId: string, body: CreateShiftRequest): Promise<Shift> {
  return apiPost<Shift>(tenantPath(tenantId, '/shifts'), body)
}

export interface ShiftSchedule {
  scheduleId: string
  employmentId: string
  shiftId: string
  workDate: string
  slot: string
  status: string
}

export interface AssignSchedulesRequest {
  shiftId: string
  employmentIds: string[]
  fromDate: string
  toDate: string
}

export function listSchedules(
  tenantId: string,
  query: { employmentId?: string; from: string; to: string },
): Promise<{ items: ShiftSchedule[] }> {
  return apiGet<{ items: ShiftSchedule[] }>(tenantPath(tenantId, '/shift-schedules'), { params: query })
}

export function assignSchedules(
  tenantId: string,
  body: AssignSchedulesRequest,
): Promise<{ items: ShiftSchedule[] }> {
  return apiPost<{ items: ShiftSchedule[] }>(tenantPath(tenantId, '/shift-schedules'), body)
}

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

export interface AttendanceMonthlySummary {
  summaryId: string
  employmentId: string
  year: number
  month: number
  workedMinutes: number
  overtimeMinutes: number
  leaveMinutes: number
  exceptionDays: number
  status: string
  closedAt?: string
}

export function listDailyResults(
  tenantId: string,
  query: { employmentId?: string; from: string; to: string },
): Promise<{ items: AttendanceDailyResult[] }> {
  return apiGet<{ items: AttendanceDailyResult[] }>(tenantPath(tenantId, '/attendance/daily-results'), {
    params: query,
  })
}

export function calculateDaily(
  tenantId: string,
  body: { employmentId: string; workDate: string },
): Promise<AttendanceDailyResult> {
  return apiPost<AttendanceDailyResult>(tenantPath(tenantId, '/attendance/daily-results:calculate'), body)
}

export function listMonthlySummaries(
  tenantId: string,
  query: { year: number; month: number },
): Promise<{ items: AttendanceMonthlySummary[] }> {
  return apiGet<{ items: AttendanceMonthlySummary[] }>(tenantPath(tenantId, '/attendance/monthly-summaries'), {
    params: query,
  })
}

export function calculateMonthly(
  tenantId: string,
  body: { year: number; month: number },
): Promise<{ items: AttendanceMonthlySummary[] }> {
  return apiPost<{ items: AttendanceMonthlySummary[] }>(
    tenantPath(tenantId, '/attendance/monthly-summaries:calculate'),
    body,
  )
}

/** 提交表单时复用的幂等键构造器 */
export { createIdempotencyKey }

/** 假期类型列表 */
export function listLeaveTypes(tenantId: string): Promise<{ items: LeaveTypeConfig[] }> {
  return apiGet<{ items: LeaveTypeConfig[] }>(tenantPath(tenantId, '/leave-types'))
}

/** 新建假期类型 */
export function createLeaveType(
  tenantId: string,
  body: { code: string; name: string; unitCode: string; paid: boolean },
): Promise<LeaveTypeConfig> {
  return apiPost<LeaveTypeConfig>(tenantPath(tenantId, '/leave-types'), body)
}

/** 修改假期类型 */
export function updateLeaveType(
  tenantId: string,
  leaveTypeId: string,
  body: { name?: string; paid?: boolean; status?: string },
): Promise<LeaveTypeConfig> {
  return apiPatch<LeaveTypeConfig>(tenantPath(tenantId, '/leave-types/' + encodeURIComponent(leaveTypeId)), body)
}


/** 考勤规则列表 */
export function listAttendancePolicies(tenantId: string): Promise<{ items: AttendancePolicy[] }> {
  return apiGet<{ items: AttendancePolicy[] }>(tenantPath(tenantId, '/attendance/policies'))
}

/** 发布新的考勤规则版本 */
export function publishAttendancePolicyVersion(
  tenantId: string,
  policyId: string,
  body: { rules: AttendancePolicyRules; effectiveFrom: string },
): Promise<AttendancePolicy> {
  return apiPost<AttendancePolicy>(
    tenantPath(tenantId, '/attendance/policies/' + encodeURIComponent(policyId) + '/versions'),
    body,
  )
}


/** 考勤打卡流水(按用工关系与日期范围;后端要求必须指定用工关系) */
/** 本人打卡(上班/下班) */
export function createPunch(
  tenantId: string,
  body: { employmentId?: string; punchType: 'in' | 'out'; punchedAt?: string; timezone?: string; location?: string },
): Promise<AttendancePunch> {
  return apiPost<AttendancePunch>(tenantPath(tenantId, '/attendance/punches'), body, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export function listAttendanceRecords(
  tenantId: string,
  query: { employmentId: string; fromDate?: string; toDate?: string; limit?: number },
): Promise<{ items: AttendancePunch[] }> {
  const params = new URLSearchParams()
  params.set('employmentId', query.employmentId)
  if (query.fromDate) params.set('fromDate', query.fromDate)
  if (query.toDate) params.set('toDate', query.toDate)
  params.set('limit', String(query.limit ?? 50))
  return apiGet<{ items: AttendancePunch[] }>(tenantPath(tenantId, '/attendance/records') + '?' + params.toString())
}

