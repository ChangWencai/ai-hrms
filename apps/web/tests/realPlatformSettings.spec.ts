import type { AxiosRequestConfig } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { http } from '@/api/client'
import { resetAuthTokenForTests, setAccessToken } from '@/api/authToken'
import * as platform from '@/api/platform'
import { aiDataCategories, getAiSettings, updateAiSettings } from '@/api/settings'
import { useSessionStore } from '@/stores/session'

const originalAdapter = http.defaults.adapter
const tenant = {
  tenantId: 't_42', code: 'xinghe', name: '星河', status: 'active', timezone: 'Asia/Shanghai',
  planCode: 'trial', planName: '试用套餐', memberCount: 4, trialEndsAt: '2026-12-15T00:00:00Z',
  createdAt: '2026-11-15T00:00:00Z',
}
const usage = { tenantId: 't_42', memberCount: 4, activeEmployees: 0, aiRuns: 0, aiInputTokens: 0,
  aiOutputTokens: 0, parsedDocuments: 0, fileBytes: 0 }

type Exchange = { method: string; path: string; result: unknown; inspect?: (config: AxiosRequestConfig) => void }
let exchanges: Exchange[]
function serve(...requests: Exchange[]) { exchanges = requests }

beforeEach(() => {
  vi.stubEnv('VITE_USE_MOCK', 'false')
  resetAuthTokenForTests()
  setActivePinia(createPinia())
  exchanges = []
  http.defaults.adapter = async (config) => {
    const next = exchanges.shift()
    if (!next) throw Error(`Unexpected ${config.method} ${config.url}`)
    expect(config.method).toBe(next.method)
    expect(config.url).toBe(next.path)
    next.inspect?.(config)
    return { config, data: next.result, status: 200, statusText: 'OK', headers: {} }
  }
})

afterEach(() => {
  http.defaults.adapter = originalAdapter
  vi.unstubAllEnvs()
  expect(exchanges).toEqual([])
})

describe('Go 网关平台和 AI 设置', () => {
  it('登录和恢复识别独立平台身份，不混入租户权限', async () => {
    const response = {
      identityType: 'platform', user: { id: 'u_7', displayName: '运营' }, activeMembership: null,
      memberships: [{ tenantId: 't_42', tenantName: '星河', membershipId: 'm_9', displayName: '运营', status: 'active', roles: [] }],
      permissions: { codes: ['platform.tenant.read', 'platform.usage.read'], policyVersion: 'platform' },
    }
    serve(
      { method: 'post', path: '/v1/session/login', result: { ...response, accessToken: 'platform-token', refreshToken: 'platform-refresh', expiresAt: '2026-11-29T12:00:00Z' } },
      { method: 'get', path: '/v1/session', result: response, inspect: ({ headers }) => expect(headers?.Authorization).toBe('Bearer platform-token') },
    )
    await useSessionStore().login({ phone: '13800139000', password: 'password-12345' })
    setActivePinia(createPinia())
    const restored = useSessionStore()
    expect(await restored.restore()).toBe(true)
    expect(restored.isPlatform).toBe(true)
    expect(restored.tenantId).toBeNull()
    expect(restored.memberships).toHaveLength(1)
    expect(restored.canPlatform('platform.usage.read')).toBe(true)
    expect(restored.can('platform.usage.read')).toBe(false)
    expect(restored.can('tenant.ai_config.write')).toBe(false)
  })

  it('保留租户游标和真实用量，不补造额度、趋势或缺失的月度数字', async () => {
    setAccessToken('platform-token')
    serve(
      { method: 'get', path: '/v1/platform/tenants', result: { items: [tenant], page: { pageSize: 50, nextCursor: 'opaque+cursor=' } } },
      { method: 'get', path: '/v1/platform/tenants', result: { items: [], page: { pageSize: 50, nextCursor: null } }, inspect: ({ params }) => expect(params.cursor).toBe('opaque+cursor=') },
      { method: 'get', path: '/v1/platform/tenants/t_42', result: tenant },
      { method: 'get', path: '/v1/platform/tenants/t_42/usage', result: { ...usage, periodStart: '2026-11-01', aiRuns: 8, aiInputTokens: 120, aiOutputTokens: 30, fileBytes: 2048 } },
      { method: 'get', path: '/v1/platform/tenants/t_42/usage', result: usage },
    )
    const page = await platform.listPlatformTenants()
    expect(page.items[0]).toMatchObject({ name: '星河', plan: '试用套餐', employeeCount: null, trialEndsOn: tenant.trialEndsAt })
    expect((await platform.listPlatformTenants(page.page.nextCursor)).items).toEqual([])
    expect(await platform.getPlatformTenant(tenant.tenantId)).toEqual(page.items[0])
    const summary = await platform.getPlatformUsage(tenant.tenantId)
    expect(summary).toMatchObject({ period: '2026-11-01', capturedAt: null, series: [] })
    expect(Object.fromEntries(summary.metrics.map(({ metric, used }) => [metric, used]))).toMatchObject({ aiRuns: 8, activeEmployees: 0, aiInputTokens: 120, aiOutputTokens: 30, fileBytes: 2048 })
    expect(summary.metrics.every(({ limit }) => limit === null)).toBe(true)
    expect(await platform.getPlatformUsage(tenant.tenantId)).toMatchObject({ period: null, metrics: [{ metric: 'memberCount', used: 4 }] })
  })

  it('AI 设置使用 Go 功能键值表、合法分类和已存在的模型标识', async () => {
    const path = '/v1/tenants/t_42/settings/ai'
    const response = { modelConfigId: 'mdl_8', features: { knowledgeQa: true, customTool: false }, allowedDataCategories: ['public'], policyVersion: '12' }
    serve(
      { method: 'get', path, result: response },
      { method: 'patch', path, result: { ...response, features: { knowledgeQa: false, customTool: false }, allowedDataCategories: ['public', 'internal'], policyVersion: '13' },
        inspect: ({ data }) => expect(JSON.parse(data)).toEqual({ modelConfigId: 'mdl_8', features: { knowledgeQa: false, customTool: false }, allowedDataCategories: ['public', 'internal'] }) },
    )
    const settings = await getAiSettings('t_42')
    expect(settings.modelName).toBeNull()
    expect(settings.version).toBe('12')
    expect(aiDataCategories().map(({ value }) => value)).toEqual(['public', 'internal', 'confidential'])
    settings.features.find(({ code }) => code === 'knowledgeQa')!.enabled = false
    settings.allowedDataCategories.push('internal')
    expect(await updateAiSettings('t_42', settings)).toMatchObject({ version: '13' })
  })
})
