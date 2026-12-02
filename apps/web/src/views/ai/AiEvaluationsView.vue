<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as aiApi from '@/api/ai'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { AI_RUN_STATUS_META, metaOf } from '@/utils/status'
import type { AiEvaluationRun } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const runs = ref<AiEvaluationRun[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const form = ref({
  suiteCode: 'hr-faq',
  datasetVersion: 'v1',
  cases: JSON.stringify(
    [
      { ref: 'policy', query: '公司年假制度是什么？', expectedTools: ['knowledge.search'] },
      { ref: 'balance', query: '我还剩几天年假？', expectedTools: ['attendance.leave_balance.get_self'] },
    ],
    null,
    2,
  ),
})

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await aiApi.listEvaluations(tenantId.value, 50)
    runs.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function runEvaluation(): Promise<void> {
  saving.value = true
  try {
    const parsed = JSON.parse(form.value.cases) as { ref: string; query: string; expectedTools: string[] }[]
    const cases: Record<string, { query: string; expectedTools: string[] }> = {}
    for (const item of parsed) {
      cases[item.ref] = { query: item.query, expectedTools: item.expectedTools }
    }
    await aiApi.runEvaluation(tenantId.value, {
      suiteCode: form.value.suiteCode,
      datasetVersion: form.value.datasetVersion,
      cases,
    })
    dialogVisible.value = false
    ElMessage.success('评测已执行')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

function passRate(run: AiEvaluationRun): string {
  const rate = run.metrics?.passRate
  return typeof rate === 'number' ? (rate * 100).toFixed(0) + '%' : '-'
}

onMounted(load)
</script>

<template>
  <div class="ai-evaluations-view">
    <PageHeader title="AI 评测" description="按期望工具命中情况评测问答质量">
      <template #actions>
        <el-button size="small" @click="load">刷新</el-button>
        <el-button size="small" type="primary" @click="dialogVisible = true">执行评测</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-card v-else shadow="never">
      <EmptyState v-if="runs.length === 0" title="暂无评测记录" description="执行一次评测后即可看到通过率与平均分。" />
      <el-table v-else :data="runs" size="small">
        <el-table-column label="时间" width="190">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column prop="suiteCode" label="套件" width="150" />
        <el-table-column prop="datasetVersion" label="数据集" width="110" />
        <el-table-column prop="modelCode" label="模型" width="170" />
        <el-table-column label="用例数" width="90">
          <template #default="{ row }">{{ row.metrics?.caseCount ?? '-' }}</template>
        </el-table-column>
        <el-table-column label="通过率" width="100">
          <template #default="{ row }">{{ passRate(row) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="130">
          <template #default="{ row }">
            <StatusTag :meta="metaOf(AI_RUN_STATUS_META, row.status)" size="small" />
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" title="执行评测" width="640px">
      <el-form label-width="96px">
        <el-form-item label="套件"><el-input v-model="form.suiteCode" /></el-form-item>
        <el-form-item label="数据集版本"><el-input v-model="form.datasetVersion" /></el-form-item>
        <el-form-item label="用例(JSON)">
          <el-input v-model="form.cases" type="textarea" :rows="10" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="runEvaluation">执行</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.ai-evaluations-view {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>
