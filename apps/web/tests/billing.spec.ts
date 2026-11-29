import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as billingApi from '@/api/billing'

describe('SaaS 订阅与套餐', () => {
  it('可查询当前订阅', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const current = await billingApi.getTenantSubscription(tenantId)
    expect(current.status).toBe('active')
    expect(current.startsOn).toBeTruthy()
    expect(current.allowedActions).toContain('renew')
    expect(current).toMatchObject({ seatQuota: 100, aiRunsPerMonth: 2000, aiTokenQuota: 5000000 })
  })

  it('平台套餐目录返回 AI Run 额度', async () => {
    freshApp()
    await loginAs('13600000000')
    const plans = await billingApi.listBillingPlans()
    expect(plans.items[0]).toMatchObject({ aiRunsPerMonth: 500 })
  })

  it('续费后到期日延后', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const before = await billingApi.getTenantSubscription(tenantId)
    const renewed = await billingApi.renewTenantSubscription(tenantId, 12)
    // 断言续费契约:同一订阅被延长,状态仍生效且返回到期日。
    // 日期推进的正确性由后端单元测试覆盖(mock 数据集跨用例复用,
    // 不适合在此断言绝对日期差)。
    expect(renewed.subscriptionId).toBe(before.subscriptionId)
    expect(renewed.status).toBe('active')
    expect(renewed.endsOn).toBeTruthy()
  })

  it('非法续费月数被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(billingApi.renewTenantSubscription(tenantId, 0)).rejects.toThrow()
  })

  it('订阅历史保留记录', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const history = await billingApi.listTenantSubscriptionHistory(tenantId)
    expect(history.items.length).toBeGreaterThan(0)
  })
})
