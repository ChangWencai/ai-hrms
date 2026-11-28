import type {
  Candidate,
  PayrollPeriod,
  PayrollRun,
  PerformanceCycle,
  JobOffer,
  RecruitmentApplication,
  RecruitmentInterview,
  Requisition,
  TrainingCourse,
} from '@/api/types'
import { MockProblem } from './types'
import type { MockContext } from './types'
import type { TenantDataset } from './db'
import { bodyOf, created, createEntityId, define, nowIso, ok, requireCapability, requireString, requireTenant } from './routes-core'

/* ------------------------------ 招聘 ------------------------------ */

define('GET', '/v1/tenants/:tenantId/requisitions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.requisition.read')
  return ok({ items: tenant.dataset.requisitions ?? [] })
})

define('POST', '/v1/tenants/:tenantId/requisitions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.requisition.write')
  const body = bodyOf<{ departmentId?: string; headcount?: number; targetStartOn?: string; salaryMin?: string; salaryMax?: string; requirements?: string }>(ctx)
  const departmentId = requireString(body.departmentId, 'departmentId')
  const requisition: Requisition = {
    requisitionId: createEntityId('req'),
    requisitionNo: 'REQ-' + Date.now().toString(36).toUpperCase(),
    departmentId,
    departmentName: tenant.dataset.departments.find((item) => item.departmentId === departmentId)?.name ?? '部门',
    headcount: body.headcount ?? 1,
    targetStartOn: body.targetStartOn ?? null,
    salaryRange: body.salaryMin || body.salaryMax ? [body.salaryMin, body.salaryMax].filter(Boolean).join(' - ') : null,
    currency: 'CNY',
    requirements: body.requirements ?? '',
    status: 'draft',
    allowedActions: ['submit'],
    createdAt: nowIso(),
  }
  tenant.dataset.requisitions = [...(tenant.dataset.requisitions ?? []), requisition]
  return created(requisition)
})

define('POST', '/v1/tenants/:tenantId/requisitions/:requisitionId/actions/submit', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.requisition.write')
  const target = (tenant.dataset.requisitions ?? []).find((item) => item.requisitionId === ctx.params.requisitionId)
  if (!target) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '招聘需求不存在。')
  target.status = 'open'
  target.allowedActions = []
  return ok(target)
})

define('GET', '/v1/tenants/:tenantId/candidates', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.read')
  return ok({ items: tenant.dataset.candidates ?? [] })
})

define('POST', '/v1/tenants/:tenantId/candidates', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ fullName?: string; phone?: string; email?: string; currentCompany?: string; currentTitle?: string; sourceCode?: string }>(ctx)
  const fullName = requireString(body.fullName, 'fullName')
  if (!body.phone && !body.email) throw new MockProblem(422, 'VALIDATION_FAILED', '手机号或邮箱至少填写一项。')
  const candidate: Candidate = {
    candidateId: createEntityId('cand'),
    candidateNo: 'CAND-' + Date.now().toString(36).toUpperCase(),
    fullName,
    phone: body.phone ?? null,
    email: body.email ?? null,
    currentCompany: body.currentCompany ?? null,
    currentTitle: body.currentTitle ?? null,
    sourceCode: body.sourceCode ?? null,
    status: 'active',
    createdAt: nowIso(),
  }
  tenant.dataset.candidates = [...(tenant.dataset.candidates ?? []), candidate]
  return created(candidate)
})

define('GET', '/v1/tenants/:tenantId/applications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.read')
  return ok({ items: tenant.dataset.recruitmentApplications ?? [] })
})

