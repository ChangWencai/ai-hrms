<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as leaveApi from '@/api/leave'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDateTime } from '@/utils/format'
import { LEAVE_STATUS_META, NODE_STATE_META, WORKFLOW_START_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { LeaveApplication } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const application = ref<LeaveApplication | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const acting = ref(false)

const tenantId = computed(() => session.tenantId ?? '')
const applicationId = computed(() => String(route.params.applicationId ?? ''))

const businessMessage = computed(() => {
  if (!application.value) return ''
  const item = application.value
  if (item.status === 'approved' && item.businessResult) {
    return item.businessResult.balanceUpdated ? '已批准，余额已更新。' : '审批已通过，正在更新余额。'
  }
  if (item.status === 'rejected' && item.businessResult) return item.businessResult.message
  return ''
})

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    application.value = await leaveApi.getLeaveApplication(tenantId.value, applicationId.value)
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function withdraw(): Promise<void> {
  if (!application.value) return
  try {
    await ElMessageBox.confirm('撤回后释放已预占额度，需要重新发起申请。', '确认撤回申请？', {
      confirmButtonText: '确认撤回',
      cancelButtonText: '返回',
      type: 'warning',
    })
  } catch {
    return
  }
  acting.value = true
  try {
    application.value = await leaveApi.withdrawLeave(tenantId.value, applicationId.value, application.value.version)
    ElMessage.success('已撤回')
  } catch (caught) {
    const apiError = toApiError(caught)
    ElMessage.error(apiError.userMessage)
    if (apiError.isVersionConflict || apiError.code === 'INVALID_STATE_TRANSITION') await load()
  } finally {
    acting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page detail-page">
    <el-breadcrumb separator="/">
      <el-breadcrumb-item :to="{ name: 'self-requests' }">我的申请</el-breadcrumb-item>
      <el-breadcrumb-item>申请详情</el-breadcrumb-item>
    </el-breadcrumb>

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="application" class="section-stack">
      <section class="card">
        <PageHeader :title="application.leaveTypeName + ' ' + application.requestedDays + ' 天'" :description="application.applicationNumber">
          <template #actions>
            <StatusTag :meta="LEAVE_STATUS_META[application.status]" />
            <el-button @click="load">刷新</el-button>
            <el-button
              v-if="application.allowedActions.includes('withdraw')"
              :loading="acting"
              @click="withdraw"
            >
              撤回申请
            </el-button>
          </template>
        </PageHeader>

        <dl class="detail-grid">
          <div><dt>期间</dt><dd>{{ formatDate(application.startAt) }} 至 {{ formatDate(application.endAt) }}</dd></div>
          <div><dt>时长</dt><dd>{{ application.requestedDays }} 天</dd></div>
          <div><dt>理由</dt><dd>{{ application.reason || '—' }}</dd></div>
          <div><dt>提交时间</dt><dd>{{ formatDateTime(application.createdAt) }}</dd></div>
          <div>
            <dt>流程启动</dt>
            <dd><StatusTag :meta="WORKFLOW_START_META[application.workflowStartStatus]" size="small" /></dd>
          </div>
        </dl>

        <el-alert
          v-if="application.workflowStartStatus === 'blocked'"
          :title="application.workflowStartErrorHint ?? '审批流程待管理员处理：缺少合格审批人，未显示为正常待审批。'"
          type="error"
          :closable="false"
          show-icon
          class="business-alert"
        />
        <el-alert
          v-else-if="businessMessage"
          :title="businessMessage"
          :type="application.status === 'approved' ? 'success' : application.status === 'rejected' ? 'error' : 'info'"
          :closable="false"
          show-icon
          class="business-alert"
        />
      </section>

      <section v-if="application.approvalSteps.length > 0" class="card">
        <div class="card-title">审批进度</div>
        <ol class="timeline">
          <li v-for="step in application.approvalSteps" :key="step.nodeCode" class="timeline-item">
            <div class="node-head">
              <strong>{{ step.nodeName }}</strong>
              <StatusTag :meta="NODE_STATE_META[step.status] ?? { label: step.status, tone: 'info', icon: 'info' }" size="small" />
            </div>
            <p class="muted small">
              {{ step.assigneeName ?? '待分配' }}
              <span v-if="step.decidedAt"> · {{ formatDateTime(step.decidedAt) }}</span>
            </p>
            <p v-if="step.comment" class="comment">意见：{{ step.comment }}</p>
          </li>
        </ol>
        <p class="muted small">
          时间线分别记录申请提交、流程启动和审批决定；审批通过后以考勤领域返回的最终状态与余额为准。
        </p>
      </section>

      <section class="card">
        <div class="card-title">下一步</div>
        <p class="muted small" v-if="application.status === 'pending_approval'">
          当前节点审批人在 Workflow 待办处理；其他人已处理时刷新节点会显示实际决定。
        </p>
        <p class="muted small" v-else-if="application.status === 'rejected'">
          任一路节点驳回即结束流程。需要再申请时请创建新草稿，原申请保留可追溯。
        </p>
        <p class="muted small" v-else-if="application.status === 'submitted'">
          正在核对提交结果；流程启动成功后状态会变为待审批。
        </p>
        <el-button @click="router.push('/self/requests')">返回我的申请</el-button>
      </section>
    </div>

    <el-skeleton v-else-if="loading" :rows="6" animated />
  </div>
</template>

<style scoped>
.detail-page {
  max-width: 720px;
  margin: 0 auto;
}

.detail-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: 14px 24px;
  margin: 0;
}

.detail-grid dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.detail-grid dd {
  margin: 2px 0 0;
  font-weight: 500;
}

.business-alert {
  margin-top: 12px;
}

.timeline {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.timeline-item {
  border-left: 3px solid var(--aihr-border);
  padding-left: 12px;
}

.node-head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.comment {
  margin-top: 4px;
  font-size: 14px;
}
</style>
