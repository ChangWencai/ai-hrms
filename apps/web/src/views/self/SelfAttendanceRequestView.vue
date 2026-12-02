<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import { useSessionStore } from '@/stores/session'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { attendanceRequestStatusMeta } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'

const session = useSessionStore()
const tenantId = computed(() => session.tenantId ?? '')

type RequestKind = 'overtime' | 'trip' | 'adjustment'
const kind = ref<RequestKind>('overtime')
const submitting = ref(false)
const loading = ref(false)
const localError = ref<ApiError | null>(null)

const overtimeItems = ref<attendanceApi.OvertimeApplication[]>([])
const tripItems = ref<attendanceApi.BusinessTripApplication[]>([])
const adjustmentItems = ref<attendanceApi.AttendanceAdjustment[]>([])

const overtimeForm = ref({ startsAt: '', endsAt: '', compensationType: 'pay', reason: '' })
const tripForm = ref({ destination: '', startsAt: '', endsAt: '', purpose: '' })
const adjustmentForm = ref({ punchType: 'in', punchAt: '', reason: '' })

function toIso(value: string): string {
  if (!value) return ''
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? '' : parsed.toISOString()
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [overtime, trips, adjustments] = await Promise.all([
      attendanceApi.listOvertime(tenantId.value),
      attendanceApi.listBusinessTrips(tenantId.value),
      attendanceApi.listAdjustments(tenantId.value),
    ])
    overtimeItems.value = overtime.items
    tripItems.value = trips.items
    adjustmentItems.value = adjustments.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function submitOvertime(): Promise<void> {
  submitting.value = true
  try {
    await attendanceApi.submitOvertime(
      tenantId.value,
      {
        startsAt: toIso(overtimeForm.value.startsAt),
        endsAt: toIso(overtimeForm.value.endsAt),
        compensationType: overtimeForm.value.compensationType,
        reason: overtimeForm.value.reason || undefined,
      },
      attendanceApi.createIdempotencyKey(),
    )
    ElMessage.success('加班申请已提交')
    overtimeForm.value = { startsAt: '', endsAt: '', compensationType: 'pay', reason: '' }
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    submitting.value = false
  }
}

async function submitTrip(): Promise<void> {
  submitting.value = true
  try {
    await attendanceApi.submitBusinessTrip(
      tenantId.value,
      {
        destination: tripForm.value.destination,
        startsAt: toIso(tripForm.value.startsAt),
        endsAt: toIso(tripForm.value.endsAt),
        purpose: tripForm.value.purpose || undefined,
      },
      attendanceApi.createIdempotencyKey(),
    )
    ElMessage.success('出差申请已提交')
    tripForm.value = { destination: '', startsAt: '', endsAt: '', purpose: '' }
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    submitting.value = false
  }
}

async function submitAdjustment(): Promise<void> {
  submitting.value = true
  try {
    await attendanceApi.submitAdjustment(
      tenantId.value,
      {
        punchType: adjustmentForm.value.punchType,
        punchAt: toIso(adjustmentForm.value.punchAt),
        reason: adjustmentForm.value.reason || undefined,
      },
      attendanceApi.createIdempotencyKey(),
    )
    ElMessage.success('补卡申请已提交')
    adjustmentForm.value = { punchType: 'in', punchAt: '', reason: '' }
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    submitting.value = false
  }
}

watch(kind, () => {
  localError.value = null
})

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="假勤申请" subtitle="提交本人加班、出差与补卡申请，并跟踪审批状态" />

    <el-tabs v-model="kind">
      <el-tab-pane label="加班" name="overtime">
        <el-card class="request-form-card" shadow="never">
          <el-form label-width="96px" class="form">
            <el-form-item label="开始时间">
              <el-date-picker v-model="overtimeForm.startsAt" class="form-date" type="datetime" placeholder="选择开始时间" />
            </el-form-item>
            <el-form-item label="结束时间">
              <el-date-picker v-model="overtimeForm.endsAt" class="form-date" type="datetime" placeholder="选择结束时间" />
            </el-form-item>
            <el-form-item label="补偿方式">
              <el-radio-group v-model="overtimeForm.compensationType">
                <el-radio value="pay">加班费</el-radio>
                <el-radio value="time_off">调休</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item label="加班原因">
              <el-input v-model="overtimeForm.reason" type="textarea" :rows="2" maxlength="500" />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="submitting" @click="submitOvertime">提交申请</el-button>
            </el-form-item>
          </el-form>
        </el-card>

        <ErrorNotice v-if="localError" :error="localError" @retry="load" />
        <el-table v-loading="loading" :data="overtimeItems" empty-text="暂无加班申请">
          <el-table-column prop="applicationNo" label="单号" width="170" />
          <el-table-column label="开始" min-width="150">
            <template #default="{ row }">{{ formatDateTime(row.startsAt) }}</template>
          </el-table-column>
          <el-table-column label="结束" min-width="150">
            <template #default="{ row }">{{ formatDateTime(row.endsAt) }}</template>
          </el-table-column>
          <el-table-column label="申请时长" width="110">
            <template #default="{ row }">{{ (row.requestedMinutes / 60).toFixed(1) }}h</template>
          </el-table-column>
          <el-table-column label="状态" width="130">
            <template #default="{ row }">
              <StatusTag :meta="attendanceRequestStatusMeta(row.status)" size="small" />
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="出差" name="trip">
        <el-card class="request-form-card" shadow="never">
          <el-form label-width="96px" class="form">
            <el-form-item label="目的地">
              <el-input v-model="tripForm.destination" maxlength="200" />
            </el-form-item>
            <el-form-item label="开始时间">
              <el-date-picker v-model="tripForm.startsAt" class="form-date" type="datetime" placeholder="选择开始时间" />
            </el-form-item>
            <el-form-item label="结束时间">
              <el-date-picker v-model="tripForm.endsAt" class="form-date" type="datetime" placeholder="选择结束时间" />
            </el-form-item>
            <el-form-item label="出差事由">
              <el-input v-model="tripForm.purpose" type="textarea" :rows="2" maxlength="500" />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="submitting" @click="submitTrip">提交申请</el-button>
            </el-form-item>
          </el-form>
        </el-card>

        <ErrorNotice v-if="localError" :error="localError" @retry="load" />
        <el-table v-loading="loading" :data="tripItems" empty-text="暂无出差申请">
          <el-table-column prop="applicationNo" label="单号" width="170" />
          <el-table-column prop="destination" label="目的地" min-width="130" />
          <el-table-column label="开始" min-width="150">
            <template #default="{ row }">{{ formatDateTime(row.startsAt) }}</template>
          </el-table-column>
          <el-table-column label="结束" min-width="150">
            <template #default="{ row }">{{ formatDateTime(row.endsAt) }}</template>
          </el-table-column>
          <el-table-column label="状态" width="130">
            <template #default="{ row }">
              <StatusTag :meta="attendanceRequestStatusMeta(row.status)" size="small" />
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="补卡" name="adjustment">
        <el-card class="request-form-card" shadow="never">
          <el-form label-width="96px" class="form">
            <el-form-item label="补卡类型">
              <el-radio-group v-model="adjustmentForm.punchType">
                <el-radio value="in">上班打卡</el-radio>
                <el-radio value="out">下班打卡</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item label="补卡时间">
              <el-date-picker v-model="adjustmentForm.punchAt" class="form-date" type="datetime" placeholder="选择补卡时间" />
            </el-form-item>
            <el-form-item label="补卡原因">
              <el-input v-model="adjustmentForm.reason" type="textarea" :rows="2" maxlength="500" />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="submitting" @click="submitAdjustment">提交申请</el-button>
            </el-form-item>
          </el-form>
        </el-card>

        <ErrorNotice v-if="localError" :error="localError" @retry="load" />
        <el-table v-loading="loading" :data="adjustmentItems" empty-text="暂无补卡申请">
          <el-table-column label="类型" width="100">
            <template #default="{ row }">{{ row.requestedPunchType === 'in' ? '上班打卡' : '下班打卡' }}</template>
          </el-table-column>
          <el-table-column label="补卡时间" min-width="150">
            <template #default="{ row }">{{ formatDateTime(row.requestedPunchAt) }}</template>
          </el-table-column>
          <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip />
          <el-table-column label="状态" width="130">
            <template #default="{ row }">
              <StatusTag :meta="attendanceRequestStatusMeta(row.status)" size="small" />
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>
    </el-tabs>

    <EmptyState
      v-if="!loading && !localError && kind === 'overtime' && overtimeItems.length === 0"
      description="暂无加班申请，可在上方表单提交"
    />
  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.form {
  max-width: 600px;
}

.request-form-card {
  max-width: 680px;
}

.form-date {
  width: 100%;
}

.form :deep(.el-date-editor) {
  width: 100%;
}

.form :deep(.form-actions .el-form-item__content) {
  justify-content: flex-end;
}

.form :deep(.form-actions .el-button) {
  min-height: 40px;
}

@media (max-width: 640px) {
  .request-form-card {
    width: 100%;
  }

  .request-form-card :deep(.el-card__body) {
    padding: 16px;
  }

  .form :deep(.el-form-item) {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    margin-bottom: 16px;
  }

  .form :deep(.el-form-item__label) {
    width: auto !important;
    height: auto;
    margin: 0 0 5px;
    padding: 0;
    line-height: 1.5;
    text-align: left;
  }

  .form :deep(.el-form-item__content) {
    margin-left: 0 !important;
  }

  .form :deep(.form-actions .el-form-item__content),
  .form :deep(.form-actions .el-button) {
    width: 100%;
    min-height: 44px;
  }
}
</style>