define('POST', '/v1/tenants/:tenantId/applications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ candidateId?: string; requisitionId?: string }>(ctx)
  const candidateId = requireString(body.candidateId, 'candidateId')
  const requisitionId = requireString(body.requisitionId, 'requisitionId')
  const candidate = (tenant.dataset.candidates ?? []).find((item) => item.candidateId === candidateId)
  const requisition = (tenant.dataset.requisitions ?? []).find((item) => item.requisitionId === requisitionId)
  if (!candidate || !requisition) throw new MockProblem(422, 'VALIDATION_FAILED', '候选人或招聘需求不存在。')
  if (requisition.status !== 'open') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '招聘需求尚未开放。')
  const application: RecruitmentApplication = {
    applicationId: createEntityId('app'),
    applicationNo: 'APP-' + Date.now().toString(36).toUpperCase(),
    candidateId,
    candidateName: candidate.fullName,
    requisitionId,
    openingId: 'job_mock',
    stage: 'applied',
    status: 'active',
    appliedAt: nowIso(),
    allowedActions: ['advance:screening', 'advance:rejected'],
    createdAt: nowIso(),
  }
  tenant.dataset.recruitmentApplications = [...(tenant.dataset.recruitmentApplications ?? []), application]
  return created(application)
})

/** 阶段流转表与后端 allowedTransitions 保持一致。 */
const recruitmentTransitions: Record<string, string[]> = {
  applied: ['screening', 'rejected'],
  screening: ['interview', 'rejected'],
  interview: ['offer', 'rejected'],
  offer: ['hired', 'rejected'],
}

define('POST', '/v1/tenants/:tenantId/applications/:applicationId/actions/advance', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ stage?: string; reasonCode?: string }>(ctx)
  const stage = requireString(body.stage, 'stage').toLowerCase()
  const application = (tenant.dataset.recruitmentApplications ?? []).find(
    (item) => item.applicationId === ctx.params.applicationId,
  )
  if (!application) throw new MockProblem(404, 'NOT_FOUND', '申请不存在。')
  if (application.status !== 'active') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该申请已结束，无法变更阶段。')
  const allowed = recruitmentTransitions[application.stage] ?? []
  if (!allowed.includes(stage)) throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '当前阶段不支持该流转目标。')
  const nextStages = recruitmentTransitions[stage] ?? []
  const updated: RecruitmentApplication = {
    ...application,
    stage,
    status: stage === 'rejected' ? 'rejected' : stage === 'hired' ? 'hired' : application.status,
    allowedActions: nextStages.length === 0 ? [] : nextStages.map((item) => 'advance:' + item),
  }
  tenant.dataset.recruitmentApplications = (tenant.dataset.recruitmentApplications ?? []).map((item) =>
    item.applicationId === updated.applicationId ? updated : item,
  )
  return ok(updated)
})

/* ------------------------------ 薪酬 ------------------------------ */

define('GET', '/v1/tenants/:tenantId/payroll/periods', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.record.read')
  return ok({ items: tenant.dataset.payrollPeriods ?? [] })
})

define('POST', '/v1/tenants/:tenantId/payroll/periods', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const body = bodyOf<{ year?: number; month?: number }>(ctx)
  const year = Number(body.year ?? 0)
  const month = Number(body.month ?? 0)
  if (!year || !month || month < 1 || month > 12) throw new MockProblem(422, 'VALIDATION_FAILED', '薪酬月需要合法的年份与月份。')
  const start = new Date(Date.UTC(year, month - 1, 1))
  const end = new Date(Date.UTC(year, month, 0))
  const period: PayrollPeriod = {
    periodId: createEntityId('pp'),
    year,
    month,
    periodStart: start.toISOString().slice(0, 10),
    periodEnd: end.toISOString().slice(0, 10),
    payDate: null,
    status: 'open',
    latestRunId: null,
    createdAt: nowIso(),
  }
  tenant.dataset.payrollPeriods = [...(tenant.dataset.payrollPeriods ?? []), period]
  return created(period)
})

