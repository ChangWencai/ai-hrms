import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as settingsApi from '@/api/notificationSettings'

describe('通知配置', () => {
  it('默认全部启用', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await settingsApi.getNotificationSettings(tenantId)
    expect(result.items.length).toBeGreaterThan(0)
    expect(result.items.every((item) => item.enabled)).toBe(true)
  })

  it('关闭某类后持久化,其他类别不受影响', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const updated = await settingsApi.updateNotificationSettings(tenantId, [
      { categoryCode: 'task_assigned', enabled: false },
    ])
    const task = updated.items.find((item) => item.categoryCode === 'task_assigned')
    expect(task?.enabled).toBe(false)
    const reread = await settingsApi.getNotificationSettings(tenantId)
    expect(reread.items.find((item) => item.categoryCode === 'task_assigned')?.enabled).toBe(false)
    expect(reread.items.find((item) => item.categoryCode === 'instance_result')?.enabled).toBe(true)
  })

  it('未知分类被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      settingsApi.updateNotificationSettings(tenantId, [{ categoryCode: 'not_a_category', enabled: false }]),
    ).rejects.toThrow()
  })
})
