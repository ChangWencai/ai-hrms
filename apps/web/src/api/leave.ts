import { apiGet, apiPost, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type {
  CursorPage,
  LeaveAccountsResponse,
  LeaveApplication,
  LeavePreview,
  LeavePreviewRequest,
  SubmitLeaveRequest,
} from './types'

export function getLeaveAccounts(tenantId: string): Promise<LeaveAccountsResponse> {
  return apiGet<LeaveAccountsResponse>(tenantPath(tenantId, '/leave-accounts'))
}

export function previewLeave(tenantId: string, body: LeavePreviewRequest): Promise<LeavePreview> {
  return apiPost<LeavePreview>(tenantPath(tenantId, '/leave-applications:preview'), body)
}

/** 同一意图重试必须复用幂等键；改参数后由调用方生成新键 */
export function submitLeave(
  tenantId: string,
  body: SubmitLeaveRequest,
  idempotencyKey: string,
): Promise<LeaveApplication> {
  return apiPost<LeaveApplication>(tenantPath(tenantId, '/leave-applications'), body, { idempotencyKey })
}

export function listLeaveApplications(
  tenantId: string,
  query: { cursor?: string | null; pageSize?: number; status?: string | null } = {},
): Promise<CursorPage<LeaveApplication>> {
  return getCursorPage<LeaveApplication>(tenantPath(tenantId, '/leave-applications'), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    status: query.status,
  })
}

export function getLeaveApplication(tenantId: string, applicationId: string): Promise<LeaveApplication> {
  return apiGet<LeaveApplication>(
    tenantPath(tenantId, '/leave-applications/' + encodeURIComponent(applicationId)),
  )
}

export function withdrawLeave(
  tenantId: string,
  applicationId: string,
  version: number,
): Promise<LeaveApplication> {
  return apiPost<LeaveApplication>(
    tenantPath(tenantId, '/leave-applications/' + encodeURIComponent(applicationId) + '/actions/withdraw'),
    {},
    { idempotencyKey: createIdempotencyKey(), ifMatch: version },
  )
}
