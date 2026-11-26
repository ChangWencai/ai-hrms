import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as analyticsApi from '@/api/analytics'

describe('分析报表 API', () => {
  it('返回指标目录并按区间聚合', async () => {
    freshApp()
    // HR 管理员拥有 analytics.metric.read；普通员工没有。
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const catalog = await analyticsApi.getMetricCatalog(tenantId)
    expect(catalog.items.length).toBeGreaterThanOrEqual(5)
    const codes = catalog.items.map((item) => item.code)
    expect(codes).toContain('workforce.headcount')
    const result = await analyticsApi.queryMetrics(tenantId, {
      metrics: ['workforce.headcount', 'attendance.pending_leave'],
      fromDate: '2026-01-01',
      toDate: '2026-12-31',
    })
    expect(result.results).toHaveLength(2)
    const headcount = result.results.find((item) => item.code === 'workforce.headcount')!
    expect(headcount.points.length).toBeGreaterThan(0)
    expect(Number(headcount.total)).toBeGreaterThan(0)
    const pending = result.results.find((item) => item.code === 'attendance.pending_leave')!
    expect(pending.unit).toBe('件')
  })

  it('未知指标返回校验错误', async () => {
    freshApp()
    // HR 管理员拥有 analytics.metric.read；普通员工没有。
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      analyticsApi.queryMetrics(tenantId, { metrics: ['payroll.cost'] }),
    ).rejects.toMatchObject({ code: 'VALIDATION_FAILED' })
  })
})
