import { apiGet, apiPatch, apiPost, downloadFile, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { CursorPage, EmployeeDirectoryItem, EmployeeProfile } from './types'

export interface EmployeeDirectoryQuery {
  cursor?: string | null
  pageSize?: number
  keyword?: string
  departmentId?: string | null
  status?: string | null
}

export function listEmployees(
  tenantId: string,
  query: EmployeeDirectoryQuery = {},
): Promise<CursorPage<EmployeeDirectoryItem>> {
  return getCursorPage<EmployeeDirectoryItem>(tenantPath(tenantId, '/employees'), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    keyword: query.keyword,
    departmentId: query.departmentId,
    status: query.status,
  })
}

export function getEmployee(
  tenantId: string,
  employeeId: string,
  employmentId?: string | null,
): Promise<EmployeeProfile> {
  return apiGet<EmployeeProfile>(tenantPath(tenantId, '/employees/' + encodeURIComponent(employeeId)), {
    params: employmentId ? { employmentId } : {},
  })
}

export function getSelfProfile(tenantId: string, employmentId?: string | null): Promise<EmployeeProfile> {
  return apiGet<EmployeeProfile>(tenantPath(tenantId, '/employees/self'), {
    params: employmentId ? { employmentId } : {},
  })
}

export function updateEmployee(
  tenantId: string,
  employeeId: string,
  body: {
    displayName?: string
    contact?: { phone?: string; email?: string; emergencyContact?: string }
  },
  version: number,
  employmentId?: string | null,
): Promise<EmployeeProfile> {
  return apiPatch<EmployeeProfile>(tenantPath(tenantId, '/employees/' + encodeURIComponent(employeeId)), body, {
    ifMatch: version,
    params: employmentId ? { employmentId } : {},
  })
}

/** 导出员工目录 CSV（PRD 数据导出 / 个人信息导出） */
export function exportEmployees(tenantId: string): Promise<{ blob: Blob; filename: string }> {
  return downloadFile(tenantPath(tenantId, '/employees/export'))
}

/** 办理任职变动(调岗/调部门/晋升/汇报关系变更),旧任职自动关闭并保留历史 */
export function changeAssignment(
  tenantId: string,
  employmentId: string,
  body: {
    departmentId?: string
    positionId?: string
    jobLevelId?: string
    managerEmploymentId?: string
    effectiveFrom?: string
    changeReasonCode?: string
    reason?: string
  },
): Promise<{
  assignmentId: string
  employmentId: string
  departmentId: string
  positionId: string
  jobLevelId?: string
  managerName?: string
  effectiveFrom: string
  previousClosedOn?: string
  changeReasonCode?: string
}> {
  return apiPost(
    tenantPath(tenantId, '/employments/' + encodeURIComponent(employmentId) + '/assignments'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

