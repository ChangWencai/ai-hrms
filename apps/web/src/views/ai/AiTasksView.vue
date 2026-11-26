<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { listRuns } from '@/api/ai'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { formatDateTime } from '@/utils/format'
import { AI_RUN_STATUS_META } from '@/utils/status'
import { metaOf } from '@/utils/status'
import type { AiRunSummary } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const error = ref<ApiError | null>(null)
const statusFilter = ref('')
const items = ref<AiRunSummary[]>([])
const loading = ref(false)

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const statusOptions = [
  { label: '全部状态', value: '' },
  { label: '待我确认', value: 'awaiting_confirmation' },
  { label: '已送审', value: 'awaiting_approval' },
  { label: '执行中', value: 'running' },
  { label: '已完成', value: 'succeeded' },
  { label: '已驳回', value: 'rejected' },
  { label: '技术失败', value: 'failed' },
]

const awaitingCount = computed(
  () => items.value.filter((item) => item.status === 'awaiting_confirmation').length,
)

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const page = await listRuns(tenantId.value, {
      pageSize: 50,
      status: statusFilter.value || null,
    })
    items.value = page.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function openRun(run: AiRunSummary): Promise<void> {
  await router.push({
    name: 'ai-workspace',
    params: { tenantId: tenantId.value },
    query: { runId: run.runId, conversationId: run.conversationId },
  })
}

onMounted(() => {
  if (!session.can('ai.chat.use')) return
  void load()
})
</script>

<template>
  <div class="page">
    <PageHeader title="任务中心" description="按 Run 恢复未结束的任务；「待我确认」只包含你本人发起的动作。">
      <template #actions>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="awaitingCount > 0"
      :title="'有 ' + awaitingCount + ' 个动作等待你确认，确认卡过期后需要重新预览。'"
      type="warning"
      :closable="false"
      show-icon
    />

    <div class="card">
      <div class="filters">
        <el-select v-model="statusFilter" placeholder="按状态筛选" style="max-width: 180px" @change="load">
          <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
        </el-select>
      </div>

      <ErrorNotice :error="error" :on-retry="load" />

      <div class="table-scroll">
        <el-table :data="items" v-loading="loading" size="small" row-key="runId">
          <el-table-column label="任务" min-width="220">
            <template #default="{ row }">
              <div class="task-title">{{ row.title }}</div>
              <span class="muted small mono">{{ row.runId }}</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="130">
            <template #default="{ row }">
              <StatusTag :meta="metaOf(AI_RUN_STATUS_META, row.status)" />
            </template>
          </el-table-column>
          <el-table-column label="更新时间" width="160">
            <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
          </el-table-column>
          <el-table-column label="业务单据" width="180">
            <template #default="{ row }">
              <span v-if="row.subjectRef">{{ row.subjectRef.label }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="120" fixed="right">
            <template #default="{ row }">
              <el-button text type="primary" size="small" @click="openRun(row)">打开</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-if="!loading && items.length === 0" description="没有符合条件的 Run" :image-size="72" />
    </div>
  </div>
</template>

<style scoped>
.filters {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.task-title {
  font-weight: 500;
}
</style>