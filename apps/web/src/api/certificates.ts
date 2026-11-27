import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'

export type CertificateStatus = 'submitted' | 'issued' | 'rejected'

export interface CertificateRequestRecord {
  requestId: string
  employmentId: string
  certificateType: string
  purpose?: string
  status: CertificateStatus
  issuedNo?: string
  issuedAt?: string
  validFrom?: string
  validTo?: string
  rejectedReason?: string
  createdAt: string
}

export function listCertificateRequests(
  tenantId: string,
  status?: CertificateStatus,
): Promise<{ items: CertificateRequestRecord[] }> {
  return apiGet<{ items: CertificateRequestRecord[] }>(tenantPath(tenantId, '/certificate-requests'), {
    params: status ? { status } : undefined,
  })
}

export function requestCertificate(
  tenantId: string,
  body: { certificateType: string; purpose?: string; employmentId?: string },
): Promise<CertificateRequestRecord> {
  return apiPost<CertificateRequestRecord>(tenantPath(tenantId, '/certificate-requests'), body, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export function issueCertificate(
  tenantId: string,
  requestId: string,
  body: { validFrom?: string; validTo?: string },
): Promise<CertificateRequestRecord> {
  return apiPost<CertificateRequestRecord>(
    tenantPath(tenantId, '/certificate-requests/' + encodeURIComponent(requestId) + '/actions/issue'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function rejectCertificate(
  tenantId: string,
  requestId: string,
  reason: string,
): Promise<CertificateRequestRecord> {
  return apiPost<CertificateRequestRecord>(
    tenantPath(tenantId, '/certificate-requests/' + encodeURIComponent(requestId) + '/actions/reject'),
    { reason },
    { idempotencyKey: createIdempotencyKey() },
  )
}