define('POST', '/v1/tenants/:tenantId/payroll/periods/:periodId/actions/run', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const period = (tenant.dataset.payrollPeriods ?? []).find((item) => item.periodId === ctx.params.periodId)
  if (!period) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '薪酬月不存在。')
  const run: PayrollRun = {
    runId: createEntityId('prun'),
    periodId: period.periodId,
    runNo: 1,
    status: 'calculated',
    employeeCount: 0,
    totalGross: '0.00',
    totalNet: '0.00',
    currency: 'CNY',
    allowedActions: ['approve'],
    employees: [],
    createdAt: nowIso(),
  }
  period.latestRunId = run.runId
  tenant.dataset.payrollRuns = { ...(tenant.dataset.payrollRuns ?? {}), [run.runId]: run }
  return created(run)
})

define('GET', '/v1/tenants/:tenantId/payroll/runs/:runId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.record.read')
  const run = (tenant.dataset.payrollRuns ?? {})[ctx.params.runId]
  if (!run) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '核算批次不存在。')
  return ok(run)
})

define('POST', '/v1/tenants/:tenantId/payroll/runs/:runId/actions/approve', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const run = (tenant.dataset.payrollRuns ?? {})[ctx.params.runId]
  if (!run) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '核算批次不存在。')
  run.status = 'approved'
  run.allowedActions = []
  return ok(run)
})

define('GET', '/v1/tenants/:tenantId/payroll/payslips', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.payslip.read_self')
  return ok({ items: [] })
})

/* ------------------------------ 绩效 ------------------------------ */

define('GET', '/v1/tenants/:tenantId/performance/cycles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  return ok({ items: tenant.dataset.performanceCycles ?? [] })
})

define('POST', '/v1/tenants/:tenantId/performance/cycles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const body = bodyOf<{ code?: string; name?: string; cycleType?: string; startsOn?: string; endsOn?: string }>(ctx)
  const cycle: PerformanceCycle = {
    cycleId: createEntityId('pcy'),
    code: requireString(body.code, 'code'),
    name: requireString(body.name, 'name'),
    cycleType: body.cycleType ?? 'quarterly',
    startsOn: requireString(body.startsOn, 'startsOn'),
    endsOn: requireString(body.endsOn, 'endsOn'),
    status: 'draft',
    reviewCount: 0,
    allowedActions: ['open'],
    createdAt: nowIso(),
  }
  tenant.dataset.performanceCycles = [...(tenant.dataset.performanceCycles ?? []), cycle]
  return created(cycle)
})

define('POST', '/v1/tenants/:tenantId/performance/cycles/:cycleId/actions/open', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const cycle = (tenant.dataset.performanceCycles ?? []).find((item) => item.cycleId === ctx.params.cycleId)
  if (!cycle) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '绩效周期不存在。')
  cycle.status = 'open'
  cycle.allowedActions = []
  return ok(cycle)
})

define('GET', '/v1/tenants/:tenantId/performance/reviews', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  return ok({ items: tenant.dataset.performanceReviews ?? [] })
})

/* ------------------------------ 培训 ------------------------------ */

define('GET', '/v1/tenants/:tenantId/training/courses', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  return ok({ items: tenant.dataset.trainingCourses ?? [] })
})

define('POST', '/v1/tenants/:tenantId/training/courses', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.write')
  const body = bodyOf<{ code?: string; title?: string; deliveryType?: string; durationMinutes?: number; description?: string }>(ctx)
  const course: TrainingCourse = {
    courseId: createEntityId('trn'),
    courseCode: requireString(body.code, 'code'),
    title: requireString(body.title, 'title'),
    description: body.description ?? '',
    deliveryType: body.deliveryType ?? 'online',
    durationMinutes: body.durationMinutes ?? null,
    status: 'draft',
    sessionCount: 0,
    allowedActions: ['publish'],
    createdAt: nowIso(),
  }
  tenant.dataset.trainingCourses = [...(tenant.dataset.trainingCourses ?? []), course]
  return created(course)
})

