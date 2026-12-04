<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import { useEmploymentDirectory } from '@/composables/useEmploymentDirectory'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDateTime } from '@/utils/format'
import { attendanceRequestStatusMeta, ATTENDANCE_STATUS_META, metaOf } from '@/utils/status'

const route = useRoute()
const router = useRouter()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const {
  canReadDirectory,
  employments,
  load: loadEmployments,
} = useEmploymentDirectory(tenantId)
const employmentLabels = computed(() => Object.fromEntries(
  employments.value.map((item) => [item.employmentId, item.label]),
))

const activeTab = ref<'results' | 'requests' | 'adjustments'>('results')
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)

const currentMonth = new Date()
const month = ref(
  `${currentMonth.getFullYear()}-${String(currentMonth.getMonth() + 1).padStart(2, '0')}`,
)
const dailyResults = ref<attendanceApi.AttendanceDailyResult[]>([])
const monthlySummaries = ref<attendanceApi.AttendanceMonthlySummary[]>([])
const overtime = ref<attendanceApi.OvertimeApplication[]>([])
const trips = ref<attendanceApi.BusinessTripApplication[]>([])
const adjustments = ref<attendanceApi.AttendanceAdjustment[]>([])

const monthRange = computed(() => {
  const [year, monthNumber] = month.value.split('-').map(Number)
  const from = new Date(Date.UTC(year, monthNumber - 1, 1)).toISOString().slice(0, 10)
  const to = new Date(Date.UTC(year, monthNumber, 0)).toISOString().slice(0, 10)
  return { from, to, year, month: monthNumber }
})

async function loadResults(): Promise<void> {
  const range = monthRange.value
  const [daily, summaries] = await Promise.all([
    attendanceApi.listDailyResults(tenantId.value, { from: range.from, to: range.to }),
    attendanceApi.listMonthlySummaries(tenantId.value, { year: range.year, month: range.month }),
  ])
  dailyResults.value = daily.items
  monthlySummaries.value = summaries.items
}

async function loadRequests(): Promise<void> {
  const [overtimeResult, tripResult] = await Promise.all([
    attendanceApi.listOvertime(tenantId.value),
    attendanceApi.listBusinessTrips(tenantId.value),
  ])
  overtime.value = overtimeResult.items
  trips.value = tripResult.items
}

