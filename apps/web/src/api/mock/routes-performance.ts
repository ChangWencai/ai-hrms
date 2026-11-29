import type { CreateReviewBody, GoalBody, PerformanceGoal, PerformanceReview, SubmitReviewBody } from '@/api/performance'
import type { PerformanceCycle, PerformanceSection } from '@/api/types'
import type { TenantDataset } from './db'
import { bodyOf, created, createEntityId, define, nowIso, ok, requireCapability, requireString, requireTenant } from './routes-core'
import { MockProblem } from './types'

const root = '/v1/tenants/:tenantId/performance'
const RATING_LEVELS = ['S', 'A', 'B', 'C', 'D'] as const
type Tenant = ReturnType<typeof requireTenant>

function cycleOf(dataset: TenantDataset, cycleId: string): PerformanceCycle {
  const cycle = dataset.performanceCycles?.find((item) => item.cycleId === cycleId)
  if (!cycle) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '绩效周期不存在。')
  return cycle
}

function ownEmployments(tenant: Tenant): string[] {
  return tenant.dataset.employees.find((item) => item.employeeId === tenant.membership.employeeId)?.employments.map((item) => item.employmentId) ?? []
}

function reviewsOf(dataset: TenantDataset): PerformanceReview[] {
  return dataset.performanceReviews ??= []
}

function reviewView(tenant: Tenant, item: PerformanceReview): PerformanceReview {
  const allowedActions = []
  if (item.status === 'draft' && item.reviewerMembershipId === tenant.membership.membershipId) allowedActions.push('submit')
  if (item.status === 'submitted' && ownEmployments(tenant).includes(item.subjectEmploymentId)) allowedActions.push('acknowledge')
  return { ...item, allowedActions }
}

function reviewOf(tenant: Tenant, id: string): PerformanceReview {
  const review = reviewsOf(tenant.dataset).find((item) => item.reviewId === id)
  if (!review || (review.reviewerMembershipId !== tenant.membership.membershipId && !ownEmployments(tenant).includes(review.subjectEmploymentId))) {
    throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '绩效评价不存在。')
  }
  return review
}

function invalidState(detail: string): never {
  throw new MockProblem(409, 'INVALID_STATE_TRANSITION', detail)
}

define('GET', root + '/cycles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  const status = ctx.query.get('status')
  return ok({ items: (tenant.dataset.performanceCycles ?? []).filter((item) => !status || item.status === status) })
})

define('POST', root + '/cycles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const body = bodyOf<{ code?: string; name?: string; cycleType?: string; startsOn?: string; endsOn?: string }>(ctx)
  const cycle: PerformanceCycle = {
    cycleId: createEntityId('pcy'), code: requireString(body.code, 'code'), name: requireString(body.name, 'name'),
    cycleType: body.cycleType ?? 'quarterly', startsOn: requireString(body.startsOn, 'startsOn'), endsOn: requireString(body.endsOn, 'endsOn'),
    status: 'draft', reviewCount: 0, allowedActions: ['open'], createdAt: nowIso(),
  }
  if (cycle.endsOn < cycle.startsOn) throw new MockProblem(422, 'VALIDATION_FAILED', '结束日期不能早于开始日期。')
  ;(tenant.dataset.performanceCycles ??= []).push(cycle)
  return created(cycle)
})

for (const action of ['open', 'close'] as const) {
  define('POST', root + '/cycles/:cycleId/actions/' + action, (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'performance.review.write')
    const cycle = cycleOf(tenant.dataset, ctx.params.cycleId)
    const before = action === 'open' ? 'draft' : 'open'
    const after = action === 'open' ? 'open' : 'closed'
    if (cycle.status !== before && cycle.status !== after) invalidState('当前状态不能执行此周期操作。')
    cycle.status = after
    cycle.allowedActions = []
    return ok(cycle)
  })
}

define('GET', root + '/cycles/:cycleId/distribution', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  const { cycleId } = cycleOf(tenant.dataset, ctx.params.cycleId)
  const reviews = reviewsOf(tenant.dataset).filter((item) => item.cycleId === cycleId)
  const completed = reviews.filter((item) => item.status !== 'draft')
  const counts = Object.fromEntries(RATING_LEVELS.map((level) => [level, completed.filter((item) => item.overallRating === level).length]))
  return ok({ cycleId, total: reviews.length, submitted: completed.length, counts })
})

define('GET', root + '/reviews', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  const subjects = ownEmployments(tenant)
  const cycle = ctx.query.get('cycleId')
  const mine = ctx.query.get('mine') === 'true'
  return ok({ items: reviewsOf(tenant.dataset).filter((item) => (!cycle || item.cycleId === cycle)
    && (item.reviewerMembershipId === tenant.membership.membershipId || (!mine && subjects.includes(item.subjectEmploymentId))))
    .map((item) => reviewView(tenant, item)) })
})

