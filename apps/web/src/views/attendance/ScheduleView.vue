<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import { useEmploymentDirectory } from '@/composables/useEmploymentDirectory'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, localDateString } from '@/utils/format'
import { attendanceRequestStatusMeta, ATTENDANCE_STATUS_META } from '@/utils/status'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const {
  canReadDirectory: canReadEmployeeDirectory,
  employments,
  loading: employeeLoading,
  unavailable: employeeLookupUnavailable,
  load: loadEmployments,
} = useEmploymentDirectory(tenantId)
const activeTab = ref('shifts')

const shifts = ref<attendanceApi.Shift[]>([])
const schedules = ref<attendanceApi.ShiftSchedule[]>([])
const shiftNames = computed(() => Object.fromEntries(shifts.value.map((shift) => [shift.shiftId, shift.name])))
const loading = ref(false)
const localError = ref<ApiError | null>(null)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await attendanceApi.listShifts(tenantId.value)
    shifts.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 新建班次 */
const creating = ref(false)
const saving = ref(false)
const form = ref({ code: '', name: '', startLocalTime: '09:00', endLocalTime: '18:00', breakMinutes: 60, timezone: 'Asia/Shanghai' })

function startCreate(): void {
  form.value = { code: 'SH' + String(Date.now()).slice(-6), name: '', startLocalTime: '09:00', endLocalTime: '18:00', breakMinutes: 60, timezone: 'Asia/Shanghai' }
  creating.value = true
}

