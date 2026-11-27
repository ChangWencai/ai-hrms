import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as payrollApi from '@/api/payroll'

describe('社保公积金', () => {
  it('可新建地区缴费规则并查询到', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await payrollApi.createRegionalContributionRule(tenantId, {
      regionCode: '310000',
      ruleCode: 'social_insurance',
      effectiveFrom: '2026-01-01',
      parameters: {
        baseMin: '7000',
        baseMax: '36000',
        pension: { employeeRate: '8', employerRate: '16' },
        medical: { employeeRate: '2', employerRate: '9.5' },
        unemployment: { employeeRate: '0.5', employerRate: '0.5' },
        housingFund: { employeeRate: '7', employerRate: '7' },
      },
    })
    expect(created.regionCode).toBe('310000')
    const listed = await payrollApi.listRegionalContributionRules(tenantId)
    expect(listed.items.some((item) => item.ruleId === created.ruleId)).toBe(true)
  })

  it('可设置员工社保档案并查询生效档案', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await payrollApi.setStatutoryProfile(tenantId, {
      employmentId: 'empl_101',
      regionCode: '310000',
      baseAmount: '15000.00',
      housingFundBase: '15000.00',
      validFrom: '2026-01-01',
    })
    const effective = await payrollApi.getEffectiveStatutoryProfile(tenantId, 'empl_101')
    expect(effective.baseAmount).toBe('15000.00')
  })
})