define('POST', root + '/reviews', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const body = bodyOf<CreateReviewBody>(ctx)
  const cycle = cycleOf(tenant.dataset, body.cycleId)
  if (cycle.status !== 'open') invalidState('只有进行中的绩效周期可以创建评价。')
  const template = tenant.dataset.performanceTemplates?.find((item) => item.templateId === body.templateId && item.status === 'active')
  if (!template) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '绩效模板不存在。')
  const subject = tenant.dataset.employees.find((item) => item.employments.some((employment) => employment.employmentId === body.subjectEmploymentId))
  if (!subject) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '用工关系不存在。')
  const reviewerMembershipId = body.reviewerMembershipId || tenant.membership.membershipId
  if (body.reviewType === 'self' && (reviewerMembershipId !== tenant.membership.membershipId || !ownEmployments(tenant).includes(body.subjectEmploymentId))) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '自评必须由本人创建并承担。')
  }
  if (reviewsOf(tenant.dataset).some((item) => item.cycleId === cycle.cycleId && item.subjectEmploymentId === body.subjectEmploymentId
    && item.reviewerMembershipId === reviewerMembershipId && item.reviewType === body.reviewType)) {
    throw new MockProblem(409, 'PERFORMANCE_REVIEW_EXISTS', '该参与人在本周期已有同类型评价。')
  }
  const review: PerformanceReview = {
    reviewId: createEntityId('prev'), cycleId: cycle.cycleId, templateId: template.templateId, subjectEmploymentId: body.subjectEmploymentId,
    subjectName: subject.displayName, reviewerMembershipId, reviewType: body.reviewType, status: 'draft', goals: [], allowedActions: [], createdAt: nowIso(),
    ratings: (template.sections as PerformanceSection[]).map(({ sectionId, code, title }) => ({ sectionId, sectionCode: code, title })),
  }
  reviewsOf(tenant.dataset).unshift(review)
  cycle.reviewCount = reviewsOf(tenant.dataset).filter((item) => item.cycleId === cycle.cycleId).length
  return created(reviewView(tenant, review))
})

define('GET', root + '/reviews/:reviewId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  return ok(reviewView(tenant, reviewOf(tenant, ctx.params.reviewId)))
})

define('POST', root + '/reviews/:reviewId/actions/submit', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const review = reviewOf(tenant, ctx.params.reviewId)
  if (review.status !== 'draft') invalidState('该评价已提交。')
  if (!reviewView(tenant, review).allowedActions.includes('submit')) throw new MockProblem(403, 'PERMISSION_DENIED', '只能提交本人负责的评价。')
  const body = bodyOf<SubmitReviewBody>(ctx)
  const valid = (level: string) => RATING_LEVELS.some((item) => item === level)
  const sections = new Set(body.ratings?.map((item) => item.sectionId))
  if (!valid(body.overallRating) || !body.ratings?.length || sections.size !== body.ratings.length
    || body.ratings.some((item) => !valid(item.rating) || !review.ratings.some((section) => section.sectionId === item.sectionId))) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '请选择总体等级并提交至少一个有效维度评分。')
  }
  review.ratings = review.ratings.map((item) => ({ ...item, ...body.ratings.find((rating) => rating.sectionId === item.sectionId) }))
  Object.assign(review, { status: 'submitted', overallRating: body.overallRating, narrative: body.narrative, submittedAt: nowIso() })
  return ok(reviewView(tenant, review))
})

define('POST', root + '/reviews/:reviewId/actions/acknowledge', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  const review = reviewOf(tenant, ctx.params.reviewId)
  if (!ownEmployments(tenant).includes(review.subjectEmploymentId)) throw new MockProblem(403, 'PERMISSION_DENIED', '只有评价对象可以确认。')
  if (review.status === 'acknowledged') return ok(reviewView(tenant, review))
  if (review.status !== 'submitted') invalidState('只有已提交的评价可以确认。')
  Object.assign(review, { status: 'acknowledged', acknowledgedAt: nowIso() })
  return ok(reviewView(tenant, review))
})

define('POST', root + '/reviews/:reviewId/goals', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const review = reviewOf(tenant, ctx.params.reviewId)
  if (review.status !== 'draft') invalidState('只有草稿状态的评价可以维护目标。')
  if (review.reviewerMembershipId !== tenant.membership.membershipId) throw new MockProblem(403, 'PERMISSION_DENIED', '只能维护本人负责的评价。')
  const body = bodyOf<GoalBody>(ctx)
  const goal: PerformanceGoal = { goalId: createEntityId('pgoal'), title: requireString(body.title, 'title'), status: 'draft', target: body.target }
  review.goals.push(goal)
  ;(tenant.dataset.performanceGoals ??= []).push(goal)
  return created(reviewView(tenant, review))
})
