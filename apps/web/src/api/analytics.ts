import { apiGet, apiPost, tenantPath } from './client'
import type { AnalyticsMetricDefinition, AnalyticsQueryResult } from './types'

/** 固定指标目录 */
export function getMetricCatalog(tenantId: string): Promise<{ items: AnalyticsMetricDefinition[] }> {
  return apiGet<{ items: AnalyticsMetricDefinition[] }>(tenantPath(tenantId, '/analytics/catalog'))
}

/** 按指标与日期区间查询聚合结果 */
export function queryMetrics(
  tenantId: string,
  body: { metrics: string[]; fromDate?: string; toDate?: string },
): Promise<AnalyticsQueryResult> {
  return apiPost<AnalyticsQueryResult>(tenantPath(tenantId, '/analytics/queries'), body)
}
