<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as analyticsApi from '@/api/analytics'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import UsageBarChart from '@/components/UsageBarChart.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { localDateString } from '@/utils/format'
import type { AnalyticsMetricDefinition, AnalyticsMetricResult } from '@/api/types'

const route = useRoute()
const catalog = ref<AnalyticsMetricDefinition[]>([])
const results = ref<AnalyticsMetricResult[]>([])
const selected = ref<string[]>(['workforce.headcount', 'payroll.cost', 'payroll.cost_by_department'])
const range = ref<[string, string]>([defaultFrom(), defaultTo()])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const tenantId = computed(() => String(route.params.tenantId ?? ''))

function defaultFrom(): string {
  const date = new Date()
  date.setDate(1)
  date.setMonth(date.getMonth() - 3)
  return localDateString(date)
}

function defaultTo(): string {
  return localDateString()
}

const chartMetrics = computed(() => results.value.filter((item) => item.points.length > 0))

async function loadCatalog(): Promise<void> {
  try {
    const response = await analyticsApi.getMetricCatalog(tenantId.value)
    catalog.value = response.items
    const available = new Set(response.items.map((item) => item.code))
    selected.value = selected.value.filter((code) => available.has(code))
    if (selected.value.length === 0) selected.value = response.items.slice(0, 3).map((item) => item.code)
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function query(): Promise<void> {
  if (!tenantId.value || selected.value.length === 0) return
  loading.value = true
  localError.value = null
  try {
    const response = await analyticsApi.queryMetrics(tenantId.value, {
      metrics: selected.value,
      fromDate: range.value[0],
      toDate: range.value[1],
    })
    results.value = response.results
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

function chartGroups(metric: AnalyticsMetricResult): Array<{ unit: string; labels: string[]; values: number[] }> {
  const groups = new Map<string, AnalyticsMetricResult['points']>()
  for (const point of metric.points) {
    const unit = metric.code === 'payroll.cost_by_department' ? point.unit : metric.unit
    groups.set(unit, [...(groups.get(unit) ?? []), point])
  }
  return [...groups.entries()].map(([unit, points]) => ({
    unit,
    labels: points.map((point) => point.dimensionLabel),
    values: points.map((point) => Number(point.value)),
  }))
}

function chartDescription(metric: AnalyticsMetricResult): string {
  if (metric.dimension === 'month') return '按月趋势'
  if (metric.dimension === 'department') return '按部门对比'
  return '按' + metric.points.length + '个分类展示'
}

function trendDescription(metric: AnalyticsMetricResult): string {
  if (metric.dimension !== 'month' || metric.points.length < 2) return ''
  const first = Number(metric.points[0].value)
  const last = Number(metric.points[metric.points.length - 1].value)
  if (!Number.isFinite(first) || !Number.isFinite(last)) return ''
  const change = last - first
  if (change === 0) return '首末月份持平'
  if (first === 0) return change > 0 ? '较首月增加' : '较首月减少'
  const percentage = Math.abs((change / first) * 100).toFixed(1)
  return change > 0 ? `较首月增加 ${percentage}%` : `较首月减少 ${percentage}%`
}

onMounted(async () => {
  await loadCatalog()
  await query()
})
</script>

<template>
  <div class="analytics-view">
    <PageHeader title="数据分析" description="固定指标目录与授权范围聚合；口径随结果返回">
      <template #actions>
        <el-button size="small" :loading="loading" @click="query">刷新</el-button>
      </template>
    </PageHeader>

    <el-card shadow="never" class="analytics-view__filters">
      <div class="analytics-view__filter-row">
        <span class="analytics-view__label">指标</span>
        <el-select v-model="selected" multiple collapse-tags placeholder="选择指标" class="analytics-view__select">
          <el-option v-for="item in catalog" :key="item.code" :label="item.name" :value="item.code" />
        </el-select>
      </div>
      <div class="analytics-view__filter-row">
        <span class="analytics-view__label">区间</span>
        <el-date-picker
          v-model="range"
          type="daterange"
          class="analytics-view__date-range"
          value-format="YYYY-MM-DD"
          start-placeholder="开始日期"
          end-placeholder="结束日期"
          :clearable="false"
        />
      </div>
    </el-card>

    <ErrorNotice v-if="localError" :error="localError" @retry="query" />

    <el-skeleton v-else-if="loading" :rows="5" animated />

    <template v-else>
      <div v-if="results.length === 0" class="analytics-view__empty">暂无指标数据。</div>
      <div v-else class="analytics-view__grid">
        <el-card v-for="metric in results" :key="metric.code" shadow="never" class="analytics-view__card">
          <div class="analytics-view__card-head">
            <span class="analytics-view__metric-name">{{ metric.name }}</span>
            <span class="analytics-view__metric-total">{{ metric.total }} {{ metric.unit }}</span>
          </div>
          <div class="analytics-view__caliber">{{ metric.caliber }} · {{ metric.calculatedFrom }}</div>
          <div v-if="trendDescription(metric)" class="analytics-view__trend">
            {{ chartDescription(metric) }}，{{ trendDescription(metric) }}
          </div>
          <UsageBarChart
            v-for="group in chartGroups(metric)"
            :key="metric.code + ':' + group.unit"
            :title="metric.name"
            :labels="group.labels"
            :values="group.values"
            :unit="group.unit"
          />
          <el-table :data="metric.points" size="small">
            <el-table-column prop="dimensionLabel" label="维度" />
            <el-table-column prop="value" label="数值" width="100" />
            <el-table-column prop="unit" label="单位" width="80" />
          </el-table>
        </el-card>
      </div>
      <div v-if="chartMetrics.length > 0" class="analytics-view__note">图表下方同时列出明细数据。</div>
    </template>
  </div>
</template>

<style scoped>
.analytics-view__filters {
  margin-bottom: 16px;
}
.analytics-view__filter-row {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 8px;
  min-width: 0;
}
.analytics-view__filter-row:last-child {
  margin-bottom: 0;
}
.analytics-view__label {
  color: var(--el-text-color-secondary);
  font-size: 13px;
  width: 32px;
}
.analytics-view__select {
  flex: 1 1 240px;
  width: min(100%, 480px);
  min-width: 0;
}
.analytics-view__date-range {
  flex: 1 1 240px;
  width: min(100%, 480px);
  min-width: 0;
}
.analytics-view__grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(420px, 100%), 1fr));
  gap: 16px;
}
.analytics-view__card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  margin-bottom: 4px;
  gap: 4px 12px;
  min-width: 0;
}
.analytics-view__metric-name {
  font-weight: 600;
}
.analytics-view__metric-total {
  font-size: 20px;
  font-weight: 600;
  color: var(--el-color-primary);
  overflow-wrap: anywhere;
}
.analytics-view__caliber {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  margin-bottom: 8px;
}
.analytics-view__trend {
  color: var(--el-color-primary);
  font-size: 13px;
  margin: 4px 0 8px;
}
.analytics-view__empty {
  padding: 40px;
  text-align: center;
  color: var(--el-text-color-secondary);
}
.analytics-view__note {
  margin-top: 12px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

@media (max-width: 600px) {
  .analytics-view__filter-row {
    align-items: stretch;
    flex-direction: column;
    gap: 6px;
  }

  .analytics-view__label {
    width: auto;
  }

  .analytics-view__select,
  .analytics-view__date-range {
    flex-basis: auto;
    width: 100%;
    max-width: 100%;
  }

  .analytics-view__grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
