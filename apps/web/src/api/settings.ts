import { apiGet, apiPatch, apiPost, apiPut, getCursorPage, mockEnabled, tenantPath } from './client'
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

export type MemberListItem = Pick<Member, 'membershipId' | 'displayName' | 'status'> &
  Partial<Pick<Member, 'phone' | 'email' | 'joinedAt'>> & {
    roles: (string | Member['roles'][number])[]
  }

export function listMembers(tenantId: string, cursor?: string): Promise<CursorPage<MemberListItem>> {
  return getCursorPage<MemberListItem>(tenantPath(tenantId, '/memberships'), { cursor })
}

export interface MemberRoleOption {
  roleId: string
  code: string
  name: string
  description?: string
  active: boolean
}

export async function listMemberRoles(tenantId: string): Promise<MemberRoleOption[]> {
  if (mockEnabled()) {
    const { items } = await listRoles(tenantId)
    return items.map(({ roleId, code, name, description }) => ({ roleId, code, name, description, active: true }))
  }
  const { items } = await apiGet<{ items: { id: string; code: string; name: string; status: string }[] }>(
    tenantPath(tenantId, '/roles'),
  )
  return items.map(({ id, code, name, status }) => ({ roleId: id, code, name, active: status === 'active' }))
}

export interface CreatedInvitation {
  invitationId: string
  email: string
  roleId: string
  employeeId?: string
  status: string
  expiresAt: string
}

export function inviteMember(
  tenantId: string,
  { email, roleId, employeeId, displayName }: {
    email: string; roleId: string; employeeId?: string | null; displayName?: string
  },
): Promise<CreatedInvitation | Member> {
  return apiPost<CreatedInvitation | Member>(tenantPath(tenantId, '/invitations'), {
    email,
    roleId,
    ...(employeeId ? { employeeId } : {}),
    ...(mockEnabled() && displayName ? { displayName } : {}),
  }, { idempotencyKey: createIdempotencyKey() })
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

export async function replaceMemberRoles(
  tenantId: string,
  membershipId: string,
  roleIds: string[],
): Promise<void> {
  await apiPut(tenantPath(tenantId, '/memberships/' + encodeURIComponent(membershipId) + '/roles'), {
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

interface GoAiSettings {
  modelConfigId: string | null
  allowedDataCategories: string[] | null
  features: Record<string, boolean> | null
  policyVersion: string
}

export type AiSettings = Omit<AiTenantSettings, 'version' | 'modelName'> & {
  version: number | string
  modelName: string | null
}

const featureNames: Record<string, string> = { knowledgeQa: '知识问答', leaveAssistant: '请假助手' }

function aiSettingsFromGo(data: GoAiSettings): AiSettings {
  return {
    modelConfigId: data.modelConfigId ?? '',
    modelName: null,
    allowedDataCategories: data.allowedDataCategories ?? [],
    features: Object.entries(data.features ?? {}).map(([code, enabled]) => ({
      code, enabled, name: Object.hasOwn(featureNames, code) ? featureNames[code] : code,
    })),
    version: data.policyVersion,
  }
}

export async function getAiSettings(tenantId: string): Promise<AiSettings> {
  const path = tenantPath(tenantId, '/settings/ai')
  if (mockEnabled()) return apiGet<AiTenantSettings>(path)
  return aiSettingsFromGo(await apiGet<GoAiSettings>(path))
}

export async function updateAiSettings(
  tenantId: string,
  { modelConfigId, features, allowedDataCategories, version }: AiSettings,
): Promise<AiSettings> {
  const path = tenantPath(tenantId, '/settings/ai')
  if (mockEnabled()) return apiPatch<AiTenantSettings>(path, { features, allowedDataCategories }, { ifMatch: version })
  return aiSettingsFromGo(await apiPatch<GoAiSettings>(path, {
    modelConfigId,
    features: Object.fromEntries(features.map(({ code, enabled }) => [code, enabled])),
    allowedDataCategories,
  }, { idempotencyKey: createIdempotencyKey() }))
}

export function aiDataCategories(): { value: string; label: string }[] {
  return mockEnabled()
    ? [
        { value: 'public_policy', label: '公开制度' },
        { value: 'leave_balance', label: '本人假期余额' },
        { value: 'org_directory', label: '组织与目录' },
        { value: 'salary', label: '薪酬' },
        { value: 'id_documents', label: '证件' },
      ]
    : [
        { value: 'public', label: '公开' },
        { value: 'internal', label: '内部' },
        { value: 'confidential', label: '机密' },
      ]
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