async function loadAdjustments(): Promise<void> {
  const result = await attendanceApi.listAdjustments(tenantId.value)
  adjustments.value = result.items
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    if (activeTab.value === 'results') await loadResults()
    else if (activeTab.value === 'requests') await loadRequests()
    else await loadAdjustments()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function recalculateMonthly(): Promise<void> {
  saving.value = true
  try {
    const range = monthRange.value
    await attendanceApi.calculateMonthly(tenantId.value, { year: range.year, month: range.month })
    ElMessage.success('月度汇总已重算')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

function minutesToHours(minutes: number): string {
  if (!minutes) return '0'
  return (minutes / 60).toFixed(1)
}

function viewSchedules(): void {
  void router.push('/t/' + tenantId.value + '/attendance/schedules')
}

onMounted(() => {
  void load()
  if (canReadDirectory.value) void loadEmployments()
})
</script>

<template>
  <div class="page">
    <PageHeader title="考勤管理" subtitle="排班、打卡修正、加班出差与日/月考勤结果" />

    <el-tabs v-model="activeTab" @tab-change="load">
      <el-tab-pane label="月度汇总" name="results">
        <el-card shadow="never">
          <div class="toolbar">
            <el-date-picker v-model="month" type="month" value-format="YYYY-MM" placeholder="选择月份" />
            <el-button :loading="loading" @click="load">查询</el-button>
            <el-button type="primary" :loading="saving" @click="recalculateMonthly">重算月度汇总</el-button>
          </div>

          <ErrorNotice v-if="localError" :error="localError" @retry="load" />

          <template v-if="loading || monthlySummaries.length > 0 || dailyResults.length > 0">
            <el-table v-loading="loading" :data="monthlySummaries" empty-text="本月暂无汇总">
              <el-table-column label="员工" min-width="180">
                <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
              </el-table-column>
              <el-table-column label="出勤(小时)" width="120">
                <template #default="{ row }">{{ minutesToHours(row.workedMinutes) }}</template>
              </el-table-column>
              <el-table-column label="加班(小时)" width="120">
                <template #default="{ row }">{{ minutesToHours(row.overtimeMinutes) }}</template>
              </el-table-column>
              <el-table-column label="请假(小时)" width="120">
                <template #default="{ row }">{{ minutesToHours(row.leaveMinutes) }}</template>
              </el-table-column>
              <el-table-column prop="exceptionDays" label="异常天数" width="110" />
              <el-table-column label="状态" width="100">
                <template #default="{ row }">
                  <StatusTag :meta="metaOf(ATTENDANCE_STATUS_META, row.status)" size="small" />
                </template>
              </el-table-column>
            </el-table>

            <el-divider content-position="left">日结果</el-divider>
            <el-table v-loading="loading" :data="dailyResults" empty-text="本月暂无日结果">
              <el-table-column label="员工" min-width="180">
                <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
              </el-table-column>
              <el-table-column label="日期" width="130">
                <template #default="{ row }">{{ formatDate(row.workDate) }}</template>
              </el-table-column>
              <el-table-column label="应出勤" width="100">
                <template #default="{ row }">{{ minutesToHours(row.scheduledMinutes) }}h</template>
              </el-table-column>
              <el-table-column label="实际" width="100">
                <template #default="{ row }">{{ minutesToHours(row.workedMinutes) }}h</template>
              </el-table-column>
              <el-table-column prop="lateMinutes" label="迟到(分)" width="110" />
              <el-table-column prop="earlyLeaveMinutes" label="早退(分)" width="110" />
              <el-table-column prop="absenceMinutes" label="缺勤(分)" width="110" />
              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <StatusTag :meta="metaOf(ATTENDANCE_STATUS_META, row.status)" size="small" />
                </template>
              </el-table-column>
              <el-table-column prop="correctionNo" label="修正版本" width="100" />
            </el-table>
          </template>

          <EmptyState
            v-else-if="!localError"
            description="本月暂无考勤数据，可先完成排班与打卡，再执行日结果计算"
            action-label="查看排班"
            @action="viewSchedules"
          />
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="加班与出差" name="requests">
        <el-card shadow="never">
          <ErrorNotice v-if="localError" :error="localError" @retry="load" />
          <el-divider content-position="left">加班申请</el-divider>
          <el-table v-loading="loading" :data="overtime" empty-text="暂无加班申请">
            <el-table-column prop="applicationNo" label="单号" width="160" />
            <el-table-column label="员工" min-width="180">
              <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
            </el-table-column>
            <el-table-column label="开始" min-width="170">
              <template #default="{ row }">{{ formatDateTime(row.startsAt) }}</template>
            </el-table-column>
            <el-table-column label="结束" min-width="170">
              <template #default="{ row }">{{ formatDateTime(row.endsAt) }}</template>
            </el-table-column>
            <el-table-column label="申请时长" width="110">
              <template #default="{ row }">{{ minutesToHours(row.requestedMinutes) }}h</template>
            </el-table-column>
            <el-table-column prop="compensationType" label="补偿" width="100" />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <StatusTag :meta="attendanceRequestStatusMeta(row.status)" size="small" />
              </template>
            </el-table-column>
          </el-table>

          <el-divider content-position="left">出差申请</el-divider>
          <el-table v-loading="loading" :data="trips" empty-text="暂无出差申请">
            <el-table-column prop="applicationNo" label="单号" width="160" />
            <el-table-column label="员工" min-width="180">
              <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
            </el-table-column>
            <el-table-column prop="destination" label="目的地" min-width="130" />
            <el-table-column label="开始" min-width="170">
              <template #default="{ row }">{{ formatDateTime(row.startsAt) }}</template>
            </el-table-column>
            <el-table-column label="结束" min-width="170">
              <template #default="{ row }">{{ formatDateTime(row.endsAt) }}</template>
            </el-table-column>
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <StatusTag :meta="attendanceRequestStatusMeta(row.status)" size="small" />
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="补卡申请" name="adjustments">
        <el-card shadow="never">
          <ErrorNotice v-if="localError" :error="localError" @retry="load" />
          <el-table v-loading="loading" :data="adjustments" empty-text="暂无补卡申请">
            <el-table-column label="员工" min-width="180">
              <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
            </el-table-column>
            <el-table-column prop="requestedPunchType" label="类型" width="90" />
            <el-table-column prop="requestedPunchAt" label="补卡时间" min-width="180" />
            <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <StatusTag :meta="attendanceRequestStatusMeta(row.status)" size="small" />
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>


    </el-tabs>


  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.dialog-hint {
  margin: 6px 0 0;
  color: var(--ui-ink-soft);
  font-size: 12px;
}
</style>
