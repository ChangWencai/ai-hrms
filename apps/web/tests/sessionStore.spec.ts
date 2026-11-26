import { beforeEach, describe, expect, it } from 'vitest'
import { currentEpoch, isStaleEpoch } from '@/api/authToken'
import { useSessionStore } from '@/stores/session'
import { freshApp, loginAs } from './helpers'

describe('会话、企业切换与旧响应丢弃', () => {
  beforeEach(() => {
    freshApp()
  })

  it('登录后根据成员数量决定是否需要选企业', async () => {
    const auth = await loginAs('13800000000')
    const session = useSessionStore()
    expect(auth.accessToken).toBeTruthy()
    expect(session.isAuthenticated).toBe(true)
    expect(session.memberships.filter((item) => item.status === 'active')).toHaveLength(2)
    expect(session.needsTenantSelection).toBe(true)
    expect(session.tenantId).toBe('t_01')
  })

  it('切换企业后替换令牌、成员与能力快照', async () => {
    await loginAs('13800000000')
    const session = useSessionStore()
    const firstToken = session.accessToken
    const ok = await session.switchTenant('t_02')
    expect(ok).toBe(true)
    expect(session.tenantId).toBe('t_02')
    expect(session.needsTenantSelection).toBe(false)
    expect(session.accessToken).not.toBe(firstToken)
    expect(session.activeMembership?.tenantName).toBe('云杉医疗')
  })

  it('切换企业递增鉴权代号，旧响应被判定为过期', async () => {
    await loginAs('13800000000')
    const session = useSessionStore()
    const before = currentEpoch()
    expect(isStaleEpoch(before)).toBe(false)
    await session.switchTenant('t_02')
    expect(isStaleEpoch(before)).toBe(true)
    expect(currentEpoch()).toBeGreaterThan(before)
  })

  it('退出登录清空身份与企业级缓存', async () => {
    await loginAs('13800000000')
    const session = useSessionStore()
    await session.logout()
    expect(session.isAuthenticated).toBe(false)
    expect(session.tenantId).toBeNull()
    expect(session.user).toBeNull()
    expect(session.capabilities).toHaveLength(0)
  })

  it('平台身份不合并企业成员权限', async () => {
    await loginAs('13600000000')
    const session = useSessionStore()
    expect(session.isPlatform).toBe(true)
    expect(session.activeMembership).toBeNull()
    expect(session.can('platform.tenant.read')).toBe(true)
    expect(session.can('people.directory.read')).toBe(false)
  })
})
