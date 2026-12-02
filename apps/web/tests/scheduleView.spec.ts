import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus, { ElSelect } from 'element-plus'
import ScheduleView from '@/views/attendance/ScheduleView.vue'
import { freshApp, loginAs } from './helpers'

const { listShifts, createShift, assignSchedules, listSchedules, listEmployees } = vi.hoisted(() => ({
  listShifts: vi.fn(),
  createShift: vi.fn(),
  assignSchedules: vi.fn(),
  listSchedules: vi.fn(),
  listEmployees: vi.fn(),
}))

vi.mock('@/api/attendance', () => ({
  listShifts,
  createShift,
  assignSchedules,
  listSchedules,
}))

vi.mock('@/api/employees', () => ({
  listEmployees,
}))

describe('排班管理页面', () => {
  beforeEach(() => {
    freshApp()
    listShifts.mockReset().mockResolvedValue({
      items: [{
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
      }],
    })
    createShift.mockReset()
    assignSchedules.mockReset().mockResolvedValue({ items: [] })
    listSchedules.mockReset().mockResolvedValue({ items: [] })
    listEmployees.mockReset().mockImplementation((_tenantId, query) => Promise.resolve({
      items: query.cursor
        ? [{
            employeeId: 'employee_2',
            employmentId: 'employment_2',
            employeeNumber: 'E-002',
            displayName: '李四',
            departmentId: 'department_1',
            departmentName: '产品部',
          }]
        : [{
            employeeId: 'employee_1',
            employmentId: 'employment_1',
            employeeNumber: 'E-001',
            displayName: '张三',
            departmentId: 'department_1',
            departmentName: '产品部',
          }],
      page: { nextCursor: query.cursor ? null : 'cursor_2' },
    }))
  })

  it('提供员工选择与规范的排班控件，并提交选中的用工关系数组', async () => {
    await loginAs('13800000000')
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/attendance/schedule', component: ScheduleView }],
    })
    await router.push('/t/tenant_1/attendance/schedule')
    await router.isReady()

    const wrapper = mount(ScheduleView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    expect(wrapper.text()).toContain('启用')
    expect(wrapper.text()).not.toContain('active')

    await wrapper.get('.schedule-view__header button').trigger('click')
    await flushPromises()
    expect(wrapper.find('input[placeholder="上班时间"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="下班时间"]').exists()).toBe(true)
    expect(wrapper.find('.el-input-number').exists()).toBe(true)

    await wrapper.get('.el-table button').trigger('click')
    await wrapper.get('.el-tabs__item:nth-child(2)').trigger('click')
    await flushPromises()
    expect(listEmployees).toHaveBeenCalledTimes(2)
    expect(listEmployees).toHaveBeenNthCalledWith(2, 'tenant_1', { pageSize: 200, cursor: 'cursor_2' })
    const employeeSelect = wrapper.findAllComponents(ElSelect).at(-1)
    expect(employeeSelect).toBeDefined()
    await employeeSelect!.setValue(['employment_1', 'employment_2'])
    await wrapper.findAll('.form-actions button').at(-2)!.trigger('click')
    await flushPromises()

    expect(assignSchedules).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      shiftId: 'shift_1',
      employmentIds: ['employment_1', 'employment_2'],
    }))
    expect(listSchedules).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      from: expect.any(String),
      to: expect.any(String),
    }))
    expect(wrapper.text()).not.toContain('请先选择排班查询的起止日期')
    wrapper.unmount()
  })
})
