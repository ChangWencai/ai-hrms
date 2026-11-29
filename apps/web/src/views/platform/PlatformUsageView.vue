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
import EmptyState from '@/components/EmptyState.vue'
import { useSessionStore } from '@/stores/session'
import type { PlatformTenant, PlatformUsage } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const tenants = ref<PlatformTenant[]>([])
const nextCursor = ref<string | null>(null)
const tenantLoading = ref(false)
const tenantError = ref<ApiError | null>(null)
const selectedTenantId = computed(() => typeof route.query.tenantId === 'string' ? route.query.tenantId : '')
const detail = ref<PlatformTenant | null>(null)
const usage = ref<PlatformUsage | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)

const selectedTenant = computed(() => tenants.value.find((item) => item.tenantId === selectedTenantId.value)
  ?? (detail.value?.tenantId === selectedTenantId.value ? detail.value : null))
const tenantOptions = computed(() => selectedTenant.value && !tenants.value.some((item) => item.tenantId === selectedTenantId.value)
  ? [selectedTenant.value, ...tenants.value] : tenants.value)
const labels = computed(() => usage.value?.series.map((item) => item.label) ?? [])
const values = computed(() => usage.value?.series.map((item) => item.value) ?? [])

let usageRequest = 0
async function loadTenants(append = false): Promise<void> {
  if (!session.canPlatform('platform.tenant.read') || tenantLoading.value) return
  tenantLoading.value = true
  tenantError.value = null
  try {
    const response = await platformApi.listPlatformTenants(append ? nextCursor.value : null)
    tenants.value = append ? [...tenants.value, ...response.items] : response.items
    nextCursor.value = response.page.nextCursor ?? null
    if (!selectedTenantId.value && tenants.value[0]) await selectTenant(tenants.value[0].tenantId)
  } catch (caught) {
    tenantError.value = toApiError(caught)
  } finally {
    tenantLoading.value = false
  }
}

async function loadUsage(): Promise<void> {
  const request = ++usageRequest
  const id = selectedTenantId.value
  usage.value = null
  detail.value = null
  error.value = null
  if (!id || !session.canPlatform('platform.usage.read')) {
    loading.value = false
    return
  }
  loading.value = true
  if (session.canPlatform('platform.tenant.read') && !tenants.value.some((tenant) => tenant.tenantId === id)) {
    void platformApi.getPlatformTenant(id).then((tenant) => {
      if (request === usageRequest) detail.value = tenant
    }, () => { /* 用量接口独立处理错误。 */ })
  }
  try {
    const response = await platformApi.getPlatformUsage(id)
    if (request === usageRequest) usage.value = response
  } catch (caught) {
    if (request === usageRequest) error.value = toApiError(caught)
  } finally {
    if (request === usageRequest) loading.value = false
  }
}

async function selectTenant(tenantId: string): Promise<void> {
  await router.replace({ query: { ...route.query, tenantId } })
}

watch(selectedTenantId, loadUsage, { immediate: true })

onMounted(() => {
  if (session.canPlatform('platform.usage.read')) void loadTenants()
})
</script>

<template>
  <div class="page">
    <PageHeader title="资源用量" description="查看租户成员数和最近一期的资源用量。">
      <template #actions>
        <el-select v-if="session.canPlatform('platform.usage.read') && session.canPlatform('platform.tenant.read')" :model-value="selectedTenantId" :loading="tenantLoading" placeholder="选择租户" style="max-width: 200px" @change="selectTenant">
          <el-option v-for="tenant in tenantOptions" :key="tenant.tenantId" :label="tenant.name" :value="tenant.tenantId" />
        </el-select>
        <el-button v-if="nextCursor" :loading="tenantLoading" @click="loadTenants(true)">加载更多租户</el-button>
        <el-button v-if="selectedTenantId && session.canPlatform('platform.usage.read')" :loading="loading" @click="loadUsage">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="tenantError" :on-retry="() => loadTenants()" />
    <ErrorNotice :error="error" :on-retry="loadUsage" />

    <div v-if="usage" class="section-stack">
      <section class="card">
        <div class="card-title">
          <span>统计口径</span>
          <span v-if="usage.capturedAt" class="muted small">采集于 {{ formatDateTime(usage.capturedAt) }}</span>
        </div>
        <p class="muted small">
          租户：{{ selectedTenant?.name ?? usage.tenantName ?? usage.tenantId }}
          <template v-if="selectedTenant?.plan">（{{ selectedTenant.plan }}）</template>
          · {{ usage.period ? `统计期：${usage.period}` : '暂无月度用量记录' }}
        </p>
      </section>

      <section class="card">
        <div class="card-title">核心指标</div>
        <div class="metrics">
          <div v-for="metric in usage.metrics" :key="metric.metric" class="metric-card">
            <span class="muted small">{{ metric.label }}</span>
            <strong>{{ metric.used.toLocaleString() }} {{ metric.unit }}</strong>
            <el-progress
              v-if="metric.limit !== null && metric.limit > 0"
              :percentage="Math.min(100, Math.round((metric.used / metric.limit) * 100))"
              :stroke-width="6"
              :show-text="false"
            />
            <span v-if="metric.limit !== null && metric.limit > 0" class="muted small">
              上限 {{ metric.limit.toLocaleString() }} {{ metric.unit }} · 已使用
              {{ formatPercent(metric.used, metric.limit) }}
            </span>
          </div>
        </div>
      </section>

      <section v-if="usage.series.length" class="card">
        <div class="card-title">AI Run 趋势</div>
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

    <el-skeleton v-else-if="loading || tenantLoading" :rows="5" animated />
    <EmptyState v-else-if="!error && !tenantError" title="暂无可显示的资源用量" description="选择一个可访问的租户以查看用量。" />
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
