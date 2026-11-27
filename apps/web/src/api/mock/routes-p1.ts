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

