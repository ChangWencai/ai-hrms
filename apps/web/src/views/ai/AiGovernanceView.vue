<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as aiApi from '@/api/ai'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { GuardrailEvent } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const events = ref<GuardrailEvent[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await aiApi.listGuardrails(tenantId.value, 50)
    events.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="ai-governance-view">
    <PageHeader title="AI 治理" description="工具越权拦截、回答反馈与调用用量的治理视图">
      <template #actions>
        <el-button size="small" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-card v-else shadow="never">
      <template #header><span class="ai-governance-view__title">护栏事件</span></template>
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
  </div>
</template>

<style scoped>
.ai-governance-view__title {
  font-weight: 600;
}
</style>
