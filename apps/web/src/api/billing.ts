import { apiGet, apiPatch, apiPost, apiPut, tenantPath } from './client'

/** SaaS 套餐(平台级) */
export interface BillingPlan {
  planId: string
  planCode: string
  name: string
  description?: string
  monthlyPriceCents: number
  currency: string
  seatQuota?: number
  aiRunsPerMonth?: number
  aiTokenQuota?: number
  status: string
}

/** 租户订阅 */
export interface TenantSubscription {
  subscriptionId: string
  tenantId: string
  planId: string
  planCode?: string
  planName?: string
  seatQuota?: number
  aiRunsPerMonth?: number
  aiTokenQuota?: number
  status: string
  startsOn: string
  endsOn?: string
  renewalMode: string
  version: number
  allowedActions: string[]
  createdAt: string
}

/** 平台:查询套餐目录 */
export function listBillingPlans(status?: string): Promise<{ items: BillingPlan[] }> {
  return apiGet<{ items: BillingPlan[] }>('/v1/platform/plans', { params: { status } })
}

/** 平台:新建套餐 */
export function createBillingPlan(body: {
  code: string
  name: string
  description?: string
  monthlyPriceCents?: number
  currency?: string
  seatQuota?: number
  aiRunsPerMonth?: number
  aiTokenQuota?: number
}): Promise<BillingPlan> {
  return apiPost<BillingPlan>('/v1/platform/plans', body)
}

/** 平台:维护套餐 */
export function updateBillingPlan(
  planId: string,
  body: { name?: string; description?: string; monthlyPriceCents?: number; seatQuota?: number; aiRunsPerMonth?: number; aiTokenQuota?: number; status?: string },
): Promise<BillingPlan> {
  return apiPatch<BillingPlan>('/v1/platform/plans/' + encodeURIComponent(planId), body)
}

/** 企业:查看当前订阅 */
export function getTenantSubscription(tenantId: string): Promise<TenantSubscription> {
  return apiGet<TenantSubscription>(tenantPath(tenantId, '/subscription'))
}

/** 企业:查看订阅历史 */
export function listTenantSubscriptionHistory(tenantId: string): Promise<{ items: TenantSubscription[] }> {
  return apiGet<{ items: TenantSubscription[] }>(tenantPath(tenantId, '/subscription/history'))
}

/** 企业:续费订阅 */
export function renewTenantSubscription(tenantId: string, months: number): Promise<TenantSubscription> {
  return apiPost<TenantSubscription>(tenantPath(tenantId, '/subscription/actions/renew'), { months })
}

/** 平台:设置租户订阅 */
export function assignTenantSubscription(
  tenantId: string,
  body: { planId: string; startsOn?: string; endsOn?: string; renewalMode?: string },
): Promise<TenantSubscription> {
  return apiPut<TenantSubscription>('/v1/platform/tenants/' + encodeURIComponent(tenantId) + '/subscription', body)
}

/** SaaS 账单 */
export interface BillingInvoice {
  invoiceId: string
  tenantId: string
  invoiceNo: string
  periodStart: string
  periodEnd: string
  status: string
  planCode?: string
  planAmountCents: number
  aiRuns: number
  aiTokens: number
  aiAmountCents: number
  totalAmountCents: number
  currency: string
  issuedAt: string
  paidAt?: string
}

/** 企业查看账单 */
export function listTenantInvoices(tenantId: string): Promise<{ items: BillingInvoice[] }> {
  return apiGet<{ items: BillingInvoice[] }>(tenantPath(tenantId, '/invoices'))
}
