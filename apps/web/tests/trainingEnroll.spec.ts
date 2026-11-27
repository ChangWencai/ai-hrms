import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as trainingApi from '@/api/training'

describe('培训场次与报名', () => {
  it('可查询课程场次', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const courses = await trainingApi.listTrainingCourses(tenantId)
    if (courses.items.length === 0) return
    const sessions = await trainingApi.listTrainingSessions(tenantId, courses.items[0].courseId)
    expect(Array.isArray(sessions.items)).toBe(true)
  })

  it('完成不存在的报名被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      trainingApi.completeTrainingEnrollment(tenantId, 'enr_does_not_exist'),
    ).rejects.toThrow()
  })
})
