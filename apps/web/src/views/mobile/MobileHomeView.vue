<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import * as employeeApi from '@/api/employees'
import * as attendanceApi from '@/api/attendance'
import * as leaveApi from '@/api/leave'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import { localDateString } from '@/utils/format'
import type { EmployeeProfile } from '@/api/types'
import type { ApiError } from '@/utils/apiError'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const tenantId = computed(() => String(route.params.tenantId ?? session.activeMembership?.tenantId ?? ''))
const profile = ref<EmployeeProfile | null>(null)
const leaveDays = ref<string>('—')
const todayStatus = ref('—')
const error = ref<ApiError | null>(null)
const loading = ref(false)

const shortcuts = [
  { label: '请假申请', to: '/m/leave' },
  { label: '考勤查询', to: '/m/attendance' },
  { label: '我的工资单', to: '/m/payslip' },
  { label: '我的档案', to: '/m/profile' },
]

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  error.value = null
  try {
    profile.value = await employeeApi.getSelfProfile(tenantId.value)
    const accounts = await leaveApi.getLeaveAccounts(tenantId.value).catch(() => null)
    const annual = accounts?.items.find((item) => item.leaveTypeCode === 'annual')
    if (annual) leaveDays.value = annual.availableDays
    const today = localDateString()
    const results = await attendanceApi
      .listDailyResults(tenantId.value, { from: today, to: today })
      .catch(() => null)
    if (results && results.items.length > 0) {
      todayStatus.value = results.items[0].status
    } else {
      todayStatus.value = '暂无记录'
    }
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="m-home">
    <p v-if="loading" class="m-hint">加载中…</p>
    <p v-else-if="error" class="m-error">{{ error.userMessage }}</p>

    <section v-else class="m-card m-card--hero">
      <p class="m-card__title">你好，{{ profile?.displayName || session.displayName || '同事' }}</p>
      <div class="m-stats">
        <div class="m-stat">
          <span class="m-stat__value">{{ leaveDays }}</span>
          <span class="m-stat__label">年假剩余(天)</span>
        </div>
        <div class="m-stat">
          <span class="m-stat__value">{{ todayStatus }}</span>
          <span class="m-stat__label">今日考勤</span>
        </div>
      </div>
    </section>

    <section class="m-card">
      <p class="m-card__title">常用</p>
      <div class="m-grid">
        <button
          v-for="item in shortcuts"
          :key="item.to"
          type="button"
          class="m-grid__item"
          @click="router.push(item.to)"
        >
          {{ item.label }}
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.m-home {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
