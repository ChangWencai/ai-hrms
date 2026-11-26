import type { AiMessage, AiRunEvent, AiRunResult, AiRunStatus, AiConfirmation, AiToolStep, Citation } from '@/api/types'
import { AI_RUN_STATUS_META } from '@/utils/status'
import type { StatusMeta } from '@/utils/status'

export interface AiRunUiState {
  runId: string
  status: AiRunStatus
  messages: AiMessage[]
  toolSteps: AiToolStep[]
  citations: Citation[]
  confirmation: AiConfirmation | null
  error: { code: string; message: string } | null
  result: AiRunResult | null
  seenEventIds: string[]
  lastEventId: string | null
  updatedAt: string
}

const TERMINAL: ReadonlySet<AiRunStatus> = new Set<AiRunStatus>([
  'succeeded',
  'rejected',
  'failed',
  'cancelled',
  'timed_out',
])

export function isTerminalRunStatus(status: AiRunStatus): boolean {
  return TERMINAL.has(status)
}

/** 未终结且为待确认时允许写操作；未知状态一律禁用 */
export function isRunWriteAllowed(status: AiRunStatus): boolean {
  return status === 'awaiting_confirmation'
}

export function runStatusMeta(status: AiRunStatus): StatusMeta {
  return AI_RUN_STATUS_META[status] ?? AI_RUN_STATUS_META.unknown
}

export function createRunUiState(runId: string, status: AiRunStatus = 'queued'): AiRunUiState {
  return {
    runId,
    status,
    messages: [],
    toolSteps: [],
    citations: [],
    confirmation: null,
    error: null,
    result: null,
    seenEventIds: [],
    lastEventId: null,
    updatedAt: new Date().toISOString(),
  }
}

function nextLastEventId(previous: string | null, id: string): string | null {
  const prev = previous && /^\d+$/.test(previous) ? Number(previous) : -1
  const current = /^\d+$/.test(id) ? Number(id) : -1
  if (current < 0) return previous
  return current > prev ? String(current) : previous
}

function appendDelta(messages: AiMessage[], messageId: string, delta: string, timestamp: string): AiMessage[] {
  const index = messages.findIndex((message) => message.messageId === messageId)
  if (index === -1) {
    return [
      ...messages,
      { messageId, role: 'assistant', content: delta, createdAt: timestamp },
    ]
  }
  const next = messages.slice()
  next[index] = { ...next[index], content: next[index].content + delta }
  return next
}

function upsertToolStep(steps: AiToolStep[], step: AiToolStep): AiToolStep[] {
  const index = steps.findIndex((item) => item.stepId === step.stepId)
  if (index === -1) return [...steps, step]
  const next = steps.slice()
  next[index] = { ...next[index], ...step }
  return next
}

/**
 * 工作台与任务详情共用的事件归并：按 Run 和事件序号去重，
 * 终态后忽略迟到事件，避免状态回退。
 */
export function applyRunEvent(
  state: AiRunUiState,
  event: AiRunEvent,
  now: Date = new Date(),
): AiRunUiState {
  if (state.seenEventIds.includes(event.id)) return state
  if (isTerminalRunStatus(state.status)) return state
  const timestamp = now.toISOString()
  const base: AiRunUiState = {
    ...state,
    seenEventIds: [...state.seenEventIds, event.id],
    lastEventId: nextLastEventId(state.lastEventId, event.id),
    updatedAt: timestamp,
  }

  switch (event.event) {
    case 'run.status': {
      // 服务端新增状态对旧客户端等价于未知，统一降级为「状态更新中」。
      const status = event.data.status
      const known = status && status in AI_RUN_STATUS_META ? status : 'unknown'
      return { ...base, status: known }
    }
    case 'message.delta':
      return {
        ...base,
        messages: appendDelta(base.messages, event.data.messageId, event.data.delta, timestamp),
      }
    case 'tool.status':
      return {
        ...base,
        toolSteps: upsertToolStep(base.toolSteps, {
          stepId: event.data.stepId,
          label: event.data.label,
          status: event.data.status,
          updatedAt: timestamp,
        }),
      }
    case 'confirmation.required':
      return {
        ...base,
        status: 'awaiting_confirmation',
        confirmation: { ...event.data },
      }
    case 'citation.added':
      if (base.citations.some((item) => item.citationId === event.data.citationId)) return base
      return { ...base, citations: [...base.citations, { ...event.data }] }
    case 'run.completed':
      return {
        ...base,
        status: 'succeeded',
        result: event.data.result,
        confirmation: null,
      }
    case 'run.rejected':
      return { ...base, status: 'rejected', confirmation: null }
    case 'run.error':
      return {
        ...base,
        status: 'failed',
        error: { code: event.data.code, message: event.data.message },
        confirmation: null,
      }
    default:
      return base
  }
}

export function stateFromRun(run: {
  runId: string
  status: AiRunStatus
  messages: AiMessage[]
  toolSteps: AiToolStep[]
  citations: Citation[]
  confirmation: AiConfirmation | null
  error: { code: string; message: string } | null
  result: AiRunResult | null
  updatedAt: string
}): AiRunUiState {
  return {
    runId: run.runId,
    status: run.status,
    messages: run.messages.map((message) => ({ ...message })),
    toolSteps: run.toolSteps.map((step) => ({ ...step })),
    citations: run.citations.map((citation) => ({ ...citation })),
    confirmation: run.confirmation ? { ...run.confirmation } : null,
    error: run.error ? { ...run.error } : null,
    result: run.result ? { ...run.result } : null,
    seenEventIds: [],
    lastEventId: null,
    updatedAt: run.updatedAt,
  }
}
