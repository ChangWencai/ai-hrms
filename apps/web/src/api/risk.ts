import { apiGet, tenantPath } from './client'

/** 主动风险提醒 */
export interface RiskEvidence {
  label: string
  value: string
}

export interface RiskItem {
  riskId: string
  code: string
  severity: 'high' | 'medium' | 'low'
  title: string
  subjectType: string
  subjectId?: string
  subjectName?: string
  evidence: RiskEvidence[]
  suggestion: string
  uncertainty: string
}

export interface RiskScanResult {
  from: string
  to: string
  items: RiskItem[]
  notes: string
}

/** 扫描主动风险提醒(离职率异常、考勤异常集中) */
export function listRiskInsights(
  tenantId: string,
  query: { from?: string; to?: string } = {},
): Promise<RiskScanResult> {
  return apiGet<RiskScanResult>(tenantPath(tenantId, '/risk/insights'), { params: query })
}
