import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as employeeApi from '@/api/employees'
import * as leaveApi from '@/api/leave'
import * as attendanceApi from '@/api/attendance'
import * as payrollApi from '@/api/payroll'

describe('移动端 H5 复用接口', () => {
  it('工作台所需的个人档案、假期余额与考勤可按移动端方式获取', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    // 工作台首屏三项数据。
    const profile = await employeeApi.getSelfProfile(tenantId)
    expect(profile.displayName).toBeTruthy()
    expect(Array.isArray(profile.employments)).toBe(true)

    const accounts = await leaveApi.getLeaveAccounts(tenantId)
    expect(Array.isArray(accounts.items)).toBe(true)

    const today = new Date().toISOString().slice(0, 10)
    const results = await attendanceApi.listDailyResults(tenantId, { from: today, to: today })
    expect(Array.isArray(results.items)).toBe(true)
  })

  it('请假试算返回可用余额,可直接用于移动端提交', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const preview = await leaveApi.previewLeave(tenantId, {
      leaveTypeCode: 'annual',
      startAt: '2026-12-08T09:00:00+08:00',
      endAt: '2026-12-08T18:00:00+08:00',
      reason: '移动端请假申请',
    })
    expect(preview.requestedDays).toBeTruthy()
    // 提交需要携带试算得到的版本号,避免余额被并发修改。
    expect(preview.balanceVersion).toBeTruthy()
    expect(preview.policyVersion).toBeTruthy()
  })

  it('工资单与档案可按移动端方式读取', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const slips = await payrollApi.listPayslips(tenantId)
    expect(Array.isArray(slips.items)).toBe(true)
    const profile = await employeeApi.getSelfProfile(tenantId)
    expect(profile.contact).toBeTruthy()
  })
})
