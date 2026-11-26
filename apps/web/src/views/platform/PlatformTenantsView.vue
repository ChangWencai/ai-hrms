<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import * as platformApi from '@/api/platform'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'
import { PLATFORM_TENANT_STATUS_META, metaOf } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { PlatformTenant } from '@/api/types'

const router = useRouter()
const tenants = ref<PlatformTenant[]>([])
const loading = ref(false)
const error = ref<ApiError | null>(null)

const summary = computed(() => ({
  total: tenants.value.length,
  active: tenants.value.filter((item) => item.status === 'active').length,
  trial: tenants.value.filter((item) => item.status === 'trial').length,
  suspended: tenants.value.filter((item) => item.status === 'suspended').length,
}))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const response = await platformApi.listPlatformTenants()
    tenants.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openUsage(tenantId: string): void {
  void router.push({ name: 'platform-usage', query: { tenantId } })
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="租户" description="平台身份查看租户状态、套餐与基础资源用量；平台身份没有企业人事权限。">
      <template #actions>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <div class="summary-cards">
      <div class="card stat"><span class="muted small">租户总数</span><strong>{{ summary.total }}</strong></div>
      <div class="card stat"><span class="muted small">正常</span><strong>{{ summary.active }}</strong></div>
      <div class="card stat"><span class="muted small">试用中</span><strong>{{ summary.trial }}</strong></div>
      <div class="card stat"><span class="muted small">已暂停</span><strong>{{ summary.suspended }}</strong></div>
    </div>

    <ErrorNotice :error="error" :on-retry="load" />

    <div class="card">
      <div class="table-scroll">
        <el-table :data="tenants" v-loading="loading" size="small" row-key="tenantId">
          <el-table-column prop="name" label="企业" min-width="160" />
          <el-table-column prop="plan" label="套餐" min-width="150" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(PLATFORM_TENANT_STATUS_META, row.status)" /></template>
          </el-table-column>
          <el-table-column label="成员 / 员工" width="130">
            <template #default="{ row }">{{ row.memberCount }} / {{ row.employeeCount }}</template>
          </el-table-column>
          <el-table-column label="创建时间" width="120">
            <template #default="{ row }">{{ formatDate(row.createdAt) }}</template>
          </el-table-column>
          <el-table-column label="试用到期" width="120">
            <template #default="{ row }">{{ row.trialEndsOn ? formatDate(row.trialEndsOn) : '—' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="110" fixed="right">
            <template #default="{ row }">
              <el-button text size="small" type="primary" @click="openUsage(row.tenantId)">查看用量</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>
  </div>
</template>

<style scoped>
.summary-cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 12px;
}

.stat {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.stat strong {
  font-size: 22px;
}
</style>