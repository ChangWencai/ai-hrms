import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as performanceApi from '@/api/performance'

describe('绩效模板', () => {
  it('可新建模板并查询到评分项', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await performanceApi.createPerformanceTemplate(tenantId, {
      code: 'tpl-t1',
      name: '研发季度考核',
      sections: [
        { code: 'goals', title: '业绩目标', sectionType: 'goals', weight: 70 },
        { code: 'values', title: '价值观', sectionType: 'values', weight: 30 },
      ],
    })
    expect(created.sections.length).toBe(2)
    expect(created.sections[0].weight).toBe(70)
    const listed = await performanceApi.listPerformanceTemplates(tenantId)
    expect(listed.items.some((item) => item.code === 'tpl-t1')).toBe(true)
  })
})
