import { apiGet, apiPatch, apiPost, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { CaseType, CursorPage, LifecycleCase } from './types'

const CASE_PATH: Record<CaseType, string> = {
  onboarding: 'onboarding-cases',
  probation: 'probation-reviews',
  offboarding: 'offboarding-cases',
}

export function listCases(
  tenantId: string,
  caseType: CaseType,
  query: { cursor?: string | null; pageSize?: number; status?: string | null } = {},
): Promise<CursorPage<LifecycleCase>> {
  return getCursorPage<LifecycleCase>(tenantPath(tenantId, '/' + CASE_PATH[caseType]), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    status: query.status,
  })
}

export function getCase(tenantId: string, caseType: CaseType, caseId: string): Promise<LifecycleCase> {
  return apiGet<LifecycleCase>(tenantPath(tenantId, '/' + CASE_PATH[caseType] + '/' + encodeURIComponent(caseId)))
}

export function updateCase(
  tenantId: string,
  caseType: CaseType,
  caseId: string,
  body: { effectiveOn?: string; ownerName?: string },
  version: number,
): Promise<LifecycleCase> {
  return apiPatch<LifecycleCase>(
    tenantPath(tenantId, '/' + CASE_PATH[caseType] + '/' + encodeURIComponent(caseId)),
    body,
    { ifMatch: version },
  )
}

export function submitCase(tenantId: string, caseType: CaseType, caseId: string): Promise<LifecycleCase> {
  return apiPost<LifecycleCase>(
    tenantPath(tenantId, '/' + CASE_PATH[caseType] + '/' + encodeURIComponent(caseId) + '/actions/submit'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function completeCase(tenantId: string, caseType: CaseType, caseId: string): Promise<LifecycleCase> {
  return apiPost<LifecycleCase>(
    tenantPath(tenantId, '/' + CASE_PATH[caseType] + '/' + encodeURIComponent(caseId) + '/actions/complete'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}
