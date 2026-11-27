import { apiGet, apiPost, apiPut, getCursorPage, tenantPath } from './client'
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

/** 审批模板节点配置 */
export interface WorkflowTemplateNode {
  code: string
  name: string
  assigneeType: string
  permissionCode?: string
  membershipId?: string
  dueInHours?: number
}

export interface WorkflowTemplateConfig {
  templateCode: string
  name: string
  versionNo: number
  nodes: WorkflowTemplateNode[]
  allowedActions: string[]
}

/** 查询审批模板当前配置 */
export function getWorkflowTemplate(tenantId: string, templateCode: string): Promise<WorkflowTemplateConfig> {
  return apiGet<WorkflowTemplateConfig>(
    tenantPath(tenantId, '/workflows/templates/' + encodeURIComponent(templateCode)),
  )
}

/** 配置审批节点负责人与顺序(发布新版本) */
export function configureWorkflowTemplate(
  tenantId: string,
  templateCode: string,
  nodes: WorkflowTemplateNode[],
): Promise<WorkflowTemplateConfig> {
  return apiPut<WorkflowTemplateConfig>(
    tenantPath(tenantId, '/workflows/templates/' + encodeURIComponent(templateCode)),
    { nodes },
  )
}
