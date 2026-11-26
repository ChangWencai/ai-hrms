import type { Router } from 'vue-router'
import { useSessionStore } from '@/stores/session'
import { defaultLanding, enterpriseLanding } from './landing'

function tenantParamOf(value: unknown): string | null {
  if (typeof value === 'string' && value) return value
  if (Array.isArray(value) && typeof value[0] === 'string') return value[0]
  return null
}

export function installGuards(router: Router): void {
  router.beforeEach(async (to) => {
    const session = useSessionStore()

    if (to.meta.public) {
      if (to.name === 'login' && session.isAuthenticated) return defaultLanding(session)
      return true
    }

    if (!session.isAuthenticated) {
      const restored = await session.restore()
      if (!restored) return { name: 'login', query: { redirect: to.fullPath } }
    }

    if (to.name === 'select-tenant') {
      if (session.isPlatform) return { name: 'platform-tenants' }
      return true
    }

    if (to.meta.platformOnly) {
      if (!session.isPlatform) return { name: 'forbidden', query: { reason: 'platform' } }
      return true
    }

    const tenantId = tenantParamOf(to.params.tenantId)
    if (tenantId) {
      if (session.isPlatform && !session.activeMembership) return { name: 'platform-tenants' }
      if (!session.activeMembership) return { name: 'select-tenant' }
      if (session.activeMembership.tenantId !== tenantId) {
        const switched = await session.switchTenant(tenantId)
        if (!switched) return { name: 'select-tenant' }
      }
    }

    if (!tenantId && !session.activeMembership) {
      if (session.isPlatform) return { name: 'platform-tenants' }
      return { name: 'select-tenant' }
    }

    if (to.name === 'tenant-home' && tenantId) {
      return enterpriseLanding(session, tenantId)
    }

    if (to.meta.capability && !session.can(to.meta.capability)) {
      return { name: 'forbidden', query: { from: to.fullPath } }
    }

    return true
  })
}