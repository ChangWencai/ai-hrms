<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))

const activeTab = ref<'results' | 'requests' | 'adjustments' | 'schedules'>('results')
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)

const month = ref(new Date().toISOString().slice(0, 7))
const dailyResults = ref<attendanceApi.AttendanceDailyResult[]>([])
const monthlySummaries = ref<attendanceApi.AttendanceMonthlySummary[]>([])
const overtime = ref<attendanceApi.OvertimeApplication[]>([])
const trips = ref<attendanceApi.BusinessTripApplication[]>([])
const adjustments = ref<attendanceApi.AttendanceAdjustment[]>([])
const shifts = ref<attendanceApi.Shift[]>([])
const schedules = ref<attendanceApi.ShiftSchedule[]>([])

const shiftDialog = ref(false)
const shiftForm = ref({ code: '', name: '', startLocalTime: '09:00', endLocalTime: '18:00', breakMinutes: 60 })
const scheduleDialog = ref(false)
const scheduleForm = ref({ shiftId: '', employmentIds: '', fromDate: '', toDate: '' })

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

async function loadSchedules(): Promise<void> {
  const range = monthRange.value
  const [shiftResult, scheduleResult] = await Promise.all([
    attendanceApi.listShifts(tenantId.value),
    attendanceApi.listSchedules(tenantId.value, { from: range.from, to: range.to }),
  ])
  shifts.value = shiftResult.items
  schedules.value = scheduleResult.items
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    if (activeTab.value === 'results') await loadResults()
    else if (activeTab.value === 'requests') await loadRequests()
    else if (activeTab.value === 'adjustments') await loadAdjustments()
    else await loadSchedules()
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

async function createShift(): Promise<void> {
  saving.value = true
  try {
    await attendanceApi.createShift(tenantId.value, {
      code: shiftForm.value.code,
      name: shiftForm.value.name,
      startLocalTime: shiftForm.value.startLocalTime,
      endLocalTime: shiftForm.value.endLocalTime,
      breakMinutes: Number(shiftForm.value.breakMinutes) || 0,
    })
    shiftDialog.value = false
    ElMessage.success('班次已创建')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function assignSchedules(): Promise<void> {
  saving.value = true
  try {
    const employmentIds = scheduleForm.value.employmentIds
      .split(/[\s,]+/)
      .map((item) => item.trim())
      .filter(Boolean)
    await attendanceApi.assignSchedules(tenantId.value, {
      shiftId: scheduleForm.value.shiftId,
      employmentIds,
      fromDate: scheduleForm.value.fromDate,
      toDate: scheduleForm.value.toDate,
    })
    scheduleDialog.value = false
    ElMessage.success('排班已保存')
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

function statusTagType(status: string): 'success' | 'warning' | 'danger' | 'info' {
  if (status === 'normal' || status === 'approved' || status === 'scheduled') return 'success'
  if (status === 'late' || status === 'early_leave' || status === 'pending' || status === 'submitted') return 'warning'
  if (status === 'absent' || status === 'rejected') return 'danger'
  return 'info'
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="考勤管理" subtitle="排班、打卡修正、加班出差与日/月考勤结果" />

    <el-tabs v-model="activeTab" @tab-change="load">
      <el-tab-pane label="考勤结果" name="results">
        <el-card shadow="never">
          <div class="toolbar">
            <el-date-picker v-model="month" type="month" value-format="YYYY-MM" placeholder="选择月份" />
            <el-button :loading="loading" @click="load">查询</el-button>
            <el-button type="primary" :loading="saving" @click="recalculateMonthly">重算月度汇总</el-button>
          </div>

          <ErrorNotice v-if="localError" :error="localError" @retry="load" />

          <el-table v-loading="loading" :data="monthlySummaries" empty-text="本月暂无汇总">
            <el-table-column prop="employmentId" label="员工" min-width="160" />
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
                <el-tag :type="statusTagType(row.status)">{{ row.status }}</el-tag>
              </template>
            </el-table-column>
          </el-table>

          <el-divider content-position="left">日结果</el-divider>
          <el-table v-loading="loading" :data="dailyResults" empty-text="本月暂无日结果">
            <el-table-column prop="employmentId" label="员工" min-width="160" />
            <el-table-column prop="workDate" label="日期" width="120" />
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
                <el-tag :type="statusTagType(row.status)">{{ row.status }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="correctionNo" label="修正版本" width="100" />
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="加班与出差" name="requests">
        <el-card shadow="never">
          <ErrorNotice v-if="localError" :error="localError" @retry="load" />
          <el-divider content-position="left">加班申请</el-divider>
          <el-table v-loading="loading" :data="overtime" empty-text="暂无加班申请">
            <el-table-column prop="applicationNo" label="单号" width="160" />
            <el-table-column prop="employmentId" label="员工" min-width="150" />
            <el-table-column prop="startsAt" label="开始" min-width="170" />
            <el-table-column prop="endsAt" label="结束" min-width="170" />
            <el-table-column label="申请时长" width="110">
              <template #default="{ row }">{{ minutesToHours(row.requestedMinutes) }}h</template>
            </el-table-column>
            <el-table-column prop="compensationType" label="补偿" width="100" />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <el-tag :type="statusTagType(row.status)">{{ row.status }}</el-tag>
              </template>
            </el-table-column>
          </el-table>

          <el-divider content-position="left">出差申请</el-divider>
          <el-table v-loading="loading" :data="trips" empty-text="暂无出差申请">
            <el-table-column prop="applicationNo" label="单号" width="160" />
            <el-table-column prop="employmentId" label="员工" min-width="150" />
            <el-table-column prop="destination" label="目的地" min-width="130" />
            <el-table-column prop="startsAt" label="开始" min-width="170" />
            <el-table-column prop="endsAt" label="结束" min-width="170" />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <el-tag :type="statusTagType(row.status)">{{ row.status }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="补卡申请" name="adjustments">
        <el-card shadow="never">
          <ErrorNotice v-if="localError" :error="localError" @retry="load" />
          <el-table v-loading="loading" :data="adjustments" empty-text="暂无补卡申请">
            <el-table-column prop="employmentId" label="员工" min-width="160" />
            <el-table-column prop="requestedPunchType" label="类型" width="90" />
            <el-table-column prop="requestedPunchAt" label="补卡时间" min-width="180" />
            <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <el-tag :type="statusTagType(row.status)">{{ row.status }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="排班" name="schedules">
        <el-card shadow="never">
          <div class="toolbar">
            <el-date-picker v-model="month" type="month" value-format="YYYY-MM" placeholder="选择月份" />
            <el-button :loading="loading" @click="load">查询</el-button>
            <el-button @click="shiftDialog = true">新建班次</el-button>
            <el-button type="primary" @click="scheduleDialog = true">批量排班</el-button>
          </div>

          <ErrorNotice v-if="localError" :error="localError" @retry="load" />

          <el-divider content-position="left">班次</el-divider>
          <el-table :data="shifts" empty-text="暂无班次">
            <el-table-column prop="code" label="代码" width="120" />
            <el-table-column prop="name" label="名称" min-width="140" />
            <el-table-column label="时间" min-width="150">
              <template #default="{ row }">
                {{ row.startLocalTime }} - {{ row.endLocalTime }}
                <el-tag v-if="row.crossesMidnight" size="small" type="info">跨天</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="工作时长" width="110">
              <template #default="{ row }">{{ minutesToHours(row.workMinutes) }}h</template>
            </el-table-column>
            <el-table-column prop="status" label="状态" width="100" />
          </el-table>

          <el-divider content-position="left">排班明细</el-divider>
          <el-table v-loading="loading" :data="schedules" empty-text="本月暂无排班">
            <el-table-column prop="workDate" label="日期" width="130" />
            <el-table-column prop="employmentId" label="员工" min-width="160" />
            <el-table-column prop="shiftId" label="班次" min-width="140" />
            <el-table-column prop="slot" label="时段" width="100" />
            <el-table-column prop="status" label="状态" width="110" />
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="shiftDialog" title="新建班次" width="460px">
      <el-form label-width="100px">
        <el-form-item label="代码"><el-input v-model="shiftForm.code" /></el-form-item>
        <el-form-item label="名称"><el-input v-model="shiftForm.name" /></el-form-item>
        <el-form-item label="上班时间"><el-input v-model="shiftForm.startLocalTime" placeholder="09:00" /></el-form-item>
        <el-form-item label="下班时间"><el-input v-model="shiftForm.endLocalTime" placeholder="18:00" /></el-form-item>
        <el-form-item label="休息(分钟)">
          <el-input-number v-model="shiftForm.breakMinutes" :min="0" :max="480" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="shiftDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="createShift">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="scheduleDialog" title="批量排班" width="520px">
      <el-form label-width="110px">
        <el-form-item label="班次">
          <el-select v-model="scheduleForm.shiftId" placeholder="选择班次">
            <el-option v-for="shift in shifts" :key="shift.shiftId" :label="shift.name" :value="shift.shiftId" />
          </el-select>
        </el-form-item>
        <el-form-item label="员工">
          <el-input
            v-model="scheduleForm.employmentIds"
            type="textarea"
            :rows="3"
            placeholder="用工关系标识，多个用逗号或换行分隔"
          />
        </el-form-item>
        <el-form-item label="开始日期">
          <el-input v-model="scheduleForm.fromDate" placeholder="2026-01-01" />
        </el-form-item>
        <el-form-item label="结束日期">
          <el-input v-model="scheduleForm.toDate" placeholder="2026-01-31" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="scheduleDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="assignSchedules">保存</el-button>
      </template>
    </el-dialog>

    <EmptyState
      v-if="!loading && !localError && dailyResults.length === 0 && monthlySummaries.length === 0 && activeTab === 'results'"
      description="本月暂无考勤数据，可先完成排班与打卡，再执行日结果计算"
    />
  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.toolbar {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
</style>
