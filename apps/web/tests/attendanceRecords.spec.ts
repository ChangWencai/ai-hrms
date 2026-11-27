import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as attendanceApi from '@/api/attendance'

describe('考勤记录明细', () => {
  it('可按用工关系与日期范围查询', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await attendanceApi.listAttendanceRecords(tenantId, {
      employmentId: 'empl_101',
      fromDate: '2026-11-01',
      toDate: '2026-11-30',
      limit: 20,
    })
    expect(Array.isArray(result.items)).toBe(true)
  })

  it('返回字段包含工时与异常分钟', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await attendanceApi.listAttendanceRecords(tenantId, { limit: 5 })
    for (const item of result.items) {
      expect(typeof item.scheduledMinutes).toBe('number')
      expect(typeof item.lateMinutes).toBe('number')
      expect(typeof item.absenceMinutes).toBe('number')
    }
  })
})
