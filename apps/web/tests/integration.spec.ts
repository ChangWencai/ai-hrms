import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as integrationApi from '@/api/integration'

describe('外部集成订阅', () => {
  it('创建订阅后可查看与删除', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const created = await integrationApi.createWebhookSubscription(tenantId, {
      name: '考勤事件推送',
      targetUrl: 'https://example.test/hooks/hrms',
      secret: 'k1',
      eventTypes: ['attendance.*'],
    })
    expect(created.subscriptionId).toContain('whk_')
    expect(created.status).toBe('active')
    expect(created.eventTypes).toEqual(['attendance.*'])

    const listed = await integrationApi.listWebhookSubscriptions(tenantId)
    expect(listed.items.some((item) => item.subscriptionId === created.subscriptionId)).toBe(true)

    await integrationApi.deleteWebhookSubscription(tenantId, created.subscriptionId)
    const after = await integrationApi.listWebhookSubscriptions(tenantId)
    expect(after.items.some((item) => item.subscriptionId === created.subscriptionId)).toBe(false)
  })

  it('非法回调地址被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      integrationApi.createWebhookSubscription(tenantId, {
        name: '坏地址',
        targetUrl: 'ftp://example.test/hooks',
        secret: 'k1',
        eventTypes: ['*'],
      }),
    ).rejects.toThrow()
  })

  it('未选事件类型被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      integrationApi.createWebhookSubscription(tenantId, {
        name: '空事件',
        targetUrl: 'https://example.test/hooks',
        secret: 'k1',
        eventTypes: [],
      }),
    ).rejects.toThrow()
  })
})
