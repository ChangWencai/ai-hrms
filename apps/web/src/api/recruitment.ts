import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { Candidate, RecruitmentApplication, Requisition } from './types'

export function listRequisitions(tenantId: string, status?: string | null): Promise<{ items: Requisition[] }> {
  return apiGet<{ items: Requisition[] }>(tenantPath(tenantId, '/requisitions'), {
    params: status ? { status } : undefined,
  })
}

export function createRequisition(
  tenantId: string,
  body: { departmentId: string; positionId?: string; headcount: number; targetStartOn?: string; salaryMin?: string; salaryMax?: string; requirements?: string },
): Promise<Requisition> {
  return apiPost<Requisition>(tenantPath(tenantId, '/requisitions'), body, { idempotencyKey: createIdempotencyKey() })
}

export function submitRequisition(tenantId: string, requisitionId: string): Promise<Requisition> {
  return apiPost<Requisition>(
    tenantPath(tenantId, '/requisitions/' + encodeURIComponent(requisitionId) + '/actions/submit'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function listCandidates(tenantId: string, status?: string | null): Promise<{ items: Candidate[] }> {
  return apiGet<{ items: Candidate[] }>(tenantPath(tenantId, '/candidates'), {
    params: status ? { status } : undefined,
  })
}

export function createCandidate(
  tenantId: string,
  body: { fullName: string; phone?: string; email?: string; currentCompany?: string; currentTitle?: string; sourceCode?: string },
): Promise<Candidate> {
  return apiPost<Candidate>(tenantPath(tenantId, '/candidates'), body, { idempotencyKey: createIdempotencyKey() })
}

export function listApplications(
  tenantId: string,
  query: { requisitionId?: string; candidateId?: string; stage?: string } = {},
): Promise<{ items: RecruitmentApplication[] }> {
  return apiGet<{ items: RecruitmentApplication[] }>(tenantPath(tenantId, '/applications'), { params: query })
}

export function createApplication(tenantId: string, body: { candidateId: string; requisitionId: string }): Promise<RecruitmentApplication> {
  return apiPost<RecruitmentApplication>(tenantPath(tenantId, '/applications'), body, { idempotencyKey: createIdempotencyKey() })
}