define('POST', '/v1/tenants/:tenantId/training/courses/:courseId/actions/publish', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.write')
  const course = (tenant.dataset.trainingCourses ?? []).find((item) => item.courseId === ctx.params.courseId)
  if (!course) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '课程不存在。')
  course.status = 'active'
  course.allowedActions = []
  return ok(course)
})

define('GET', '/v1/tenants/:tenantId/training/enrollments', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  return ok({ items: tenant.dataset.trainingEnrollments ?? [] })
})

type MockTrainingSession = {
  sessionId: string
  courseId: string
  courseTitle?: string
  sessionCode: string
  startsAt: string
  endsAt: string
  timezone: string
  capacity?: number
  enrolled: number
  status: string
  createdAt: string
}

define('GET', '/v1/tenants/:tenantId/training/courses/:courseId/sessions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  const items = (tenant.dataset.trainingSessions ?? []).filter((item) => item.courseId === ctx.params.courseId)
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/training/courses/:courseId/sessions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.write')
  const course = (tenant.dataset.trainingCourses ?? []).find((item) => item.courseId === ctx.params.courseId)
  if (!course) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '课程不存在。')
  if (course.status !== 'active') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '课程发布后才能安排场次。')
  const body = bodyOf<{ code?: string; startsAt?: string; endsAt?: string; timezone?: string; capacity?: number }>(ctx)
  const session: MockTrainingSession = {
    sessionId: createEntityId('sess'),
    courseId: course.courseId,
    courseTitle: course.title,
    sessionCode: requireString(body.code, 'code'),
    startsAt: requireString(body.startsAt, 'startsAt'),
    endsAt: requireString(body.endsAt, 'endsAt'),
    timezone: body.timezone ?? 'Asia/Shanghai',
    capacity: body.capacity || undefined,
    enrolled: 0,
    status: 'scheduled',
    createdAt: nowIso(),
  }
  tenant.dataset.trainingSessions = [...(tenant.dataset.trainingSessions ?? []), session]
  course.sessionCount = (course.sessionCount ?? 0) + 1
  return created(session)
})

define('POST', '/v1/tenants/:tenantId/training/sessions/:sessionId/enrollments', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  const session = (tenant.dataset.trainingSessions ?? []).find((item) => item.sessionId === ctx.params.sessionId)
  if (!session) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '场次不存在。')
  if (session.capacity && session.enrolled >= session.capacity) {
    throw new MockProblem(409, 'CAPACITY_EXCEEDED', '场次名额已满。')
  }
  const existing = (tenant.dataset.trainingEnrollments ?? []).find(
    (item) => item.sessionId === session.sessionId && item.status !== 'cancelled',
  )
  if (existing) return ok(existing)
  const enrollment = {
    enrollmentId: createEntityId('enr'),
    sessionId: session.sessionId,
    courseId: session.courseId,
    courseTitle: session.courseTitle,
    employmentId: 'emp_mock_self',
    status: 'enrolled',
    allowedActions: ['complete'],
    createdAt: nowIso(),
  }
  session.enrolled += 1
  tenant.dataset.trainingEnrollments = [...(tenant.dataset.trainingEnrollments ?? []), enrollment]
  return created(enrollment)
})

define('POST', '/v1/tenants/:tenantId/training/enrollments/:enrollmentId/actions/complete', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  const enrollment = (tenant.dataset.trainingEnrollments ?? []).find(
    (item) => item.enrollmentId === ctx.params.enrollmentId,
  )
  if (!enrollment) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '报名记录不存在。')
  const body = bodyOf<{ result?: string }>(ctx)
  const updated = {
    ...enrollment,
    status: 'completed',
    result: body.result ?? enrollment.result,
    completedAt: nowIso(),
    allowedActions: [],
  }
  tenant.dataset.trainingEnrollments = (tenant.dataset.trainingEnrollments ?? []).map((item) =>
    item.enrollmentId === updated.enrollmentId ? updated : item,
  )
  return ok(updated)
})

