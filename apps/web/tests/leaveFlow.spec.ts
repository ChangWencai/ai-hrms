import { beforeEach, describe, expect, it } from 'vitest'
import { getMockDb } from '@/api/mock'
import { useLeaveStore } from '@/stores/leave'
import { freshApp, loginAs } from './helpers'

const START = '2026-12-01T09:00:00+08:00'
const END = '2026-12-02T18:00:00+08:00'

async function prepare() {
  await loginAs('13900000000')
  const store = useLeaveStore()
  await store.loadAccounts('t_01')
  store.updateForm({
    leaveTypeCode: 'annual',
    startAt: START,
    endAt: END,
    reason: '家中有事',
  })
  return store
}

describe('请假预览 → 确认提交', () => {
  beforeEach(() => {
    freshApp()
  })

  it('预览使用服务端计算的时长与余额', async () => {
    const store = await prepare()
    const preview = await store.previewLeave('t_01')
    expect(preview?.requestedDays).toBe('2.00')
    expect(preview?.availableDays).toBe('8.00')
    expect(preview?.balanceVersion).toContain('balv_')
    expect(store.canSubmit).toBe(true)
  })

  it('确认提交后返回已提交并等待启动审批', async () => {
    const store = await prepare()
    await store.previewLeave('t_01')
    const application = await store.submit('t_01')
    expect(application).not.toBeNull()
    expect(application?.status).toBe('submitted')
    expect(application?.workflowStartStatus).toBe('pending')
    expect(store.submitted?.applicationId).toBe(application?.applicationId)
    // 手工写入路径只创建一张单据
    const created = getMockDb()
      .datasets.get('t_01')!
      .leaveApplications.filter((item) => item.applicationId === application?.applicationId)
    expect(created).toHaveLength(1)
  })

  it('预览后修改输入会要求重新预览，不提交旧预览', async () => {
    const store = await prepare()
    await store.previewLeave('t_01')
    store.updateForm({ reason: '变更理由' })
    const result = await store.submit('t_01')
    expect(result).toBeNull()
    expect(store.previewStale).toBe(true)
    expect(store.form.reason).toBe('变更理由')
  })

  it('余额版本变化返回 409，保留输入并标记需重新预览', async () => {
    const store = await prepare()
    await store.previewLeave('t_01')
    const balances = getMockDb().datasets.get('t_01')!.leaveBalances.get('emp_102')!
    const annual = balances.find((item) => item.leaveTypeCode === 'annual')!
    annual.balanceVersion = 'balv_changed'

    const result = await store.submit('t_01')
    expect(result).toBeNull()
    expect(store.error?.isPreviewStale).toBe(true)
    expect(store.previewStale).toBe(true)
    expect(store.form.startAt).toBe(START)
    expect(store.form.reason).toBe('家中有事')
  })

  it('余额不足返回 422 LEAVE_BALANCE_INSUFFICIENT', async () => {
    await loginAs('13900000000')
    const store = useLeaveStore()
    await store.loadAccounts('t_01')
    store.updateForm({
      leaveTypeCode: 'annual',
      startAt: '2026-12-14T09:00:00+08:00',
      endAt: '2026-12-25T18:00:00+08:00',
      reason: '长期休假',
    })
    const preview = await store.previewLeave('t_01')
    expect(preview?.warnings.length).toBeGreaterThan(0)
    const result = await store.submit('t_01')
    expect(result).toBeNull()
    expect(store.error?.isBalanceInsufficient).toBe(true)
  })

  it('提交失败后重试复用同一幂等键，不产生第二张申请', async () => {
    const store = await prepare()
    await store.previewLeave('t_01')
    const key = store.ensureSubmitKey()
    const first = await store.submit('t_01')
    expect(first).not.toBeNull()
    expect(store.submitKey).toBe(key)
    // 幂等重放：同键同请求体返回首次结果
    const { submitLeave } = await import('@/api/leave')
    const replay = await submitLeave(
      't_01',
      {
        leaveTypeCode: store.form.leaveTypeCode,
        startAt: store.form.startAt,
        endAt: store.form.endAt,
        reason: store.form.reason,
        expectedBalanceVersion: 'balv_t_01_annual_01JDC8A6QJ6M9N8K5F4A3C2B1D',
        expectedPolicyVersion: 'att-policy-t_01-v4',
      },
      key,
    )
    expect(replay.applicationId).toBe(first?.applicationId)
  })
})
