import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as billingApi from '@/api/billing'

describe('SaaS 账单', () => {
  it('企业可查看月度账单(含套餐费与 AI 用量费)', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await billingApi.listTenantInvoices(tenantId)
    expect(result.items.length).toBeGreaterThan(0)
    const invoice = result.items[0]
    expect(invoice.invoiceNo).toContain('INV-')
    // 合计应为套餐费 + AI 用量费。
    expect(invoice.totalAmountCents).toBe(invoice.planAmountCents + invoice.aiAmountCents)
    expect(invoice.currency).toBe('CNY')
  })
})
