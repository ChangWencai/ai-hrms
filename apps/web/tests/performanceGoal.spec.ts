import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as performanceApi from '@/api/performance'

describe('绩效目标确认与调整', () => {
  it('确认后目标锁定,仍可记录进度', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    // 直接写入 mock 数据集中的目标
    const created = await performanceApi.confirmPerformanceGoal(tenantId, 'pgoal_1')
    const goal = created.goals.find((item) => item.goalId === 'pgoal_1')
    expect(goal?.status).toBe('confirmed')

    // 确认后修改标题应被拒绝
    await expect(
      performanceApi.updatePerformanceGoal(tenantId, 'pgoal_1', { title: '新标题' }),
    ).rejects.toThrow()

    // 但记录进度允许
    const updated = await performanceApi.updatePerformanceGoal(tenantId, 'pgoal_1', { result: '已完成 80%' })
    expect(updated.goals.find((item) => item.goalId === 'pgoal_1')).toBeTruthy()
  })
})
