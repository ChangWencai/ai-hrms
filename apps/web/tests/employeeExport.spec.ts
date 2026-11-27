import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as employeeApi from '@/api/employees'

/** jsdom 的 Blob 没有 text()，用 FileReader 读取内容 */
function readBlob(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result ?? ''))
    reader.onerror = () => reject(reader.error)
    reader.readAsText(blob)
  })
}

describe('员工数据导出', () => {
  it('导出返回 CSV 与文件名', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await employeeApi.exportEmployees(tenantId)
    expect(result.filename).toBe('employees.csv')
    expect(result.blob).toBeInstanceOf(Blob)
    const text = await readBlob(result.blob)
    expect(text.split('\r\n')[0]).toContain('姓名')
    expect(text).toContain('手机号')
  })
})
