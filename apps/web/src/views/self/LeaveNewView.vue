<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useLeaveStore } from '@/stores/leave'
import * as employeeApi from '@/api/employees'
import { useSessionStore } from '@/stores/session'
import { formatDate, formatDays } from '@/utils/format'
import { LEAVE_STATUS_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'

const route = useRoute()
const router = useRouter()
const leave = useLeaveStore()
const session = useSessionStore()

const startDate = ref('')
const endDate = ref('')
const employmentOptions = ref<{ employmentId: string; label: string }[]>([])
const previewLoading = ref(false)
const previewAnchor = ref<HTMLElement | null>(null)

const tenantId = computed(() => route.params.tenantId
  ? String(route.params.tenantId)
  : session.tenantId ?? '')

const submitted = computed(() => leave.submitted)
const warnings = computed(() => leave.preview?.warnings ?? [])

function toIso(date: string, endOfDay: boolean): string {
  return date + (endOfDay ? 'T18:00:00+08:00' : 'T09:00:00+08:00')
}

watch([startDate, endDate], () => {
  leave.updateForm({
    startAt: startDate.value ? toIso(startDate.value, false) : '',
    endAt: endDate.value ? toIso(endDate.value, true) : '',
  })
})

async function load(): Promise<void> {
  leave.resetForm()
  if (!tenantId.value) return
  await leave.loadAccounts(tenantId.value)
  try {
    const profile = await employeeApi.getSelfProfile(tenantId.value)
    if (profile.employments.length > 1) {
      employmentOptions.value = profile.employments.map((item) => ({
        employmentId: item.employmentId,
        label: item.legalEntityName + ' · ' + item.employmentNumber,
      }))
      leave.updateForm({ employmentId: profile.employments[0].employmentId })
    }
  } catch {
    employmentOptions.value = []
  }
}

function validateDates(): boolean {
  if (!startDate.value || !endDate.value) {
    ElMessage.warning('请选择请假起止日期')
    return false
  }
  if (endDate.value < startDate.value) {
    ElMessage.warning('结束日期不能早于开始日期')
    return false
  }
  return true
}

async function runPreview(): Promise<void> {
  if (!validateDates()) return
  previewLoading.value = true
  const result = await leave.previewLeave(tenantId.value)
  previewLoading.value = false
  if (result) await previewAnchor.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
}

async function confirmSubmit(): Promise<void> {
  const application = await leave.submit(tenantId.value)
  if (application) {
    ElMessage.success('已提交，正在启动审批')
    await previewAnchor.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
  } else if (leave.previewStale) {
    ElMessage.warning('余额或规则已更新，请重新预览后确认')
  } else if (leave.error) {
    ElMessage.error(leave.error.userMessage)
  }
}

async function rePreview(): Promise<void> {
  await leave.previewLeave(tenantId.value)
}

onMounted(load)
</script>

<template>
  <div class="page leave-page">
    <PageHeader title="我的请假" description="时长、余额与规则以服务端预览为准；提交前需要本人确认。" />

    <template v-if="submitted">
      <section class="card success-card">
        <div class="success-head">
          <StatusTag :meta="LEAVE_STATUS_META[submitted.status]" />
          <span class="mono muted">{{ submitted.applicationNumber }}</span>
        </div>
        <h2>已提交，等待审批</h2>
        <p class="muted">
          {{ submitted.leaveTypeName }} {{ submitted.requestedDays }} 天 · {{ formatDate(submitted.startAt) }} 至
          {{ formatDate(submitted.endAt) }}
        </p>
        <el-alert
          :title="submitted.workflowStartStatus === 'blocked' ? '审批流程待管理员处理' : '已提交 · 正在启动审批，流程建成后显示待审批'"
          :type="submitted.workflowStartStatus === 'blocked' ? 'error' : 'info'"
          :closable="false"
          show-icon
        />
        <div class="inline-actions">
          <el-button type="primary" @click="router.push({ name: 'self-request-detail', params: { applicationId: submitted.applicationId } })">
            查看进度
          </el-button>
          <el-button @click="load">再请一次</el-button>
        </div>
      </section>
    </template>

    <template v-else>
      <section class="card">
        <div class="balance-row">
          <div class="leave-type">
            <span class="field-label">假期类型</span>
            <el-select
              v-model="leave.form.leaveTypeCode"
              aria-label="假期类型"
              @change="leave.updateForm({ leaveTypeCode: leave.form.leaveTypeCode })"
            >
              <el-option v-for="type in leave.leaveTypes" :key="type.code" :label="type.name" :value="type.code" />
            </el-select>
          </div>
          <div class="balance">
            <span class="muted small">可用余额</span>
            <strong>{{ formatDays(leave.selectedBalance?.availableDays) }}</strong>
          </div>
        </div>
        <p v-if="leave.loadingAccounts" class="muted small">正在读取假期余额…</p>

        <el-form label-position="top" class="leave-form">
          <el-form-item
            v-if="employmentOptions.length > 1"
            label="用工关系（多段时必须显式选择）"
            class="leave-form__full"
          >
            <el-select v-model="leave.form.employmentId" style="width: 100%">
              <el-option v-for="item in employmentOptions" :key="item.employmentId" :label="item.label" :value="item.employmentId" />
            </el-select>
          </el-form-item>
          <el-form-item label="开始日期" class="leave-form__date">
            <el-date-picker v-model="startDate" type="date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" placeholder="选择开始日期" style="width: 100%" />
          </el-form-item>
          <el-form-item label="结束日期" class="leave-form__date">
            <el-date-picker v-model="endDate" type="date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" placeholder="选择结束日期" style="width: 100%" />
          </el-form-item>
          <el-form-item label="请假理由" class="leave-form__full">
            <el-input v-model="leave.form.reason" type="textarea" :rows="3" maxlength="200" show-word-limit placeholder="简要说明事由" />
          </el-form-item>
        </el-form>

        <el-alert v-if="leave.previewStale" type="warning" :closable="false" show-icon class="stale-alert">
          <template #title>余额或规则已更新，输入已保留。请重新预览并确认变化后再提交。</template>
          <el-button size="small" type="warning" plain @click="rePreview">重新预览</el-button>
        </el-alert>
        <el-alert
          v-else-if="leave.error && !leave.preview"
          :title="leave.error.userMessage"
          type="error"
          :closable="false"
          show-icon
          class="stale-alert"
        />

        <el-button type="primary" size="large" class="preview-button" :loading="previewLoading" @click="runPreview">
          预览申请
        </el-button>
        <p class="muted small">预览不创建单据；编辑任一项后旧预览失效。</p>
      </section>

      <section v-if="leave.preview" ref="previewAnchor" class="card preview-card">
        <div class="card-title">
          <span>申请预览</span>
          <span class="muted small">以服务端计算为准</span>
        </div>
        <dl class="preview-grid">
          <div><dt>假种</dt><dd>{{ leave.leaveTypes.find((item) => item.code === leave.preview?.leaveTypeCode)?.name }}</dd></div>
          <div><dt>时长</dt><dd>{{ formatDays(leave.preview.requestedDays) }}</dd></div>
          <div><dt>可用余额</dt><dd>{{ formatDays(leave.preview.availableDays) }}</dd></div>
          <div><dt>期间</dt><dd>{{ formatDate(leave.form.startAt) }} 至 {{ formatDate(leave.form.endAt) }}</dd></div>
        </dl>

        <el-alert
          v-for="warning in warnings"
          :key="warning"
          :title="warning"
          type="warning"
          :closable="false"
          show-icon
          class="warning-item"
        />

        <el-alert
          v-if="leave.error && leave.error.isBalanceInsufficient"
          :title="leave.error.userMessage"
          type="error"
          :closable="false"
          show-icon
        />

        <div class="confirm-block">
          <p class="muted small">确认后将创建请假申请并进入直属上级审批，请核对假种、期间与时长。</p>
          <!-- 主按钮写明具体动作 -->
          <el-button type="primary" size="large" :loading="leave.submitting" @click="confirmSubmit">
            确认提交请假
          </el-button>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.leave-page {
  max-width: 720px;
  margin: 0 auto;
}

.balance-row {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 20px;
  padding: 14px 16px;
  background: #f8f9fc;
  border: 1px solid var(--ui-line);
  border-radius: 10px;
}

.leave-type {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: min(240px, 60%);
}

.balance {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
  min-width: 100px;
}

.balance strong {
  color: var(--ui-accent-deep);
  font-size: 22px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}

.leave-form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  column-gap: 16px;
  margin-top: 8px;
}

