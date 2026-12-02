<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as workflowApi from '@/api/workflow'
import { useCursorList } from '@/composables/useCursorList'
import { formatDateTime } from '@/utils/format'
import { TASK_STATUS_META } from '@/utils/status'
import { useSessionStore } from '@/stores/session'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CursorPager from '@/components/CursorPager.vue'
import type { ActOnTaskRequest, WorkflowTask } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
// 处理待办(同意/驳回)需要独立权限,查看待办不等同于有权审批
const canAct = computed(() => session.can('workflow.task.act'))
const router = useRouter()
const activeTab = ref<'pending' | 'processed'>('pending')
const acting = ref(false)
const decisionVisible = ref(false)
const decisionTarget = ref<WorkflowTask | null>(null)
const decisionAction = ref<'approve' | 'reject'>('approve')
const comment = ref('')

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

const list = useCursorList<WorkflowTask>({
  pageSize: 20,
  fetchPage: async ({ cursor, pageSize }) => {
    if (activeTab.value === 'pending') {
      return workflowApi.listWorkflowTasks(tenantId.value, { cursor, pageSize, status: 'pending' })
    }
    const page = await workflowApi.listWorkflowTasks(tenantId.value, { cursor, pageSize, scope: 'all' })
    return {
      items: page.items.filter((item) => item.status !== 'pending'),
      page: page.page,
    }
  },
})

async function reload(): Promise<void> {
  list.reset()
  await list.loadFirst()
}

function openInstance(task: WorkflowTask): void {
  void router.push({ name: 'workflow-instance', params: { tenantId: tenantId.value, instanceId: task.instanceId } })
}

function openDecision(task: WorkflowTask, action: 'approve' | 'reject'): void {
  decisionTarget.value = task
  decisionAction.value = action
  comment.value = ''
  decisionVisible.value = true
}

async function submitDecision(): Promise<void> {
  const task = decisionTarget.value
  if (!task) return
  if (decisionAction.value === 'reject' && !comment.value.trim()) {
    ElMessage.warning('驳回时必须填写申请人可见的原因')
    return
  }
  if (decisionAction.value === 'approve') {
    try {
      await ElMessageBox.confirm(
        '对象：' + task.subjectTitle + '\n节点：' + task.nodeName + '\n结论：同意' + (comment.value ? '\n意见：' + comment.value : ''),
        '确认同意该审批？',
        { confirmButtonText: '确认同意', cancelButtonText: '返回', type: 'info' },
      )
    } catch {
      return
    }
  }
  acting.value = true
  try {
    const payload: ActOnTaskRequest = {
      actionCode: decisionAction.value,
      comment: comment.value.trim() || undefined,
      expectedInstanceVersion: task.version,
      expectedTaskVersion: task.version,
    }
    await workflowApi.actOnTask(tenantId.value, task.taskId, payload)
    ElMessage.success(decisionAction.value === 'approve' ? '已同意，任务已转下一节点' : '已驳回，流程已结束')
    decisionVisible.value = false
    await reload()
  } catch (caught) {
    const error = caught as { userMessage?: string; code?: string }
    if (error.code === 'WORKFLOW_TASK_STALE' || error.code === 'INVALID_STATE_TRANSITION') {
      ElMessage.warning('节点已被处理，正在刷新实际决定')
      await reload()
    } else {
      ElMessage.error(error.userMessage ?? '审批失败，请重试')
    }
  } finally {
    acting.value = false
  }
}

watch(activeTab, () => {
  void reload()
})

onMounted(reload)
</script>

