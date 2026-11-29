import { describe, expect, it } from 'vitest'
import * as api from '@/api/performance'
import { freshApp, loginAs } from './helpers'

describe('绩效生命周期', () => {
  it('从周期和评价草稿到评分、签收和归档', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenant = session.session.activeMembership!.tenantId
    const cycle = await api.createPerformanceCycle(tenant, {
      code: '2026-11', name: '十一月', cycleType: 'monthly', startsOn: '2026-11-01', endsOn: '2026-11-30',
    })
    const template = await api.createPerformanceTemplate(tenant, {
      code: 'delivery', name: '交付', sections: [{ code: 'delivery', title: '交付', sectionType: 'rating' }],
    })
    const body = { cycleId: cycle.cycleId, templateId: template.templateId, subjectEmploymentId: 'empl_101', reviewType: 'self' } as const
    await expect(api.createPerformanceReview(tenant, body)).rejects.toMatchObject({ status: 409 })
    expect((await api.openPerformanceCycle(tenant, cycle.cycleId)).status).toBe('open')
    const review = await api.createPerformanceReview(tenant, body)
    expect((await api.getPerformanceReview(tenant, review.reviewId)).allowedActions).toEqual(['submit'])
    const withGoal = await api.addPerformanceGoal(tenant, review.reviewId, { title: '完成发布', target: '一次' })
    expect(withGoal.goals).toEqual([expect.objectContaining({ title: '完成发布', status: 'draft', target: '一次' })])
    expect((await api.updatePerformanceGoal(tenant, withGoal.goals[0].goalId, { result: '已发布' }, review.reviewId)).goals[0].result).toBe('已发布')
    await expect(api.submitPerformanceReview(tenant, review.reviewId, { overallRating: 'A', narrative: '', ratings: [] })).rejects.toMatchObject({ status: 422 })
    const submitted = await api.submitPerformanceReview(tenant, review.reviewId, {
      overallRating: 'A', narrative: '按期交付', ratings: [{ sectionId: review.ratings[0].sectionId, rating: 'A', comments: '发布完成' }],
    })
    expect(submitted).toMatchObject({ status: 'submitted', allowedActions: ['acknowledge'], narrative: '按期交付' })
    await expect(api.addPerformanceGoal(tenant, review.reviewId, { title: '太晚了' })).rejects.toMatchObject({ status: 409 })
    expect(await api.acknowledgePerformanceReview(tenant, review.reviewId)).toMatchObject({ status: 'acknowledged', allowedActions: [] })
    expect(await api.closePerformanceCycle(tenant, cycle.cycleId)).toMatchObject({ status: 'closed', reviewCount: 1 })
    await expect(api.openPerformanceCycle(tenant, cycle.cycleId)).rejects.toMatchObject({ status: 409 })
    expect(await api.getPerformanceDistribution(tenant, cycle.cycleId)).toMatchObject({ total: 1, submitted: 1, counts: { A: 1, B: 0 } })
  })
})
