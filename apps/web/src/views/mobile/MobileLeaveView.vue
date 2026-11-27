<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import * as leaveApi from '@/api/leave'
import { createIdempotencyKey } from '@/utils/id'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { LeaveTypeConfig } from '@/api/types'
import type { LeavePreview } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const tenantId = computed(() => String(route.params.tenantId ?? session.activeMembership?.tenantId ?? ''))

const leaveTypes = ref<LeaveTypeConfig[]>([])
const form = ref({ leaveTypeCode: 'annual', startDate: '', endDate: '', reason: '' })
const preview = ref<LeavePreview | null>(null)
const error = ref<ApiError | null>(null)
const saving = ref(false)

function today(offsetDays = 0): string {
  const value = new Date()
  value.setDate(value.getDate() + offsetDays)
  return value.toISOString().slice(0, 10)
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  form.value.startDate = today(1)
  form.value.endDate = today(1)
  try {
    const result = await attendanceApi.listLeaveTypes(tenantId.value)
    leaveTypes.value = result.items
    if (result.items.length > 0) form.value.leaveTypeCode = result.items[0].code
  } catch (caught) {
    error.value = toApiError(caught)
  }
}

function toTimestamp(date: string): string {
  // 移动端按整天申请:开始取当日 09:00,结束取当日 18:00。
  return date + 'T09:00:00+08:00'
}

function toEndTimestamp(date: string): string {
  return date + 'T18:00:00+08:00'
}

async function doPreview(): Promise<void> {
  error.value = null
  try {
    preview.value = await leaveApi.previewLeave(tenantId.value, {
      leaveTypeCode: form.value.leaveTypeCode,
      startAt: toTimestamp(form.value.startDate),
      endAt: toEndTimestamp(form.value.endDate),
      reason: form.value.reason || '移动端请假申请',
    })
  } catch (caught) {
    error.value = toApiError(caught)
  }
}

async function submit(): Promise<void> {
  if (saving.value) return
  saving.value = true
  error.value = null
  try {
    if (!preview.value) {
      error.value = toApiError(new Error('请先试算天数后再提交'))
      return
    }
    await leaveApi.submitLeave(
      tenantId.value,
      {
        leaveTypeCode: form.value.leaveTypeCode,
        startAt: toTimestamp(form.value.startDate),
        endAt: toEndTimestamp(form.value.endDate),
        reason: form.value.reason || '移动端请假申请',
        expectedBalanceVersion: preview.value.balanceVersion,
        expectedPolicyVersion: preview.value.policyVersion,
      },
      createIdempotencyKey(),
    )
    ElMessage.success('请假申请已提交')
    preview.value = null
    form.value.reason = ''
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="m-leave">
    <p v-if="error" class="m-error">{{ error.userMessage }}</p>

    <section class="m-card">
      <label class="m-field">
        <span>假期类型</span>
        <select v-model="form.leaveTypeCode">
          <option v-for="item in leaveTypes" :key="item.code" :value="item.code">{{ item.name }}</option>
        </select>
      </label>
      <label class="m-field">
        <span>开始日期</span>
        <input v-model="form.startDate" type="date" />
      </label>
      <label class="m-field">
        <span>结束日期</span>
        <input v-model="form.endDate" type="date" />
      </label>
      <label class="m-field">
        <span>事由</span>
        <textarea v-model="form.reason" rows="3" placeholder="选填" />
      </label>

      <div class="m-actions">
        <button type="button" class="m-btn m-btn--ghost" @click="doPreview">试算天数</button>
        <button type="button" class="m-btn m-btn--primary" :disabled="saving" @click="submit">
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
