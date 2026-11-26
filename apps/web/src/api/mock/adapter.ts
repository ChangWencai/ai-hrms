import { AxiosError } from 'axios'
import type { AxiosAdapter, AxiosResponse, InternalAxiosRequestConfig } from 'axios'
import { getMockDb, mockLatencyMs } from './db'
import type { MockDb } from './db'
import { matchRoute } from './match'
import { MockProblem } from './types'
import type { MockContext, MockReply } from './types'
import { createEntityId } from '@/utils/id'

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, ms)
  })
}

function parseBody(data: unknown): unknown {
  if (data === undefined || data === null || data === '') return null
  if (typeof data === 'string') {
    try {
      return JSON.parse(data) as unknown
    } catch {
      return data
    }
  }
  return data
}

function normalizeHeaders(headers: InternalAxiosRequestConfig['headers'] | undefined): Record<string, string> {
  const result: Record<string, string> = {}
  if (!headers) return result
  const record = headers as unknown as Record<string, unknown>
  for (const [key, value] of Object.entries(record)) {
    if (value === undefined || value === null) continue
    result[key.toLowerCase()] = Array.isArray(value) ? String(value[0]) : String(value)
  }
  return result
}

function buildRequestUrl(config: InternalAxiosRequestConfig): URL {
  const base = config.baseURL ?? ''
  const raw = config.url ?? ''
  let url: URL
  if (/^https?:\/\//.test(raw)) {
    url = new URL(raw)
  } else if (/^https?:\/\//.test(base)) {
    url = new URL(raw, base)
  } else {
    url = new URL(raw.startsWith('/') ? raw : `/${raw}`, 'http://mock.local')
    const prefix = base.replace(/\/$/, '')
    if (prefix && prefix !== '/' && url.pathname.startsWith(prefix)) {
      url.pathname = url.pathname.slice(prefix.length)
    }
  }
  const params = config.params as Record<string, unknown> | undefined
  if (params) {
    for (const [key, value] of Object.entries(params)) {
      if (value === null || value === undefined) continue
      if (Array.isArray(value)) {
        for (const item of value) url.searchParams.append(key, String(item))
      } else {
        url.searchParams.set(key, String(value))
      }
    }
  }
  return url
}

function resolveSession(db: MockDb, authorization: string | undefined) {
  if (!authorization) return null
  const token = authorization.replace(/^Bearer\s+/i, '').trim()
  const session = db.sessions.get(token)
  if (!session) return null
  if (new Date(session.expiresAt).getTime() < Date.now()) {
    db.sessions.delete(token)
    return null
  }
  return session
}

function hashBody(body: unknown): string {
  return JSON.stringify(body ?? null)
}

const TITLES: Record<number, string> = {
  400: 'Bad Request',
  401: 'Authentication required',
  403: 'Permission denied',
  404: 'Resource not found',
  409: 'Conflict',
  412: 'Precondition failed',
  422: 'Request validation failed',
  429: 'Rate limited',
  503: 'Dependency unavailable',
}

function problemError(config: InternalAxiosRequestConfig, problem: MockProblem): AxiosError {
  const body = {
    type: `https://api.aihr.example/problems/${problem.code.toLowerCase().replace(/_/g, '-')}`,
    title: TITLES[problem.status] ?? 'Request failed',
    status: problem.status,
    detail: problem.detail,
    code: problem.code,
    traceId: createEntityId('trace'),
    instance: (problem.extra.instance as string | undefined) ?? config.url ?? '',
    ...problem.extra,
  }
  const response: AxiosResponse = {
    data: body,
    status: problem.status,
    statusText: TITLES[problem.status] ?? 'Error',
    headers: {},
    config,
    request: {},
  }
  return new AxiosError(problem.detail, problem.code, config, {}, response)
}

function toResponse(
  config: InternalAxiosRequestConfig,
  reply: MockReply,
  headers: Record<string, string>,
): AxiosResponse {
  return {
    data: reply.body ?? null,
    status: reply.status ?? 200,
    statusText: String(reply.status ?? 200),
    headers,
    config,
    request: {},
  }
}

export function createMockAdapter(fixedDb?: MockDb): AxiosAdapter {
  const adapter = async (config: InternalAxiosRequestConfig): Promise<AxiosResponse> => {
    // Resolve the active database per request so resetMockDb() takes effect even
    // though the axios instance is created once at module load.
    const db = fixedDb ?? getMockDb()
    const latency = mockLatencyMs()
    if (latency > 0) await delay(latency)
    if (config.signal && 'aborted' in config.signal && config.signal.aborted) {
      throw new AxiosError('请求已取消', 'ERR_CANCELED', config)
    }

    const url = buildRequestUrl(config)
    const method = (config.method ?? 'get').toUpperCase()
    const body = parseBody(config.data)
    const headers = normalizeHeaders(config.headers)
    const matched = matchRoute(method, url.pathname)
    if (!matched) {
      throw problemError(config, new MockProblem(404, 'RESOURCE_NOT_FOUND', '接口不存在。', { instance: url.pathname }))
    }

    const tenantId = matched.params.tenantId ?? 'global'
    const idempotencyKey = headers['idempotency-key']
    const replayKey = idempotencyKey ? `${tenantId}|${method}|${url.pathname}|${idempotencyKey}` : null
    if (replayKey) {
      const record = db.idempotency.get(replayKey)
      if (record) {
        if (record.requestHash !== hashBody(body)) {
          throw problemError(
            config,
            new MockProblem(409, 'IDEMPOTENCY_KEY_REUSED', '同一幂等键对应了不同的请求内容，请使用新的幂等键。'),
          )
        }
        return toResponse(config, { status: record.status, body: record.body }, { ...record.headers })
      }
    }

    const context: MockContext = {
      db,
      method,
      path: url.pathname,
      params: matched.params,
      query: url.searchParams,
      body,
      headers,
      session: resolveSession(db, headers.authorization),
      url,
    }

    let reply: MockReply
    try {
      reply = await matched.route.handler(context)
    } catch (error) {
      if (error instanceof MockProblem) throw problemError(config, error)
      throw error
    }

    const status = reply.status ?? 200
    const responseHeaders: Record<string, string> = {
      'x-request-id': headers['x-request-id'] ?? createEntityId('req'),
      ...(reply.headers ?? {}),
    }
    if (replayKey && status < 300) {
      db.idempotency.set(replayKey, {
        requestHash: hashBody(body),
        status,
        body: reply.body ?? null,
        headers: responseHeaders,
      })
    }
    return toResponse(config, { ...reply, status }, responseHeaders)
  }

  return adapter as AxiosAdapter
}

// Resolve the active database per request: tests reset the mock database between
// cases and the adapter must not pin the instance it saw at import time.
export const mockAdapter: AxiosAdapter = createMockAdapter()