.leave-form .el-form-item {
  min-width: 0;
}

.leave-form__full {
  grid-column: 1 / -1;
}

.leave-form__date {
  grid-column: span 1;
}

.leave-form :deep(.el-date-editor) {
  width: 100%;
}

.preview-button {
  width: 100%;
  margin-top: 8px;
}

.preview-card {
  border-color: #f3c9b8;
}

.preview-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 12px 20px;
  margin: 0 0 12px;
}

.preview-grid dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.preview-grid dd {
  margin: 2px 0 0;
  font-weight: 600;
}

.warning-item {
  margin-bottom: 8px;
}

.stale-alert {
  margin-bottom: 12px;
}

.confirm-block {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 12px;
}

.success-card {
  border-color: #bbf7d0;
  background: #f0fdf4;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.success-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

@media (max-width: 768px) {
  .leave-page {
    padding: 0;
  }

  :deep(.el-form-item__label) {
    font-size: 14px;
  }
}

@media (max-width: 560px) {
  .leave-form {
    grid-template-columns: minmax(0, 1fr);
    column-gap: 0;
  }

  .leave-form__date,
  .leave-form__full {
    grid-column: 1;
  }

  .balance-row {
    gap: 10px;
    padding: 12px;
  }

  .leave-type {
    width: min(220px, 62%);
  }

  .balance {
    min-width: 84px;
  }
}
</style>
