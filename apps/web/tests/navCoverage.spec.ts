import { describe, expect, it } from 'vitest'
import { enterpriseNav, selfNav } from '@/router/nav'
import { routes } from '@/router/routes'

const tenantId = 't_test'
const tenantPrefix = '/t/:tenantId'

function collectTargets(): string[] {
  const targets: string[] = []
  const walk = (items: ReturnType<typeof enterpriseNav>): void => {
    for (const item of items) {
      targets.push(item.to)
      if (item.children) walk(item.children)
    }
  }
  walk(enterpriseNav(tenantId))
  return targets
}

// Enterprise routes are registered relative to '/t/:tenantId', so the
// registered path set is built by joining each child with that prefix.
function registeredEnterprisePaths(): Set<string> {
  const registered = new Set<string>()
  for (const route of routes) {
    if (route.path !== tenantPrefix) continue
    for (const child of route.children ?? []) {
      if (typeof child.path === 'string') registered.add(tenantPrefix + '/' + child.path)
    }
  }
  return registered
}

describe('企业导航覆盖', () => {
  it('每个导航项都指向已注册的企业页面', () => {
    const registered = registeredEnterprisePaths()
    const missing = collectTargets()
      .map((target) => target.replace('/t/' + tenantId, tenantPrefix))
      .filter((target) => !registered.has(target))
    expect(missing).toEqual([])
  })

  it('核心业务模块都有导航入口', () => {
    const targets = collectTargets().map((target) => target.replace('/t/' + tenantId, ''))
    const required = [
      '/recruitment',
      '/attendance',
      '/attendance/requests',
      '/attendance/adjustments',
      '/attendance/schedules',
      '/payroll',
      '/performance',
      '/training',
      '/knowledge',
      '/analytics',
      '/notifications',
      '/ai-governance',
      '/ai-evaluations',
    ]
    const missing = required.filter((suffix) => !targets.includes(suffix))
    expect(missing).toEqual([])
  })

  it('自助导航项都指向已注册的自助页面', () => {
    const registered = new Set<string>()
    for (const route of routes) {
      if (route.path === '/self') {
        for (const child of route.children ?? []) {
          if (typeof child.path === 'string') registered.add('/self/' + child.path)
        }
      }
    }
    const missing = selfNav
      .map((item) => item.to)
      .filter((target) => target !== '/self' && !registered.has(target))
    expect(missing).toEqual([])
  })

  it('自助端提供加班/出差/补卡申请入口', () => {
    const targets = selfNav.map((item) => item.to)
    expect(targets).toContain('/self/attendance-requests')
  })
})
