import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as riskApi from '@/api/risk'

describe('主动风险提醒', () => {
  it('扫描返回带证据与不确定性说明的风险项', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await riskApi.listRiskInsights(tenantId, { from: '2026-11-01', to: '2026-11-30' })
    expect(result.items.length).toBeGreaterThan(0)
    const item = result.items[0]
    // 每项必须有证据与不确定性说明,不能只给结论。
    expect(item.evidence.length).toBeGreaterThan(0)
    expect(item.uncertainty.length).toBeGreaterThan(0)
    expect(item.suggestion.length).toBeGreaterThan(0)
    expect(result.notes.length).toBeGreaterThan(0)
  })
})
