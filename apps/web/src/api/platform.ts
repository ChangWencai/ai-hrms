import { apiGet, getCursorPage, mockEnabled } from './client'
import type { CursorPage, PlatformTenant, PlatformUsage, PlatformUsageMetric } from './types'

interface GoPlatformTenant {
  tenantId: string
  name: string
  status: string
  planCode?: string
  planName?: string
  createdAt: string
  memberCount: number
  trialEndsAt?: string | null
}

interface GoUsage {
  tenantId: string
  periodStart?: string
  memberCount: number
  activeEmployees: number
  aiRuns: number
  aiInputTokens: number
  aiOutputTokens: number
  parsedDocuments: number
  fileBytes: number
}

const tenantPath = (tenantId: string) => '/v1/platform/tenants/' + encodeURIComponent(tenantId)

function tenantFromGo(row: GoPlatformTenant): PlatformTenant {
  return {
    tenantId: row.tenantId,
    name: row.name,
    status: row.status === 'trialing' ? 'trial' : row.status,
    plan: row.planName || row.planCode || null,
    createdAt: row.createdAt,
    memberCount: row.memberCount,
    employeeCount: null,
    trialEndsOn: row.trialEndsAt ?? null,
  }
}

export async function listPlatformTenants(cursor?: string | null): Promise<CursorPage<PlatformTenant>> {
  const path = '/v1/platform/tenants'
  if (mockEnabled()) {
    const { items } = await apiGet<{ items: PlatformTenant[] }>(path)
    return { items, page: { pageSize: items.length, nextCursor: null } }
  }
  const page = await getCursorPage<GoPlatformTenant>(path, { pageSize: 50, cursor })
  return { items: page.items.map(tenantFromGo), page: page.page }
}

export async function getPlatformTenant(tenantId: string): Promise<PlatformTenant> {
  const path = tenantPath(tenantId)
  if (mockEnabled()) return apiGet<PlatformTenant>(path)
  return tenantFromGo(await apiGet<GoPlatformTenant>(path))
}

export async function getPlatformUsage(tenantId: string): Promise<PlatformUsage> {
  const path = tenantPath(tenantId) + '/usage'
  if (mockEnabled()) return apiGet<PlatformUsage>(path)
  const row = await apiGet<GoUsage>(path)
  const metric = (key: keyof GoUsage, label: string, used: number, unit: string): PlatformUsageMetric =>
    ({ metric: key, label, used, unit, limit: null })
  const metrics = [metric('memberCount', '成员数', row.memberCount, '人')]
  if (row.periodStart) {
    metrics.push(
      metric('activeEmployees', '在职员工', row.activeEmployees, '人'),
      metric('aiRuns', 'AI 运行', row.aiRuns, '次'),
      metric('aiInputTokens', 'AI 输入 Token', row.aiInputTokens, 'Token'),
      metric('aiOutputTokens', 'AI 输出 Token', row.aiOutputTokens, 'Token'),
      metric('parsedDocuments', '已解析文档', row.parsedDocuments, '份'),
      metric('fileBytes', '文件存储', row.fileBytes, '字节'),
    )
  }
  return {
    tenantId: row.tenantId,
    tenantName: null,
    period: row.periodStart || null,
    capturedAt: null,
    metrics,
    series: [],
  }
}
