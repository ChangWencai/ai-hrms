<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as payrollApi from '@/api/payroll'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { PAYROLL_STATUS_META, metaOf } from '@/utils/status'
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

function formatAmount(value: string): string {
  const amount = Number(value)
  return Number.isFinite(amount)
    ? amount.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
    : value
}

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
        <div class="payroll-view__period-create" role="group" aria-label="开启薪酬月">
          <label class="payroll-view__period-field">
            <span>年份</span>
            <el-input-number
              v-model="form.year"
              aria-label="年份"
              :min="2000"
              :max="2100"
              size="small"
              controls-position="right"
            />
          </label>
          <label class="payroll-view__period-field">
            <span>月份</span>
            <el-input-number
              v-model="form.month"
              aria-label="月份"
              :min="1"
              :max="12"
              size="small"
              controls-position="right"
            />
          </label>
          <el-button size="small" type="primary" :loading="saving" @click="createPeriod">开启薪酬月</el-button>
        </div>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <template v-else>
      <el-card shadow="never" class="payroll-view__section">
        <template #header><span class="payroll-view__title">薪酬月</span></template>
        <EmptyState v-if="periods.length === 0" title="还没有薪酬月" description="开启薪酬月后即可执行核算。" />
        <el-table v-else class="payroll-view__desktop-table" :data="periods" size="small">
          <el-table-column label="期间" width="140">
            <template #default="{ row }">{{ row.year }}-{{ String(row.month).padStart(2, '0') }}</template>
          </el-table-column>
          <el-table-column prop="periodStart" label="开始" width="120" />
          <el-table-column prop="periodEnd" label="结束" width="120" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <StatusTag :meta="metaOf(PAYROLL_STATUS_META, row.status)" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="160">
            <template #default="{ row }">
              <el-button link type="primary" @click="calculate(row)">执行核算</el-button>
            </template>
          </el-table-column>
        </el-table>
        <div v-if="periods.length > 0" class="payroll-view__mobile-list">
          <article v-for="period in periods" :key="period.periodId" class="payroll-view__record-card">
            <header class="payroll-view__record-head">
              <strong>{{ period.year }}-{{ String(period.month).padStart(2, '0') }}</strong>
              <StatusTag :meta="metaOf(PAYROLL_STATUS_META, period.status)" size="small" />
            </header>
            <dl class="payroll-view__record-facts">
              <div>
                <dt>期间</dt>
                <dd>{{ period.periodStart }} 至 {{ period.periodEnd }}</dd>
              </div>
            </dl>
            <el-button type="primary" @click="calculate(period)">执行核算</el-button>
          </article>
        </div>
      </el-card>

      <el-card v-if="run" shadow="never" class="payroll-view__section">
        <template #header><span class="payroll-view__title">核算结果 · 第 {{ run.runNo }} 批</span></template>
        <div class="payroll-view__summary">
          <div class="payroll-view__metric">
            <span>批次状态</span>
            <StatusTag :meta="metaOf(PAYROLL_STATUS_META, run.status)" />
          </div>
          <div class="payroll-view__metric">
            <span>人数</span>
            <strong>{{ run.employeeCount }}</strong>
          </div>
          <div class="payroll-view__metric">
            <span>应发合计</span>
            <strong>{{ formatAmount(run.totalGross) }} {{ run.currency }}</strong>
          </div>
          <div class="payroll-view__metric">
            <span>实发合计</span>
            <strong>{{ formatAmount(run.totalNet) }} {{ run.currency }}</strong>
          </div>
          <el-button
            v-if="run.allowedActions.includes('approve')"
            class="payroll-view__approve"
            type="primary"
            @click="approve"
          >
            审批并通过
          </el-button>
        </div>
        <el-table class="payroll-view__desktop-table" :data="run.employees" size="small">
          <el-table-column prop="employeeName" label="员工" width="140" />
          <el-table-column prop="gross" label="应发" width="120" />
          <el-table-column prop="deductions" label="扣款" width="120" />
          <el-table-column prop="net" label="实发" width="120" />
        </el-table>
        <div v-if="run.employees.length > 0" class="payroll-view__mobile-list">
          <article v-for="employee in run.employees" :key="employee.employmentId" class="payroll-view__record-card">
            <strong class="payroll-view__record-title">{{ employee.employeeName || employee.employmentId }}</strong>
            <dl class="payroll-view__record-facts payroll-view__record-facts--financial">
              <div>
                <dt>应发</dt>
                <dd>{{ employee.gross }} {{ employee.currency }}</dd>
              </div>
              <div>
                <dt>扣款</dt>
                <dd>{{ employee.deductions }} {{ employee.currency }}</dd>
              </div>
              <div>
                <dt>实发</dt>
                <dd>{{ employee.net }} {{ employee.currency }}</dd>
              </div>
            </dl>
          </article>
        </div>
      </el-card>

      <el-card shadow="never" class="payroll-view__section">
        <template #header><span class="payroll-view__title">我的工资单</span></template>
        <EmptyState v-if="payslips.length === 0" title="暂无工资单" description="工资单在核算审批通过后发布。" />
        <el-table v-else class="payroll-view__desktop-table" :data="payslips" size="small">
          <el-table-column label="生成时间" width="200">
            <template #default="{ row }">{{ formatDateTime(row.generatedAt) }}</template>
          </el-table-column>
          <el-table-column prop="net" label="实发" width="120" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <StatusTag :meta="metaOf(PAYROLL_STATUS_META, row.status)" />
            </template>
          </el-table-column>
        </el-table>
        <div v-if="payslips.length > 0" class="payroll-view__mobile-list">
          <article v-for="payslip in payslips" :key="payslip.payslipId" class="payroll-view__record-card">
            <header class="payroll-view__record-head">
              <span class="payroll-view__record-label">生成时间</span>
              <StatusTag :meta="metaOf(PAYROLL_STATUS_META, payslip.status)" size="small" />
            </header>
            <strong class="payroll-view__record-amount">
              {{ formatAmount(payslip.net) }} {{ payslip.currency }}
            </strong>
            <span class="payroll-view__record-label">{{ formatDateTime(payslip.generatedAt) }}</span>
          </article>
        </div>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.payroll-view__section {
  margin-bottom: 16px;
}

