import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import PayrollView from '@/views/payroll/PayrollView.vue'

const { listPayrollPeriods, listPayslips, runPayroll, approvePayrollRun } = vi.hoisted(() => ({
  listPayrollPeriods: vi.fn(),
  listPayslips: vi.fn(),
  runPayroll: vi.fn(),
  approvePayrollRun: vi.fn(),
}))

vi.mock('@/api/payroll', () => ({
  listPayrollPeriods,
  listPayslips,
  runPayroll,
  approvePayrollRun,
}))

describe('薪酬页面', () => {
  beforeEach(() => {
    listPayrollPeriods.mockReset().mockResolvedValue({
      items: [{
        periodId: 'period_1',
        year: 2026,
        month: 11,
        periodStart: '2026-11-01',
        periodEnd: '2026-11-30',
        status: 'open',
        createdAt: '2026-11-01T00:00:00Z',
      }],
    })
    listPayslips.mockReset().mockResolvedValue({
      items: [{
        payslipId: 'payslip_1',
        employmentId: 'employment_1',
        status: 'published',
        components: [],
        gross: '12345.67',
        deductions: '0.00',
        net: '12345.67',
        currency: 'CNY',
        generatedAt: '2026-11-30T00:00:00Z',
      }],
    })
    runPayroll.mockReset().mockResolvedValue({
      runId: 'run_1',
      periodId: 'period_1',
      runNo: 1,
      status: 'calculated',
      employeeCount: 2,
      totalGross: '12345.67',
      totalNet: '12000.00',
      currency: 'CNY',
      allowedActions: ['approve'],
      employees: [],
      createdAt: '2026-11-30T00:00:00Z',
    })
    approvePayrollRun.mockReset()
  })

  it('uses readable status labels and presents batch totals as responsive metrics', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/payroll', component: PayrollView }],
    })
    await router.push('/t/tenant_1/payroll')
    await router.isReady()

    const wrapper = mount(PayrollView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    expect(wrapper.text()).toContain('进行中')
    expect(wrapper.text()).toContain('已发布')
    expect(wrapper.text()).not.toContain('open')
    expect(wrapper.text()).not.toContain('published')
    expect(wrapper.find('[aria-label="开启薪酬月"]').exists()).toBe(true)
    expect(wrapper.find('[aria-label="年份"]').exists()).toBe(true)
    expect(wrapper.find('[aria-label="月份"]').exists()).toBe(true)

    const periodCard = wrapper.find('.payroll-view__record-card')
    expect(periodCard.text()).toContain('2026-11')
    expect(periodCard.text()).toContain('2026-11-01 至 2026-11-30')
    expect(periodCard.text()).toContain('进行中')
    expect(periodCard.find('button').text()).toContain('执行核算')

    const payslipCard = wrapper.findAll('.payroll-view__record-card').at(-1)
    expect(payslipCard?.text()).toContain('12,345.67 CNY')
    expect(payslipCard?.text()).toContain('已发布')

    const calculateButton = wrapper.findAll('button').find((button) => button.text().includes('执行核算'))
    expect(calculateButton).toBeDefined()
    await calculateButton!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('待审批')
    expect(wrapper.text()).toContain('应发合计')
    expect(wrapper.text()).toContain('12,345.67 CNY')
    expect(wrapper.text()).toContain('12,000.00 CNY')
    expect(wrapper.text()).not.toContain('calculated')

    wrapper.unmount()
  })
})
