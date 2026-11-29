import { apiGet, apiPatch, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { Department, JobLevel, LegalEntity, Position } from './types'

// The gateway returns `id` and a path array; the demo dataset also carries staffing details.
type DepartmentResponse = Department | (Pick<Department, 'name' | 'code' | 'status' | 'version'> & {
  id: string; parentId?: string; path: string[]
})

function departmentView(row: DepartmentResponse): Department {
  if ('departmentId' in row) return row
  return { departmentId: row.id, parentId: row.parentId ?? null, name: row.name, code: row.code,
    status: row.status, version: row.version, path: row.path.join(' / '), managerName: null, headcount: null }
}

export async function getDepartments(tenantId: string): Promise<{ items: Department[] }> {
  const { items } = await apiGet<{ items: DepartmentResponse[] }>(tenantPath(tenantId, '/departments'))
  return { items: items.map(departmentView) }
}

export async function createDepartment(
  tenantId: string,
  body: { name: string; code: string; parentId: string | null },
): Promise<Department> {
  return departmentView(await apiPost<DepartmentResponse>(tenantPath(tenantId, '/departments'), body, {
    idempotencyKey: createIdempotencyKey(),
  }))
}

export async function updateDepartment(
  tenantId: string,
  departmentId: string,
  body: { name?: string; status?: 'active' | 'disabled' },
  version: number,
): Promise<Department> {
  return departmentView(await apiPatch<DepartmentResponse>(tenantPath(tenantId, '/departments/' + encodeURIComponent(departmentId)), body, {
    ifMatch: version,
  }))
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

