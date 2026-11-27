import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as payrollApi from '@/api/payroll'

describe('薪酬配置', () => {
  it('可新建并启用薪资结构', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await payrollApi.createPayStructure(tenantId, {
      code: 'ps-t1', name: '标准月薪结构', effectiveFrom: '2026-01-01',
    })
    expect(created.status).toBe('draft')
    const activated = await payrollApi.activatePayStructure(tenantId, created.structureId)
    expect(activated.status).toBe('active')
    const listed = await payrollApi.listPayStructures(tenantId)
    expect(listed.items.some((item) => item.structureId === created.structureId && item.status === 'active')).toBe(true)
  })

  it('可新建薪酬档案并查询到', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await payrollApi.createCompensationRecord(tenantId, {
      employmentId: 'empl_101',
      structureId: 'ps_1',
      components: [{ code: 'base', name: '基本工资', type: 'earning', amount: '15000.00' }],
      currency: 'CNY',
      validFrom: '2026-01-01',
    })
    expect(created.components.length).toBe(1)
    const listed = await payrollApi.listCompensationRecords(tenantId)
    expect(listed.items.some((item) => item.compensationId === created.compensationId)).toBe(true)
  })
})
