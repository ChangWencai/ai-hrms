import { apiGet, apiPatch, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { Department, JobLevel, LegalEntity, Position } from './types'

export function getDepartments(tenantId: string): Promise<{ items: Department[] }> {
  return apiGet<{ items: Department[] }>(tenantPath(tenantId, '/departments'))
}

export function createDepartment(
  tenantId: string,
  body: { name: string; code: string; parentId: string | null; managerName?: string | null },
): Promise<Department> {
  return apiPost<Department>(tenantPath(tenantId, '/departments'), body, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export function updateDepartment(
  tenantId: string,
  departmentId: string,
  body: { name?: string; managerName?: string | null; status?: 'active' | 'disabled' },
  version: number,
): Promise<Department> {
  return apiPatch<Department>(tenantPath(tenantId, '/departments/' + encodeURIComponent(departmentId)), body, {
    ifMatch: version,
  })
}

export function getPositions(tenantId: string): Promise<{ items: Position[] }> {
  return apiGet<{ items: Position[] }>(tenantPath(tenantId, '/positions'))
}

export function createPosition(
  tenantId: string,
  body: { name: string; code: string; level?: string | null },
): Promise<Position> {
  return apiPost<Position>(tenantPath(tenantId, '/positions'), body, { idempotencyKey: createIdempotencyKey() })
}

export function updatePosition(
  tenantId: string,
  positionId: string,
  body: { name?: string; level?: string | null; status?: 'active' | 'disabled' },
  version: number,
): Promise<Position> {
  return apiPatch<Position>(tenantPath(tenantId, '/positions/' + encodeURIComponent(positionId)), body, {
    ifMatch: version,
  })
}

/** 法人主体列表 */
export function listLegalEntities(tenantId: string): Promise<{ items: LegalEntity[] }> {
  return apiGet<{ items: LegalEntity[] }>(tenantPath(tenantId, '/legal-entities'))
}

/** 新建法人主体 */
export function createLegalEntity(
  tenantId: string,
  body: { code: string; name: string; countryCode?: string },
): Promise<LegalEntity> {
  return apiPost<LegalEntity>(tenantPath(tenantId, '/legal-entities'), body)
}

/** 修改法人主体 */
export function updateLegalEntity(
  tenantId: string,
  entityId: string,
  body: { name?: string; status?: string },
  version?: number,
): Promise<LegalEntity> {
  return apiPatch<LegalEntity>(
    tenantPath(tenantId, '/legal-entities/' + encodeURIComponent(entityId)),
    body,
    version === undefined ? {} : { ifMatch: version },
  )
}

/** 职级列表 */
export function listJobLevels(tenantId: string): Promise<{ items: JobLevel[] }> {
  return apiGet<{ items: JobLevel[] }>(tenantPath(tenantId, '/job-levels'))
}

/** 新建职级 */
export function createJobLevel(
  tenantId: string,
  body: { code: string; name: string; rankOrder?: number },
): Promise<JobLevel> {
  return apiPost<JobLevel>(tenantPath(tenantId, '/job-levels'), body)
}

/** 修改职级 */
export function updateJobLevel(
  tenantId: string,
  jobLevelId: string,
  body: { name?: string; rankOrder?: number; status?: string },
): Promise<JobLevel> {
  return apiPatch<JobLevel>(tenantPath(tenantId, '/job-levels/' + encodeURIComponent(jobLevelId)), body)
}

