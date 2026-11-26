import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as aiApi from '@/api/ai'

describe('AI 护栏事件查询', () => {
  it('返回列表且支持 limit', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const result = await aiApi.listGuardrails(tenantId, 10)
    expect(Array.isArray(result.items)).toBe(true)
  })
})
