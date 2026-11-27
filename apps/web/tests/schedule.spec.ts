import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as attendanceApi from '@/api/attendance'

describe('排班管理', () => {
  it('可创建班次并查询到', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await attendanceApi.createShift(tenantId, {
      code: 'SH-STD',
      name: '标准班',
      startLocalTime: '09:00',
      endLocalTime: '18:00',
      breakMinutes: 60,
      timezone: 'Asia/Shanghai',
    })
    expect(created.name).toBe('标准班')
    const listed = await attendanceApi.listShifts(tenantId)
    expect(listed.items.some((item) => item.shiftId === created.shiftId)).toBe(true)
  })

  it('可为员工排班并按日期查询', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const shift = await attendanceApi.createShift(tenantId, {
      code: 'SH-B',
      name: '早班',
      startLocalTime: '07:00',
      endLocalTime: '15:00',
    })
    await attendanceApi.assignSchedules(tenantId, {
      shiftId: shift.shiftId,
      employmentIds: ['empl_101'],
      fromDate: '2026-12-01',
      toDate: '2026-12-07',
    })
    const schedules = await attendanceApi.listSchedules(tenantId, {
      from: '2026-12-01',
      to: '2026-12-07',
    })
    expect(schedules.items.some((item) => item.employmentId === 'empl_101')).toBe(true)
  })
})