.payroll-view__mobile-list {
  display: none;
}

.payroll-view__record-card {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 12px;
  padding: 14px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
  box-shadow: var(--ui-shadow-sm);
}

.payroll-view__record-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  color: var(--ui-ink);
  font-size: 15px;
}

.payroll-view__record-title {
  color: var(--ui-ink);
  font-size: 15px;
}

.payroll-view__record-label {
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.payroll-view__record-amount {
  color: var(--ui-ink);
  font-size: 20px;
  font-variant-numeric: tabular-nums;
}

.payroll-view__record-facts {
  display: grid;
  gap: 8px;
  margin: 0;
  padding-top: 10px;
  border-top: 1px solid var(--ui-line);
}

.payroll-view__record-facts--financial {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.payroll-view__record-facts > div {
  display: grid;
  gap: 4px;
  min-width: 0;
}

.payroll-view__record-facts dt {
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.payroll-view__record-facts dd {
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--ui-ink);
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}

.payroll-view__title {
  font-weight: 600;
}

.payroll-view__period-create {
  display: flex;
  align-items: flex-end;
  gap: 8px;
}

.payroll-view__period-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.payroll-view__period-field :deep(.el-input-number) {
  width: 104px;
}

.payroll-view__summary {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 12px;
}

.payroll-view__metric {
  display: flex;
  min-width: 0;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  gap: 5px;
  padding: 10px 12px;
  color: var(--ui-ink-soft);
  font-size: 12px;
  background: #f8f9fc;
  border: 1px solid var(--ui-line);
  border-radius: 8px;
}

.payroll-view__metric strong {
  max-width: 100%;
  color: var(--ui-ink);
  font-size: 15px;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}

.payroll-view__approve {
  grid-column: 1 / -1;
  justify-self: end;
}

@media (max-width: 600px) {
  .payroll-view__desktop-table {
    display: none;
  }

  .payroll-view__mobile-list {
    display: grid;
    gap: 10px;
  }

  .payroll-view :deep(.page-header .actions) {
    width: 100%;
  }

  .payroll-view__period-create {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    width: 100%;
  }

  .payroll-view__period-field :deep(.el-input-number) {
    width: 100%;
  }

  .payroll-view__period-create :deep(.el-button) {
    grid-column: 1 / -1;
    width: 100%;
  }

  .payroll-view__summary {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .payroll-view__approve {
    width: 100%;
  }
}
</style>
