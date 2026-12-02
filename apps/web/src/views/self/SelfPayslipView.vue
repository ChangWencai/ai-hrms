<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as payrollApi from '@/api/payroll'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'
import { metaOf, PAYROLL_STATUS_META } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { Payslip } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const payslips = ref<Payslip[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await payrollApi.listPayslips(tenantId.value)
    payslips.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 金额格式化为两位小数 */
function money(value: string | number | undefined): string {
  const amount = Number(value ?? 0)
  return Number.isFinite(amount) ? amount.toFixed(2) : String(value ?? '-')
}

onMounted(load)
</script>

<template>
  <div class="self-payslip-view">
    <PageHeader title="我的工资单" description="仅显示本人有效用工关系的工资单；数据由薪酬核算审批通过后发布。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="3" animated />

    <el-card v-else shadow="never">
      <template #header><span>工资单</span></template>
      <EmptyState v-if="payslips.length === 0" title="暂无工资单" description="工资单在核算审批通过后发布，届时会出现在这里。" />
      <el-table v-else :data="payslips" size="small">
        <el-table-column label="期间" width="140">
          <template #default="{ row }">{{ formatDate(row.generatedAt) }}</template>
        </el-table-column>
        <el-table-column label="应发" width="140">
          <template #default="{ row }">{{ money(row.gross) }}</template>
        </el-table-column>
        <el-table-column label="扣款" width="140">
          <template #default="{ row }">{{ money(row.deductions) }}</template>
        </el-table-column>
        <el-table-column label="实发" width="140">
          <template #default="{ row }">{{ money(row.net) }}</template>
        </el-table-column>
        <el-table-column prop="currency" label="币种" width="90" />
        <el-table-column label="状态" width="130">
          <template #default="{ row }">
            <StatusTag :meta="metaOf(PAYROLL_STATUS_META, row.status)" size="small" />
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.self-payslip-view :deep(.el-table) {
  --el-table-border-color: var(--el-border-color-lighter);
}
</style>
