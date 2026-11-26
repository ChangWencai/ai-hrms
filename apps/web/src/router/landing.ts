import type { useSessionStore } from '@/stores/session'

type SessionStore = ReturnType<typeof useSessionStore>

/** 按能力决定可访问的首页：有 AI 权限进工作台，否则进首个可访问的工作页 */
export function enterpriseLanding(session: SessionStore, tenantId: string): string {
  const base = '/t/' + tenantId
  if (session.can('ai.chat.use')) return base + '/ai'
  if (session.can('people.directory.read')) return base + '/people'
  if (session.can('workflow.task.read')) return base + '/workflow/tasks'
  if (session.can('knowledge.document.read')) return base + '/knowledge'
  return '/self'
}

export function defaultLanding(session: SessionStore): string {
  if (session.isPlatform) return '/platform/tenants'
  if (session.needsTenantSelection) return '/select-tenant'
  const tenantId = session.tenantId
  if (!tenantId) {
    return session.memberships.some((item) => item.status === 'active') ? '/select-tenant' : '/self'
  }
  return enterpriseLanding(session, tenantId)
}
