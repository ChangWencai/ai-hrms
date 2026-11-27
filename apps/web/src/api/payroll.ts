import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { PayrollPeriod, PayrollRun, Payslip, CompensationComponent, CompensationRecord, PayStructure, ContributionParameters, RegionalContributionRule, StatutoryProfile } from './types'

export function listPayrollPeriods(tenantId: string): Promise<{ items: PayrollPeriod[] }> {
  return apiGet<{ items: PayrollPeriod[] }>(tenantPath(tenantId, '/payroll/periods'))
}

export function createPayrollPeriod(tenantId: string, body: { year: number; month: number }): Promise<PayrollPeriod> {
  return apiPost<PayrollPeriod>(tenantPath(tenantId, '/payroll/periods'), body, { idempotencyKey: createIdempotencyKey() })
}

export function runPayroll(tenantId: string, periodId: string): Promise<PayrollRun> {
  return apiPost<PayrollRun>(
    tenantPath(tenantId, '/payroll/periods/' + encodeURIComponent(periodId) + '/actions/run'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function getPayrollRun(tenantId: string, runId: string): Promise<PayrollRun> {
  return apiGet<PayrollRun>(tenantPath(tenantId, '/payroll/runs/' + encodeURIComponent(runId)))
}

export function approvePayrollRun(tenantId: string, runId: string): Promise<PayrollRun> {
  return apiPost<PayrollRun>(
    tenantPath(tenantId, '/payroll/runs/' + encodeURIComponent(runId) + '/actions/approve'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function listPayslips(tenantId: string): Promise<{ items: Payslip[] }> {
  return apiGet<{ items: Payslip[] }>(tenantPath(tenantId, '/payroll/payslips'))
}

/** 薪资结构列表 */
export function listPayStructures(tenantId: string): Promise<{ items: PayStructure[] }> {
  return apiGet<{ items: PayStructure[] }>(tenantPath(tenantId, '/payroll/pay-structures'))
}

/** 新建薪资结构(草稿) */
export function createPayStructure(
  tenantId: string,
  body: { code: string; name: string; effectiveFrom: string },
): Promise<PayStructure> {
  return apiPost<PayStructure>(tenantPath(tenantId, '/payroll/pay-structures'), body)
}

/** 启用薪资结构 */
export function activatePayStructure(tenantId: string, structureId: string): Promise<PayStructure> {
  return apiPost<PayStructure>(
    tenantPath(tenantId, '/payroll/pay-structures/' + encodeURIComponent(structureId) + '/actions/activate'),
  )
}

/** 薪酬档案列表 */
export function listCompensationRecords(
  tenantId: string,
  employmentId?: string,
): Promise<{ items: CompensationRecord[] }> {
  const query = employmentId ? '?employmentId=' + encodeURIComponent(employmentId) : ''
  return apiGet<{ items: CompensationRecord[] }>(tenantPath(tenantId, '/payroll/compensation-records') + query)
}

/** 新建薪酬档案 */
export function createCompensationRecord(
  tenantId: string,
  body: {
    employmentId: string
    structureId: string
    components: CompensationComponent[]
    currency: string
    validFrom: string
    changeReason?: string
  },
): Promise<CompensationRecord> {
  return apiPost<CompensationRecord>(tenantPath(tenantId, '/payroll/compensation-records'), body)
}


/** 地区社保规则列表 */
export function listRegionalContributionRules(tenantId: string): Promise<{ items: RegionalContributionRule[] }> {
  return apiGet<{ items: RegionalContributionRule[] }>(tenantPath(tenantId, '/payroll/contribution-rules'))
}

/** 新建地区社保规则 */
export function createRegionalContributionRule(
  tenantId: string,
  body: { regionCode: string; ruleCode: string; parameters: ContributionParameters; effectiveFrom: string },
): Promise<RegionalContributionRule> {
  return apiPost<RegionalContributionRule>(tenantPath(tenantId, '/payroll/contribution-rules'), body)
}

/** 设置员工社保档案 */
export function setStatutoryProfile(
  tenantId: string,
  body: {
    employmentId: string
    regionCode: string
    baseAmount: string
    housingFundBase: string
    validFrom: string
    validTo?: string
  },
): Promise<StatutoryProfile> {
  return apiPost<StatutoryProfile>(tenantPath(tenantId, '/payroll/statutory-profiles'), body)
}

/** 查询员工当前生效社保档案 */
export function getEffectiveStatutoryProfile(
  tenantId: string,
  employmentId: string,
): Promise<StatutoryProfile> {
  return apiGet<StatutoryProfile>(
    tenantPath(tenantId, '/payroll/statutory-profiles:effective') +
      '?employmentId=' + encodeURIComponent(employmentId),
  )
}

