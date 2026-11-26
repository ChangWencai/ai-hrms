import { getAccessToken } from '@/api/authToken'

export interface SseEventPayload {
  id: string | null
  event: string
  data: string
}

/** 按空行切分 SSE 帧；返回仍不完整的尾部缓冲 */
export function parseSseBlocks(buffer: string): { events: SseEventPayload[]; rest: string } {
  const normalized = buffer.replace(/\r\n/g, '\n')
  const events: SseEventPayload[] = []
  let rest = normalized
  let index = rest.indexOf('\n\n')
  while (index >= 0) {
    const block = rest.slice(0, index)
    rest = rest.slice(index + 2)
    const parsed = parseSseBlock(block)
    if (parsed) events.push(parsed)
    index = rest.indexOf('\n\n')
  }
  return { events, rest }
}

/** 单帧解析：忽略注释帧（心跳），data 支持多行 */
export function parseSseBlock(block: string): SseEventPayload | null {
  const lines = block.replace(/\r\n/g, '\n').split('\n')
  let id: string | null = null
  let event = 'message'
  const dataLines: string[] = []
  for (const line of lines) {
    if (!line || line.startsWith(':')) continue
    const colon = line.indexOf(':')
    const field = colon === -1 ? line : line.slice(0, colon)
    let value = colon === -1 ? '' : line.slice(colon + 1)
    if (value.startsWith(' ')) value = value.slice(1)
    if (field === 'id') id = value
    else if (field === 'event') event = value
    else if (field === 'data') dataLines.push(value)
  }
  if (dataLines.length === 0) return null
  return { id, event, data: dataLines.join('\n') }
}

export interface RunEventStreamOptions {
  url: string
  lastEventId?: string | null
  onEvent: (payload: SseEventPayload) => void
  onOpen?: () => void
  onReconnecting?: (attempt: number) => void
  onError?: (error: Error) => void
  maxRetries?: number
  signal?: AbortSignal
}

export interface RunEventStreamHandle {
  close: () => void
}

/**
 * 带 Bearer 头的 GET 流式读取，断线按 Last-Event-ID 续读。
 * 事件去重由上层按事件 ID 完成。
 */
export function openRunEventStream(options: RunEventStreamOptions): RunEventStreamHandle {
  const controller = new AbortController()
  let closed = false
  let lastEventId = options.lastEventId ?? null
  const maxRetries = options.maxRetries ?? 3

  const abortFromOutside = (): void => {
    closed = true
    controller.abort()
  }
  options.signal?.addEventListener('abort', abortFromOutside, { once: true })

  const sleep = (ms: number): Promise<void> =>
    new Promise((resolve) => {
      const timer = setTimeout(resolve, ms)
      controller.signal.addEventListener(
        'abort',
        () => {
          clearTimeout(timer)
          resolve()
        },
        { once: true },
      )
    })

  const connect = async (attempt: number): Promise<void> => {
    if (closed) return
    try {
      const headers: Record<string, string> = { Accept: 'text/event-stream' }
      const token = getAccessToken()
      if (token) headers.Authorization = `Bearer ${token}`
      if (lastEventId) headers['Last-Event-ID'] = lastEventId
      const response = await fetch(options.url, {
        method: 'GET',
        headers,
        signal: controller.signal,
        credentials: 'same-origin',
      })
      if (!response.ok) throw new Error(`SSE 连接失败（HTTP ${response.status}）`)
      if (!response.body) throw new Error('SSE 连接缺少响应流')
      options.onOpen?.()
      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const parsed = parseSseBlocks(buffer)
        buffer = parsed.rest
        for (const payload of parsed.events) {
          if (payload.id) lastEventId = payload.id
          options.onEvent(payload)
        }
      }
      if (closed) return
      throw new Error('SSE 连接被服务端关闭')
    } catch (error) {
      if (closed) return
      if (attempt < maxRetries) {
        options.onReconnecting?.(attempt + 1)
        await sleep(500 * 2 ** attempt)
        await connect(attempt + 1)
        return
      }
      options.onError?.(error instanceof Error ? error : new Error(String(error)))
    }
  }

  void connect(0)

  return {
    close: () => {
      closed = true
      options.signal?.removeEventListener('abort', abortFromOutside)
      controller.abort()
    },
  }
}
