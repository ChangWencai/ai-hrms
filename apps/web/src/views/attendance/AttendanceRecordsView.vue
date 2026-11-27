<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as attendanceApi from '@/api/attendance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { AttendanceDailyResult } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const employmentId = ref('')
const fromDate = ref('')
const toDate = ref('')
const records = ref<AttendanceDailyResult[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)

/** 异常条数:迟到、早退或旷工任一大于 0 */
const anomalyCount = computed(
  () => records.value.filter((item) => item.lateMinutes > 0 || item.earlyLeaveMinutes > 0 || item.absenceMinutes > 0).length,
)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await attendanceApi.listAttendanceRecords(tenantId.value, {
      employmentId: employmentId.value.trim() || undefined,
      fromDate: fromDate.value || undefined,
      toDate: toDate.value || undefined,
      limit: 100,
    })
    records.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 分钟转可读时长 */
function minutes(value: number): string {
  if (!value) return '0'
  const hours = Math.floor(value / 60)
  const rest = value % 60
  return hours > 0 ? hours + ' 小时 ' + rest + ' 分' : rest + ' 分'
}

onMounted(load)
</script>

<template>
  <div class="attendance-records-view">
    <PageHeader title="考勤记录" description="按用工关系与日期范围查询每日考勤结果，异常工时单独统计。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="attendance-records-view__search">
      <el-input v-model="employmentId" placeholder="用工关系 ID（可留空查全部）" style="max-width: 280px" />
      <el-input v-model="fromDate" placeholder="开始日期 YYYY-MM-DD" style="max-width: 180px" />
      <el-input v-model="toDate" placeholder="结束日期 YYYY-MM-DD" style="max-width: 180px" />
      <el-button type="primary" @click="load">查询</el-button>
    </el-card>

    <el-skeleton v-if="loading" :rows="4" animated />
    <template v-else>
      <div v-if="records.length > 0" class="attendance-records-view__summary">
        共 {{ records.length }} 条记录，异常 {{ anomalyCount }} 条
      </div>
      <el-card shadow="never">
        <template #header><span>每日考勤结果</span></template>
        <EmptyState v-if="records.length === 0" title="暂无考勤记录" description="员工打卡并完成日结算后，结果会出现在这里。" />
        <el-table v-else :data="records" size="small">
          <el-table-column prop="workDate" label="日期" width="130" />
          <el-table-column prop="employmentId" label="用工关系" width="180" />
          <el-table-column label="应出勤" width="130">
            <template #default="{ row }">{{ minutes(row.scheduledMinutes) }}</template>
          </el-table-column>
          <el-table-column label="实际" width="130">
            <template #default="{ row }">{{ minutes(row.workedMinutes) }}</template>
          </el-table-column>
          <el-table-column label="迟到" width="110">
            <template #default="{ row }">{{ minutes(row.lateMinutes) }}</template>
          </el-table-column>
          <el-table-column label="早退" width="110">
            <template #default="{ row }">{{ minutes(row.earlyLeaveMinutes) }}</template>
          </el-table-column>
          <el-table-column label="缺勤" width="110">
            <template #default="{ row }">{{ minutes(row.absenceMinutes) }}</template>
          </el-table-column>
          <el-table-column prop="status" label="状态" width="120" />
          <el-table-column prop="correctionNo" label="补卡次数" />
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
