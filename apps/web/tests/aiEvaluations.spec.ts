import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as aiApi from '@/api/ai'

describe('AI 评测', () => {
  it('执行评测后返回通过率并出现在列表中', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const run = await aiApi.runEvaluation(tenantId, {
      suiteCode: 'hr-faq',
      datasetVersion: 'v1',
      cases: {
        policy: { query: '公司年假制度是什么？', expectedTools: ['knowledge.search'] },
        balance: { query: '我还剩几天年假？', expectedTools: ['attendance.leave_balance.get_self'] },
      },
    })
    expect(run.status).toBe('completed')
    expect(run.metrics?.caseCount).toBe(2)
    expect(run.metrics?.passRate).toBe(1)

    const listed = await aiApi.listEvaluations(tenantId, 10)
    expect(listed.items.length).toBe(1)
    expect(listed.items[0].runId).toBe(run.runId)
  })

  it('空用例集返回 422', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      aiApi.runEvaluation(tenantId, { suiteCode: 'empty', datasetVersion: 'v1', cases: {} }),
    ).rejects.toMatchObject({ status: 422 })
  })
})
