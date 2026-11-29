import { apiGet, apiPatch, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { PerformanceCycle, PerformanceReview as BaseReview, PerformanceTemplate } from './types'

export type PerformanceGoal = BaseReview['goals'][number] & { target?: string; result?: string }
export type PerformanceReview = Omit<BaseReview, 'goals'> & {
  goals: PerformanceGoal[]
  narrative?: string
  submittedAt?: string
  acknowledgedAt?: string
}

export interface PerformanceDistribution {
  cycleId: string
  total: number
  submitted: number
  counts: Record<string, number>
}

export interface CreateReviewBody {
  cycleId: string
  templateId: string
  subjectEmploymentId: string
  reviewerMembershipId?: string
  reviewType: 'self' | 'manager' | 'peer'
}

export const RATING_LEVELS = ['S', 'A', 'B', 'C', 'D'] as const
export interface SubmitReviewBody {
  overallRating: string
  narrative: string
  ratings: { sectionId: string; rating: string; comments: string }[]
}

export interface GoalBody { title: string; description?: string; target?: string }

function post<T>(url: string, body: unknown = {}): Promise<T> {
  return apiPost<T>(url, body, { idempotencyKey: createIdempotencyKey() })
}

export function listPerformanceCycles(tenantId: string): Promise<{ items: PerformanceCycle[] }> {
  return apiGet<{ items: PerformanceCycle[] }>(tenantPath(tenantId, '/performance/cycles'))
}

export function createPerformanceCycle(
  tenantId: string,
  body: { code: string; name: string; cycleType: string; startsOn: string; endsOn: string },
): Promise<PerformanceCycle> {
  return apiPost<PerformanceCycle>(tenantPath(tenantId, '/performance/cycles'), body, { idempotencyKey: createIdempotencyKey() })
}

export function openPerformanceCycle(tenantId: string, cycleId: string): Promise<PerformanceCycle> {
  return post(tenantPath(tenantId, '/performance/cycles/' + encodeURIComponent(cycleId) + '/actions/open'))
}

export function closePerformanceCycle(tenantId: string, cycleId: string): Promise<PerformanceCycle> {
  return post(tenantPath(tenantId, '/performance/cycles/' + encodeURIComponent(cycleId) + '/actions/close'))
}

export function getPerformanceDistribution(tenantId: string, cycleId: string): Promise<PerformanceDistribution> {
  return apiGet(tenantPath(tenantId, '/performance/cycles/' + encodeURIComponent(cycleId) + '/distribution'))
}

export function listPerformanceReviews(
  tenantId: string,
  query: { cycleId?: string; mine?: boolean } = {},
): Promise<{ items: PerformanceReview[] }> {
  return apiGet<{ items: PerformanceReview[] }>(tenantPath(tenantId, '/performance/reviews'), {
    params: { ...(query.cycleId ? { cycleId: query.cycleId } : {}), ...(query.mine ? { mine: 'true' } : {}) },
  })
}

export function getPerformanceReview(tenantId: string, reviewId: string): Promise<PerformanceReview> {
  return apiGet(tenantPath(tenantId, '/performance/reviews/' + encodeURIComponent(reviewId)))
}

export function createPerformanceReview(tenantId: string, body: CreateReviewBody): Promise<PerformanceReview> {
  return post(tenantPath(tenantId, '/performance/reviews'), body)
}

export function submitPerformanceReview(tenantId: string, reviewId: string, body: SubmitReviewBody): Promise<PerformanceReview> {
  return post(tenantPath(tenantId, '/performance/reviews/' + encodeURIComponent(reviewId) + '/actions/submit'), body)
}

export function acknowledgePerformanceReview(tenantId: string, reviewId: string): Promise<PerformanceReview> {
  return post(tenantPath(tenantId, '/performance/reviews/' + encodeURIComponent(reviewId) + '/actions/acknowledge'))
}

export function addPerformanceGoal(tenantId: string, reviewId: string, body: GoalBody): Promise<PerformanceReview> {
  return post(tenantPath(tenantId, '/performance/reviews/' + encodeURIComponent(reviewId) + '/goals'), body)
}

/** 绩效模板列表 */
export function listPerformanceTemplates(tenantId: string): Promise<{ items: PerformanceTemplate[] }> {
  return apiGet<{ items: PerformanceTemplate[] }>(tenantPath(tenantId, '/performance/templates'))
}

/** 新建绩效模板 */
export function createPerformanceTemplate(
  tenantId: string,
  body: {
    code: string
    name: string
    sections: { code: string; title: string; sectionType: string; weight?: number }[]
  },
): Promise<PerformanceTemplate> {
  return post(tenantPath(tenantId, '/performance/templates'), body)
}


/** 调整绩效目标或记录进度(标题/描述/目标值仅草稿可改) */
export function updatePerformanceGoal(
  tenantId: string,
  goalId: string,
  body: { title?: string; description?: string; target?: string; result?: string },
  reviewId?: string,
): Promise<PerformanceReview> {
  return apiPatch<PerformanceReview>(
    tenantPath(tenantId, '/performance/goals/' + encodeURIComponent(goalId)),
    body,
  ).then((updated) => goalReview(tenantId, updated, reviewId))
}

/** 主管确认绩效目标 */
export function confirmPerformanceGoal(tenantId: string, goalId: string, reviewId?: string): Promise<PerformanceReview> {
  return post<PerformanceReview>(tenantPath(tenantId, '/performance/goals/' + encodeURIComponent(goalId) + '/actions/confirm'))
    .then((updated) => goalReview(tenantId, updated, reviewId))
}

// The legacy demo handlers return only goals; the gateway returns the review.
function goalReview(tenantId: string, updated: PerformanceReview, reviewId?: string): Promise<PerformanceReview> | PerformanceReview {
  return updated.reviewId || !reviewId ? updated : getPerformanceReview(tenantId, reviewId)
}

/** 绩效面谈记录 */
export interface InterviewNote {
  noteId: string
  reviewId: string
  interviewedAt: string
  summary?: string
  agreements?: string
  nextSteps?: string
  createdAt: string
}

/** 查询某条评价的面谈记录 */
export function listInterviewNotes(tenantId: string, reviewId: string): Promise<{ items: InterviewNote[] }> {
  return apiGet<{ items: InterviewNote[] }>(
    tenantPath(tenantId, '/performance/reviews/' + encodeURIComponent(reviewId) + '/interview-notes'),
  )
}

/** 追加一条面谈记录 */
export function addInterviewNote(
  tenantId: string,
  reviewId: string,
  body: { interviewedAt?: string; summary?: string; agreements?: string; nextSteps?: string },
): Promise<{ items: InterviewNote[] }> {
  return apiPost<{ items: InterviewNote[] }>(
    tenantPath(tenantId, '/performance/reviews/' + encodeURIComponent(reviewId) + '/interview-notes'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

