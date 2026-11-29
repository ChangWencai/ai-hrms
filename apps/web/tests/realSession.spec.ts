import type { AxiosAdapter } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetAuthTokenForTests } from '@/api/authToken'
import { http } from '@/api/client'
import { useSessionStore } from '@/stores/session'

const user = { id: 'u_10', displayName: '林宁' }
const first = { tenantId: 't_10', tenantName: '甲公司', membershipId: 'm_10', displayName: '林宁', status: 'active', roles: ['owner'] }
const second = { tenantId: 't_20', tenantName: '乙公司', membershipId: 'm_20', displayName: '林宁', status: 'active', roles: ['employee'] }
const companySession = {
  user,
  activeMembership: first,
  memberships: [first, second],
  permissions: { codes: ['ai.use', 'employee.profile.read'], policyVersion: 'p_10' },
}
const secondSession = {
  ...companySession,
  activeMembership: second,
  memberships: [first, second, { ...first, tenantId: 't_30', membershipId: 'm_30', status: 'suspended' }],
  permissions: { codes: ['employee.self.read'], policyVersion: 'p_20' },
}
const credentials = { phone: '13812345678', password: 'Password-1234' }
const registration = { ...credentials, tenantName: '甲公司', ownerName: '林宁', verificationCode: '123456' }
const expiresAt = '2026-11-29T12:00:00Z'

interface Exchange {
  method: string
  path: string
  bearer?: string
  body?: unknown
  data?: unknown
  status?: number
}

function serve(...exchanges: Exchange[]): void {
  const adapter: AxiosAdapter = async (config) => {
    const next = exchanges.shift()
    if (!next) throw new Error(`Unexpected request: ${config.method} ${config.url}`)
    expect(config.method).toBe(next.method)
    expect(config.url).toBe(next.path)
    expect(config.headers.toJSON().Authorization).toBe(next.bearer && `Bearer ${next.bearer}`)
    expect(config.data === undefined ? undefined : JSON.parse(config.data)).toEqual(next.body)
    return { config, data: next.data, status: next.status ?? 200, statusText: '', headers: {} }
  }
  http.defaults.adapter = adapter
  pending = exchanges
}

function reload() {
  const storage = { ...sessionStorage }
  resetAuthTokenForTests()
  for (const [key, value] of Object.entries(storage)) sessionStorage.setItem(key, value)
  setActivePinia(createPinia())
  return useSessionStore()
}

const originalAdapter = http.defaults.adapter
let pending: Exchange[] = []

beforeEach(() => {
  vi.stubEnv('VITE_USE_MOCK', 'false')
  resetAuthTokenForTests()
  setActivePinia(createPinia())
  pending = []
})

afterEach(() => {
  http.defaults.adapter = originalAdapter
  vi.unstubAllEnvs()
  expect(pending).toHaveLength(0)
})

describe('Go 网关会话', () => {
  it('企业注册后使用 Go 权限码门控，并在页面重载后恢复会话', async () => {
    serve(
      { method: 'post', path: '/v1/tenant-registrations', body: registration, status: 201, data: { ...companySession, accessToken: 'register-access', refreshToken: 'register-refresh', expiresAt } },
      { method: 'get', path: '/v1/session', bearer: 'register-access', data: companySession },
    )

    const session = useSessionStore()
    await session.register(registration)
    expect(session.user?.userId).toBe('u_10')
    expect(session.tenantId).toBe('t_10')
    expect(session.isAuthenticated).toBe(true)
    expect(session.can(['ai.use', 'employee.profile.read'])).toBe(true)
    expect(session.can('platform.tenant.read')).toBe(false)

    const restored = reload()
    expect(await restored.restore()).toBe(true)
    expect(restored.tenantId).toBe('t_10')
    expect(restored.permissions.policyVersion).toBe('p_10')
    expect(restored.can('employee.profile.read')).toBe(true)
  })

  it('切换后恢复同一企业，轮换刷新令牌，退出后可以重新登录', async () => {
    serve(
      { method: 'post', path: '/v1/session/login', body: credentials, data: { ...companySession, accessToken: 'login-access', refreshToken: 'login-refresh', expiresAt } },
      { method: 'post', path: '/v1/session/tenant', body: { tenantId: 't_20' }, bearer: 'login-access', data: { ...secondSession, accessToken: 'switch-access', refreshToken: 'switch-refresh', expiresAt } },
      { method: 'get', path: '/v1/session', bearer: 'switch-access', status: 401 },
      { method: 'post', path: '/v1/session/refresh', body: { refreshToken: 'switch-refresh' }, data: { ...secondSession, accessToken: 'rotated-access', refreshToken: 'rotated-refresh', expiresAt } },
      { method: 'post', path: '/v1/session/logout', body: { refreshToken: 'rotated-refresh' }, status: 204 },
      { method: 'post', path: '/v1/session/login', body: credentials, data: { ...companySession, accessToken: 'new-access', refreshToken: 'new-refresh', expiresAt } },
    )

    const session = useSessionStore()
    await session.login(credentials)
    expect(session.needsTenantSelection).toBe(true)
    expect(await session.switchTenant('t_20')).toBe(true)
    expect(session.memberships.find((item) => item.tenantId === 't_30')?.status).toBe('disabled')
    expect(session.can('employee.profile.read')).toBe(false)

    const restored = reload()
    expect(await Promise.all([restored.restore(), restored.restore()])).toEqual([true, true])
    expect(restored.tenantId).toBe('t_20')
    expect(restored.accessToken).toBe('rotated-access')
    expect(restored.can('employee.self.read')).toBe(true)
    expect(restored.needsTenantSelection).toBe(false)

    await restored.logout()
    expect(restored.isAuthenticated).toBe(false)
    const afterLogout = reload()
    expect(await afterLogout.restore()).toBe(false)
    await afterLogout.login(credentials)
    expect(afterLogout.isAuthenticated).toBe(true)
    expect(afterLogout.tenantId).toBe('t_10')
  })

  it('刷新令牌也失效时清除旧会话，重新登录后可恢复无租户身份', async () => {
    const userSession = { user, activeMembership: null, memberships: [] }
    serve(
      { method: 'post', path: '/v1/session/login', body: credentials, data: { ...companySession, accessToken: 'expired-access', refreshToken: 'expired-refresh', expiresAt } },
      { method: 'get', path: '/v1/session', bearer: 'expired-access', status: 401 },
      { method: 'post', path: '/v1/session/refresh', body: { refreshToken: 'expired-refresh' }, status: 401 },
      { method: 'post', path: '/v1/session/login', body: credentials, status: 401 },
      { method: 'post', path: '/v1/session/login', body: credentials, data: { ...userSession, accessToken: 'user-access', refreshToken: 'user-refresh', expiresAt } },
      { method: 'get', path: '/v1/session', bearer: 'user-access', data: userSession },
    )

    await useSessionStore().login(credentials)
    const expired = reload()
    expect(await expired.restore()).toBe(false)
    expect(expired.accessToken).toBeNull()
    expect(expired.user).toBeNull()
    const anonymous = reload()
    expect(await anonymous.restore()).toBe(false)
    await expect(anonymous.login(credentials)).rejects.toMatchObject({ kind: 'unauthorized' })
    expect(anonymous.error?.kind).toBe('unauthorized')
    await anonymous.login(credentials)
    const restored = reload()
    expect(await restored.restore()).toBe(true)
    expect(restored.tenantId).toBeNull()
    expect(restored.capabilities).toEqual([])
  })
})
