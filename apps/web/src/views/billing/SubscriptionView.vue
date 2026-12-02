<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as billingApi from '@/api/billing'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'
import { BILLING_INVOICE_STATUS_META, metaOf } from '@/utils/status'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))

const current = ref<billingApi.TenantSubscription | null>(null)
const plans = ref<billingApi.BillingPlan[]>([])
const history = ref<billingApi.TenantSubscription[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const renewMonths = ref(12)
const invoices = ref<billingApi.BillingInvoice[]>([])

function money(cents: number, currency: string): string {
  return (cents / 100).toFixed(2) + ' ' + currency
}


const statusMeta: Record<string, { label: string; type: 'success' | 'info' | 'warning' | 'danger' }> = {
  active: { label: '生效中', type: 'success' },
  superseded: { label: '已替换', type: 'info' },
  expired: { label: '已到期', type: 'warning' },
  canceled: { label: '已取消', type: 'danger' },
}

function priceText(plan: billingApi.BillingPlan): string {
  const amount = (plan.monthlyPriceCents / 100).toFixed(2)
  return amount + ' ' + plan.currency + ' / 月'
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [subscription, planResult, historyResult, invoiceResult] = await Promise.all([
      billingApi.getTenantSubscription(tenantId.value).catch(() => null),
      billingApi.listBillingPlans('active').catch(() => ({ items: [] })),
      billingApi.listTenantSubscriptionHistory(tenantId.value).catch(() => ({ items: [] })),
      billingApi.listTenantInvoices(tenantId.value).catch(() => ({ items: [] })),
    ])
    current.value = subscription
    plans.value = planResult.items
    history.value = historyResult.items
    invoices.value = invoiceResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function renew(): Promise<void> {
  if (saving.value) return
  const months = Number(renewMonths.value)
  if (!months || months <= 0) {
    localError.value = toApiError(new Error('续费月数必须大于 0'))
    return
  }
  saving.value = true
  try {
    current.value = await billingApi.renewTenantSubscription(tenantId.value, months)
    ElMessage.success('续费成功，到期日 ' + (current.value.endsOn ?? '长期有效'))
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="subscription-view">
    <PageHeader title="订阅与套餐" description="查看企业当前订阅、可选购套餐与历史订阅记录。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-if="loading" :rows="4" animated />

    <template v-else>
      <el-card shadow="never" class="subscription-view__current">
        <template #header><span>当前订阅</span></template>
        <EmptyState
          v-if="!current"
          title="尚未开通订阅"
          description="请联系平台管理员为企业配置套餐。"
        />
        <template v-else>
          <dl class="subscription-view__facts">
            <div>
              <dt>套餐</dt>
              <dd>{{ current.planName || current.planCode || '—' }}</dd>
            </div>
            <div>
              <dt>状态</dt>
              <dd>
                <el-tag :type="statusMeta[current.status]?.type ?? 'info'" size="small">
                  {{ statusMeta[current.status]?.label ?? current.status }}
                </el-tag>
              </dd>
            </div>
            <div>
              <dt>生效期</dt>
              <dd>{{ formatDate(current.startsOn) }} 至 {{ current.endsOn ? formatDate(current.endsOn) : '长期' }}</dd>
            </div>
            <div>
              <dt>席位数</dt>
              <dd>{{ current.seatQuota ?? '不限' }}</dd>
            </div>
            <div>
              <dt>AI 次数/月</dt>
              <dd>{{ current.aiRunsPerMonth ?? '不限' }}</dd>
            </div>
            <div>
              <dt>AI Token 额度</dt>
              <dd>{{ current.aiTokenQuota ?? '不限' }}</dd>
            </div>
            <div>
              <dt>续费方式</dt>
              <dd>{{ current.renewalMode === 'auto' ? '自动续费' : '手动续费' }}</dd>
            </div>
          </dl>
          <div class="subscription-view__renew">
            <el-input-number v-model="renewMonths" :min="1" :max="36" />
            <span class="muted small">个月</span>
            <el-button type="primary" :loading="saving" @click="renew">续费</el-button>
          </div>
        </template>
      </el-card>

      <el-card shadow="never" class="subscription-view__plans">
        <template #header><span>可选购套餐</span></template>
        <EmptyState v-if="plans.length === 0" title="暂无可选购套餐" description="平台尚未发布套餐。" />
        <el-table v-else :data="plans" size="small">
          <el-table-column prop="name" label="套餐" width="160" />
          <el-table-column prop="planCode" label="编码" width="140" />
          <el-table-column label="价格" width="160">
            <template #default="{ row }">{{ priceText(row) }}</template>
          </el-table-column>
          <el-table-column label="席位" width="100">
            <template #default="{ row }">{{ row.seatQuota ?? '不限' }}</template>
          </el-table-column>
          <el-table-column label="AI 次数/月" width="130">
            <template #default="{ row }">{{ row.aiRunsPerMonth ?? '不限' }}</template>
          </el-table-column>
          <el-table-column label="AI Token" width="140">
            <template #default="{ row }">{{ row.aiTokenQuota ?? '不限' }}</template>
          </el-table-column>
          <el-table-column prop="description" label="说明" />
        </el-table>
      </el-card>

      <el-card shadow="never" class="subscription-view__invoices">
        <template #header><span>账单</span></template>
        <EmptyState
          v-if="invoices.length === 0"
          title="暂无账单"
          description="账单由平台按月生成，包含套餐费与超出额度的 AI 用量费用。"
        />
        <el-table v-else :data="invoices" size="small">
          <el-table-column prop="invoiceNo" label="账单号" width="180" />
          <el-table-column label="账期" width="140">
            <template #default="{ row }">{{ row.periodStart.slice(0, 7) }}</template>
          </el-table-column>
          <el-table-column label="套餐费" width="130">
            <template #default="{ row }">{{ money(row.planAmountCents, row.currency) }}</template>
          </el-table-column>
          <el-table-column label="AI 用量" min-width="150">
            <template #default="{ row }">
              {{ row.aiTokens.toLocaleString() }} token / {{ money(row.aiAmountCents, row.currency) }}
            </template>
          </el-table-column>
          <el-table-column label="合计" width="140">
            <template #default="{ row }">
              <strong>{{ money(row.totalAmountCents, row.currency) }}</strong>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }"><StatusTag :meta="metaOf(BILLING_INVOICE_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never">
        <template #header><span>订阅历史</span></template>
        <EmptyState v-if="history.length === 0" title="暂无历史订阅" description="订阅变更后会在此保留历史记录。" />
        <el-table v-else :data="history" size="small">
          <el-table-column label="生效期" min-width="200">
            <template #default="{ row }">
              {{ formatDate(row.startsOn) }} 至 {{ row.endsOn ? formatDate(row.endsOn) : '长期' }}
            </template>
          </el-table-column>
          <el-table-column prop="planName" label="套餐" min-width="140" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="statusMeta[row.status]?.type ?? 'info'" size="small">
                {{ statusMeta[row.status]?.label ?? row.status }}
              </el-tag>
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.subscription-view__current {
  margin-bottom: 16px;
}

.subscription-view__plans {
  margin-bottom: 16px;
}

.subscription-view__facts {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 32px;
  margin: 0 0 16px;
}

.subscription-view__facts dt {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.subscription-view__facts dd {
  margin: 0;
  font-weight: 600;
}

.subscription-view__renew {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
