import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import * as aiApi from '@/api/ai'
import { toApiError } from '@/utils/apiError'
import { applyRunEvent, createRunUiState, isTerminalRunStatus, stateFromRun } from '@/utils/aiRun'
import { registerTenantResetter } from '@/stores/resetRegistry'
import type { AiRunUiState } from '@/utils/aiRun'
import type { ApiError } from '@/utils/apiError'
import type { AiConversation, AiMessage, AiRunEvent, AiRunSummary } from '@/api/types'

export type StreamState = 'idle' | 'connecting' | 'connected' | 'reconnecting' | 'error'

export const useAiStore = defineStore('ai', () => {
  const conversations = ref<AiConversation[]>([])
  const activeConversationId = ref<string | null>(null)
  const messages = ref<AiMessage[]>([])
  const runState = ref<AiRunUiState | null>(null)
  const runs = ref<AiRunSummary[]>([])
  const streamState = ref<StreamState>('idle')
  const streamError = ref<string | null>(null)
  const sending = ref(false)
  const error = ref<ApiError | null>(null)
  const restoring = ref(false)

  let subscription: { close: () => void } | null = null
  let activeTenantId = ''

  const isRunning = computed(() => {
    const status = runState.value?.status
    return Boolean(status && !isTerminalRunStatus(status))
  })
  const awaitingConfirmation = computed(
    () => runState.value?.status === 'awaiting_confirmation' && Boolean(runState.value.confirmation),
  )
  const canWrite = computed(() => runState.value?.status === 'awaiting_confirmation')

  function stopStream(): void {
    subscription?.close()
    subscription = null
    streamState.value = 'idle'
  }

  function handleEvent(event: AiRunEvent): void {
    if (!runState.value) return
    runState.value = applyRunEvent(runState.value, event)
    if (isTerminalRunStatus(runState.value.status)) {
      streamState.value = 'idle'
    }
  }

  function subscribe(tenantId: string, runId: string, lastEventId?: string | null): void {
    stopStream()
    streamState.value = 'connecting'
    streamError.value = null
    subscription = aiApi.subscribeRunEvents(tenantId, runId, {
      lastEventId: lastEventId ?? null,
      onEvent: handleEvent,
      onOpen: () => {
        streamState.value = 'connected'
        streamError.value = null
      },
      onReconnecting: (attempt) => {
        streamState.value = 'reconnecting'
        streamError.value = '连接中断，正在重连（第 ' + attempt + ' 次）'
      },
      onError: (streamFailure) => {
        streamState.value = 'error'
        streamError.value = streamFailure.message
        void reloadRun(tenantId, runId)
      },
    })
  }

  async function loadConversations(tenantId: string): Promise<void> {
    error.value = null
    try {
      const response = await aiApi.listConversations(tenantId)
      conversations.value = response.items
    } catch (caught) {
      error.value = toApiError(caught)
    }
  }

  async function openConversation(tenantId: string, conversationId: string): Promise<void> {
    activeTenantId = tenantId
    activeConversationId.value = conversationId
    error.value = null
    try {
      const response = await aiApi.listConversationMessages(tenantId, conversationId)
      messages.value = response.items
      runState.value = null
      stopStream()
    } catch (caught) {
      error.value = toApiError(caught)
    }
  }

  async function createConversation(tenantId: string): Promise<string | null> {
    error.value = null
    try {
      const conversation = await aiApi.createConversation(tenantId)
      conversations.value = [conversation, ...conversations.value]
      activeTenantId = tenantId
      activeConversationId.value = conversation.conversationId
      messages.value = []
      runState.value = null
      stopStream()
      return conversation.conversationId
    } catch (caught) {
      error.value = toApiError(caught)
      return null
    }
  }

  async function send(tenantId: string, text: string): Promise<boolean> {
    const message = text.trim()
    if (!message) return false
    sending.value = true
    error.value = null
    try {
      activeTenantId = tenantId
      let conversationId = activeConversationId.value
      if (!conversationId) {
        conversationId = await createConversation(tenantId)
        if (!conversationId) return false
      }
      messages.value = [
        ...messages.value,
        { messageId: 'local_' + Date.now(), role: 'user', content: message, createdAt: new Date().toISOString() },
      ]
      const created = await aiApi.createRun(tenantId, conversationId, { message, options: { responseLanguage: 'zh-CN' } })
      runState.value = createRunUiState(created.runId, created.status)
      subscribe(tenantId, created.runId)
      return true
    } catch (caught) {
      error.value = toApiError(caught)
      return false
    } finally {
      sending.value = false
    }
  }

  async function loadRuns(tenantId: string, status?: string): Promise<void> {
    error.value = null
    try {
      const page = await aiApi.listRuns(tenantId, { pageSize: 50, status: status ?? null })
      runs.value = page.items
    } catch (caught) {
      error.value = toApiError(caught)
    }
  }

  async function reloadRun(tenantId: string, runId: string): Promise<void> {
    try {
      const run = await aiApi.getRun(tenantId, runId)
      runState.value = stateFromRun(run)
    } catch (caught) {
      error.value = toApiError(caught)
    }
  }

  async function restoreRun(tenantId: string, runId: string): Promise<void> {
    restoring.value = true
    try {
      const run = await aiApi.getRun(tenantId, runId)
      runState.value = stateFromRun(run)
      activeConversationId.value = run.conversationId
      messages.value = run.messages
      if (!isTerminalRunStatus(run.status)) subscribe(tenantId, runId)
    } catch (caught) {
      error.value = toApiError(caught)
    } finally {
      restoring.value = false
    }
  }

  async function confirm(tenantId: string): Promise<boolean> {
    const state = runState.value
    const confirmation = state?.confirmation
    if (!state || !confirmation) return false
    error.value = null
    try {
      await aiApi.decideConfirmation(tenantId, state.runId, confirmation.requestId, {
        decision: 'confirmed',
        confirmationToken: confirmation.confirmationToken,
        expectedActionHash: confirmation.actionHash,
      })
      await reloadRun(tenantId, state.runId)
      return true
    } catch (caught) {
      error.value = toApiError(caught)
      return false
    }
  }

  async function rejectConfirmation(tenantId: string): Promise<boolean> {
    const state = runState.value
    const confirmation = state?.confirmation
    if (!state || !confirmation) return false
    error.value = null
    try {
      await aiApi.decideConfirmation(tenantId, state.runId, confirmation.requestId, {
        decision: 'rejected',
        confirmationToken: confirmation.confirmationToken,
        expectedActionHash: confirmation.actionHash,
      })
      await reloadRun(tenantId, state.runId)
      return true
    } catch (caught) {
      error.value = toApiError(caught)
      return false
    }
  }

  async function cancel(tenantId: string): Promise<boolean> {
    const state = runState.value
    if (!state) return false
    try {
      await aiApi.cancelRun(tenantId, state.runId)
      await reloadRun(tenantId, state.runId)
      return true
    } catch (caught) {
      error.value = toApiError(caught)
      return false
    }
  }

  function reset(): void {
    stopStream()
    conversations.value = []
    activeConversationId.value = null
    messages.value = []
    runState.value = null
    runs.value = []
    streamState.value = 'idle'
    streamError.value = null
    sending.value = false
    error.value = null
    activeTenantId = ''
  }

  function activeTenant(): string {
    return activeTenantId
  }

  registerTenantResetter(reset)

  return {
    conversations,
    activeConversationId,
    messages,
    runState,
    runs,
    streamState,
    streamError,
    sending,
    error,
    restoring,
    isRunning,
    awaitingConfirmation,
    canWrite,
    loadConversations,
    openConversation,
    createConversation,
    send,
    loadRuns,
    restoreRun,
    reloadRun,
    confirm,
    rejectConfirmation,
    cancel,
    reset,
    activeTenant,
    _subscribe: subscribe,
  }
})