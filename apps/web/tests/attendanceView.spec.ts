import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus, { ElSelect, ElTimePicker } from 'element-plus'
import AttendanceView from '@/views/attendance/AttendanceView.vue'
import { freshApp, loginAs } from './helpers'
import { useSessionStore } from '@/stores/session'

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
    routes: [{ path: '/t/:tenantId/attendance', component: AttendanceView }],
  })
  await router.push('/t/tenant_1/attendance')
  await router.isReady()
  return mount(AttendanceView, { global: { plugins: [router, ElementPlus] } })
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
    const wrapper = await mountAtAttendance()
    await flushPromises()

    expect(listEmployees).toHaveBeenCalledWith('tenant_1', { pageSize: 200, cursor: null })
    expect(wrapper.text()).toContain('张三 · E-001 · 产品部')
    expect(wrapper.text()).toContain('迟到')
    expect(wrapper.text()).toContain('草稿')
    expect(wrapper.text()).not.toContain('employment_1')
    expect(wrapper.text()).not.toContain('late')
    wrapper.unmount()
  })

  it('月度与日结果都为空时只显示一个引导状态，并可进入排班', async () => {
    await loginAs('13800000000')
    listDailyResults.mockResolvedValue({ items: [] })
    listMonthlySummaries.mockResolvedValue({ items: [] })
    const wrapper = await mountAtAttendance()
    await flushPromises()

    expect(wrapper.findAll('.el-tabs__content .el-tab-pane.is-active .el-table')).toHaveLength(0)
    expect(wrapper.findAll('.empty-state')).toHaveLength(1)
    expect(wrapper.get('.empty-state').text()).toContain('本月暂无考勤数据')
    expect(wrapper.get('.empty-state').text()).toContain('查看排班')

    await wrapper.findAll('button').find((button) => button.text().trim() === '查看排班')!.trigger('click')
    await flushPromises()
    expect(listShifts).toHaveBeenCalled()

    wrapper.unmount()
  })

  it('批量排班可搜索并多选员工，默认填写本地日期区间', async () => {
    await loginAs('13800000000')
    const wrapper = await mountAtAttendance()
    await flushPromises()

    await wrapper.get('.el-tabs__item:nth-child(4)').trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((button) => button.text().trim() === '批量排班')!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('搜索姓名、工号或部门后选择')
    const selects = wrapper.findAllComponents(ElSelect)
    await selects[0].setValue('shift_1')
    await selects[1].setValue(['employment_1', 'employment_2'])

    const from = wrapper.find<HTMLInputElement>('input[placeholder="选择开始日期"]')
    const to = wrapper.find<HTMLInputElement>('input[placeholder="选择结束日期"]')
    expect(from.element.value).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect(to.element.value).toMatch(/^\d{4}-\d{2}-\d{2}$/)

    await wrapper.findAll('button').find((button) => button.text().trim() === '保存')!.trigger('click')
    await flushPromises()
    expect(assignSchedules).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      shiftId: 'shift_1',
      employmentIds: ['employment_1', 'employment_2'],
      fromDate: expect.any(String),
      toDate: expect.any(String),
    }))
    wrapper.unmount()
  })

  it('无员工目录权限时保留编号输入，并使用规范的班次时间选择器', async () => {
    await loginAs('13800000000')
    const session = useSessionStore()
    session.permissions.capabilityCodes = session.permissions.capabilityCodes.filter((code) => code !== 'employee.profile.read')
    const wrapper = await mountAtAttendance()
    await flushPromises()

    expect(listEmployees).not.toHaveBeenCalled()
    await wrapper.get('.el-tabs__item:nth-child(4)').trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((button) => button.text().trim() === '批量排班')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('textarea[placeholder="输入用工关系编号，多个用逗号或换行分隔"]').exists()).toBe(true)
    await wrapper.findComponent(ElSelect).setValue('shift_1')
    await wrapper.get('textarea[placeholder="输入用工关系编号，多个用逗号或换行分隔"]').setValue('employment_1')
    await wrapper.findAll('button').find((button) => button.text().trim() === '保存')!.trigger('click')
    await flushPromises()

    expect(assignSchedules).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      employmentIds: ['employment_1'],
    }))
    await wrapper.findAll('button').find((button) => button.text().trim() === '新建班次')!.trigger('click')
    await flushPromises()
    expect(wrapper.findAllComponents(ElTimePicker)).toHaveLength(2)
    expect(wrapper.find('input[placeholder="选择上班时间"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="选择下班时间"]').exists()).toBe(true)
    wrapper.unmount()
  })
})
