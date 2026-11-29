import { afterEach, describe, expect, it } from 'vitest'
import type { AxiosAdapter } from 'axios'
import { createCase, getCase, listCasePositions, listCases } from '@/api/cases'
import { http } from '@/api/client'
import { createLegalEntity } from '@/api/org'
import { freshApp, loginAs } from './helpers'

const originalAdapter = http.defaults.adapter

afterEach(() => { http.defaults.adapter = originalAdapter })

describe('人事办理草稿', () => {
  it('创建三类草稿，按服务端返回的类型和编号读取；同一请求重试不会多建入职单', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenant = session.session.activeMembership!.tenantId
    const entity = await createLegalEntity(tenant, { code: 'HR', name: '测试法人' })
    const onboardingBody = {
      newEmployee: { displayName: '沈安' }, legalEntityId: entity.id, departmentId: 'dep_104', positionId: 'pos_104',
      employmentType: 'full_time', targetStartOn: '2026-12-01',
    }
    const onboarding = await createCase(tenant, 'onboarding', onboardingBody, 'onboarding-retry')
    const retried = await createCase(tenant, 'onboarding', onboardingBody, 'onboarding-retry')
    expect(retried.caseId).toBe(onboarding.caseId)
    const probation = await createCase(tenant, 'probation', { employmentId: 'empl_102', dueOn: '2026-12-20', evaluation: '达成目标' })
    const offboarding = await createCase(tenant, 'offboarding', { employmentId: 'empl_102', requestedLastDay: '2026-12-31', reasonCode: 'voluntary' })
    expect(offboarding.checklist).toEqual([
      { code: 'handover', label: '工作交接', done: false, required: true },
      { code: 'assets_return', label: '资产归还', done: false, required: false },
      { code: 'account_disable', label: '账号停用', done: false, required: false },
    ])
    for (const item of [onboarding, probation, offboarding]) {
      expect(await getCase(tenant, item.caseType, item.caseId)).toMatchObject({ status: 'draft', allowedActions: ['update_case', 'submit_workflow'] })
      const { items } = await listCases(tenant, item.caseType, { status: 'draft' })
      expect(items.filter((row) => row.caseId === item.caseId)).toHaveLength(1)
    }
    await expect(createCase(tenant, 'probation', { employmentId: 'empl_101' })).rejects.toMatchObject({ status: 409 })
  })

  it('适配 Go 列表没有 page 的响应及岗位 id/title 字段', async () => {
    const adapter: AxiosAdapter = async (config) => {
      const positions = config.url === '/v1/tenants/t_test/positions'
      if (!positions) expect(config.url).toBe('/v1/tenants/t_test/onboarding-cases')
      return { config, status: 200, statusText: 'OK', headers: {}, data: { items: positions
        ? [{ id: 'pos_1', title: '工程师', status: 'active' }, { id: 'pos_2', title: '已停用', status: 'disabled' }]
        : [{ caseId: 'oc_1' }] } }
    }
    http.defaults.adapter = adapter
    expect(await listCasePositions('t_test')).toEqual([{ id: 'pos_1', name: '工程师' }])
    expect(await listCases('t_test', 'onboarding')).toEqual({ items: [{ caseId: 'oc_1' }], page: { pageSize: 1, nextCursor: null } })
  })
})
