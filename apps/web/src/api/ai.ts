import { API_BASE_URL, apiDelete, apiGet, apiPatch, apiPost, getCursorPage, mockEnabled, tenantPath } from './client'
import { openMockRunEvents } from './mock'
import { createIdempotencyKey } from '@/utils/id'
import { openRunEventStream } from '@/utils/sse'
import type { SseEventPayload } from '@/utils/sse'
import type {
  AiConversation,
  AiMemory,
  AiRun,
  AiRunEvent,
  AiEvaluationRun,
  GuardrailEvent,
  ToolInvocation,
  AiRunSummary,
  CreateRunRequest,
  CreateRunResponse,
  CursorPage,
} from './types'

export function listConversations(tenantId: string): Promise<{ items: AiConversation[] }> {
  return apiGet<{ items: AiConversation[] }>(tenantPath(tenantId, '/ai/conversations'))
}

export function createConversation(tenantId: string): Promise<AiConversation> {
  return apiPost<AiConversation>(tenantPath(tenantId, '/ai/conversations'), { channel: 'web' }, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export function listConversationMessages(tenantId: string, conversationId: string): Promise<{ items: AiRun['messages'] }> {
  return apiGet<{ items: AiRun['messages'] }>(
    tenantPath(tenantId, '/ai/conversations/' + encodeURIComponent(conversationId) + '/messages'),
  )
}

export function createRun(
  tenantId: string,
  conversationId: string,
  body: CreateRunRequest,
): Promise<CreateRunResponse> {
  return apiPost<CreateRunResponse>(
    tenantPath(tenantId, '/ai/conversations/' + encodeURIComponent(conversationId) + '/runs'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function listRuns(
  tenantId: string,
  query: { cursor?: string | null; pageSize?: number; status?: string | null; conversationId?: string | null } = {},
): Promise<CursorPage<AiRunSummary>> {
  return getCursorPage<AiRunSummary>(tenantPath(tenantId, '/ai/runs'), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    status: query.status,
    conversationId: query.conversationId,
  })
}

export function getRun(tenantId: string, runId: string): Promise<AiRun> {
  return apiGet<AiRun>(tenantPath(tenantId, '/ai/runs/' + encodeURIComponent(runId)))
}

export function cancelRun(tenantId: string, runId: string): Promise<AiRun> {
  return apiPost<AiRun>(tenantPath(tenantId, '/ai/runs/' + encodeURIComponent(runId) + '/actions/cancel'), {}, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export function decideConfirmation(
  tenantId: string,
  runId: string,
  requestId: string,
  body: { decision: 'confirmed' | 'rejected'; confirmationToken: string; expectedActionHash: string },
): Promise<{ runId: string; status: string; businessRef: { type: string; id: string; label: string } | null }> {
  return apiPost(
    tenantPath(
      tenantId,
      '/ai/runs/' +
        encodeURIComponent(runId) +
        '/confirmations/' +
        encodeURIComponent(requestId) +
        '/actions/decide',
    ),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export interface RunEventSubscriptionOptions {
  lastEventId?: string | null
  onEvent: (event: AiRunEvent) => void
  onOpen?: () => void
  onReconnecting?: (attempt: number) => void
  onError?: (error: Error) => void
  signal?: AbortSignal
}

export interface RunEventSubscription {
  close: () => void
}

function parseEventPayload(payload: SseEventPayload): AiRunEvent {
  const data = JSON.parse(payload.data) as Record<string, unknown>
  return { id: payload.id ?? '', event: payload.event, data } as unknown as AiRunEvent
}

/** 使用可携带 Bearer 头的流式 GET；mock 模式走内存事件流 */
export function subscribeRunEvents(
  tenantId: string,
  runId: string,
  options: RunEventSubscriptionOptions,
): RunEventSubscription {
  if (mockEnabled()) {
    return openMockRunEvents(runId, {
      lastEventId: options.lastEventId,
      onEvent: options.onEvent,
      onOpen: options.onOpen,
      onReconnecting: options.onReconnecting,
      onError: options.onError,
      signal: options.signal,
    })
  }
  const url =
    API_BASE_URL + tenantPath(tenantId, '/ai/runs/' + encodeURIComponent(runId) + '/events')
  return openRunEventStream({
    url,
    lastEventId: options.lastEventId,
    onOpen: options.onOpen,
    onReconnecting: options.onReconnecting,
    onError: options.onError,
    signal: options.signal,
    onEvent: (payload) => options.onEvent(parseEventPayload(payload)),
  })
}

export function listMemory(tenantId: string): Promise<{ items: AiMemory[] }> {
  return apiGet<{ items: AiMemory[] }>(tenantPath(tenantId, '/ai/memory'))
}

export function createMemory(
  tenantId: string,
  body: { key: string; value: string; consent: boolean },
): Promise<AiMemory> {
  return apiPost<AiMemory>(tenantPath(tenantId, '/ai/memory'), body, { idempotencyKey: createIdempotencyKey() })
}

export function updateMemory(tenantId: string, memoryId: string, body: { value: string }): Promise<AiMemory> {
  return apiPatch<AiMemory>(tenantPath(tenantId, '/ai/memory/' + encodeURIComponent(memoryId)), body)
}

export function deleteMemory(tenantId: string, memoryId: string): Promise<null> {
  return apiDelete<null>(tenantPath(tenantId, '/ai/memory/' + encodeURIComponent(memoryId)))
}

/** 提交对某次回答的反馈（-1 差评 / 0 中性 / 1 好评）。 */
export function submitFeedback(
  tenantId: string,
  conversationId: string,
  body: { rating: number; comment?: string; messageId?: string },
): Promise<{ feedbackId: string; conversationId: string; rating: number; comment?: string; createdAt: string }> {
  return apiPost(
    tenantPath(tenantId, '/ai/conversations/' + encodeURIComponent(conversationId) + '/feedback'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

/** 查询护栏事件（工具越权拦截记录）。 */
export function listGuardrails(tenantId: string, limit = 50): Promise<{ items: GuardrailEvent[] }> {
  return apiGet<{ items: GuardrailEvent[] }>(tenantPath(tenantId, '/ai/guardrails'), { params: { limit } })
}

/** 查询评测运行记录 */
export function listEvaluations(tenantId: string, limit = 50): Promise<{ items: AiEvaluationRun[] }> {
  return apiGet<{ items: AiEvaluationRun[] }>(tenantPath(tenantId, '/ai/evaluations'), { params: { limit } })
}

/** 执行评测套件并按期望工具命中情况评分 */
export function runEvaluation(
  tenantId: string,
  body: {
    suiteCode: string
    datasetVersion: string
    modelCode?: string
    cases: Record<string, { query: string; expectedTools: string[] }>
  },
): Promise<AiEvaluationRun> {
  return apiPost<AiEvaluationRun>(tenantPath(tenantId, '/ai/evaluations:run'), body, {
    idempotencyKey: createIdempotencyKey(),
  })
}

/** AI 工具调用记录（需要 ai.audit.read） */
export function listToolInvocations(
  tenantId: string,
  status?: string,
  limit = 50,
): Promise<{ items: ToolInvocation[] }> {
  const query = new URLSearchParams({ limit: String(limit) })
  if (status) query.set('status', status)
  return apiGet<{ items: ToolInvocation[] }>(tenantPath(tenantId, '/ai/tool-invocations') + '?' + query.toString())
}
