import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { routes } from '@/router/routes'
import MobileLeaveView from '@/views/mobile/MobileLeaveView.vue'
import type { LeavePreview } from '@/api/types'
import { ApiError } from '@/utils/apiError'
import { localDateString } from '@/utils/format'
import { freshApp, loginAs, makeRouter } from './helpers'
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

describe('移动端页面', () => {
  it('请假默认日期使用本地日历日', async () => {
    const originalTimezone = process.env.TZ
    process.env.TZ = 'Asia/Shanghai'
    freshApp()
    await loginAs('13900000000')
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-12-01T16:30:00.000Z'))
    const tomorrow = new Date()
    tomorrow.setDate(tomorrow.getDate() + 1)
    const router = makeRouter()
    await router.push('/')
    const leave = mount(MobileLeaveView, { global: { plugins: [router] } })
    try {
      await flushPromises()
      const dateInputs = leave.findAll<HTMLInputElement>('input[type="date"]')
      expect(dateInputs[0].element.value).toBe(localDateString(tomorrow))
      expect(localDateString(tomorrow)).toBe('2026-12-03')
    } finally {
      leave.unmount()
      vi.useRealTimers()
      if (originalTimezone === undefined) delete process.env.TZ
      else process.env.TZ = originalTimezone
    }
  })

  it('在 /m 主区域渲染实际子页，切换标签后展示请假页', async () => {
    freshApp()
    await loginAs('13900000000')
    const router = createRouter({ history: createMemoryHistory(), routes })
    await router.push('/m')
    const wrapper = mount(RouterView, { global: { plugins: [router] } })
    try {
      expect(wrapper.get('main').text()).toContain('请假申请')
      await wrapper.get('.m-tabs__item:nth-child(2)').trigger('click')
      await vi.waitFor(() => expect(wrapper.get('main').text()).toContain('试算天数'))
      expect(wrapper.get('.m-tabs__item--active').text()).toBe('请假')
      expect(wrapper.get('.m-tabs__item--active').attributes('aria-current')).toBe('page')
    } finally {
      wrapper.unmount()
    }
  })

  it('编辑表单后丢弃旧试算和仍在途的响应，仅按当前试算提交', async () => {
    freshApp()
    const { session } = await loginAs('13900000000')
    const router = makeRouter()
    await router.push('/')
    const first: LeavePreview = {
      leaveTypeCode: 'annual', requestedDays: '1', availableDays: '8',
      balanceVersion: 'old-balance', policyVersion: 'old-policy', warnings: [],
    }
    const latest = { ...first, requestedDays: '2', balanceVersion: 'current-balance', policyVersion: 'current-policy' }
    let resolveStale!: (value: LeavePreview) => void
    const pending = new Promise<LeavePreview>((resolve) => { resolveStale = resolve })
    const preview = vi.spyOn(leaveApi, 'previewLeave').mockResolvedValueOnce(first)
      .mockReturnValueOnce(pending).mockResolvedValueOnce(latest)
    const submit = vi.spyOn(leaveApi, 'submitLeave').mockRejectedValue(new ApiError({
      status: 409, code: 'PREVIEW_STALE', detail: '假期余额已变化，请重新预览后再提交。',
    }))
    const wrapper = mount(MobileLeaveView, { global: { plugins: [router] } })
    try {
      await vi.waitFor(() => expect(wrapper.findAll('option').length).toBeGreaterThan(0))
      const submitButton = wrapper.get<HTMLButtonElement>('.m-btn--primary')
      const previewButton = wrapper.get('.m-btn--ghost')
      await previewButton.trigger('click')
      await flushPromises()
      expect(wrapper.get('.m-preview').text()).toContain('共 1 天')
      const reason = wrapper.get('textarea')
      await reason.setValue('修改后的事由')
      expect(wrapper.find('.m-preview').exists()).toBe(false)
      expect(submitButton.element.disabled).toBe(true)
      await previewButton.trigger('click')
      await reason.setValue('当前事由')
      await previewButton.trigger('click')
      await flushPromises()
      resolveStale(first)
      await flushPromises()
      expect(wrapper.get('.m-preview').text()).toContain('共 2 天')
      await submitButton.trigger('click')
      expect(submit).toHaveBeenCalledExactlyOnceWith(session.activeMembership!.tenantId, expect.objectContaining({
        reason: '当前事由', expectedBalanceVersion: 'current-balance', expectedPolicyVersion: 'current-policy',
      }), expect.any(String))
      await flushPromises()
      expect(wrapper.get('.m-error').text()).toContain('请重新预览')
      expect(submitButton.element.disabled).toBe(true)
      expect(preview.mock.calls.at(-1)?.[1]).not.toHaveProperty('reason')
    } finally {
      wrapper.unmount()
      preview.mockRestore()
      submit.mockRestore()
    }
  })
})
