import type { AiRunEvent } from '@/api/types'
import { getMockDb } from './db'
import type { MockRun } from './db'

export interface MockRunEventOptions {
  lastEventId?: string | null
  onEvent: (event: AiRunEvent) => void
  onOpen?: () => void
  onReconnecting?: (attempt: number) => void
  onError?: (error: Error) => void
  signal?: AbortSignal
}

export interface MockRunEventHandle {
  close: () => void
}

function findRun(runId: string): MockRun | null {
  for (const dataset of getMockDb().datasets.values()) {
    const run = dataset.runs.get(runId)
    if (run) return run
  }
  return null
}

function applyServerState(run: MockRun, event: AiRunEvent): void {
  switch (event.event) {
    case 'run.status':
      run.run.status = event.data.status
      break
    case 'confirmation.required':
      run.run.confirmation = event.data
      run.run.status = 'awaiting_confirmation'
      break
    case 'run.completed':
      run.run.status = 'succeeded'
      run.run.result = event.data.result
      run.run.confirmation = null
      run.terminal = true
      break
    case 'run.rejected':
      run.run.status = 'rejected'
      run.run.confirmation = null
      run.terminal = true
      break
    case 'run.error':
      run.run.status = 'failed'
      run.run.error = { code: event.data.code, message: event.data.message }
      run.run.confirmation = null
      run.terminal = true
      break
    default:
      break
  }
  run.run.updatedAt = new Date().toISOString()
}

/**
 * 模拟鉴权 SSE：按事件序号续读、以可配置节奏推送，并在确认决策后继续推送后续事件。
 * 真实实现见 src/utils/sse.ts。
 */
export function openMockRunEvents(runId: string, options: MockRunEventOptions): MockRunEventHandle {
  let closed = false
  let cursor = 0
  let timer: ReturnType<typeof setInterval> | null = null

  const stop = (): void => {
    if (timer) clearInterval(timer)
    timer = null
  }

  const startCursor = (lastEventId: string | null | undefined, run: MockRun): number => {
    if (!lastEventId || !/^\d+$/.test(lastEventId)) return 0
    const target = Number(lastEventId)
    const index = run.events.findIndex((event) => Number(event.id) > target)
    return index === -1 ? run.events.length : index
  }

  const notify = (): void => {
    if (closed) return
    const run = findRun(runId)
    if (!run) {
      stop()
      options.onError?.(new Error('Run 不存在或不可访问。'))
      return
    }
    while (cursor < run.events.length) {
      const event = run.events[cursor]
      cursor += 1
      applyServerState(run, event)
      options.onEvent(event)
    }
    if (run.terminal) {
      stop()
    }
  }

  const initial = findRun(runId)
  if (!initial) {
    setTimeout(() => {
      options.onError?.(new Error('Run 不存在或不可访问。'))
    }, 0)
    return { close: () => undefined }
  }
  cursor = startCursor(options.lastEventId, initial)

  const openTimer = setTimeout(() => {
    if (closed) return
    options.onOpen?.()
    notify()
    timer = setInterval(notify, 140)
  }, 0)

  const abortHandler = (): void => {
    closed = true
    clearTimeout(openTimer)
    stop()
  }
  options.signal?.addEventListener('abort', abortHandler, { once: true })

  return {
    close: () => {
      closed = true
      clearTimeout(openTimer)
      stop()
      options.signal?.removeEventListener('abort', abortHandler)
    },
  }
}
