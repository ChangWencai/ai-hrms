import axios from 'axios'
import type { AxiosInstance, AxiosRequestConfig, AxiosResponse } from 'axios'
import { currentEpoch, getAccessToken, isStaleEpoch, notifyUnauthorized } from './authToken'
import { createMockAdapter } from './mock'
import type { CursorPage } from './types'
import { ApiError, toApiError } from '@/utils/apiError'
import { createRequestId } from '@/utils/id'

export const API_BASE_URL: string = import.meta.env.VITE_API_BASE_URL ?? ''

export function mockEnabled(): boolean {
  return import.meta.env.VITE_USE_MOCK === 'true'
}

export interface RequestOptions {
  /** 创建或执行有副作用请求必填；重试同一意图时复用 */
  idempotencyKey?: string
  /** 更新带版本资源时必填，接受 version 或已带引号的 ETag */
  ifMatch?: string | number
  params?: Record<string, unknown>
  signal?: AbortSignal
  headers?: Record<string, string>
  timeoutMs?: number
}

function quoteIfMatch(value: string | number): string {
  const text = String(value)
  if (text.startsWith('"') || text.startsWith('W/"')) return text
  return `"${text}"`
}

export function createHttpClient(
  options: { baseURL?: string; useMock?: boolean; timeoutMs?: number } = {},
): AxiosInstance {
  const instance = axios.create({
    baseURL: options.baseURL ?? API_BASE_URL,
    timeout: options.timeoutMs ?? 20000,
    withCredentials: false,
  })

  instance.interceptors.request.use((config) => {
    const token = getAccessToken()
    if (token) config.headers.set('Authorization', `Bearer ${token}`)
    config.headers.set('Accept', 'application/json')
    config.headers.set('X-Request-ID', createRequestId())
    config.authEpoch = currentEpoch()
    return config
  })

  instance.interceptors.response.use(
    (response: AxiosResponse) => {
      const epoch = response.config.authEpoch
      if (typeof epoch === 'number' && isStaleEpoch(epoch)) {
        return Promise.reject(
          new ApiError({ status: 0, code: 'STALE_RESPONSE', detail: '响应已过期，已丢弃。', stale: true }),
        )
      }
      return response
    },
    (error: unknown) => {
      const apiError = toApiError(error)
      if (apiError.kind === 'unauthorized') notifyUnauthorized()
      return Promise.reject(apiError)
    },
  )

  if (options.useMock ?? mockEnabled()) {
    instance.defaults.adapter = createMockAdapter()
  }

  return instance
}

/** 供应用和测试共用；mock 模式由 VITE_USE_MOCK 控制 */
export const http: AxiosInstance = createHttpClient()

async function request<T>(config: AxiosRequestConfig, options: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { ...(options.headers ?? {}) }
  if (options.idempotencyKey) headers['Idempotency-Key'] = options.idempotencyKey
  if (options.ifMatch !== undefined) headers['If-Match'] = quoteIfMatch(options.ifMatch)
  const response = await http.request<T>({
    ...config,
    headers,
    params: options.params,
    signal: options.signal,
    timeout: options.timeoutMs ?? config.timeout,
  })
  return response.data
}

export function apiGet<T>(url: string, options: RequestOptions = {}): Promise<T> {
  return request<T>({ url, method: 'GET' }, options)
}

export function apiPost<T>(url: string, body?: unknown, options: RequestOptions = {}): Promise<T> {
  return request<T>({ url, method: 'POST', data: body }, options)
}

export function apiPatch<T>(url: string, body?: unknown, options: RequestOptions = {}): Promise<T> {
  return request<T>({ url, method: 'PATCH', data: body }, options)
}

export function apiPut<T>(url: string, body?: unknown, options: RequestOptions = {}): Promise<T> {
  return request<T>({ url, method: 'PUT', data: body }, options)
}

export function apiDelete<T>(url: string, options: RequestOptions = {}): Promise<T> {
  return request<T>({ url, method: 'DELETE' }, options)
}

export interface PageQuery {
  cursor?: string | null
  pageSize?: number
  [key: string]: string | number | boolean | null | undefined
}

/** 游标分页参数：游标绑定筛选和排序，改筛选时必须重置 */
export function toPageParams(query: PageQuery = {}): Record<string, string | number> {
  const params: Record<string, string | number> = { pageSize: query.pageSize ?? 20 }
  for (const [key, value] of Object.entries(query)) {
    if (key === 'pageSize' || value === null || value === undefined || value === '') continue
    params[key] = typeof value === 'boolean' ? String(value) : value
  }
  return params
}

export function getCursorPage<T>(url: string, query: PageQuery = {}, options: RequestOptions = {}): Promise<CursorPage<T>> {
  return apiGet<CursorPage<T>>(url, { ...options, params: { ...toPageParams(query), ...(options.params ?? {}) } })
}

export const tenantPath = (tenantId: string, suffix = ''): string =>
  `/v1/tenants/${encodeURIComponent(tenantId)}${suffix}`
/** 下载二进制响应（导出类接口），返回 blob 与建议文件名 */
export async function downloadFile(
  url: string,
  options: RequestOptions = {},
): Promise<{ blob: Blob; filename: string }> {
  const headers: Record<string, string> = { ...(options.headers ?? {}) }
  const response = await http.request<Blob>({
    url,
    method: 'GET',
    responseType: 'blob',
    headers,
    params: options.params,
    signal: options.signal,
    timeout: options.timeoutMs,
  })
  // 响应头大小写不敏感：mock 保留原始大小写，真实 HTTP 通常为小写。
  const headerValue = (name: string): string => {
    for (const [key, value] of Object.entries(response.headers ?? {})) {
      if (key.toLowerCase() === name) return String(value ?? '')
    }
    return ''
  }
  // Mock 模式返回字符串，真实 HTTP 返回 Blob；统一为 Blob 便于下载。
  const payload = response.data
  const blob =
    payload instanceof Blob
      ? payload
      : new Blob([payload as unknown as BlobPart], {
          type: headerValue('content-type') || 'text/csv; charset=utf-8',
        })
  const disposition = headerValue('content-disposition')
  const match = /filename="?([^";]+)"?/.exec(disposition)
  return { blob, filename: match ? match[1] : 'export.csv' }
}
