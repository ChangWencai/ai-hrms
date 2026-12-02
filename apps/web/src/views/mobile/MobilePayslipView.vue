<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as payrollApi from '@/api/payroll'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import { metaOf, PAYROLL_STATUS_META } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { Payslip } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const tenantId = computed(() => String(route.params.tenantId ?? session.activeMembership?.tenantId ?? ''))

const payslips = ref<Payslip[]>([])
const error = ref<ApiError | null>(null)
const loading = ref(false)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  error.value = null
  try {
    const response = await payrollApi.listPayslips(tenantId.value)
    payslips.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function money(value: string, currency: string): string {
  return value + ' ' + currency
}

onMounted(load)
</script>

<template>
  <div class="m-payslip">
    <p v-if="error" class="m-error">{{ error.userMessage }}</p>
    <p v-if="loading" class="m-hint">加载中…</p>
    <p v-else-if="payslips.length === 0" class="m-hint">暂无已发布的工资单。</p>

    <section v-for="slip in payslips" :key="slip.payslipId" class="m-card">
      <div class="m-card__row">
        <strong>工资单 {{ slip.payslipId }}</strong>
        <span :class="['m-tag', 'm-tag--status', `m-tag--${metaOf(PAYROLL_STATUS_META, slip.status).tone}`]">
          {{ metaOf(PAYROLL_STATUS_META, slip.status).label }}
        </span>
      </div>
      <div class="m-stats">
        <div class="m-stat">
          <span class="m-stat__value">{{ money(slip.net, slip.currency) }}</span>
          <span class="m-stat__label">实发</span>
        </div>
        <div class="m-stat">
          <span class="m-stat__value">{{ money(slip.gross, slip.currency) }}</span>
          <span class="m-stat__label">应发</span>
        </div>
      </div>
      <p class="m-hint">生成时间 {{ slip.generatedAt.slice(0, 10) }}</p>
      <ul v-if="slip.components.length > 0" class="m-list m-list--compact">
        <li v-for="component in slip.components" :key="component.code" class="m-list__row">
          <span>{{ component.name }}</span>
          <span>{{ money(component.amount, slip.currency) }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
.m-payslip {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
