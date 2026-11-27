import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as aiApi from '@/api/ai'
import * as analyticsApi from '@/api/analytics'

describe('AI 治理：工具调用与 Token 用量', () => {
  it('工具调用记录可查询且支持状态过滤', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await aiApi.listToolInvocations(tenantId, undefined, 10)
    expect(Array.isArray(result.items)).toBe(true)
    const filtered = await aiApi.listToolInvocations(tenantId, 'succeeded', 10)
    expect(Array.isArray(filtered.items)).toBe(true)
  })

  it('指标目录包含 AI Token 用量', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const catalog = await analyticsApi.getMetricCatalog(tenantId)
    const codes = catalog.items.map((item) => item.code)
    expect(codes).toContain('ai.tokens')
  })

  it('可查询 AI Token 用量指标', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await analyticsApi.queryMetrics(tenantId, {
      metrics: ['ai.tokens'],
      fromDate: '2026-01-01',
      toDate: '2026-12-31',
    })
    expect(result.results?.[0]?.code).toBe('ai.tokens')
  })
})
