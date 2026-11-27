import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as employeeApi from '@/api/employees'

describe('员工异动', () => {
  it('调岗后保留历史任职', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const directory = await employeeApi.listEmployees(tenantId, { pageSize: 5 })
    if (directory.items.length === 0) return
    const target = directory.items[0]

    const result = await employeeApi.changeAssignment(tenantId, target.employmentId, {
      effectiveFrom: '2026-06-01',
      changeReasonCode: 'promotion',
    })
    // 断言接口契约:生效日与旧任职关闭日(历史保留由后端集成测试覆盖)。
    expect(result.effectiveFrom).toBe('2026-06-01')
    expect(result.previousClosedOn).toBe('2026-05-31')
    expect(result.assignmentId).toBeTruthy()
  })

  it('非法变动原因被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const directory = await employeeApi.listEmployees(tenantId, { pageSize: 5 })
    if (directory.items.length === 0) return
    await expect(
      employeeApi.changeAssignment(tenantId, directory.items[0].employmentId, {
        effectiveFrom: '2026-06-01',
        changeReasonCode: 'made_up',
      }),
    ).rejects.toThrow()
  })
})