/* ---------------------------- 证明申请 ---------------------------- */

type MockCertificateRequest = NonNullable<TenantDataset['certificateRequests']>[number]

function certificateList(ctx: MockContext): MockCertificateRequest[] {
  const tenant = requireTenant(ctx)
  return tenant.dataset.certificateRequests ?? []
}

define('GET', '/v1/tenants/:tenantId/certificate-requests', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.self.read')
  const status = ctx.query.get('status')
  const items = certificateList(ctx).filter((item) => !status || item.status === status)
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/certificate-requests', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.self.read')
  const body = bodyOf<{ certificateType?: string; purpose?: string; employmentId?: string }>(ctx)
  const request: MockCertificateRequest = {
    requestId: createEntityId('cert'),
    employmentId: body.employmentId ?? 'emp_mock_self',
    certificateType: requireString(body.certificateType, 'certificateType'),
    purpose: body.purpose ?? '',
    status: 'submitted',
    createdAt: nowIso(),
  }
  tenant.dataset.certificateRequests = [...certificateList(ctx), request]
  return created(request)
})

define('POST', '/v1/tenants/:tenantId/certificate-requests/:requestId/actions/issue', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.document.write')
  const body = bodyOf<{ validFrom?: string; validTo?: string }>(ctx)
  const target = certificateList(ctx).find((item) => item.requestId === ctx.params.requestId)
  if (!target) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '证明申请不存在。')
  if (target.status !== 'submitted') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该申请已处理。')
  const updated: MockCertificateRequest = {
    ...target,
    status: 'issued',
    issuedNo: 'CERT-' + Date.now().toString(36).toUpperCase(),
    issuedAt: nowIso(),
    validFrom: body.validFrom,
    validTo: body.validTo,
  }
  tenant.dataset.certificateRequests = certificateList(ctx).map((item) =>
    item.requestId === updated.requestId ? updated : item,
  )
  return ok(updated)
})

define('POST', '/v1/tenants/:tenantId/certificate-requests/:requestId/actions/reject', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.document.write')
  const body = bodyOf<{ reason?: string }>(ctx)
  const target = certificateList(ctx).find((item) => item.requestId === ctx.params.requestId)
  if (!target) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '证明申请不存在。')
  if (target.status !== 'submitted') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该申请已处理。')
  const updated: MockCertificateRequest = {
    ...target,
    status: 'rejected',
    rejectedReason: requireString(body.reason, 'reason'),
  }
  tenant.dataset.certificateRequests = certificateList(ctx).map((item) =>
    item.requestId === updated.requestId ? updated : item,
  )
  return ok(updated)
})

define('GET', '/v1/tenants/:tenantId/applications/:applicationId/interviews', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.read')
  const items = (tenant.dataset.recruitmentInterviews ?? []).filter(
    (item) => item.applicationId === ctx.params.applicationId,
  )
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/applications/:applicationId/interviews', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ round?: number; type?: string; startAt?: string; endAt?: string; timezone?: string }>(ctx)
  const interview: RecruitmentInterview = {
    interviewId: createEntityId('intv'),
    applicationId: ctx.params.applicationId,
    round: body.round ?? 1,
    type: body.type ?? 'video',
    scheduledStart: requireString(body.startAt, 'startAt'),
    scheduledEnd: requireString(body.endAt, 'endAt'),
    timezone: body.timezone ?? 'Asia/Shanghai',
    status: 'scheduled',
    feedback: [],
    createdAt: nowIso(),
  }
  tenant.dataset.recruitmentInterviews = [...(tenant.dataset.recruitmentInterviews ?? []), interview]
  return created(interview)
})

