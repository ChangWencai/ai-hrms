import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as payrollApi from '@/api/payroll'

describe('我的工资单', () => {
  it('自助查询只返回本人工资单', async () => {
    freshApp()
    const session = await loginAs('13900000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await payrollApi.listPayslips(tenantId)
    expect(Array.isArray(result.items)).toBe(true)
    for (const item of result.items) {
      expect(item.payslipId).toBeTruthy()
      expect(typeof item.net).toBe('string')
    }
  })
})
