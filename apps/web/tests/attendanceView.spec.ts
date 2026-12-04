import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import AttendanceView from '@/views/attendance/AttendanceView.vue'
import { freshApp, loginAs } from './helpers'

const {
  listEmployees,
  listDailyResults,
  listMonthlySummaries,
  listOvertime,
  listBusinessTrips,
  listAdjustments,
  listShifts,
  listSchedules,
  calculateMonthly,
  createShift,
  assignSchedules,
} = vi.hoisted(() => ({
  listEmployees: vi.fn(),
  listDailyResults: vi.fn(),
  listMonthlySummaries: vi.fn(),
  listOvertime: vi.fn(),
  listBusinessTrips: vi.fn(),
  listAdjustments: vi.fn(),
  listShifts: vi.fn(),
  listSchedules: vi.fn(),
  calculateMonthly: vi.fn(),
  createShift: vi.fn(),
  assignSchedules: vi.fn(),
}))

vi.mock('@/api/employees', () => ({ listEmployees }))
vi.mock('@/api/attendance', () => ({
  listDailyResults,
  listMonthlySummaries,
  listOvertime,
  listBusinessTrips,
  listAdjustments,
  listShifts,
  listSchedules,
  calculateMonthly,
  createShift,
  assignSchedules,
}))

const employeePage = {
  items: [{
    employeeId: 'employee_1',
    employmentId: 'employment_1',
    employeeNumber: 'E-001',
    displayName: '张三',
    departmentId: 'department_1',
    departmentName: '产品部',
  }, {
    employeeId: 'employee_2',
    employmentId: 'employment_2',
    employeeNumber: 'E-002',
    displayName: '李四',
    departmentId: 'department_1',
    departmentName: '产品部',
  }],
  page: { nextCursor: null },
}

const shift = {
  shiftId: 'shift_1',
  code: 'SH-1',
  name: '标准班',
  startLocalTime: '09:00',
  endLocalTime: '18:00',
  crossesMidnight: false,
  breakMinutes: 60,
  timezone: 'Asia/Shanghai',
  status: 'active',
  workMinutes: 480,
}

async function mountAtAttendance() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/t/:tenantId/attendance', component: AttendanceView },
      // 排班由独立页面承担,这里只需要能解析跳转目标。
      { path: '/t/:tenantId/attendance/schedules', component: { template: '<div />' } },
    ],
  })
  await router.push('/t/tenant_1/attendance')
  await router.isReady()
  const wrapper = mount(AttendanceView, { global: { plugins: [router, ElementPlus] } })
  return { wrapper, router }
}

describe('考勤管理页面', () => {
  beforeEach(() => {
    freshApp()
    listEmployees.mockReset().mockResolvedValue(employeePage)
    listDailyResults.mockReset().mockResolvedValue({
      items: [{
        resultId: 'result_1',
        employmentId: 'employment_1',
        workDate: '2026-12-01',
        scheduledMinutes: 480,
        workedMinutes: 475,
        lateMinutes: 5,
        earlyLeaveMinutes: 0,
        absenceMinutes: 0,
        status: 'late',
        correctionNo: 0,
        calculatedAt: '2026-12-01T10:00:00+08:00',
      }],
    })
    listMonthlySummaries.mockReset().mockResolvedValue({
      items: [{
        summaryId: 'summary_1',
        employmentId: 'employment_1',
        year: 2026,
        month: 12,
        workedMinutes: 475,
        overtimeMinutes: 0,
        leaveMinutes: 0,
        exceptionDays: 1,
        status: 'draft',
      }],
    })
    listOvertime.mockReset().mockResolvedValue({ items: [] })
    listBusinessTrips.mockReset().mockResolvedValue({ items: [] })
    listAdjustments.mockReset().mockResolvedValue({ items: [] })
    listShifts.mockReset().mockResolvedValue({ items: [shift] })
    listSchedules.mockReset().mockResolvedValue({ items: [] })
    calculateMonthly.mockReset().mockResolvedValue({ items: [] })
    createShift.mockReset().mockResolvedValue(shift)
    assignSchedules.mockReset().mockResolvedValue({ items: [] })
  })

  it('用员工姓名和中文状态展示考勤结果', async () => {
    await loginAs('13800000000')
    const { wrapper } = await mountAtAttendance()
    await flushPromises()

    expect(listEmployees).toHaveBeenCalledWith('tenant_1', { pageSize: 200, cursor: null })
    expect(wrapper.text()).toContain('张三 · E-001 · 产品部')
    expect(wrapper.text()).toContain('迟到')
    expect(wrapper.text()).toContain('草稿')
    expect(wrapper.text()).not.toContain('employment_1')
    expect(wrapper.text()).not.toContain('late')
    wrapper.unmount()
  })

  it('月度与日结果都为空时只显示一个引导状态，并可进入排班页', async () => {
    await loginAs('13800000000')
    listDailyResults.mockResolvedValue({ items: [] })
    listMonthlySummaries.mockResolvedValue({ items: [] })
    const { wrapper, router } = await mountAtAttendance()
    await flushPromises()

    expect(wrapper.findAll('.el-tabs__content .el-tab-pane.is-active .el-table')).toHaveLength(0)
    expect(wrapper.findAll('.empty-state')).toHaveLength(1)
    expect(wrapper.get('.empty-state').text()).toContain('本月暂无考勤数据')
    expect(wrapper.get('.empty-state').text()).toContain('查看排班')

    await wrapper.findAll('button').find((button) => button.text().trim() === '查看排班')!.trigger('click')
    await flushPromises()
    // 排班由独立的 ScheduleView 承担,这里只验证跳转。
    expect(router.currentRoute.value.path).toBe('/t/tenant_1/attendance/schedules')

    wrapper.unmount()
  })

})
