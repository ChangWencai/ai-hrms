import { computed, reactive, ref } from 'vue'
import { defineStore } from 'pinia'
import * as leaveApi from '@/api/leave'
import { ApiError, toApiError } from '@/utils/apiError'
import { createIdempotencyKey } from '@/utils/id'
import { registerTenantResetter } from '@/stores/resetRegistry'
import type { LeaveApplication, LeaveBalance, LeavePreview, LeaveType, SubmitLeaveRequest } from '@/api/types'

export interface LeaveForm {
  leaveTypeCode: string
  employmentId: string | null
  startAt: string
  endAt: string
  reason: string
}

function emptyForm(): LeaveForm {
  return { leaveTypeCode: 'annual', employmentId: null, startAt: '', endAt: '', reason: '' }
}

export const useLeaveStore = defineStore('leave', () => {
  const balances = ref<LeaveBalance[]>([])
  const leaveTypes = ref<LeaveType[]>([])
  const form = reactive<LeaveForm>(emptyForm())
  const preview = ref<LeavePreview | null>(null)
  const previewStale = ref(false)
  const submitting = ref(false)
  const loadingAccounts = ref(false)
  const error = ref<ApiError | null>(null)
  const submitted = ref<LeaveApplication | null>(null)
  const submitKey = ref<string | null>(null)
  const previewedSignature = ref<string | null>(null)

  const selectedBalance = computed(() => balances.value.find((item) => item.leaveTypeCode === form.leaveTypeCode) ?? null)
  const canSubmit = computed(
    () => Boolean(preview.value) && !previewStale.value && !submitting.value && form.startAt !== '' && form.endAt !== '',
  )
  const signature = computed(() =>
    [form.leaveTypeCode, form.employmentId ?? '', form.startAt, form.endAt, form.reason].join('|'),
  )

  async function loadAccounts(tenantId: string): Promise<void> {
    loadingAccounts.value = true
    error.value = null
    try {
      const response = await leaveApi.getLeaveAccounts(tenantId)
      balances.value = response.items
      leaveTypes.value = response.leaveTypes
      if (!leaveTypes.value.some((item) => item.code === form.leaveTypeCode)) {
        form.leaveTypeCode = leaveTypes.value[0]?.code ?? 'annual'
      }
    } catch (caught) {
      error.value = toApiError(caught)
    } finally {
      loadingAccounts.value = false
    }
  }

  function updateForm(patch: Partial<LeaveForm>): void {
    Object.assign(form, patch)
    // 已预览过的内容一旦变化，旧预览立即失效；保留签名用于提示"需重新预览"。
    const changedSincePreview = previewedSignature.value !== null && previewedSignature.value !== signature.value
    preview.value = null
    previewStale.value = changedSincePreview
    submitKey.value = null
  }

  function resetForm(): void {
    Object.assign(form, emptyForm())
    preview.value = null
    previewStale.value = false
    submitKey.value = null
    previewedSignature.value = null
    submitted.value = null
    error.value = null
  }

  function ensureSubmitKey(): string {
    if (!submitKey.value) submitKey.value = createIdempotencyKey()
    return submitKey.value
  }

  async function previewLeave(tenantId: string): Promise<LeavePreview | null> {
    error.value = null
    previewStale.value = false
    try {
      const result = await leaveApi.previewLeave(tenantId, {
        leaveTypeCode: form.leaveTypeCode,
        startAt: form.startAt,
        endAt: form.endAt,
        reason: form.reason,
        employmentId: form.employmentId ?? undefined,
      })
      preview.value = result
      previewedSignature.value = signature.value
      submitKey.value = createIdempotencyKey()
      return result
    } catch (caught) {
      error.value = toApiError(caught)
      preview.value = null
      return null
    }
  }

  async function submit(tenantId: string): Promise<LeaveApplication | null> {
    if (!preview.value) {
      if (previewStale.value) {
        error.value = new ApiError({ status: 409, code: 'PREVIEW_STALE', detail: '申请内容已修改，请重新预览后再提交。' })
      } else {
        error.value = new ApiError({ status: 422, code: 'PREVIEW_REQUIRED', detail: '请先预览再提交。' })
      }
      return null
    }
    if (previewedSignature.value !== signature.value) {
      previewStale.value = true
      error.value = new ApiError({ status: 409, code: 'PREVIEW_STALE', detail: '申请内容已修改，请重新预览后再提交。' })
      return null
    }
    submitting.value = true
    error.value = null
    const request: SubmitLeaveRequest = {
      leaveTypeCode: form.leaveTypeCode,
      startAt: form.startAt,
      endAt: form.endAt,
      reason: form.reason,
      employmentId: form.employmentId ?? undefined,
      expectedBalanceVersion: preview.value.balanceVersion,
      expectedPolicyVersion: preview.value.policyVersion,
    }
    try {
      const application = await leaveApi.submitLeave(tenantId, request, ensureSubmitKey())
      submitted.value = application
      preview.value = null
      return application
    } catch (caught) {
      const apiError = toApiError(caught)
      error.value = apiError
      if (apiError.isPreviewStale || apiError.code === 'PREVIEW_STALE') {
        // 保留输入，由页面提示并重新预览；下次提交必须使用新的幂等键
        previewStale.value = true
        preview.value = null
        submitKey.value = null
      }
      return null
    } finally {
      submitting.value = false
    }
  }

  function clear(): void {
    balances.value = []
    leaveTypes.value = []
    Object.assign(form, emptyForm())
    preview.value = null
    previewStale.value = false
    submitting.value = false
    error.value = null
    submitted.value = null
    submitKey.value = null
    previewedSignature.value = null
  }

  registerTenantResetter(clear)

  return {
    balances,
    leaveTypes,
    form,
    preview,
    previewStale,
    submitting,
    loadingAccounts,
    error,
    submitted,
    submitKey,
    selectedBalance,
    canSubmit,
    signature,
    loadAccounts,
    updateForm,
    resetForm,
    previewLeave,
    submit,
    ensureSubmitKey,
    clear,
  }
})