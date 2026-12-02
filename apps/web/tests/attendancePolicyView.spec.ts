import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus, { ElTimePicker } from 'element-plus'
import AttendancePolicyView from '@/views/attendance/AttendancePolicyView.vue'

const { listAttendancePolicies, publishAttendancePolicyVersion } = vi.hoisted(() => ({
  listAttendancePolicies: vi.fn(),
  publishAttendancePolicyVersion: vi.fn(),
}))

vi.mock('@/api/attendance', () => ({
  listAttendancePolicies,
  publishAttendancePolicyVersion,
}))

describe('考勤规则编辑页', () => {
  beforeEach(() => {
    listAttendancePolicies.mockReset().mockResolvedValue({
      items: [{
        policyId: 'policy_1',
        code: 'DEFAULT',
        name: '默认规则',
        status: 'active',
        currentVersion: {
          versionId: 'version_1',
          versionNo: 1,
          rules: {
            timezone: 'Asia/Shanghai',
            workdays: [1, 2, 3, 4, 5],
            workStart: '09:00',
            workEnd: '18:00',
          },
          effectiveFrom: '2026-01-01',
        },
        versions: [],
      }],
    })
    publishAttendancePolicyVersion.mockReset().mockResolvedValue({})
  })

  it('用时间选择器编辑上下班时间，并以本地日期作为生效日期默认值', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/attendance/policy', component: AttendancePolicyView }],
    })
    await router.push('/t/tenant_1/attendance/policy')
    await router.isReady()
    const wrapper = mount(AttendancePolicyView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    await wrapper.findAll('button').find((button) => button.text().includes('发布新版本'))!.trigger('click')
    await flushPromises()

    const timePickers = wrapper.findAllComponents(ElTimePicker)
    expect(timePickers).toHaveLength(2)
    expect(wrapper.find('input[placeholder="选择上班时间"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="选择下班时间"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="选择生效日期"]').exists()).toBe(true)

    const now = new Date()
    const localToday = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`
    const effectiveDateInput = wrapper.find<HTMLInputElement>('input[placeholder="选择生效日期"]')
    expect(effectiveDateInput.element.value).toBe(localToday)

    wrapper.unmount()
  })
})
