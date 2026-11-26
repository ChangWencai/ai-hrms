<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as payrollApi from '@/api/payroll'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { PayrollPeriod, PayrollRun, Payslip } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const periods = ref<PayrollPeriod[]>([])
const payslips = ref<Payslip[]>([])
const run = ref<PayrollRun | null>(null)
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const form = ref({ year: new Date().getFullYear(), month: new Date().getMonth() + 1 })

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [periodResult, payslipResult] = await Promise.all([
      payrollApi.listPayrollPeriods(tenantId.value),
      payrollApi.listPayslips(tenantId.value),
    ])
    periods.value = periodResult.items
    payslips.value = payslipResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function createPeriod(): Promise<void> {
  saving.value = true
  try {
    await payrollApi.createPayrollPeriod(tenantId.value, { year: Number(form.value.year), month: Number(form.value.month) })
    ElMessage.success('薪酬月已开启')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function calculate(period: PayrollPeriod): Promise<void> {
  try {
    run.value = await payrollApi.runPayroll(tenantId.value, period.periodId)
    ElMessage.success('核算完成')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function approve(): Promise<void> {
  if (!run.value) return
  try {
    run.value = await payrollApi.approvePayrollRun(tenantId.value, run.value.runId)
    ElMessage.success('已审批并发布工资单')
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

onMounted(load)
</script>

<template>
  <div class="payroll-view">
    <PageHeader title="薪酬" description="薪酬月、核算批次与本人工资单">
      <template #actions>
        <el-input-number v-model="form.year" :min="2000" :max="2100" size="small" controls-position="right" />
        <el-input-number v-model="form.month" :min="1" :max="12" size="small" controls-position="right" />
        <el-button size="small" type="primary" :loading="saving" @click="createPeriod">开启薪酬月</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <template v-else>
      <el-card shadow="never" class="payroll-view__section">
        <template #header><span class="payroll-view__title">薪酬月</span></template>
        <EmptyState v-if="periods.length === 0" title="还没有薪酬月" description="开启薪酬月后即可执行核算。" />
        <el-table v-else :data="periods" size="small">
          <el-table-column label="期间" width="140">
            <template #default="{ row }">{{ row.year }}-{{ String(row.month).padStart(2, '0') }}</template>
          </el-table-column>
          <el-table-column prop="periodStart" label="开始" width="120" />
          <el-table-column prop="periodEnd" label="结束" width="120" />
          <el-table-column prop="status" label="状态" width="100" />
          <el-table-column label="操作" width="160">
            <template #default="{ row }">
              <el-button link type="primary" @click="calculate(row)">执行核算</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card v-if="run" shadow="never" class="payroll-view__section">
        <template #header><span class="payroll-view__title">核算结果 · 第 {{ run.runNo }} 批</span></template>
        <div class="payroll-view__summary">
          状态 {{ run.status }} · 人数 {{ run.employeeCount }} · 应发 {{ run.totalGross }} · 实发 {{ run.totalNet }} {{ run.currency }}
          <el-button v-if="run.allowedActions.includes('approve')" size="small" type="primary" @click="approve">审批并通过</el-button>
        </div>
        <el-table :data="run.employees" size="small">
          <el-table-column prop="employeeName" label="员工" width="140" />
          <el-table-column prop="gross" label="应发" width="120" />
          <el-table-column prop="deductions" label="扣款" width="120" />
          <el-table-column prop="net" label="实发" width="120" />
        </el-table>
      </el-card>

      <el-card shadow="never" class="payroll-view__section">
        <template #header><span class="payroll-view__title">我的工资单</span></template>
        <EmptyState v-if="payslips.length === 0" title="暂无工资单" description="工资单在核算审批通过后发布。" />
        <el-table v-else :data="payslips" size="small">
          <el-table-column label="生成时间" width="200">
            <template #default="{ row }">{{ formatDateTime(row.generatedAt) }}</template>
          </el-table-column>
          <el-table-column prop="net" label="实发" width="120" />
          <el-table-column prop="status" label="状态" width="120" />
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.payroll-view__section {
  margin-bottom: 16px;
}
.payroll-view__title {
  font-weight: 600;
}
.payroll-view__summary {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
  color: var(--el-text-color-regular);
}
</style>
