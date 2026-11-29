import { flushPromises, mount } from '@vue/test-utils'
import { createRouter, createMemoryHistory } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import AnalyticsView from '@/views/analytics/AnalyticsView.vue'

const { getMetricCatalog, queryMetrics } = vi.hoisted(() => ({
  getMetricCatalog: vi.fn(),
  queryMetrics: vi.fn(),
}))

vi.mock('@/api/analytics', () => ({ getMetricCatalog, queryMetrics }))
vi.mock('@/components/UsageBarChart.vue', () => ({
  default: {
    props: ['title', 'labels', 'values', 'unit'],
    template: '<div class="chart-stub">{{ title }} {{ labels.join(",") }} {{ values.join(",") }}</div>',
  },
}))

describe('数据分析页面', () => {
  beforeEach(() => {
    getMetricCatalog.mockReset()
    queryMetrics.mockReset()
    getMetricCatalog.mockResolvedValue({
      items: [
        { code: 'workforce.headcount', name: '在职人数' },
        { code: 'payroll.cost', name: '人力成本' },
        { code: 'payroll.cost_by_department', name: '部门人力成本' },
        { code: 'workforce.new_hires', name: '入职人数' },
      ],
    })
    queryMetrics.mockResolvedValue({
      results: [
        {
          code: 'payroll.cost',
          name: '人力成本',
          unit: '元',
          dimension: 'month',
          total: '30000.00',
          points: [
            { dimension: 'month:2026-10', dimensionLabel: '2026-10', value: '10000.00', unit: '元' },
            { dimension: 'month:2026-11', dimensionLabel: '2026-11', value: '20000.00', unit: '元' },
          ],
          calculatedFrom: '已发布工资单',
          caliber: '按应发合计统计',
        },
        {
          code: 'payroll.cost_by_department',
          name: '部门人力成本',
          unit: '各币种',
          dimension: 'department',
          total: '按部门与币种分组',
          points: [
            { dimension: 'dep_a:CNY', dimensionLabel: '研发部 · CNY', value: '30000.00', unit: 'CNY' },
            { dimension: 'dep_b:USD', dimensionLabel: '销售部 · USD', value: '5000.00', unit: 'USD' },
          ],
          calculatedFrom: '薪酬领域人力成本聚合',
          caliber: '按月、部门与币种分组',
        },
      ],
    })
  })

  it('默认展示人力成本月度图表、趋势和对应明细', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/analytics', component: AnalyticsView }],
    })
    await router.push('/t/tenant_1/analytics')
    await router.isReady()

    const wrapper = mount(AnalyticsView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    expect(queryMetrics).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      metrics: ['workforce.headcount', 'payroll.cost', 'payroll.cost_by_department'],
    }))
    expect(wrapper.text()).toContain('较首月增加 100.0%')
    expect(wrapper.text()).toContain('2026-10')
    expect(wrapper.text()).toContain('2026-11')
    expect(wrapper.text()).toContain('按月趋势')
    expect(wrapper.text()).toContain('部门人力成本')
    expect(wrapper.findAll('.chart-stub')).toHaveLength(3)
    expect(wrapper.text()).toContain('研发部 · CNY')
    expect(wrapper.text()).toContain('销售部 · USD')

    wrapper.unmount()
  })
})
