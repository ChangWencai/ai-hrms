import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import PeopleListView from '@/views/people/PeopleListView.vue'

const { listEmployees, exportEmployees, getDepartments } = vi.hoisted(() => ({
  listEmployees: vi.fn(),
  exportEmployees: vi.fn(),
  getDepartments: vi.fn(),
}))

vi.mock('@/api/employees', () => ({ listEmployees, exportEmployees }))
vi.mock('@/api/org', () => ({ getDepartments }))

describe('员工目录筛选', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    listEmployees.mockReset().mockResolvedValue({ items: [], page: { nextCursor: null } })
    exportEmployees.mockReset()
    getDepartments.mockReset().mockResolvedValue({ items: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('对姓名和工号输入做 250ms 防抖，并使用最新关键词查询', async () => {
    vi.useFakeTimers()
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/people', component: PeopleListView }],
    })
    await router.push('/t/tenant_1/people')
    await router.isReady()

    const wrapper = mount(PeopleListView, {
      global: { plugins: [router, pinia, ElementPlus] },
    })
    await flushPromises()
    expect(listEmployees).toHaveBeenCalledTimes(1)

    const search = wrapper.find('.filters__search input')
    await search.setValue('周')
    await vi.advanceTimersByTimeAsync(200)
    await search.setValue('周凯')
    await vi.advanceTimersByTimeAsync(249)
    await flushPromises()
    expect(listEmployees).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(listEmployees).toHaveBeenCalledTimes(2)
    expect(listEmployees.mock.calls[1][1]).toEqual(expect.objectContaining({ keyword: '周凯' }))

    wrapper.unmount()
  })

  it('目录为空时只显示一份空状态，筛选控件有可见关联标签', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/t/:tenantId/people', component: PeopleListView }],
    })
    await router.push('/t/tenant_1/people')
    await router.isReady()

    const wrapper = mount(PeopleListView, {
      global: { plugins: [router, pinia, ElementPlus] },
    })
    await flushPromises()

    expect(wrapper.findAll('.el-empty')).toHaveLength(1)
    expect(wrapper.findAll('.el-table')).toHaveLength(0)
    expect(wrapper.get('label[for="people-search"]').text()).toBe('姓名或工号')
    expect(wrapper.find('input#people-search').exists()).toBe(true)
    expect(wrapper.get('label[for="people-department"]').text()).toBe('部门')
    expect(wrapper.get('label[for="people-status"]').text()).toBe('用工状态')

    wrapper.unmount()
  })

  it('手机端以卡片展示员工关键信息并可打开档案', async () => {
    listEmployees.mockResolvedValueOnce({
      items: [{
        employeeId: 'employee_1',
        employmentId: 'employment_1',
        employeeNumber: 'E-001',
        displayName: '张三',
        legalEntityId: 'entity_1',
        legalEntityName: '星海科技（上海）有限公司',
        departmentId: 'department_1',
        departmentName: '产品部',
        positionId: 'position_1',
        positionName: '产品经理',
        employmentStatus: 'active',
        hiredOn: '2025-03-01',
        duplicateName: false,
      }],
      page: { nextCursor: null },
    })
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/t/:tenantId/people', component: PeopleListView },
        { path: '/t/:tenantId/people/:employeeId', name: 'people-detail', component: { template: '<div>员工档案</div>' } },
      ],
    })
    await router.push('/t/tenant_1/people')
    await router.isReady()

    const wrapper = mount(PeopleListView, {
      global: { plugins: [router, pinia, ElementPlus] },
    })
    await flushPromises()

    const card = wrapper.get('.people-mobile-card')
    expect(card.text()).toContain('张三')
    expect(card.text()).toContain('E-001')
    expect(card.text()).toContain('星海科技（上海）有限公司')
    expect(card.text()).toContain('产品部')
    expect(card.text()).toContain('产品经理')
    expect(card.text()).toContain('在职')
    expect(card.text()).toContain('2025-03-01')

    await card.get('button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/t/tenant_1/people/employee_1')
    expect(router.currentRoute.value.query.employmentId).toBe('employment_1')

    wrapper.unmount()
  })
})
