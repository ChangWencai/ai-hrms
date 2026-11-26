import { describe, expect, it } from 'vitest'
import { ApiError, toApiError, versionConflictMessage } from '@/utils/apiError'

function axiosProblem(status: number, data: unknown, headers: Record<string, string> = {}) {
  return { isAxiosError: true, response: { status, data, headers } }
}

describe('RFC 9457 Problem Details 解析', () => {
  it('解析 422 字段级错误', () => {
    const error = toApiError(
      axiosProblem(422, {
        type: 'https://api.aihr.example/problems/validation-error',
        title: 'Request validation failed',
        status: 422,
        detail: '请检查标记的字段后重试。',
        code: 'VALIDATION_FAILED',
        traceId: 'trace_1',
        errors: [{ field: 'endAt', code: 'MUST_BE_AFTER_START', message: '结束时间必须晚于开始时间。' }],
      }),
    )
    expect(error.kind).toBe('validation')
    expect(error.traceId).toBe('trace_1')
    expect(error.fieldErrors).toHaveLength(1)
    expect(error.fieldError('endAt')?.message).toContain('结束时间')
  })

  it('401 统一为重新登录提示', () => {
    const error = toApiError(axiosProblem(401, { code: 'AUTHENTICATION_REQUIRED' }))
    expect(error.kind).toBe('unauthorized')
    expect(error.userMessage).toBe('登录状态已失效，请重新登录。')
  })

  it('403 提示无权限', () => {
    const error = toApiError(axiosProblem(403, { code: 'PERMISSION_DENIED', detail: '缺少权限：settings.member.manage。' }))
    expect(error.kind).toBe('forbidden')
    expect(error.userMessage).toContain('没有访问权限')
  })

  it('404 统一为无法打开此记录', () => {
    const error = toApiError(axiosProblem(404, { code: 'RESOURCE_NOT_FOUND', detail: '请假申请不存在。' }))
    expect(error.userMessage).toBe('无法打开此记录。')
  })

  it('409 PREVIEW_STALE 识别为预览过期', () => {
    const error = toApiError(axiosProblem(409, { code: 'PREVIEW_STALE', detail: '余额已更新，请重新预览。' }))
    expect(error.kind).toBe('conflict')
    expect(error.isPreviewStale).toBe(true)
    expect(error.isBalanceInsufficient).toBe(false)
  })

  it('412 提供当前版本并生成差异提示', () => {
    const error = toApiError(axiosProblem(412, { code: 'PRECONDITION_FAILED' }, { etag: '"7"' }))
    expect(error.isVersionConflict).toBe(true)
    expect(error.currentVersion).toBe('7')
    expect(versionConflictMessage(error)).toContain('版本 7')
  })

  it('429 解析 Retry-After', () => {
    const error = toApiError(axiosProblem(429, { code: 'RATE_LIMITED' }, { 'retry-after': '12' }))
    expect(error.kind).toBe('rate_limited')
    expect(error.retryAfterSeconds).toBe(12)
    expect(error.userMessage).toContain('12')
    expect(error.isRetryable).toBe(true)
  })

  it('网络错误不依赖响应体', () => {
    const error = toApiError({ isAxiosError: true, code: 'ECONNABORTED' })
    expect(error.kind).toBe('offline')
    expect(error.isRetryable).toBe(true)
  })

  it('ApiError 已归一化时原样返回', () => {
    const original = new ApiError({ status: 403, code: 'PERMISSION_DENIED' })
    expect(toApiError(original)).toBe(original)
  })
})
