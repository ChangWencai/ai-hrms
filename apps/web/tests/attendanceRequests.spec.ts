import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import SelfAttendanceRequestView from '@/views/self/SelfAttendanceRequestView.vue'
import RequestsView from '@/views/self/RequestsView.vue'
import { loginAs } from './helpers'
import * as attendanceApi from '@/api/attendance'

const {
  listOvertime,
  listBusinessTrips,
  listAdjustments,
  submitOvertime,
  submitBusinessTrip,
  submitAdjustment,
  listLeaveApplications,
} = vi.hoisted(() => ({
  listOvertime: vi.fn(),
  listBusinessTrips: vi.fn(),
  listAdjustments: vi.fn(),
  submitOvertime: vi.fn(),
  submitBusinessTrip: vi.fn(),
  submitAdjustment: vi.fn(),
  listLeaveApplications: vi.fn(),
}))

vi.mock('@/api/attendance', () => ({
  listOvertime,
  listBusinessTrips,
  listAdjustments,
  submitOvertime,
  submitBusinessTrip,
  submitAdjustment,
  createIdempotencyKey: () => 'idempotency-key',
}))

vi.mock('@/api/leave', () => ({
  listLeaveApplications,
}))

function makeRouter(path: string, component: typeof SelfAttendanceRequestView | typeof RequestsView) {
  return createRouter({
    history: createMemoryHistory(),
    routes: [{ path, component }],
  })
}

describe('员工假勤申请界面', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    listOvertime.mockReset().mockResolvedValue({ items: [] })
    listBusinessTrips.mockReset().mockResolvedValue({ items: [] })
    listAdjustments.mockReset().mockResolvedValue({ items: [] })
    submitOvertime.mockReset()
    submitBusinessTrip.mockReset()
    submitAdjustment.mockReset()
    listLeaveApplications.mockReset().mockResolvedValue({
      items: [],
      page: { nextCursor: null },
    })
  })

  it('用中文状态标签展示记录，并保持表单日期控件统一宽度', async () => {
    await loginAs()
    listOvertime.mockResolvedValue({
      items: [{
        applicationId: 'overtime_1',
        applicationNo: 'OT-001',
        employmentId: 'employment_1',
        startsAt: '2026-11-30T09:00:00+08:00',
        endsAt: '2026-11-30T10:00:00+08:00',
        timezone: 'Asia/Shanghai',
        requestedMinutes: 60,
        compensationType: 'pay',
        status: 'submitted',
        allowedActions: [],
        createdAt: '2026-11-30T08:00:00+08:00',
      }],
    })
    listBusinessTrips.mockResolvedValue({
      items: [{
        applicationId: 'trip_1',
        applicationNo: 'TR-001',
        employmentId: 'employment_1',
        destination: '上海',
        startsAt: '2026-11-30T09:00:00+08:00',
        endsAt: '2026-11-30T10:00:00+08:00',
        timezone: 'Asia/Shanghai',
        status: 'approved',
        allowedActions: [],
        createdAt: '2026-11-30T08:00:00+08:00',
      }],
    })
    listAdjustments.mockResolvedValue({
      items: [{
        adjustmentId: 'adjustment_1',
        employmentId: 'employment_1',
        requestedPunchType: 'in',
        requestedPunchAt: '2026-11-30T09:00:00+08:00',
        status: 'rejected',
        allowedActions: [],
        createdAt: '2026-11-30T08:00:00+08:00',
      }],
    })
    const router = makeRouter('/self/attendance-requests', SelfAttendanceRequestView)
    await router.push('/self/attendance-requests')
    const wrapper = mount(SelfAttendanceRequestView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    expect(wrapper.text()).toContain('审批启动中')
    expect(wrapper.text()).toContain('已通过')
    expect(wrapper.text()).toContain('已驳回')
    expect(wrapper.text()).toContain('上班打卡')
    expect(wrapper.text()).not.toContain('submitted')
    expect(wrapper.text()).not.toContain('approved')
    expect(wrapper.text()).not.toContain('rejected')
    expect(wrapper.findAll('.form-date')).toHaveLength(5)

    wrapper.unmount()
  })

  it('待审批筛选映射到假勤申请各自的后端状态值', async () => {
    const session = await loginAs()
    const router = makeRouter('/self/requests', RequestsView)
    await router.push('/self/requests')
    const wrapper = mount(RequestsView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    const pendingFilter = wrapper.findAll('.el-radio-button').find((button) => button.text().includes('待审批'))
    expect(pendingFilter).toBeDefined()
    await pendingFilter!.find('input').setValue('pending_approval')
    await flushPromises()

    expect(listLeaveApplications).toHaveBeenLastCalledWith(session.session.activeMembership!.tenantId, {
      cursor: null,
      pageSize: 20,
      status: 'pending_approval',
    })
    expect(attendanceApi.listOvertime).toHaveBeenLastCalledWith(session.session.activeMembership!.tenantId, 'submitted')
    expect(attendanceApi.listBusinessTrips).toHaveBeenLastCalledWith(session.session.activeMembership!.tenantId, 'submitted')
    expect(attendanceApi.listAdjustments).toHaveBeenLastCalledWith(session.session.activeMembership!.tenantId, 'pending')

    wrapper.unmount()
  })
})
