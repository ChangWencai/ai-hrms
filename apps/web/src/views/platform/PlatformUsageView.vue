<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import * as platformApi from '@/api/platform'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime, formatPercent } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import UsageBarChart from '@/components/UsageBarChart.vue'
import type { PlatformTenant, PlatformUsage } from '@/api/types'

const route = useRoute()
const router = useRouter()
const tenants = ref<PlatformTenant[]>([])
const selectedTenantId = ref(typeof route.query.tenantId === 'string' ? route.query.tenantId : '')
const usage = ref<PlatformUsage | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)

const selectedTenant = computed(() => tenants.value.find((item) => item.tenantId === selectedTenantId.value) ?? null)
const labels = computed(() => usage.value?.series.map((item) => item.label) ?? [])
const values = computed(() => usage.value?.series.map((item) => item.value) ?? [])

async function loadTenants(): Promise<void> {
  try {
    const response = await platformApi.listPlatformTenants()
    tenants.value = response.items
    if (!selectedTenantId.value && tenants.value.length > 0) selectedTenantId.value = tenants.value[0].tenantId
  } catch (caught) {
    error.value = toApiError(caught)
  }
}

async function loadUsage(): Promise<void> {
  if (!selectedTenantId.value) return
  loading.value = true
  error.value = null
  try {
    usage.value = await platformApi.getPlatformUsage(selectedTenantId.value)
  } catch (caught) {
    error.value = toApiError(caught)
    usage.value = null
  } finally {
    loading.value = false
  }
}

async function refresh(): Promise<void> {
  await loadUsage()
}

watch(selectedTenantId, (value) => {
  void router.replace({ query: { tenantId: value } })
  void loadUsage()
})

onMounted(async () => {
  await loadTenants()
  await loadUsage()
})
</script>

<template>
  <div class="page">
    <PageHeader title="资源用量" description="展示统计口径、时间区间与数据范围；图表附等价数据表。">
      <template #actions>
        <el-select v-model="selectedTenantId" placeholder="选择租户" style="max-width: 200px">
          <el-option v-for="tenant in tenants" :key="tenant.tenantId" :label="tenant.name" :value="tenant.tenantId" />
        </el-select>
        <el-button @click="refresh">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="refresh" />

    <div v-if="usage" class="section-stack">
      <section class="card">
        <div class="card-title">
          <span>统计口径</span>
          <span class="muted small">采集于 {{ formatDateTime(usage.capturedAt) }}</span>
        </div>
        <p class="muted small">
          账期：{{ usage.period }} · 租户：{{ usage.tenantName }}（{{ selectedTenant?.plan ?? '—' }}） ·
          数据范围：该租户全部成员与资源。AI Run 与 Token 按本账期累计，存储按当前快照。
        </p>
      </section>

      <section class="card">
        <div class="card-title">核心指标</div>
        <div class="metrics">
          <div v-for="metric in usage.metrics" :key="metric.metric" class="metric-card">
            <span class="muted small">{{ metric.label }}</span>
            <strong>{{ metric.used.toLocaleString() }} {{ metric.unit }}</strong>
            <el-progress
              :percentage="Math.min(100, Math.round((metric.used / metric.limit) * 100))"
              :stroke-width="6"
              :show-text="false"
            />
            <span class="muted small">
              上限 {{ metric.limit.toLocaleString() }} {{ metric.unit }} · 已使用
              {{ formatPercent(metric.used, metric.limit) }}
            </span>
          </div>
        </div>
      </section>

      <section class="card">
        <div class="card-title">AI Run 趋势（近 5 个采样点）</div>
        <UsageBarChart :labels="labels" :values="values" title="AI Run 用量" unit=" 次" />
        <div class="table-scroll">
          <el-table :data="usage.series" size="small">
            <el-table-column prop="label" label="日期" width="120" />
            <el-table-column prop="value" label="AI Run（次）" min-width="140" />
          </el-table>
        </div>
        <p class="muted small">以上表格为图表等价数据，便于读屏与导出核对。</p>
      </section>
    </div>

    <el-skeleton v-else-if="loading" :rows="5" animated />
  </div>
</template>

<style scoped>
.metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 12px;
}

.metric-card {
  border: 1px solid var(--aihr-border);
  border-radius: 10px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.metric-card strong {
  font-size: 18px;
}
</style>
