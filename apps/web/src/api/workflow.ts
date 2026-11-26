import { apiGet, apiPost, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { ActOnTaskRequest, CursorPage, WorkflowInstance, WorkflowTask } from './types'

export function listWorkflowTasks(
  tenantId: string,
  query: { cursor?: string | null; pageSize?: number; status?: string | null; scope?: 'assigned' | 'all' } = {},
): Promise<CursorPage<WorkflowTask>> {
  return getCursorPage<WorkflowTask>(tenantPath(tenantId, '/workflows/tasks'), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    status: query.status,
    scope: query.scope,
  })
}

export function actOnTask(
  tenantId: string,
  taskId: string,
  body: ActOnTaskRequest,
): Promise<WorkflowTask> {
  return apiPost<WorkflowTask>(
    tenantPath(tenantId, '/workflows/tasks/' + encodeURIComponent(taskId) + '/actions/act'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function getWorkflowInstance(tenantId: string, instanceId: string): Promise<WorkflowInstance> {
  return apiGet<WorkflowInstance>(tenantPath(tenantId, '/workflows/instances/' + encodeURIComponent(instanceId)))
}
