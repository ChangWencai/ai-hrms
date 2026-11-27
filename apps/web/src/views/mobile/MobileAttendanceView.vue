<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as attendanceApi from '@/api/attendance'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { AttendanceDailyResult } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const tenantId = computed(() => String(route.params.tenantId ?? session.activeMembership?.tenantId ?? ''))

const month = ref(new Date().toISOString().slice(0, 7))
const results = ref<AttendanceDailyResult[]>([])
const error = ref<ApiError | null>(null)
const loading = ref(false)

const statusLabel: Record<string, string> = {
  normal: '正常',
  late: '迟到',
  early_leave: '早退',
  absent: '缺勤',
  leave: '请假',
  rest: '休息',
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  error.value = null
  try {
    const parts = month.value.split('-')
    const year = Number(parts[0])
    const monthValue = Number(parts[1])
    const lastDay = new Date(year, monthValue, 0).getDate()
    const from = month.value + '-01'
    const to = month.value + '-' + String(lastDay).padStart(2, '0')
    const response = await attendanceApi.listDailyResults(tenantId.value, { from, to })
    results.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

const exceptionCount = computed(
  () => results.value.filter((item) => item.status === 'late' || item.status === 'early_leave' || item.status === 'absent').length,
)

onMounted(load)
</script>

<template>
  <div class="m-attendance">
    <p v-if="error" class="m-error">{{ error.userMessage }}</p>

    <section class="m-card">
      <label class="m-field">
        <span>月份</span>
        <input v-model="month" type="month" @change="load" />
      </label>
      <p class="m-hint">本月共 {{ results.length }} 条记录，其中异常 {{ exceptionCount }} 天。</p>
      <p v-if="loading" class="m-hint">加载中…</p>
      <p v-else-if="results.length === 0" class="m-hint">本月暂无考勤记录。</p>
      <ul v-else class="m-list">
        <li v-for="item in results" :key="item.resultId" class="m-list__row">
          <span>{{ item.workDate }}</span>
          <span :class="['m-tag', 'm-tag--' + item.status]">{{ statusLabel[item.status] ?? item.status }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
.m-attendance {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
