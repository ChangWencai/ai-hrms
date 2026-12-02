import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus, { ElSelect } from 'element-plus'
import PayrollConfigView from '@/views/payroll/PayrollConfigView.vue'
import StatutoryView from '@/views/payroll/StatutoryView.vue'
import { freshApp, loginAs } from './helpers'
import { useSessionStore } from '@/stores/session'

const {
  listEmployees,
  listPayStructures,
  listCompensationRecords,
  createCompensationRecord,
  createPayStructure,
  activatePayStructure,
  listRegionalContributionRules,
  createRegionalContributionRule,
  setStatutoryProfile,
} = vi.hoisted(() => ({
  listEmployees: vi.fn(),
  listPayStructures: vi.fn(),
  listCompensationRecords: vi.fn(),
  createCompensationRecord: vi.fn(),
  createPayStructure: vi.fn(),
  activatePayStructure: vi.fn(),
  listRegionalContributionRules: vi.fn(),
  createRegionalContributionRule: vi.fn(),
  setStatutoryProfile: vi.fn(),
}))

vi.mock('@/api/employees', () => ({ listEmployees }))
vi.mock('@/api/payroll', () => ({
  listPayStructures,
  listCompensationRecords,
  createCompensationRecord,
  createPayStructure,
  activatePayStructure,
  listRegionalContributionRules,
  createRegionalContributionRule,
  setStatutoryProfile,
}))

const directoryPage = {
  items: [{
    employeeId: 'employee_1',
    employmentId: 'employment_1',
    employeeNumber: 'E-001',
    displayName: '张三',
    departmentId: 'department_1',
    departmentName: '产品部',
  }],
  page: { nextCursor: null },
}

async function mountAt(path: string, component: typeof PayrollConfigView | typeof StatutoryView) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: path.replace('tenant_1', ':tenantId'), component }],
  })
  await router.push(path)
  await router.isReady()
  return mount(component, { global: { plugins: [router, ElementPlus] } })
}

describe('薪酬档案员工选择', () => {
  beforeEach(() => {
    freshApp()
    listEmployees.mockReset().mockResolvedValue(directoryPage)
    listPayStructures.mockReset().mockResolvedValue({
      items: [{
        structureId: 'structure_1',
        code: 'standard',
        name: '标准月薪',
        versionNo: 1,
        status: 'active',
        components: [],
      }],
    })
    listCompensationRecords.mockReset().mockResolvedValue({ items: [] })
    createCompensationRecord.mockReset().mockResolvedValue({})
    createPayStructure.mockReset()
    activatePayStructure.mockReset()
    listRegionalContributionRules.mockReset().mockResolvedValue({ items: [] })
    createRegionalContributionRule.mockReset()
    setStatutoryProfile.mockReset().mockResolvedValue({})
  })

  it('有员工目录权限时可按员工选择薪酬档案对象', async () => {
    await loginAs('13800000000')
    const wrapper = await mountAt('/t/tenant_1/payroll/config', PayrollConfigView)
    await flushPromises()

    expect(wrapper.text()).toContain('生效中')
    expect(wrapper.text()).not.toContain('active')
    await wrapper.findAll('.el-tabs__item').find((tab) => tab.text().includes('薪酬档案'))!.trigger('click')
    await wrapper.findAll('button').find((button) => button.text().trim() === '新增')!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).not.toContain('暂无薪酬档案')
    expect(listEmployees).toHaveBeenCalledWith('tenant_1', { pageSize: 200, cursor: null })
    expect(wrapper.text()).toContain('搜索姓名、工号或部门')
    const saveButton = wrapper.findAll('.form-actions button').at(-2)!
    expect(saveButton.attributes()).toHaveProperty('disabled')
    const employeeSelect = wrapper.findAllComponents(ElSelect)[0]
    await employeeSelect.setValue('employment_1')
    await wrapper.get('input[placeholder="如 15000.00"]').setValue('15000.00')
    expect(saveButton.attributes('disabled')).toBeUndefined()
    await wrapper.findAll('.form-actions button').at(-2)!.trigger('click')
    await flushPromises()

    expect(createCompensationRecord).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      employmentId: 'employment_1',
      structureId: 'structure_1',
      validFrom: expect.any(String),
    }))
    wrapper.unmount()
  })

  it('缺少员工目录权限时不请求员工列表，并保留编号输入', async () => {
    await loginAs('13800000000')
    const session = useSessionStore()
    session.permissions.capabilityCodes = session.permissions.capabilityCodes.filter((code) => code !== 'employee.profile.read')
    const wrapper = await mountAt('/t/tenant_1/payroll/config', PayrollConfigView)
    await flushPromises()

    await wrapper.findAll('.el-tabs__item').find((tab) => tab.text().includes('薪酬档案'))!.trigger('click')
    await wrapper.findAll('button').find((button) => button.text().trim() === '新增')!.trigger('click')
    await flushPromises()

    expect(listEmployees).not.toHaveBeenCalled()
    expect(wrapper.find('input[placeholder="输入用工关系编号"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('社保档案也可用员工选择器，并正确提交所选用工关系', async () => {
    await loginAs('13800000000')
    const wrapper = await mountAt('/t/tenant_1/payroll/statutory', StatutoryView)
    await flushPromises()

    await wrapper.findAll('.el-tabs__item').find((tab) => tab.text().includes('员工社保档案'))!.trigger('click')
    await wrapper.findAll('button').find((button) => button.text().trim() === '新增档案')!.trigger('click')
    await flushPromises()

    expect(wrapper.findAllComponents(ElSelect)).toHaveLength(1)
    await wrapper.findComponent(ElSelect).setValue('employment_1')
    await wrapper.get('input[placeholder="如 15000.00"]').setValue('15000.00')
    await wrapper.findAll('.form-actions button').at(-2)!.trigger('click')
    await flushPromises()

    expect(setStatutoryProfile).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      employmentId: 'employment_1',
      baseAmount: '15000.00',
      housingFundBase: '15000.00',
      validFrom: expect.any(String),
    }))
    wrapper.unmount()
  })

  it('社保规则费率与基数成对排列，并为输入提供清晰的辅助标签', async () => {
    await loginAs('13800000000')
    const wrapper = await mountAt('/t/tenant_1/payroll/statutory', StatutoryView)
    await flushPromises()

    await wrapper.findAll('button').find((button) => button.text().trim() === '新增规则')!.trigger('click')
    await flushPromises()

    expect(wrapper.findAll('.statutory-view__paired-fields')).toHaveLength(5)
    expect(wrapper.get('input[aria-label="缴费基数下限"]').attributes('aria-label')).toBe('缴费基数下限')
    expect(wrapper.get('input[aria-label="养老个人缴费比例"]').attributes('placeholder')).toBe('个人 %')
    expect(wrapper.get('input[aria-label="养老单位缴费比例"]').attributes('placeholder')).toBe('单位 %')
    wrapper.unmount()
  })
})
