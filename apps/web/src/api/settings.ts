import { apiGet, apiPatch, apiPost, apiPut, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type {
  AiTenantSettings,
  AuditEvent,
  CursorPage,
  DataScopeRule,
  Member,
  PermissionCatalogItem,
  Role,
} from './types'

export function listMembers(tenantId: string): Promise<{ items: Member[] }> {
  return apiGet<{ items: Member[] }>(tenantPath(tenantId, '/memberships'))
}

export function inviteMember(
  tenantId: string,
  body: { email: string; roleId: string; employeeId?: string | null; displayName?: string },
): Promise<Member> {
  return apiPost<Member>(tenantPath(tenantId, '/invitations'), body, { idempotencyKey: createIdempotencyKey() })
}

export function listPermissionCatalog(tenantId: string): Promise<{ items: PermissionCatalogItem[] }> {
  return apiGet<{ items: PermissionCatalogItem[] }>(tenantPath(tenantId, '/permissions'))
}

export function listRoles(tenantId: string): Promise<{ items: Role[] }> {
  return apiGet<{ items: Role[] }>(tenantPath(tenantId, '/roles'))
}

export function createRole(
  tenantId: string,
  body: { code: string; name: string; description: string; permissionCodes: string[] },
): Promise<Role> {
  return apiPost<Role>(tenantPath(tenantId, '/roles'), body, { idempotencyKey: createIdempotencyKey() })
}

export function updateRole(
  tenantId: string,
  roleId: string,
  body: { name?: string; description?: string },
  version: number,
): Promise<Role> {
  return apiPatch<Role>(tenantPath(tenantId, '/roles/' + encodeURIComponent(roleId)), body, { ifMatch: version })
}

export function replaceRolePermissions(
  tenantId: string,
  roleId: string,
  permissionCodes: string[],
): Promise<Role> {
  return apiPut<Role>(tenantPath(tenantId, '/roles/' + encodeURIComponent(roleId) + '/permissions'), {
    permissionCodes,
  })
}

export function replaceMemberRoles(
  tenantId: string,
  membershipId: string,
  roleIds: string[],
): Promise<Member> {
  return apiPut<Member>(tenantPath(tenantId, '/memberships/' + encodeURIComponent(membershipId) + '/roles'), {
    roleIds,
  })
}

export function getRoleDataScopes(tenantId: string, roleId: string): Promise<{ items: DataScopeRule[] }> {
  return apiGet<{ items: DataScopeRule[] }>(
    tenantPath(tenantId, '/roles/' + encodeURIComponent(roleId) + '/data-scopes'),
  )
}

export function replaceRoleDataScopes(
  tenantId: string,
  roleId: string,
  items: { resourceCode: string; scopeType: DataScopeRule['scopeType']; scopeConfig: string[] }[],
): Promise<{ items: DataScopeRule[] }> {
  return apiPut<{ items: DataScopeRule[] }>(
    tenantPath(tenantId, '/roles/' + encodeURIComponent(roleId) + '/data-scopes'),
    { items },
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function getAiSettings(tenantId: string): Promise<AiTenantSettings> {
  return apiGet<AiTenantSettings>(tenantPath(tenantId, '/settings/ai'))
}

export function updateAiSettings(
  tenantId: string,
  body: Partial<AiTenantSettings>,
  version: number,
): Promise<AiTenantSettings> {
  return apiPatch<AiTenantSettings>(tenantPath(tenantId, '/settings/ai'), body, { ifMatch: version })
}

export interface AuditQuery {
  cursor?: string | null
  pageSize?: number
  from?: string
  to?: string
  actionCode?: string
  outcome?: string
  category?: string
}

export function listAuditEvents(tenantId: string, query: AuditQuery = {}): Promise<CursorPage<AuditEvent>> {
  return getCursorPage<AuditEvent>(tenantPath(tenantId, '/audit/events'), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    from: query.from,
    to: query.to,
    actionCode: query.actionCode,
    outcome: query.outcome,
    category: query.category,
  })
}
