<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as attendanceApi from '@/api/attendance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { ElMessage } from 'element-plus'
import { toApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { ApiError } from '@/utils/apiError'
import type { AttendancePunch } from '@/api/types'

/**
 * 考勤记录:展示原始打卡流水。后端该接口按用工关系查询,
 * 因此必须指定用工关系后再加载。
 */
const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const employmentId = ref('')
const fromDate = ref('')
const toDate = ref('')
const records = ref<AttendancePunch[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const queried = ref(false)

const punchTypeLabels: Record<string, string> = {
  in: '上班',
  out: '下班',
}
const sourceLabels: Record<string, string> = {
  web: '网页',
  mobile: '移动端',
  device: '考勤机',
  adjustment: '补卡',
  import: '导入',
}

function labelOf(map: Record<string, string>, code: string): string {
  return map[code] ?? code
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  const employment = employmentId.value.trim()
  if (!employment) {
    ElMessage.warning('请先填写用工关系')
    return
  }
  loading.value = true
  localError.value = null
  try {
    const result = await attendanceApi.listAttendanceRecords(tenantId.value, {
      employmentId: employment,
      fromDate: fromDate.value || undefined,
      toDate: toDate.value || undefined,
      limit: 100,
    })
    records.value = result.items
    queried.value = true
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  // 只有明确带了 employmentId 查询参数时才自动加载。
  const fromQuery = route.query.employmentId
  if (typeof fromQuery === 'string' && fromQuery) {
    employmentId.value = fromQuery
    void load()
  }
})
</script>

<template>
  <div class="attendance-records-view">
    <PageHeader title="考勤记录" description="按用工关系与日期范围查询原始打卡流水（含补卡写入的记录）。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="attendance-records-view__search">
      <el-input v-model="employmentId" placeholder="用工关系 ID（必填）" style="max-width: 280px" />
      <el-input v-model="fromDate" placeholder="开始日期 YYYY-MM-DD" style="max-width: 180px" />
      <el-input v-model="toDate" placeholder="结束日期 YYYY-MM-DD" style="max-width: 180px" />
      <el-button type="primary" :loading="loading" @click="load">查询</el-button>
    </el-card>

    <el-skeleton v-if="loading" :rows="4" animated />
    <template v-else>
      <div v-if="queried" class="attendance-records-view__summary">共 {{ records.length }} 条打卡记录</div>
      <el-card shadow="never">
        <template #header><span>打卡流水</span></template>
        <EmptyState
          v-if="records.length === 0"
          title="暂无打卡记录"
          :description="queried ? '该用工关系在此区间没有打卡。' : '填写用工关系后查询。'"
        />
        <el-table v-else :data="records" size="small">
          <el-table-column label="类型" width="100">
            <template #default="{ row }">{{ labelOf(punchTypeLabels, row.punchType) }}</template>
          </el-table-column>
          <el-table-column label="打卡时间" min-width="200">
            <template #default="{ row }">{{ formatDateTime(row.punchedAt) }}</template>
          </el-table-column>
          <el-table-column prop="timezone" label="时区" width="160" />
          <el-table-column label="来源" width="120">
            <template #default="{ row }">{{ labelOf(sourceLabels, row.sourceCode) }}</template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.attendance-records-view__search {
  display: flex;
  gap: 8px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.attendance-records-view__summary {
  margin-bottom: 12px;
  font-weight: 600;
}
</style>