<template>
  <div class="page">
    <PageHeader title="我的待办" description="待我处理与已处理分开呈现；审批决定以 Workflow 回执为准。" />

    <div class="card">
      <el-tabs v-model="activeTab">
        <el-tab-pane label="待我处理" name="pending" />
        <el-tab-pane label="已处理" name="processed" />
      </el-tabs>

      <ErrorNotice :error="list.error.value" :on-retry="reload" />

      <div class="table-scroll tasks-desktop-table">
        <el-table
          v-if="list.items.value.length > 0 || list.loading.value"
          :data="list.items.value"
          v-loading="list.loading.value"
          size="small"
          row-key="taskId"
        >
          <el-table-column label="对象" min-width="230">
            <template #default="{ row }">
              <div class="object-title">{{ row.subjectTitle }}</div>
              <span class="muted small">{{ row.applicantName }} 提交</span>
            </template>
          </el-table-column>
          <el-table-column prop="nodeName" label="当前节点" width="140" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <StatusTag :meta="TASK_STATUS_META[row.status] ?? { label: row.status, tone: 'neutral', icon: 'info' }" />
            </template>
          </el-table-column>
          <el-table-column label="截止时间" width="160">
            <template #default="{ row }">{{ row.dueAt ? formatDateTime(row.dueAt) : '—' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="230" fixed="right">
            <template #default="{ row }">
              <div class="task-actions">
                <template v-if="activeTab === 'pending' && row.allowedActions.includes('approve')">
                  <el-button v-if="canAct" type="primary" size="small" @click="openDecision(row, 'approve')">同意</el-button>
                  <el-button v-if="canAct" type="danger" plain size="small" @click="openDecision(row, 'reject')">驳回</el-button>
                </template>
                <el-button text type="primary" size="small" @click="openInstance(row)">流程详情</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <div v-if="list.items.value.length > 0" class="tasks-mobile-list">
        <article v-for="task in list.items.value" :key="task.taskId" class="task-mobile-card">
          <div class="task-mobile-card__head">
            <div class="task-mobile-card__subject">
              <strong>{{ task.subjectTitle }}</strong>
              <span class="muted small">{{ task.applicantName }} 提交</span>
            </div>
            <StatusTag :meta="TASK_STATUS_META[task.status] ?? { label: task.status, tone: 'neutral', icon: 'info' }" />
          </div>
          <dl class="task-mobile-card__details">
            <div><dt>当前节点</dt><dd>{{ task.nodeName }}</dd></div>
            <div><dt>截止时间</dt><dd>{{ task.dueAt ? formatDateTime(task.dueAt) : '—' }}</dd></div>
          </dl>
          <div class="task-actions">
            <template v-if="activeTab === 'pending' && task.allowedActions.includes('approve')">
              <el-button v-if="canAct" type="primary" @click="openDecision(task, 'approve')">同意</el-button>
              <el-button v-if="canAct" type="danger" plain @click="openDecision(task, 'reject')">驳回</el-button>
            </template>
            <el-button text type="primary" @click="openInstance(task)">流程详情</el-button>
          </div>
        </article>
      </div>
      <el-empty v-if="!list.loading.value && list.items.value.length === 0" description="没有符合条件的任务" :image-size="72" />
      <CursorPager :has-more="list.hasMore.value" :loading="list.loading.value" :loaded="list.loaded.value" @more="list.loadMore" />
    </div>

    <el-dialog v-model="decisionVisible" :title="decisionAction === 'reject' ? '驳回审批' : '同意审批'" width="500px">
      <p v-if="decisionTarget" class="muted small">
        {{ decisionTarget.subjectTitle }} · {{ decisionTarget.nodeName }}
      </p>
      <el-input
        v-model="comment"
        type="textarea"
        :rows="3"
        maxlength="200"
        show-word-limit
        :placeholder="decisionAction === 'reject' ? '填写申请人可见的驳回原因（必填）' : '可选：填写审批意见'"
      />
      <el-alert
        v-if="decisionAction === 'reject'"
        title="驳回即结束该流程，意见会回显在申请详情；需要再申请时创建新草稿。"
        type="warning"
        :closable="false"
        show-icon
        class="decision-note"
      />
      <template #footer>
        <el-button @click="decisionVisible = false">返回</el-button>
        <el-button
          :type="decisionAction === 'reject' ? 'danger' : 'primary'"
          :loading="acting"
          @click="submitDecision"
        >
          {{ decisionAction === 'reject' ? '确认驳回' : '确认同意' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.object-title {
  font-weight: 500;
}

.task-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.task-actions :deep(.el-button + .el-button) {
  margin-left: 0;
}

.decision-note {
  margin-top: 10px;
}

.tasks-mobile-list {
  display: none;
}

@media (max-width: 768px) {
  .tasks-desktop-table {
    display: none;
  }

  .tasks-mobile-list {
    display: grid;
    gap: 10px;
  }

  .task-mobile-card {
    min-width: 0;
    padding: 14px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-line);
    border-radius: 9px;
  }

  .task-mobile-card__head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 10px;
    min-width: 0;
  }

  .task-mobile-card__subject {
    display: grid;
    gap: 3px;
    min-width: 0;
  }

  .task-mobile-card__subject strong {
    overflow-wrap: anywhere;
  }

  .task-mobile-card__details {
    display: grid;
    gap: 8px;
    margin: 12px 0;
    padding-top: 10px;
    border-top: 1px solid var(--ui-line);
  }

  .task-mobile-card__details > div {
    display: grid;
    grid-template-columns: 72px minmax(0, 1fr);
    gap: 8px;
  }

  .task-mobile-card__details dt {
    color: var(--ui-ink-soft);
    font-size: 13px;
  }

  .task-mobile-card__details dd {
    min-width: 0;
    margin: 0;
    overflow-wrap: anywhere;
    font-size: 13px;
  }

  .tasks-mobile-list .el-button {
    min-height: 44px;
  }
}
</style>
