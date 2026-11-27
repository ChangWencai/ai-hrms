import { apiDelete, apiGet, apiPost, tenantPath } from './client'

/** 外部集成订阅 */
export interface WebhookSubscription {
  subscriptionId: string
  name: string
  targetUrl: string
  eventTypes: string[]
  status: string
  lastStatus?: string
  lastError?: string
  lastDeliveredAt?: string
  version: number
  createdAt: string
}

export interface CreateWebhookSubscriptionInput {
  name: string
  targetUrl: string
  secret?: string
  eventTypes: string[]
}

/** 查看外部集成订阅 */
export function listWebhookSubscriptions(tenantId: string): Promise<{ items: WebhookSubscription[] }> {
  return apiGet<{ items: WebhookSubscription[] }>(tenantPath(tenantId, '/webhook-subscriptions'))
}

/** 创建外部集成订阅 */
export function createWebhookSubscription(
  tenantId: string,
  body: CreateWebhookSubscriptionInput,
): Promise<WebhookSubscription> {
  return apiPost<WebhookSubscription>(tenantPath(tenantId, '/webhook-subscriptions'), body)
}

/** 删除外部集成订阅 */
export function deleteWebhookSubscription(tenantId: string, subscriptionId: string): Promise<void> {
  return apiDelete<void>(tenantPath(tenantId, '/webhook-subscriptions/' + encodeURIComponent(subscriptionId)))
}