define('POST', '/v1/tenants/:tenantId/interviews/:interviewId/feedback', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ recommendation?: string; feedback?: string; evidence?: string }>(ctx)
  const target = (tenant.dataset.recruitmentInterviews ?? []).find(
    (item) => item.interviewId === ctx.params.interviewId,
  )
  if (!target) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '面试不存在。')
  target.feedback = [
    ...target.feedback,
    {
      interviewerMembershipId: 'mem_mock',
      recommendation: body.recommendation ?? 'pending',
      feedback: body.feedback ?? '',
      submittedAt: nowIso(),
    },
  ]
  target.status = 'completed'
  return ok(target)
})

define('POST', '/v1/tenants/:tenantId/applications/:applicationId/offers', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ compensation?: string; currency?: string; expiresAt?: string }>(ctx)
  const offer: JobOffer = {
    offerId: createEntityId('offer'),
    offerNo: 'OFFER-' + Date.now().toString(36).toUpperCase(),
    applicationId: ctx.params.applicationId,
    status: 'draft',
    compensation: body.compensation,
    currency: body.currency ?? 'CNY',
    expiresAt: body.expiresAt,
    allowedActions: ['issue'],
    createdAt: nowIso(),
  }
  tenant.dataset.recruitmentOffers = [...(tenant.dataset.recruitmentOffers ?? []), offer]
  return created(offer)
})

define('POST', '/v1/tenants/:tenantId/offers/:offerId/actions/issue', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const offer = (tenant.dataset.recruitmentOffers ?? []).find((item) => item.offerId === ctx.params.offerId)
  if (!offer) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', 'Offer 不存在。')
  offer.status = 'issued'
  offer.issuedAt = nowIso()
  offer.allowedActions = ['respond']
  return ok(offer)
})

define('POST', '/v1/tenants/:tenantId/offers/:offerId/actions/respond', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'recruitment.candidate.write')
  const body = bodyOf<{ accepted?: boolean }>(ctx)
  const offer = (tenant.dataset.recruitmentOffers ?? []).find((item) => item.offerId === ctx.params.offerId)
  if (!offer) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', 'Offer 不存在。')
  const accepted = body.accepted === true
  offer.status = accepted ? 'accepted' : 'declined'
  offer.respondedAt = nowIso()
  offer.allowedActions = []
  const application = (tenant.dataset.recruitmentApplications ?? []).find(
    (item) => item.applicationId === offer.applicationId,
  )
  if (application) {
    application.stage = accepted ? 'hired' : 'rejected'
    application.allowedActions = []
  }
  return ok(offer)
})

define('POST', '/v1/tenants/:tenantId/attendance/punches', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.punch.create_self')
  if (!ctx.headers['idempotency-key']) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '打卡必须携带 Idempotency-Key 请求头。')
  }
  const body = bodyOf<{ employmentId?: string; punchType?: string; punchedAt?: string; timezone?: string; location?: string }>(ctx)
  const punchType = requireString(body.punchType, 'punchType')
  if (punchType !== 'in' && punchType !== 'out') {
    throw new MockProblem(422, 'VALIDATION_FAILED', '打卡类型仅支持 in 或 out。')
  }
  const punchedAt = body.punchedAt ?? nowIso()
  if (new Date(punchedAt).getTime() > Date.now() + 5 * 60 * 1000) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '打卡时间不能晚于当前时间。')
  }
  const employmentId = body.employmentId ?? 'emp_mock_self'
  const existing = (tenant.dataset.attendancePunches ?? []).find(
    (item) => item.employmentId === employmentId && item.punchType === punchType && item.punchedAt === punchedAt,
  )
  if (existing) return created(existing)
  const punch = {
    punchId: createEntityId('pun'),
    employmentId,
    punchType,
    punchedAt,
    timezone: body.timezone ?? 'Asia/Shanghai',
    sourceCode: 'web',
  }
  tenant.dataset.attendancePunches = [...(tenant.dataset.attendancePunches ?? []), punch]
  return created(punch)
})

