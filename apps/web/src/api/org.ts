import { apiGet, apiPatch, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { Department, Position } from './types'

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
