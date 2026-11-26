import type { ProblemDetails } from '@/api/types'

export interface FieldError {
  field: string
  code: string
  message: string
}

export type ApiErrorKind =
  | 'unauthorized'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'precondition'
  | 'validation'
  | 'rate_limited'
  | 'unavailable'
  | 'offline'
  | 'stale_response'
  | 'unknown'

export interface ApiErrorInit {
  status?: number
  code?: string
  detail?: string
  title?: string
  traceId?: string
  fieldErrors?: FieldError[]
  retryAfterSeconds?: number
  currentVersion?: string
  problem?: ProblemDetails
  stale?: boolean
  cause?: unknown
}

const STATUS_KIND: Record<number, ApiErrorKind> = {
  400: 'validation',
  401: 'unauthorized',
  403: 'forbidden',
  404: 'not_found',
  409: 'conflict',
  412: 'precondition',
  422: 'validation',
  429: 'rate_limited',
  503: 'unavailable',
}

const STATUS_CODE: Record<number, string> = {
  400: 'VALIDATION_FAILED',
  401: 'AUTHENTICATION_REQUIRED',
  403: 'PERMISSION_DENIED',
  404: 'RESOURCE_NOT_FOUND',
  409: 'STATE_CONFLICT',
  412: 'RESOURCE_VERSION_CONFLICT',
  422: 'VALIDATION_FAILED',
  429: 'RATE_LIMITED',
  503: 'DEPENDENCY_UNAVAILABLE',
}

const DEFAULT_USER_MESSAGE: Record<ApiErrorKind, string> = {
  unauthorized: '登录状态已失效，请重新登录。',
  forbidden: '没有访问权限，请联系企业管理员。',
  not_found: '无法打开此记录。',
  conflict: '业务状态已变化，请刷新后重试。',
  precondition: '数据已被其他人修改，请加载新版本后比较再提交。',
  validation: '请检查填写内容后重试。',
  rate_limited: '请求过于频繁，请稍后重试。',
  unavailable: '服务暂时不可用，请稍后重试。',
  offline: '网络连接失败，请检查网络后重试。',
  stale_response: '数据已过期，请重新加载。',
  unknown: '请求失败，请稍后重试。',
}

function resolveKind(status: number, init: ApiErrorInit): ApiErrorKind {
  if (init.stale) return 'stale_response'
  if (status === 0) return 'offline'
  const mapped = STATUS_KIND[status]
  if (mapped) return mapped
  if (status >= 500) return 'unavailable'
  return 'unknown'
}

export class ApiError extends Error {
  readonly kind: ApiErrorKind
  readonly status: number
  readonly code: string
  readonly detail: string
  readonly traceId?: string
  readonly fieldErrors: FieldError[]
  readonly retryAfterSeconds?: number
  readonly currentVersion?: string
  readonly problem?: ProblemDetails
  readonly stale: boolean

  constructor(init: ApiErrorInit = {}) {
    const status = init.status ?? 0
    const kind = resolveKind(status, init)
    const detail = init.detail ?? init.title ?? DEFAULT_USER_MESSAGE[kind]
    super(detail)
    this.name = 'ApiError'
    this.status = status
    this.kind = kind
    this.traceId = init.traceId
    this.code = init.code ?? STATUS_CODE[status] ?? 'UNKNOWN_ERROR'
    this.detail = detail
    this.fieldErrors = init.fieldErrors ?? []
    this.retryAfterSeconds = init.retryAfterSeconds
    this.currentVersion = init.currentVersion
    this.problem = init.problem
    this.stale = init.stale ?? false
    if (init.cause !== undefined) this.cause = init.cause
  }

  /** 409 PREVIEW_STALE：保留输入并重新预览 */
  get isPreviewStale(): boolean {
    return this.status === 409 && (this.code === 'PREVIEW_STALE' || this.code === 'PREVIEW_STALE_BALANCE')
  }

  get isBalanceInsufficient(): boolean {
    return this.code === 'LEAVE_BALANCE_INSUFFICIENT'
  }

  get isVersionConflict(): boolean {
    return this.kind === 'precondition'
  }

  get isIdempotencyReuse(): boolean {
    return this.code === 'IDEMPOTENCY_KEY_REUSED'
  }

  get isWorkflowBlocked(): boolean {
    return this.code === 'WORKFLOW_START_BLOCKED'
  }

  get isRetryable(): boolean {
    return this.kind === 'offline' || this.kind === 'unavailable' || this.kind === 'rate_limited'
  }

  get userMessage(): string {
    if (this.kind === 'unauthorized' || this.kind === 'forbidden' || this.kind === 'not_found') {
      return DEFAULT_USER_MESSAGE[this.kind]
    }
    if (this.kind === 'rate_limited' && this.retryAfterSeconds) {
      return `请求过于频繁，请 ${this.retryAfterSeconds} 秒后重试。`
    }
    return this.detail || DEFAULT_USER_MESSAGE[this.kind]
  }

  fieldError(field: string): FieldError | undefined {
    return this.fieldErrors.find((item) => item.field === field)
  }
}

interface AxiosLikeError {
  isAxiosError?: boolean
  code?: string
  message?: string
  response?: {
    status?: number
    data?: unknown
    headers?: Record<string, unknown>
  }
}

function headerValue(headers: Record<string, unknown> | undefined, name: string): string | undefined {
  if (!headers) return undefined
  const direct = headers[name] ?? headers[name.toLowerCase()]
  if (Array.isArray(direct)) return String(direct[0])
  if (direct === undefined) return undefined
  return String(direct)
}

function parseProblem(status: number, data: unknown, headers: Record<string, unknown> | undefined): ApiError {
  const problem = (data && typeof data === 'object' ? data : {}) as ProblemDetails
  const retryAfterRaw = headerValue(headers, 'retry-after')
  const retryAfterSeconds = retryAfterRaw && /^\d+$/.test(retryAfterRaw) ? Number(retryAfterRaw) : undefined
  const currentVersion = problem.currentVersion ?? headerValue(headers, 'etag')?.replace(/"/g, '')
  return new ApiError({
    status,
    code: problem.code,
    detail: problem.detail,
    title: problem.title,
    traceId: problem.traceId,
    fieldErrors: problem.errors ?? [],
    retryAfterSeconds,
    currentVersion,
    problem: data && typeof data === 'object' ? problem : undefined,
  })
}

/** 把 axios 错误、网络错误和任意异常统一成 ApiError */
export function toApiError(input: unknown): ApiError {
  if (input instanceof ApiError) return input
  const axiosLike = input as AxiosLikeError | null
  if (axiosLike && (axiosLike.isAxiosError || axiosLike.response)) {
    const status = axiosLike.response?.status ?? 0
    if (status > 0) return parseProblem(status, axiosLike.response?.data, axiosLike.response?.headers)
    return new ApiError({
      status: 0,
      code: 'NETWORK_ERROR',
      detail: '网络连接失败，请检查网络后重试。',
      cause: input,
    })
  }
  if (input instanceof Error) {
    return new ApiError({ status: 0, code: 'CLIENT_ERROR', detail: input.message, cause: input })
  }
  return new ApiError({ status: 0, code: 'UNKNOWN_ERROR' })
}

/** 412 时只展示服务端允许的版本与差异入口，不自行覆盖 */
export function versionConflictMessage(error: ApiError): string {
  if (!error.isVersionConflict) return error.userMessage
  return error.currentVersion
    ? `数据已更新为版本 ${error.currentVersion}，请加载新版本后比较再提交。`
    : '数据已被其他人修改，请加载新版本后比较再提交。'
}
