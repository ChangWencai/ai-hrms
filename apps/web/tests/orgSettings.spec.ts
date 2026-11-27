import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as orgApi from '@/api/org'
import * as attendanceApi from '@/api/attendance'

describe('组织基础配置', () => {
  it('可新增法人主体并查询到', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await orgApi.createLegalEntity(tenantId, { code: 'LE-T1', name: '测试主体' })
    expect(created.name).toBe('测试主体')
    const listed = await orgApi.listLegalEntities(tenantId)
    expect(listed.items.some((item) => item.code === 'LE-T1')).toBe(true)
  })

  it('可新增职级并查询到', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await orgApi.createJobLevel(tenantId, { code: 'JL-T1', name: 'P6', rankOrder: 6 })
    expect(created.name).toBe('P6')
    const listed = await orgApi.listJobLevels(tenantId)
    expect(listed.items.some((item) => item.code === 'JL-T1')).toBe(true)
  })

  it('可新增假期类型并查询到', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await attendanceApi.createLeaveType(tenantId, {
      code: 'lt-t1', name: '调休', unitCode: 'day', paid: true,
    })
    expect(created.name).toBe('调休')
    const listed = await attendanceApi.listLeaveTypes(tenantId)
    expect(listed.items.some((item) => item.code === 'lt-t1')).toBe(true)
  })
})
