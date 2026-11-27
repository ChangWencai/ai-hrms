import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as casesApi from '@/api/cases'

describe('员工材料', () => {
  it('归档材料后可按用工关系查询', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const created = await casesApi.attachEmploymentDocument(tenantId, {
      employmentId: 'empl_101',
      fileObjectId: 'file_001',
      documentType: 'contract',
      documentNo: 'HT-2026-001',
      signedOn: '2026-01-05',
      validFrom: '2026-01-05',
      validTo: '2029-01-04',
    })
    expect(created.documentType).toBe('contract')
    const listed = await casesApi.listEmploymentDocuments(tenantId, 'empl_101')
    expect(listed.items.some((item) => item.documentId === created.documentId)).toBe(true)
  })

  it('按用工关系过滤,不返回他人材料', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await casesApi.attachEmploymentDocument(tenantId, {
      employmentId: 'empl_101',
      fileObjectId: 'file_002',
      documentType: 'nda',
    })
    const other = await casesApi.listEmploymentDocuments(tenantId, 'empl_999')
    expect(other.items.length).toBe(0)
  })

  it('可查询即将到期材料', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await casesApi.listExpiringEmploymentDocuments(tenantId)
    expect(Array.isArray(result.items)).toBe(true)
  })
})
