import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus, { ElSelect } from 'element-plus'
import AttendanceRecordsView from '@/views/attendance/AttendanceRecordsView.vue'
import EmploymentDocumentsView from '@/views/people/EmploymentDocumentsView.vue'
import { freshApp, loginAs } from './helpers'

const { listEmployees, listAttendanceRecords, listExpiringEmploymentDocuments, listEmploymentDocuments, attachEmploymentDocument } = vi.hoisted(() => ({
  listEmployees: vi.fn(),
  listAttendanceRecords: vi.fn(),
  listExpiringEmploymentDocuments: vi.fn(),
  listEmploymentDocuments: vi.fn(),
  attachEmploymentDocument: vi.fn(),
}))

vi.mock('@/api/employees', () => ({ listEmployees }))
vi.mock('@/api/attendance', () => ({ listAttendanceRecords }))
vi.mock('@/api/cases', () => ({
  listExpiringEmploymentDocuments,
  listEmploymentDocuments,
  attachEmploymentDocument,
}))

const employeePage = {
  items: [{
    employeeId: 'employee_1',
    employmentId: 'employment_1',
    employeeNumber: 'E-001',
    displayName: '张三',
    departmentId: 'department_1',
    departmentName: '产品部',
  }, {
    employeeId: 'employee_2',
    employmentId: 'employment_2',
    employeeNumber: 'E-002',
    displayName: '李四',
    departmentId: 'department_1',
    departmentName: '产品部',
  }],
  page: { nextCursor: null },
}

async function mountAt(path: string, component: typeof AttendanceRecordsView | typeof EmploymentDocumentsView) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/t/:tenantId/:section/:page', component }],
  })
  await router.push(path)
  await router.isReady()
  return mount(component, { global: { plugins: [router, ElementPlus] } })
}

describe('员工目录选择器页面', () => {
  beforeEach(() => {
    freshApp()
    listEmployees.mockReset().mockResolvedValue(employeePage)
    listAttendanceRecords.mockReset().mockResolvedValue({ items: [] })
    listExpiringEmploymentDocuments.mockReset().mockResolvedValue({ items: [] })
    listEmploymentDocuments.mockReset().mockResolvedValue({ items: [] })
    attachEmploymentDocument.mockReset().mockResolvedValue({ documentId: 'document_1' })
  })

  it('考勤记录按选择的员工查询，并保留 URL 用工关系预填', async () => {
    await loginAs('13800000000')
    const wrapper = await mountAt('/t/tenant_1/attendance/records', AttendanceRecordsView)
    await flushPromises()

    expect(listEmployees).toHaveBeenCalledWith('tenant_1', { pageSize: 200, cursor: null })
    const employeeSelect = wrapper.findComponent(ElSelect)
    await employeeSelect.setValue('employment_1')
    await wrapper.findAll('button').find((button) => button.text().trim() === '查询')!.trigger('click')
    await flushPromises()

    expect(listAttendanceRecords).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      employmentId: 'employment_1',
      limit: 100,
    }))
    wrapper.unmount()

    const deepLinkWrapper = await mountAt('/t/tenant_1/attendance/records?employmentId=employment_from_link', AttendanceRecordsView)
    await flushPromises()
    expect(listAttendanceRecords).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      employmentId: 'employment_from_link',
    }))
    deepLinkWrapper.unmount()
  })

  it('员工材料归档沿用所选员工的用工关系编号', async () => {
    await loginAs('13800000000')
    listEmploymentDocuments.mockResolvedValue({
      items: [{
        documentId: 'document_existing',
        employmentId: 'employment_1',
        fileObjectId: 'file_existing',
        documentType: 'contract',
        status: 'ready',
        expiringSoon: false,
      }],
    })
    const wrapper = await mountAt('/t/tenant_1/people/documents', EmploymentDocumentsView)
    await flushPromises()

    const employeeSelect = wrapper.findComponent(ElSelect)
    await employeeSelect.setValue('employment_1')
    await wrapper.findAll('button').find((button) => button.text().trim() === '归档材料')!.trigger('click')
    expect(wrapper.find('.employment-doc-view__target').text()).toContain('张三')
    await employeeSelect.setValue('employment_2')
    await wrapper.get('input[placeholder="上传后返回的 fileObjectId"]').setValue('file_001')
    await wrapper.findAll('button').find((button) => button.text().trim() === '保存')!.trigger('click')
    await flushPromises()

    expect(attachEmploymentDocument).toHaveBeenCalledWith('tenant_1', expect.objectContaining({
      employmentId: 'employment_1',
      fileObjectId: 'file_001',
    }))
    expect(listEmploymentDocuments).toHaveBeenCalledWith('tenant_1', 'employment_1')
    expect(wrapper.text()).toContain('可检索')
    expect(wrapper.text()).not.toContain('ready')
    wrapper.unmount()
  })
})
