<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import * as employeeApi from '@/api/employees'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const activeTab = ref('shifts')

const shifts = ref<attendanceApi.Shift[]>([])
const schedules = ref<attendanceApi.ShiftSchedule[]>([])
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
const assignForm = ref({ shiftId: '', employmentIds: '', fromDate: '', toDate: '' })

function startAssign(shift: attendanceApi.Shift): void {
  const today = new Date()
  const nextWeek = new Date()
  nextWeek.setDate(nextWeek.getDate() + 6)
  assignForm.value = {
    shiftId: shift.shiftId,
    employmentIds: '',
    fromDate: today.toISOString().slice(0, 10),
    toDate: nextWeek.toISOString().slice(0, 10),
  }
  assigning.value = true
}

async function saveAssign(): Promise<void> {
  const ids = assignForm.value.employmentIds.split(/[,\s]+/).map((item) => item.trim()).filter(Boolean)
  if (ids.length === 0) {
    localError.value = toApiError(new Error('请填写至少一个用工关系 ID'))
    return
  }
  saving.value = true
  try {
    await attendanceApi.assignSchedules(tenantId.value, {
      shiftId: assignForm.value.shiftId,
      employmentIds: ids,
      fromDate: assignForm.value.fromDate,
      toDate: assignForm.value.toDate,
    })
    ElMessage.success('排班已提交')
    assigning.value = false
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

/** 用工关系下拉,便于选择排班对象 */
const employments = ref<{ employmentId: string; label: string }[]>([])

async function loadEmployments(): Promise<void> {
  try {
    const directory = await employeeApi.listEmployees(tenantId.value, { pageSize: 200 })
    employments.value = directory.items.map((item) => ({
      employmentId: item.employmentId,
      label: item.displayName + ' · ' + (item.departmentName ?? '未分配部门'),
    }))
  } catch {
    // 名录加载失败不影响班次维护。
    employments.value = []
  }
}

onMounted(async () => {
  await Promise.all([load(), loadEmployments()])
})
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
              <el-input v-model="form.startLocalTime" style="width: 110px" />
              <span class="schedule-view__sep">至</span>
              <el-input v-model="form.endLocalTime" style="width: 110px" />
            </el-form-item>
            <el-form-item label="休息分钟">
              <el-input v-model="form.breakMinutes" style="width: 110px" />
            </el-form-item>
            <el-form-item label="时区">
              <el-input v-model="form.timezone" />
            </el-form-item>
            <el-form-item>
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
            <el-table-column prop="status" label="状态" width="100" />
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
              <el-input v-model="assignForm.fromDate" placeholder="YYYY-MM-DD" style="width: 160px" />
              <span class="schedule-view__sep">至</span>
              <el-input v-model="assignForm.toDate" placeholder="YYYY-MM-DD" style="width: 160px" />
            </el-form-item>
            <el-form-item label="排班对象">
              <el-select
                v-model="assignForm.employmentIds"
                multiple
                filterable
                allow-create
                default-first-option
                placeholder="选择员工，或直接输入用工关系 ID"
                style="width: 100%"
              >
                <el-option v-for="item in employments" :key="item.employmentId" :label="item.label" :value="item.employmentId" />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :loading="saving" @click="saveAssign">提交排班</el-button>
              <el-button @click="assigning = false">取消</el-button>
            </el-form-item>
          </el-form>

          <div class="schedule-view__query">
            <el-input v-model="scheduleQuery.from" placeholder="开始日期 YYYY-MM-DD" style="width: 180px" />
            <el-input v-model="scheduleQuery.to" placeholder="结束日期 YYYY-MM-DD" style="width: 180px" />
            <el-button type="primary" @click="loadSchedules">查询</el-button>
          </div>

          <EmptyState v-if="schedules.length === 0" title="暂无排班记录" description="选择日期范围查询，或从班次页发起排班。" />
          <el-table v-else :data="schedules" size="small">
            <el-table-column label="工作日期" width="140">
              <template #default="{ row }">{{ formatDate(row.workDate) }}</template>
            </el-table-column>
            <el-table-column prop="employmentId" label="用工关系" width="200" />
            <el-table-column prop="slot" label="班序" width="100" />
            <el-table-column prop="status" label="状态" />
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
  margin: 0 8px;
  color: var(--el-text-color-secondary);
}

.schedule-view__query {
  display: flex;
  gap: 8px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}
</style>
