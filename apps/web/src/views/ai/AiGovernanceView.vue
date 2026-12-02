<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as aiApi from '@/api/ai'
import * as analyticsApi from '@/api/analytics'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'
import { metaOf, TOOL_INVOCATION_STATUS_META } from '@/utils/status'
import type { AnalyticsMetricResult, GuardrailEvent, ToolInvocation } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const activeTab = ref('guardrails')

const events = ref<GuardrailEvent[]>([])
const invocations = ref<ToolInvocation[]>([])
const invocationStatus = ref('')
const usage = ref<AnalyticsMetricResult | null>(null)
const loading = ref(false)
const localError = ref<ApiError | null>(null)

/** 工具调用状态筛选 */
const statusOptions = [
  { label: '全部', value: '' },
  { label: '成功', value: 'succeeded' },
  { label: '失败', value: 'failed' },
  { label: '待确认', value: 'awaiting_confirmation' },
]

async function loadGuardrails(): Promise<void> {
  const result = await aiApi.listGuardrails(tenantId.value, 50)
  events.value = result.items
}

async function loadInvocations(): Promise<void> {
  const result = await aiApi.listToolInvocations(tenantId.value, invocationStatus.value || undefined, 50)
  invocations.value = result.items
}

async function loadUsage(): Promise<void> {
  const toDate = new Date()
  const fromDate = new Date(toDate.getTime() - 30 * 24 * 60 * 60 * 1000)
  const result = await analyticsApi.queryMetrics(tenantId.value, {
    metrics: ['ai.tokens'],
    fromDate: fromDate.toISOString().slice(0, 10),
    toDate: toDate.toISOString().slice(0, 10),
  })
  usage.value = result.results?.[0] ?? null
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    await Promise.all([loadGuardrails(), loadInvocations(), loadUsage()])
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function reloadInvocations(): Promise<void> {
  localError.value = null
  try {
    await loadInvocations()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

onMounted(load)
</script>

<template>
  <div class="ai-governance-view">
    <PageHeader title="AI 治理" description="工具越权拦截、工具调用审计与 Token 用量的治理视图">
      <template #actions>
        <el-button size="small" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-tabs v-else v-model="activeTab">
      <el-tab-pane label="护栏事件" name="guardrails">
        <el-card shadow="never">
          <EmptyState v-if="events.length === 0" title="暂无护栏事件" description="AI 尝试调用未授权工具时会记录在这里。" />
          <el-table v-else :data="events" size="small">
            <el-table-column label="时间" width="200">
              <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column prop="eventType" label="事件" width="140" />
            <el-table-column prop="policyCode" label="工具/策略" width="240" />
            <el-table-column prop="decision" label="决策" width="110" />
            <el-table-column prop="summary" label="摘要" />
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="工具调用" name="invocations">
        <el-card shadow="never">
          <div class="ai-governance-view__toolbar">
            <el-select v-model="invocationStatus" size="small" style="width: 140px" @change="reloadInvocations">
              <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
            </el-select>
          </div>
          <EmptyState v-if="invocations.length === 0" title="暂无工具调用记录" description="AI 调用领域工具时会记录授权决策与执行结果。" />
          <el-table v-else :data="invocations" size="small">
            <el-table-column label="时间" width="200">
              <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column prop="toolCode" label="工具" width="180" />
            <el-table-column prop="permissionCode" label="权限码" width="220" />
            <el-table-column prop="permissionDecision" label="授权" width="100" />
            <el-table-column prop="riskLevel" label="风险" width="90" />
            <el-table-column label="状态" width="140">
              <template #default="{ row }"><StatusTag :meta="metaOf(TOOL_INVOCATION_STATUS_META, row.status)" size="small" /></template>
            </el-table-column>
            <el-table-column prop="errorCode" label="错误码" />
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="Token 用量" name="usage">
        <el-card shadow="never">
          <EmptyState v-if="!usage || usage.points.length === 0" title="近 30 天暂无用量" description="模型调用产生 Token 消耗后，这里按日展示趋势。" />
          <template v-else>
            <div class="ai-governance-view__total">近 30 天合计：{{ usage.total }} {{ usage.unit }}</div>
            <el-table :data="usage.points" size="small">
              <el-table-column prop="dimensionLabel" label="日期" width="160" />
              <el-table-column prop="value" label="Token" />
            </el-table>
          </template>
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.ai-governance-view__toolbar {
  margin-bottom: 12px;
}

.ai-governance-view__total {
  font-weight: 600;
  margin-bottom: 12px;
}
</style>
