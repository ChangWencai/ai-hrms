import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as attendanceApi from '@/api/attendance'

describe('考勤打卡流水', () => {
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

  it('打卡后可查询到该条流水,字段为打卡结构', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const employmentId = 'empl_101'

    const punch = await attendanceApi.createPunch(tenantId, {
      employmentId,
      punchType: 'in',
      punchedAt: '2026-11-02T01:00:00Z',
    })
    expect(punch.punchType).toBe('in')
    expect(punch.sourceCode).toBe('web')

    const result = await attendanceApi.listAttendanceRecords(tenantId, { employmentId })
    expect(result.items.some((item) => item.punchId === punch.punchId)).toBe(true)
    for (const item of result.items) {
      expect(typeof item.punchedAt).toBe('string')
      expect(typeof item.timezone).toBe('string')
    }
  })
})