async function saveShift(): Promise<void> {
  if (saving.value) return
  if (!form.value.name.trim()) {
    localError.value = toApiError(new Error('班次名称必填'))
    return
  }
  saving.value = true
  try {
    await attendanceApi.createShift(tenantId.value, {
      code: form.value.code,
      name: form.value.name.trim(),
      startLocalTime: form.value.startLocalTime,
      endLocalTime: form.value.endLocalTime,
      breakMinutes: Number(form.value.breakMinutes),
      timezone: form.value.timezone,
    })
    ElMessage.success('班次已创建')
    creating.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

/** 排班查询 */
const scheduleQuery = ref({ from: '', to: '' })
const assigning = ref(false)
const assignForm = ref({ shiftId: '', employmentIds: [] as string[], fromDate: '', toDate: '' })
const employmentIdsText = ref('')

function startAssign(shift: attendanceApi.Shift): void {
  const today = new Date()
  const nextWeek = new Date()
  nextWeek.setDate(nextWeek.getDate() + 6)
  assignForm.value = {
    shiftId: shift.shiftId,
    employmentIds: [],
    fromDate: localDateString(today),
    toDate: localDateString(nextWeek),
  }
  employmentIdsText.value = ''
  assigning.value = true
  if (canReadEmployeeDirectory.value) void loadEmployments()
}

async function saveAssign(): Promise<void> {
  const employmentIds = canReadEmployeeDirectory.value && !employeeLookupUnavailable.value
    ? assignForm.value.employmentIds
    : employmentIdsText.value.split(/[,\s]+/).map((item) => item.trim()).filter(Boolean)
  if (!employmentIds.length) {
    localError.value = toApiError(new Error('请选择至少一名员工'))
    return
  }
  if (!assignForm.value.fromDate || !assignForm.value.toDate) {
    localError.value = toApiError(new Error('请选择排班生效的起止日期'))
    return
  }
  if (assignForm.value.toDate < assignForm.value.fromDate) {
    localError.value = toApiError(new Error('结束日期不能早于开始日期'))
    return
  }
  saving.value = true
  try {
    await attendanceApi.assignSchedules(tenantId.value, {
      shiftId: assignForm.value.shiftId,
      employmentIds,
      fromDate: assignForm.value.fromDate,
      toDate: assignForm.value.toDate,
    })
    ElMessage.success('排班已提交')
    assigning.value = false
    scheduleQuery.value = {
      from: assignForm.value.fromDate,
      to: assignForm.value.toDate,
    }
    await loadSchedules()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

async function loadSchedules(): Promise<void> {
  if (!scheduleQuery.value.from || !scheduleQuery.value.to) {
    localError.value = toApiError(new Error('请先选择排班查询的起止日期'))
    return
  }
  loading.value = true
  localError.value = null
  try {
    const result = await attendanceApi.listSchedules(tenantId.value, {
      from: scheduleQuery.value.from,
      to: scheduleQuery.value.to,
    })
    schedules.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="schedule-view">
    <PageHeader title="排班管理" description="维护班次并按日期为员工排班；排班结果决定考勤的应出勤时间。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="3" animated />

    <el-tabs v-else v-model="activeTab">
      <el-tab-pane label="班次" name="shifts">
        <el-card shadow="never">
          <template #header>
            <div class="schedule-view__header">
              <span>班次</span>
              <el-button size="small" type="primary" @click="startCreate">新建班次</el-button>
            </div>
          </template>

          <el-form v-if="creating" label-width="110px" class="schedule-view__form">
            <el-form-item label="班次名称">
              <el-input v-model="form.name" placeholder="如：标准班" />
            </el-form-item>
            <el-form-item label="上下班时间">
              <div class="schedule-view__time-range">
                <el-time-picker
                  v-model="form.startLocalTime"
                  format="HH:mm"
                  value-format="HH:mm"
                  placeholder="上班时间"
                />
                <span class="schedule-view__sep">至</span>
                <el-time-picker
                  v-model="form.endLocalTime"
                  format="HH:mm"
                  value-format="HH:mm"
                  placeholder="下班时间"
                />
              </div>
            </el-form-item>
            <el-form-item label="休息分钟">
              <el-input-number
                v-model="form.breakMinutes"
                :min="0"
                :max="1439"
                :step="5"
                controls-position="right"
              />
              <span class="schedule-view__unit">分钟</span>
            </el-form-item>
            <el-form-item label="时区">
              <el-input v-model="form.timezone" />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="saving" @click="saveShift">保存</el-button>
              <el-button @click="creating = false">取消</el-button>
            </el-form-item>
          </el-form>

          <EmptyState v-if="shifts.length === 0" title="暂无班次" description="先创建班次，才能为员工排班。" />
          <el-table v-else :data="shifts" size="small">
            <el-table-column prop="code" label="编码" width="140" />
            <el-table-column prop="name" label="名称" />
            <el-table-column label="时间" width="180">
              <template #default="{ row }">
                {{ row.startLocalTime }} – {{ row.endLocalTime }}
                <el-tag v-if="row.crossesMidnight" size="small" type="warning">跨天</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="breakMinutes" label="休息(分)" width="100" />
            <el-table-column prop="workMinutes" label="工时(分)" width="110" />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <StatusTag :meta="ATTENDANCE_STATUS_META[row.status] ?? attendanceRequestStatusMeta(row.status)" size="small" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="110">
              <template #default="{ row }">
                <el-button text type="primary" size="small" @click="startAssign(row)">排班</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="排班记录" name="schedules">
        <el-card shadow="never">
          <template #header><span>排班记录</span></template>

          <el-form v-if="assigning" label-width="110px" class="schedule-view__form">
            <el-form-item label="班次">
              <el-select v-model="assignForm.shiftId" style="width: 100%">
                <el-option v-for="item in shifts" :key="item.shiftId" :label="item.name" :value="item.shiftId" />
              </el-select>
            </el-form-item>
            <el-form-item label="生效区间">
              <div class="schedule-view__date-range">
                <el-date-picker
                  v-model="assignForm.fromDate"
                  type="date"
                  format="YYYY-MM-DD"
                  value-format="YYYY-MM-DD"
                  placeholder="开始日期"
                />
                <span class="schedule-view__sep">至</span>
                <el-date-picker
                  v-model="assignForm.toDate"
                  type="date"
                  format="YYYY-MM-DD"
                  value-format="YYYY-MM-DD"
                  placeholder="结束日期"
                />
              </div>
            </el-form-item>
            <el-form-item label="排班对象">
              <el-select
                v-if="canReadEmployeeDirectory && !employeeLookupUnavailable"
                v-model="assignForm.employmentIds"
                multiple
                filterable
                collapse-tags
                collapse-tags-tooltip
                :loading="employeeLoading"
                :disabled="employeeLoading"
                placeholder="搜索姓名、工号或部门后选择"
                style="width: 100%"
              >
                <el-option v-for="item in employments" :key="item.employmentId" :label="item.label" :value="item.employmentId" />
              </el-select>
              <template v-else>
                <el-input v-model="employmentIdsText" placeholder="输入用工关系编号，多个用逗号或空格分隔" />
                <p v-if="employeeLookupUnavailable && canReadEmployeeDirectory" class="schedule-view__hint">
                  员工列表暂不可用，可手动输入用工关系编号。
                </p>
              </template>
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="saving" @click="saveAssign">提交排班</el-button>
              <el-button @click="assigning = false">取消</el-button>
            </el-form-item>
          </el-form>

          <div class="schedule-view__query">
            <el-date-picker
              v-model="scheduleQuery.from"
              type="date"
              format="YYYY-MM-DD"
              value-format="YYYY-MM-DD"
              placeholder="开始日期"
            />
            <el-date-picker
              v-model="scheduleQuery.to"
              type="date"
              format="YYYY-MM-DD"
              value-format="YYYY-MM-DD"
              placeholder="结束日期"
            />
            <el-button type="primary" @click="loadSchedules">查询</el-button>
          </div>

          <EmptyState v-if="schedules.length === 0" title="暂无排班记录" description="选择日期范围查询，或从班次页发起排班。" />
          <el-table v-else :data="schedules" size="small">
            <el-table-column label="工作日期" width="140">
              <template #default="{ row }">{{ formatDate(row.workDate) }}</template>
            </el-table-column>
            <el-table-column label="员工" min-width="220">
              <template #default="{ row }">{{ employments.find((item) => item.employmentId === row.employmentId)?.label ?? row.employmentId }}</template>
            </el-table-column>
            <el-table-column label="班次" min-width="120">
              <template #default="{ row }">{{ shiftNames[row.shiftId] ?? row.shiftId }}</template>
            </el-table-column>
            <el-table-column prop="slot" label="班序" width="100" />
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <StatusTag :meta="ATTENDANCE_STATUS_META[row.status] ?? attendanceRequestStatusMeta(row.status)" size="small" />
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.schedule-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.schedule-view__form {
  margin-bottom: 16px;
}

.schedule-view__sep {
  flex: 0 0 auto;
  margin: 0 4px;
  color: var(--el-text-color-secondary);
}

.schedule-view__date-range {
  display: flex;
  align-items: center;
  width: 100%;
  max-width: 380px;
}

.schedule-view__date-range :deep(.el-date-editor) {
  min-width: 0;
  flex: 1 1 0;
}

.schedule-view__time-range {
  display: flex;
  align-items: center;
  width: 100%;
  max-width: 380px;
}

.schedule-view__time-range :deep(.el-date-editor) {
  min-width: 0;
  flex: 1 1 0;
}

.schedule-view__unit {
  margin-left: 8px;
  color: var(--ui-ink-soft);
  font-size: 13px;
}

.schedule-view__hint {
  margin: 6px 0 0;
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.schedule-view__query {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.schedule-view__query :deep(.el-date-editor) {
  width: 180px;
  max-width: 100%;
}

@media (max-width: 600px) {
  .schedule-view__form :deep(.el-form-item) {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    margin-bottom: 16px;
  }

  .schedule-view__form :deep(.el-form-item__label) {
    width: auto !important;
    height: auto;
    margin: 0 0 5px;
    padding: 0;
    line-height: 1.5;
    text-align: left;
  }

  .schedule-view__form :deep(.el-form-item__content) {
    min-width: 0;
    margin-left: 0 !important;
  }

  .schedule-view__form :deep(.form-actions .el-form-item__content),
  .schedule-view__form :deep(.form-actions .el-button) {
    width: 100%;
    min-height: 44px;
  }

  .schedule-view__time-range,
  .schedule-view__date-range {
    max-width: none;
  }

  .schedule-view__query {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }

  .schedule-view__query :deep(.el-date-editor) {
    width: 100%;
  }

  .schedule-view__query :deep(.el-button) {
    grid-column: 1 / -1;
  }
}
</style>