define('GET', '/v1/tenants/:tenantId/attendance/monthly-summaries', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.record.read')
  const year = Number(ctx.query.get('year') ?? 0)
  const month = Number(ctx.query.get('month') ?? 0)
  const prefix = String(year).padStart(4, '0') + '-' + String(month).padStart(2, '0')
  const byEmployment = new Map<string, { workedMinutes: number; exceptionDays: number }>()
  for (const item of tenant.dataset.attendanceDailyResults ?? []) {
    if (!item.workDate.startsWith(prefix)) continue
    const current = byEmployment.get(item.employmentId) ?? { workedMinutes: 0, exceptionDays: 0 }
    current.workedMinutes += item.workedMinutes
    if (item.status === 'late' || item.status === 'early_leave' || item.status === 'absent') {
      current.exceptionDays += 1
    }
    byEmployment.set(item.employmentId, current)
  }
  const items = [...byEmployment.entries()].map(([employmentId, value]) => ({
    summaryId: 'sum_' + employmentId + '_' + prefix,
    employmentId,
    year,
    month,
    workedMinutes: value.workedMinutes,
    overtimeMinutes: 0,
    leaveMinutes: 0,
    exceptionDays: value.exceptionDays,
    status: 'draft',
  }))
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/attendance/daily-results:calculate', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.record.read')
  const body = bodyOf<{ employmentId?: string; workDate?: string }>(ctx)
  const employmentId = requireString(body.employmentId, 'employmentId')
  const workDate = requireString(body.workDate, 'workDate')
  const existing = (tenant.dataset.attendanceDailyResults ?? []).find(
    (item) => item.employmentId === employmentId && item.workDate === workDate,
  )
  const result = existing ?? {
    resultId: createEntityId('adr'),
    employmentId,
    workDate,
    scheduledMinutes: 480,
    workedMinutes: 0,
    lateMinutes: 0,
    earlyLeaveMinutes: 0,
    absenceMinutes: 480,
    status: 'absent',
    correctionNo: 0,
    calculatedAt: nowIso(),
  }
  tenant.dataset.attendanceDailyResults = [
    ...(tenant.dataset.attendanceDailyResults ?? []).filter(
      (item) => !(item.employmentId === employmentId && item.workDate === workDate),
    ),
    result,
  ]
  return ok(result)
})

define('POST', '/v1/tenants/:tenantId/attendance/monthly-summaries:calculate', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.record.read')
  const body = bodyOf<{ year?: number; month?: number }>(ctx)
  const year = Number(body.year ?? 0)
  const month = Number(body.month ?? 0)
  const prefix = String(year).padStart(4, '0') + '-' + String(month).padStart(2, '0')
  const byEmployment = new Map<string, { workedMinutes: number; exceptionDays: number }>()
  for (const item of tenant.dataset.attendanceDailyResults ?? []) {
    if (!item.workDate.startsWith(prefix)) continue
    const current = byEmployment.get(item.employmentId) ?? { workedMinutes: 0, exceptionDays: 0 }
    current.workedMinutes += item.workedMinutes
    if (item.status === 'late' || item.status === 'early_leave' || item.status === 'absent') {
      current.exceptionDays += 1
    }
    byEmployment.set(item.employmentId, current)
  }
  const items = [...byEmployment.entries()].map(([employmentId, value]) => ({
    summaryId: 'sum_' + employmentId + '_' + prefix,
    employmentId,
    year,
    month,
    workedMinutes: value.workedMinutes,
    overtimeMinutes: 0,
    leaveMinutes: 0,
    exceptionDays: value.exceptionDays,
    status: 'closed',
    closedAt: nowIso(),
  }))
  return ok({ items })
})

define('GET', '/v1/tenants/:tenantId/attendance/daily-results', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.record.read_self')
  const from = ctx.query.get('from') ?? ''
  const to = ctx.query.get('to') ?? ''
  const items = (tenant.dataset.attendanceDailyResults ?? []).filter((item) => {
    if (from && item.workDate < from) return false
    if (to && item.workDate > to) return false
    return true
  })
  return ok({ items })
})

