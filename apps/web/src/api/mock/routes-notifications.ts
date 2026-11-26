import type { NotificationItem } from '@/api/types'
import type { TenantDataset } from './db'
import { MockProblem } from './types'
import { define, nowIso, ok, paginate, readPage, requireCapability, requireTenant } from './routes-core'

/* ------------------------------ 通知中心 ------------------------------ */

function notificationsOf(dataset: TenantDataset): NotificationItem[] {
  return dataset.notifications.slice().sort((left, right) => right.createdAt.localeCompare(left.createdAt))
}

define('GET', '/v1/tenants/:tenantId/notifications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'notification.read')
  const unreadOnly = ctx.query.get('unreadOnly') === 'true'
  const status = ctx.query.get('status')
  const all = notificationsOf(tenant.dataset).filter((item) => {
    if (unreadOnly && item.readAt) return false
    if (status && item.status !== status) return false
    return true
  })
  const page = paginate(all, readPage(ctx))
  return ok({ items: page.items, unreadCount: tenant.dataset.notifications.filter((item) => !item.readAt).length })
})

define('POST', '/v1/tenants/:tenantId/notifications/:notificationId/actions/mark-read', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'notification.read')
  const notification = tenant.dataset.notifications.find((item) => item.notificationId === ctx.params.notificationId)
  if (!notification) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '通知不存在。')
  if (!notification.readAt) {
    notification.readAt = nowIso()
    notification.status = 'sent'
  }
  return ok(notification)
})

define('POST', '/v1/tenants/:tenantId/notifications/actions/mark-all-read', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'notification.read')
  let updated = 0
  for (const item of tenant.dataset.notifications) {
    if (!item.readAt) {
      item.readAt = nowIso()
      item.status = 'sent'
      updated += 1
    }
  }
  return ok({ updated })
})
