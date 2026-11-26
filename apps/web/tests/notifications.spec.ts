import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as notificationsApi from '@/api/notifications'

describe('通知中心 API', () => {
  it('返回未读计数并在标记已读后更新', async () => {
    freshApp()
    const session = await loginAs()
    const activeMembership = session.session.activeMembership
    expect(activeMembership).toBeTruthy()
    const tenantId = activeMembership!.tenantId
    const inbox = await notificationsApi.listNotifications(tenantId)
    expect(inbox.items.length).toBeGreaterThan(0)
    expect(inbox.unreadCount).toBe(1)
    const target = inbox.items[0]
    expect(target.readAt).toBeNull()
    const updated = await notificationsApi.markNotificationRead(tenantId, target.notificationId)
    expect(updated.readAt).toBeTruthy()
    const afterRead = await notificationsApi.listNotifications(tenantId)
    expect(afterRead.unreadCount).toBe(0)
    const unreadOnly = await notificationsApi.listNotifications(tenantId, { unreadOnly: true })
    expect(unreadOnly.items.length).toBe(0)
    const marked = await notificationsApi.markAllNotificationsRead(tenantId)
    expect(marked.updated).toBe(0)
  })
})
