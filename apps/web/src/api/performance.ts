import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { PerformanceCycle, PerformanceReview, PerformanceTemplate } from './types'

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
  return apiPost<PerformanceCycle>(
    tenantPath(tenantId, '/performance/cycles/' + encodeURIComponent(cycleId) + '/actions/open'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function listPerformanceReviews(
  tenantId: string,
  query: { cycleId?: string; mine?: boolean } = {},
): Promise<{ items: PerformanceReview[] }> {
  return apiGet<{ items: PerformanceReview[] }>(tenantPath(tenantId, '/performance/reviews'), {
    params: { ...(query.cycleId ? { cycleId: query.cycleId } : {}), ...(query.mine ? { mine: 'true' } : {}) },
  })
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
  return apiPost<PerformanceTemplate>(tenantPath(tenantId, '/performance/templates'), body)
}

