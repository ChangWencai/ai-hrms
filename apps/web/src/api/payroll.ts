import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { PayrollPeriod, PayrollRun, Payslip } from './types'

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
