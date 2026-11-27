import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as performanceApi from '@/api/performance'

describe('绩效面谈记录', () => {
  it('可追加并查询多条面谈记录', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const first = await performanceApi.addInterviewNote(tenantId, 'prev_1', {
      interviewedAt: '2026-12-20',
      summary: '本季度交付稳定',
      agreements: '下季度承担模块负责人',
      nextSteps: '补充技术分享',
    })
    expect(first.items.length).toBe(1)
    expect(first.items[0].summary).toBe('本季度交付稳定')
    expect(first.items[0].agreements).toBe('下季度承担模块负责人')

    const second = await performanceApi.addInterviewNote(tenantId, 'prev_1', { summary: '复谈:确认调整目标' })
    expect(second.items.length).toBe(2)

    const listed = await performanceApi.listInterviewNotes(tenantId, 'prev_1')
    expect(listed.items.length).toBe(2)
  })

  it('内容全空被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      performanceApi.addInterviewNote(tenantId, 'prev_1', { interviewedAt: '2026-12-21' }),
    ).rejects.toThrow()
  })
})
