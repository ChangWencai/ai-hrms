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

export function listOffers(tenantId: string, applicationId: string): Promise<{ items: JobOffer[] }> {
  return apiGet(tenantPath(tenantId, '/applications/' + encodeURIComponent(applicationId) + '/offers'))
}

export function submitOffer(tenantId: string, offerId: string): Promise<JobOffer> {
  return apiPost(tenantPath(tenantId, '/offers/' + encodeURIComponent(offerId) + '/actions/submit'), {}, { idempotencyKey: createIdempotencyKey() })
}

export interface CandidateResume {
  documentId: string
  fileObjectId: string
  documentType: string
  createdAt: string
}

export interface ResumeParse {
  parseId: string
  candidateDocumentId: string
  status: string
  parsedData?: string
  evidence?: string
  reviewedAt?: string
}

function candidateDocumentsPath(tenantId: string, candidateId: string): string {
  return tenantPath(tenantId, '/candidates/' + encodeURIComponent(candidateId) + '/documents')
}

export function listCandidateResumes(tenantId: string, candidateId: string): Promise<{ items: CandidateResume[] }> {
  return apiGet(candidateDocumentsPath(tenantId, candidateId))
}

const resumeMimeTypes: Record<string, string> = {
  pdf: 'application/pdf',
  docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  txt: 'text/plain',
}

export async function uploadCandidateResume(tenantId: string, candidateId: string, file: File): Promise<CandidateResume> {
  const mime = resumeMimeTypes[file.name.split('.').pop()?.toLowerCase() ?? '']
  if (!mime || !file.name.includes('.')) throw new Error('请选择 PDF、DOCX 或 TXT 文件。')
  if (file.size <= 0 || file.size > 10 * 1024 * 1024) throw new Error('文件不能为空或超过 10 MiB。')
  return apiPost(candidateDocumentsPath(tenantId, candidateId), await file.arrayBuffer(), {
    headers: { 'Content-Type': mime }, idempotencyKey: createIdempotencyKey(),
  })
}

export function listResumeParses(tenantId: string, candidateDocumentId: string): Promise<{ items: ResumeParse[] }> {
  return apiGet(tenantPath(tenantId, '/resume-parses'), { params: { candidateDocumentId } })
}

export function extractResume(tenantId: string, candidateDocumentId: string): Promise<ResumeParse> {
  return apiPost(tenantPath(tenantId, '/resume-parses'), { candidateDocumentId }, { idempotencyKey: createIdempotencyKey() })
}

export function reviewResumeParse(tenantId: string, parseId: string): Promise<ResumeParse> {
  return apiPost(tenantPath(tenantId, '/resume-parses/' + encodeURIComponent(parseId) + '/actions/review'), {}, { idempotencyKey: createIdempotencyKey() })
}
