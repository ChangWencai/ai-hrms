import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import NotificationSettingsView from '@/views/settings/NotificationSettingsView.vue'

const { getNotificationSettings, updateNotificationSettings } = vi.hoisted(() => ({
  getNotificationSettings: vi.fn(),
  updateNotificationSettings: vi.fn(),
}))

vi.mock('@/api/notificationSettings', () => ({
  getNotificationSettings,
  updateNotificationSettings,
}))

describe('通知配置界面', () => {
  beforeEach(() => {
    getNotificationSettings.mockReset().mockResolvedValue({
      items: [
        {
          categoryCode: 'workflow',
          label: '审批通知',
          description: '审批任务分配或处理结果发生变化时通知。',
          enabled: true,
        },
        {
          categoryCode: 'system',
          label: '系统通知',
          description: '企业配置和服务状态发生变化时通知。',
          enabled: false,
        },
      ],
    })
    updateNotificationSettings.mockReset().mockResolvedValue({ items: [] })
  })

  it('保留桌面表格，并提供带类别说明和开关名称的窄屏卡片', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/settings/notifications', component: NotificationSettingsView }],
    })
    await router.push('/t/tenant_1/settings/notifications')
    await router.isReady()

    const wrapper = mount(NotificationSettingsView, {
      global: { plugins: [router, ElementPlus] },
    })
    await flushPromises()

    expect(wrapper.find('.notification-settings-view__desktop').exists()).toBe(true)
    expect(wrapper.findAll('.notification-category')).toHaveLength(2)
    expect(wrapper.find('.notification-category').text()).toContain('审批通知')
    expect(wrapper.find('.notification-category').text()).toContain('审批任务分配或处理结果发生变化时通知。')
    expect(wrapper.findAll('[aria-label="启用审批通知"]')).toHaveLength(2)

    wrapper.unmount()
  })
})
