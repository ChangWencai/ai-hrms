<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as leaveApi from '@/api/leave'
import { createIdempotencyKey } from '@/utils/id'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import { localDateString } from '@/utils/format'
import type { ApiError } from '@/utils/apiError'
import type { LeavePreview } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const tenantId = computed(() => String(route.params.tenantId ?? session.activeMembership?.tenantId ?? ''))

const leaveTypes = ref<{ code: string; name: string }[]>([])
const form = ref({ leaveTypeCode: '', startDate: today(1), endDate: today(1), reason: '' })
const preview = ref<LeavePreview | null>(null)
const error = ref<ApiError | null>(null)
const saving = ref(false)
const previewing = ref(false)
let previewGeneration = 0
const previewInput = computed(() => ({
  leaveTypeCode: form.value.leaveTypeCode,
  startAt: form.value.startDate + 'T09:00:00+08:00',
  endAt: form.value.endDate + 'T18:00:00+08:00',
}))
const canPreview = computed(() =>
  !!(tenantId.value && form.value.leaveTypeCode && form.value.startDate && form.value.endDate),
)

function today(offsetDays = 0): string {
  const value = new Date()
  value.setDate(value.getDate() + offsetDays)
  return localDateString(value)
}

function invalidatePreview(): void {
  previewGeneration += 1
  preview.value = null
  previewing.value = false
}

watch([tenantId, previewInput, () => form.value.reason], () => {
  invalidatePreview()
  error.value = null
}, { flush: 'sync' })

watch(tenantId, async (id, _, onCleanup) => {
  let stale = false
  onCleanup(() => { stale = true })
  leaveTypes.value = []
  form.value.leaveTypeCode = ''
  if (!id) return
  try {
    const { items } = await leaveApi.getLeaveAccounts(id)
    if (stale) return
    const types = new Map(items.map((item) => [item.leaveTypeCode, item.leaveTypeName]))
    leaveTypes.value = Array.from(types, ([code, name]) => ({ code, name }))
    form.value.leaveTypeCode = leaveTypes.value[0]?.code ?? ''
  } catch (caught) {
    if (!stale) error.value = toApiError(caught)
  }
}, { immediate: true, flush: 'sync' })

async function doPreview(): Promise<void> {
  if (saving.value || previewing.value || !canPreview.value) return
  invalidatePreview()
  const generation = previewGeneration
  previewing.value = true
  error.value = null
  try {
    const result = await leaveApi.previewLeave(tenantId.value, previewInput.value)
    if (generation === previewGeneration) preview.value = result
  } catch (caught) {
    if (generation === previewGeneration) error.value = toApiError(caught)
  } finally {
    if (generation === previewGeneration) previewing.value = false
  }
}

async function submit(): Promise<void> {
  if (saving.value || !preview.value) return
  const generation = previewGeneration
  saving.value = true
  error.value = null
  try {
    await leaveApi.submitLeave(
      tenantId.value,
      {
        ...previewInput.value,
        reason: form.value.reason || '移动端请假申请',
        expectedBalanceVersion: preview.value.balanceVersion,
        expectedPolicyVersion: preview.value.policyVersion,
      },
      createIdempotencyKey(),
    )
    if (generation === previewGeneration) {
      ElMessage.success('请假申请已提交')
      invalidatePreview()
      form.value.reason = ''
    }
  } catch (caught) {
    if (generation === previewGeneration) {
      error.value = toApiError(caught)
      if (error.value.isPreviewStale) invalidatePreview()
    }
  } finally {
    saving.value = false
  }
}

</script>

<template>
  <div class="m-leave">
    <p v-if="error" class="m-error">{{ error.userMessage }}</p>

    <section class="m-card">
      <label class="m-field">
        <span>假期类型</span>
        <select v-model="form.leaveTypeCode" :disabled="saving || !leaveTypes.length">
          <option v-for="item in leaveTypes" :key="item.code" :value="item.code">{{ item.name }}</option>
        </select>
      </label>
      <label class="m-field">
        <span>开始日期</span>
        <input v-model="form.startDate" type="date" :disabled="saving" />
      </label>
      <label class="m-field">
        <span>结束日期</span>
        <input v-model="form.endDate" type="date" :disabled="saving" />
      </label>
      <label class="m-field">
        <span>事由</span>
        <textarea v-model="form.reason" rows="3" placeholder="选填" :disabled="saving" />
      </label>

      <div class="m-actions">
        <button type="button" class="m-btn m-btn--ghost" :disabled="saving || previewing || !canPreview" @click="doPreview">
          {{ previewing ? '试算中…' : '试算天数' }}
        </button>
        <button type="button" class="m-btn m-btn--primary" :disabled="saving || !preview" @click="submit">
          {{ saving ? '提交中…' : '提交申请' }}
        </button>
      </div>

      <p v-if="preview" class="m-preview">
        共 {{ preview.requestedDays }} 天，可用余额 {{ preview.availableDays }} 天
      </p>
    </section>
  </div>
</template>

<style scoped>
.m-leave {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
