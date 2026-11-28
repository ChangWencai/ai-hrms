import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { Candidate, JobOffer, RecruitmentApplication, RecruitmentInterview, Requisition } from './types'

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

export function advanceApplication(
  tenantId: string,
  applicationId: string,
  body: { stage: string; reasonCode?: string },
): Promise<RecruitmentApplication> {
  return apiPost<RecruitmentApplication>(
    tenantPath(tenantId, '/applications/' + encodeURIComponent(applicationId) + '/actions/advance'),
    { stage: body.stage, reasonCode: body.reasonCode ?? '' },
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function listInterviews(tenantId: string, applicationId: string): Promise<{ items: RecruitmentInterview[] }> {
  return apiGet<{ items: RecruitmentInterview[] }>(
    tenantPath(tenantId, '/applications/' + encodeURIComponent(applicationId) + '/interviews'),
  )
}

export function scheduleInterview(
  tenantId: string,
  applicationId: string,
  body: { round: number; type: string; startAt: string; endAt: string; timezone?: string; meetingRef?: string },
): Promise<RecruitmentInterview> {
  return apiPost<RecruitmentInterview>(
    tenantPath(tenantId, '/applications/' + encodeURIComponent(applicationId) + '/interviews'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function submitInterviewFeedback(
  tenantId: string,
  interviewId: string,
  body: { recommendation: string; feedback: string; evidence?: string },
): Promise<RecruitmentInterview> {
  return apiPost<RecruitmentInterview>(
    tenantPath(tenantId, '/interviews/' + encodeURIComponent(interviewId) + '/feedback'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function createOffer(
  tenantId: string,
  applicationId: string,
  body: { compensation: string; currency: string; expiresAt: string },
): Promise<JobOffer> {
  return apiPost<JobOffer>(
    tenantPath(tenantId, '/applications/' + encodeURIComponent(applicationId) + '/offers'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function issueOffer(tenantId: string, offerId: string): Promise<JobOffer> {
  return apiPost<JobOffer>(
    tenantPath(tenantId, '/offers/' + encodeURIComponent(offerId) + '/actions/issue'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function respondOffer(tenantId: string, offerId: string, accepted: boolean): Promise<JobOffer> {
  return apiPost<JobOffer>(
    tenantPath(tenantId, '/offers/' + encodeURIComponent(offerId) + '/actions/respond'),
    { accepted },
    { idempotencyKey: createIdempotencyKey() },
  )
}
