import { apiGet, apiPost, tenantPath } from './client'
import type { NotificationInbox, NotificationItem } from './types'

/** 查询当前成员通知，未读数一并返回 */
export function listNotifications(
  tenantId: string,
  query: { unreadOnly?: boolean; status?: string | null; limit?: number } = {},
): Promise<NotificationInbox> {
  const params: Record<string, unknown> = {}
  if (query.unreadOnly) params.unreadOnly = 'true'
  if (query.status) params.status = query.status
  if (query.limit) params.limit = query.limit
  return apiGet<NotificationInbox>(tenantPath(tenantId, '/notifications'), { params })
}

export function markNotificationRead(tenantId: string, notificationId: string): Promise<NotificationItem> {
  return apiPost<NotificationItem>(
    tenantPath(tenantId, '/notifications/' + encodeURIComponent(notificationId) + '/actions/mark-read'),
    {},
  )
}

export function markAllNotificationsRead(tenantId: string): Promise<{ updated: number }> {
  return apiPost<{ updated: number }>(tenantPath(tenantId, '/notifications/actions/mark-all-read'), {})
}
