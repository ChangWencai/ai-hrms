import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as attendanceApi from '@/api/attendance'

describe('考勤规则', () => {
  it('可查询当前规则与版本', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await attendanceApi.listAttendancePolicies(tenantId)
    expect(result.items.length).toBeGreaterThan(0)
    const policy = result.items[0]
    expect(policy.currentVersion?.rules.workStart).toBeTruthy()
    expect(Array.isArray(policy.versions)).toBe(true)
  })

  it('发布新版本后当前版本更新', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const listed = await attendanceApi.listAttendancePolicies(tenantId)
    const policy = listed.items[0]
    const updated = await attendanceApi.publishAttendancePolicyVersion(tenantId, policy.policyId, {
      rules: {
        timezone: 'Asia/Shanghai',
        workdays: [1, 2, 3, 4, 5],
        workStart: '08:30',
        workEnd: '17:30',
      },
      effectiveFrom: '2026-12-01',
    })
    expect(updated.currentVersion?.rules.workStart).toBe('08:30')
  })
})
