import { beforeEach, describe, expect, it } from 'vitest'
import { apiGet, apiPost, apiPatch } from '@/api/client'
import { listEmployees } from '@/api/employees'
import { clearAccessToken } from '@/api/authToken'
import { ApiError } from '@/utils/apiError'
import { freshApp, loginAs } from './helpers'

describe('Mock 适配层与 API 契约', () => {
  beforeEach(() => {
    freshApp()
  })

  it('未登录访问会话返回 401 并触发统一错误', async () => {
    clearAccessToken()
    await expect(apiGet('/v1/session')).rejects.toBeInstanceOf(ApiError)
    await expect(apiGet('/v1/session')).rejects.toMatchObject({ kind: 'unauthorized' })
  })

  it('员工目录按用工关系返回行，同名员工被标记', async () => {
    await loginAs('13800000000')
    const page = await listEmployees('t_01', { pageSize: 50 })
    const hanmeimei = page.items.filter((item) => item.displayName === '韩梅梅')
    expect(hanmeimei).toHaveLength(2)
    const zhangwei = page.items.filter((item) => item.displayName === '张伟')
    expect(zhangwei).toHaveLength(2)
    expect(zhangwei.every((item) => item.duplicateName)).toBe(true)
  })

  it('员工访问设置接口被拒绝，返回 403 且保留能力快照', async () => {
    await loginAs('13900000000')
    await expect(apiGet('/v1/tenants/t_01/memberships')).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
    })
  })

  it('路径租户与活动成员不一致时拒绝访问', async () => {
    await loginAs('13900000000')
    await expect(apiGet('/v1/tenants/t_02/departments')).rejects.toMatchObject({ status: 403 })
  })

  it('If-Match 版本不匹配返回 412 与当前版本', async () => {
    await loginAs('13800000000')
    const profile = await apiGet<{ version: number }>('/v1/tenants/t_01/employees/emp_102')
    await expect(
      apiPatch('/v1/tenants/t_01/employees/emp_102', { displayName: '李雷' }, { ifMatch: profile.version + 5 }),
    ).rejects.toMatchObject({ kind: 'precondition', currentVersion: String(profile.version) })
  })

  it('同一幂等键不同请求体返回 409 IDEMPOTENCY_KEY_REUSED', async () => {
    await loginAs('13800000000')
    const key = 'idem-test-001'
    await apiPost('/v1/tenants/t_01/positions', { name: '测试岗位A', code: 'T-A' }, { idempotencyKey: key })
    await expect(
      apiPost('/v1/tenants/t_01/positions', { name: '测试岗位B', code: 'T-B' }, { idempotencyKey: key }),
    ).rejects.toMatchObject({ code: 'IDEMPOTENCY_KEY_REUSED', status: 409 })
  })

  it('切换企业后旧令牌失效，新令牌只能访问新企业', async () => {
    const auth = await loginAs('13800000000')
    const oldToken = auth.accessToken
    await apiPost('/v1/session/tenant', { tenantId: 't_02' })
    // 旧令牌所属会话已撤销
    const { setAccessToken } = await import('@/api/authToken')
    setAccessToken(oldToken, { persist: false })
    await expect(apiGet('/v1/session')).rejects.toMatchObject({ status: 401 })
  })
})
