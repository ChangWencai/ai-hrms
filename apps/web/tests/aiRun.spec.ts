import { describe, expect, it } from 'vitest'
import { applyRunEvent, createRunUiState, isRunWriteAllowed, isTerminalRunStatus, runStatusMeta, stateFromRun } from '@/utils/aiRun'
import type { AiRunEvent } from '@/api/types'

function event<T extends AiRunEvent['event']>(id: string, name: T, data: unknown): AiRunEvent {
  return { id, event: name, data } as AiRunEvent
}

describe('AI Run 状态映射与事件归并', () => {
  it('queued → running → awaiting_confirmation → succeeded 状态映射', () => {
    let state = createRunUiState('run_1', 'queued')
    expect(runStatusMeta(state.status).label).toBe('已排队')
    expect(isRunWriteAllowed(state.status)).toBe(false)

    state = applyRunEvent(state, event('1', 'run.status', { status: 'running' }))
    expect(runStatusMeta(state.status).label).toBe('执行中')

    state = applyRunEvent(state, event('2', 'tool.status', { stepId: 's1', label: '正在查询余额', status: 'running' }))
    expect(state.toolSteps[0].label).toBe('正在查询余额')

    state = applyRunEvent(
      state,
      event('3', 'confirmation.required', {
        requestId: 'apr_1',
        runId: 'run_1',
        title: '确认提交请假申请',
        toolName: 'attendance.leave.submit',
        summary: '年假 2 天',
        impact: '预占额度',
        parameters: [],
        expiresAt: new Date(Date.now() + 60000).toISOString(),
        confirmationToken: 'secret',
        actionHash: 'hash',
        expired: false,
      }),
    )
    expect(state.status).toBe('awaiting_confirmation')
    expect(runStatusMeta(state.status).label).toBe('待我确认')
    expect(isRunWriteAllowed(state.status)).toBe(true)
    expect(state.confirmation?.requestId).toBe('apr_1')

    state = applyRunEvent(
      state,
      event('4', 'run.completed', { status: 'succeeded', result: { message: '已提交', subjectRef: null } }),
    )
    expect(state.status).toBe('succeeded')
    expect(isTerminalRunStatus(state.status)).toBe(true)
    expect(isRunWriteAllowed(state.status)).toBe(false)
    expect(state.result?.message).toBe('已提交')
    expect(state.confirmation).toBeNull()
  })

  it('message.delta 按消息归并，重复事件 ID 去重', () => {
    let state = createRunUiState('run_2')
    const delta = event('1', 'message.delta', { messageId: 'm1', delta: '你好' })
    state = applyRunEvent(state, delta)
    state = applyRunEvent(state, delta)
    state = applyRunEvent(state, event('2', 'message.delta', { messageId: 'm1', delta: '，世界' }))
    expect(state.messages).toHaveLength(1)
    expect(state.messages[0].content).toBe('你好，世界')
    expect(state.seenEventIds).toEqual(['1', '2'])
    expect(state.lastEventId).toBe('2')
  })

  it('未知状态显示状态更新中并禁用写操作', () => {
    const state = applyRunEvent(createRunUiState('run_3'), event('1', 'run.status', { status: 'paused_by_system' as never }))
    expect(state.status).toBe('unknown')
    expect(runStatusMeta(state.status).label).toBe('状态更新中')
    expect(isRunWriteAllowed(state.status)).toBe(false)
  })

  it('终态后忽略迟到事件，避免状态回退', () => {
    let state = createRunUiState('run_4')
    state = applyRunEvent(state, event('1', 'run.completed', { status: 'succeeded', result: { message: '完成', subjectRef: null } }))
    const after = applyRunEvent(state, event('2', 'run.status', { status: 'running' }))
    expect(after).toBe(state)
    expect(after.status).toBe('succeeded')
  })

  it('citation.added 按 citationId 去重', () => {
    const citation = {
      citationId: 'cite_1',
      documentId: 'doc_1',
      documentVersion: 1,
      title: '员工手册',
      section: '4.2',
      page: 18,
      excerpt: '年假可结转',
      effectiveFrom: '2026-01-01',
    }
    let state = createRunUiState('run_5')
    state = applyRunEvent(state, event('1', 'citation.added', citation))
    state = applyRunEvent(state, event('2', 'citation.added', citation))
    expect(state.citations).toHaveLength(1)
  })

  it('从服务端 Run 恢复界面状态', () => {
    const state = stateFromRun({
      runId: 'run_6',
      status: 'awaiting_approval',
      messages: [{ messageId: 'm1', role: 'assistant', content: '已送审', createdAt: '2026-11-26T00:00:00Z' }],
      toolSteps: [],
      citations: [],
      confirmation: null,
      error: null,
      result: null,
      updatedAt: '2026-11-26T00:00:00Z',
    })
    expect(state.status).toBe('awaiting_approval')
    expect(runStatusMeta(state.status).label).toBe('已送审')
    expect(state.messages).toHaveLength(1)
  })
})
