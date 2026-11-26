<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as analyticsApi from '@/api/analytics'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import UsageBarChart from '@/components/UsageBarChart.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { AnalyticsMetricDefinition, AnalyticsMetricResult } from '@/api/types'

const route = useRoute()
const catalog = ref<AnalyticsMetricDefinition[]>([])
const results = ref<AnalyticsMetricResult[]>([])
const selected = ref<string[]>(['workforce.headcount', 'workforce.new_hires', 'attendance.leave_days'])
const range = ref<[string, string]>([defaultFrom(), defaultTo()])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const tenantId = computed(() => String(route.params.tenantId ?? ''))

function isoDate(date: Date): string {
  return date.toISOString().slice(0, 10)
}

function defaultFrom(): string {
  const date = new Date()
  date.setMonth(date.getMonth() - 3)
  return isoDate(date)
}

function defaultTo(): string {
  return isoDate(new Date())
}

const chartMetrics = computed(() => results.value.filter((item) => item.points.length > 0 && item.dimension === 'department'))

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

function chartValues(metric: AnalyticsMetricResult): number[] {
  return metric.points.map((point) => Number(point.value))
}

function chartLabels(metric: AnalyticsMetricResult): string[] {
  return metric.points.map((point) => point.dimensionLabel)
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
          <UsageBarChart
            v-if="metric.points.length > 0"
            :title="metric.name"
            :labels="chartLabels(metric)"
            :values="chartValues(metric)"
            :unit="metric.unit"
          />
          <el-table v-else :data="metric.points" size="small">
            <el-table-column prop="dimensionLabel" label="维度" />
            <el-table-column prop="value" label="数值" width="100" />
          </el-table>
        </el-card>
      </div>
      <div v-if="chartMetrics.length > 0" class="analytics-view__note">图表展示按部门拆分的在职人数。</div>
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
  max-width: 480px;
}
.analytics-view__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(420px, 1fr));
  gap: 16px;
}
.analytics-view__card-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin-bottom: 4px;
}
.analytics-view__metric-name {
  font-weight: 600;
}
.analytics-view__metric-total {
  font-size: 20px;
  font-weight: 600;
  color: var(--el-color-primary);
}
.analytics-view__caliber {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  margin-bottom: 8px;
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
</style>
