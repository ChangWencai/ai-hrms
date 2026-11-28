import { apiGet, apiPatch, apiPost, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { CaseType, CursorPage, EmploymentDocument, LifecycleCase } from './types'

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

/** 按办理类型区分的可编辑字段,与后端 PATCH 请求体一一对应。 */
export type CaseUpdateBody =
  | { targetStartOn?: string; employmentType?: string; probationEndsOn?: string | null }
  | { dueOn?: string; evaluation?: string | null; decisionCode?: string | null }
  | { requestedLastDay?: string; reasonCode?: string; reason?: string | null }

export function updateCase(
  tenantId: string,
  caseType: CaseType,
  caseId: string,
  body: CaseUpdateBody,
  version: number,
): Promise<LifecycleCase> {
  return apiPatch<LifecycleCase>(
    tenantPath(tenantId, '/' + CASE_PATH[caseType] + '/' + encodeURIComponent(caseId)),
    body,
    { ifMatch: version },
  )
}

export function retryCaseWorkflow(tenantId: string, caseType: CaseType, caseId: string): Promise<LifecycleCase> {
  return apiPost<LifecycleCase>(
    tenantPath(tenantId, '/' + CASE_PATH[caseType] + '/' + encodeURIComponent(caseId) + '/actions/retry-workflow-start'),
    {},
    { idempotencyKey: createIdempotencyKey() },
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

/** 员工材料列表 */
export function listEmploymentDocuments(
  tenantId: string,
  employmentId: string,
): Promise<{ items: EmploymentDocument[] }> {
  return apiGet<{ items: EmploymentDocument[] }>(
    tenantPath(tenantId, '/employment-documents') + '?employmentId=' + encodeURIComponent(employmentId),
  )
}

/** 即将到期的员工材料 */
export function listExpiringEmploymentDocuments(tenantId: string): Promise<{ items: EmploymentDocument[] }> {
  return apiGet<{ items: EmploymentDocument[] }>(tenantPath(tenantId, '/employment-documents:expiring'))
}

/** 归档员工材料 */
export function attachEmploymentDocument(
  tenantId: string,
  body: {
    employmentId: string
    fileObjectId: string
    documentType: string
    documentNo?: string
    signedOn?: string
    validFrom?: string
    validTo?: string
  },
): Promise<EmploymentDocument> {
  return apiPost<EmploymentDocument>(tenantPath(tenantId, '/employment-documents'), body)
}

