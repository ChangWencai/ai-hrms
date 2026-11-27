
import { apiGet, apiPatch, tenantPath } from './client'

/** 通知分类开关 */
export interface NotificationCategory {
  categoryCode: string
  label: string
  description: string
  enabled: boolean
}

/** 查询通知配置 */
export function getNotificationSettings(tenantId: string): Promise<{ items: NotificationCategory[] }> {
  return apiGet<{ items: NotificationCategory[] }>(tenantPath(tenantId, '/settings/notifications'))
}

/** 修改通知配置 */
export function updateNotificationSettings(
  tenantId: string,
  categories: { categoryCode: string; enabled: boolean }[],
): Promise<{ items: NotificationCategory[] }> {
  return apiPatch<{ items: NotificationCategory[] }>(tenantPath(tenantId, '/settings/notifications'), { categories })
}
