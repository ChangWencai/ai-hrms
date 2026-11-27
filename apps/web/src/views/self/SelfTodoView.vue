<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as workflowApi from '@/api/workflow'
import { useSessionStore } from '@/stores/session'
import { useWorkflowStore } from '@/stores/workflow'
import { formatDateTime } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { ApiError } from '@/utils/apiError'
import type { WorkflowTask } from '@/api/types'

const router = useRouter()
const session = useSessionStore()
const store = useWorkflowStore()
const tasks = ref<WorkflowTask[]>([])
const loading = ref(false)
const error = ref<ApiError | null>(null)
const comment = ref('')
const commentVisible = ref(false)
const pendingAction = ref<{ task: WorkflowTask; action: 'approve' | 'reject' } | null>(null)
const acting = ref(false)

const tenantId = computed(() => session.tenantId ?? '')
const canAct = computed(() => session.can('workflow.task.read'))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const page = await workflowApi.listWorkflowTasks(tenantId.value, { status: 'pending', pageSize: 50 })
    tasks.value = page.items
  } catch (caught) {
    error.value = caught as ApiError
  } finally {
    loading.value = false
  }
}

function openDecision(task: WorkflowTask, action: 'approve' | 'reject'): void {
  pendingAction.value = { task, action }
  comment.value = ''
  commentVisible.value = true
}

async function confirmDecision(): Promise<void> {
  if (!pendingAction.value) return
  const { task, action } = pendingAction.value
  if (action === 'reject' && !comment.value.trim()) {
    ElMessage.warning('驳回时必须填写申请人可见的原因')
    return
  }
  acting.value = true
  try {
    if (action === 'approve') {
      await ElMessageBox.confirm(
        '同意后将进入下一审批节点；两个节点均通过后由考勤服务更新余额。',
        '确认同意该申请？',
        { confirmButtonText: '确认同意', cancelButtonText: '返回', type: 'info' },
      )
    }
    const result = await store.act(tenantId.value, task, action, comment.value.trim() || undefined)
    if (!result) {
      throw store.error ?? new Error('审批失败')
    }
    ElMessage.success(action === 'approve' ? '已同意，已转下一节点' : '已驳回，意见将回到申请详情')
    commentVisible.value = false
    await load()
  } catch (caught) {
    if (caught instanceof Error && caught.name === 'ElementPlusError') return
    const apiError = caught as ApiError
    ElMessage.error(apiError.userMessage ?? '审批失败，请刷新后重试')
    await load()
  } finally {
    acting.value = false
  }
}

function openInstance(task: WorkflowTask): void {
  void router.push({ name: 'workflow-instance', params: { tenantId: tenantId.value, instanceId: task.instanceId } })
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="待我审批" description="仅显示分派给当前成员的任务；处理结果以 Workflow 回执为准。" />

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="!canAct" class="card">
      <el-alert title="当前成员没有审批能力；部门经理会在收到审批任务后看到这里。" type="info" :closable="false" show-icon />
    </div>

    <div v-else class="todo-list" v-loading="loading">
      <article v-for="task in tasks" :key="task.taskId" class="card todo-card">
        <div class="todo-head">
          <div>
            <strong>{{ task.subjectTitle }}</strong>
            <p class="muted small">{{ task.applicantName }} 提交 · {{ task.nodeName }}</p>
          </div>
          <StatusTag :meta="{ label: '待审批', tone: 'warning', icon: 'clock' }" />
        </div>
        <dl class="summary">
          <div v-for="field in task.summaryFields" :key="field.label">
            <dt>{{ field.label }}</dt>
            <dd>{{ field.value }}</dd>
          </div>
        </dl>
        <p class="muted small">截止：{{ task.dueAt ? formatDateTime(task.dueAt) : '—' }}</p>
        <div class="todo-actions">
          <el-button type="primary" @click="openDecision(task, 'approve')">同意</el-button>
          <el-button @click="openDecision(task, 'reject')">驳回</el-button>
          <el-button text @click="openInstance(task)">查看流程</el-button>
        </div>
      </article>
      <el-empty v-if="!loading && tasks.length === 0" description="没有待处理的审批" :image-size="72" />
    </div>

    <el-dialog v-model="commentVisible" :title="pendingAction?.action === 'reject' ? '驳回申请' : '同意申请'" width="480px">
      <p v-if="pendingAction" class="muted small">
        {{ pendingAction.task.subjectTitle }} · {{ pendingAction.task.nodeName }}
      </p>
      <el-input
        v-model="comment"
        type="textarea"
        :rows="3"
        maxlength="200"
        show-word-limit
        :placeholder="pendingAction?.action === 'reject' ? '填写申请人可见的驳回原因（必填）' : '可选：填写审批意见'"
      />
      <p v-if="pendingAction?.action === 'reject'" class="muted small">驳回后流程结束，意见会出现在申请详情中。</p>
      <template #footer>
        <el-button @click="commentVisible = false">取消</el-button>
        <el-button
          :type="pendingAction?.action === 'reject' ? 'danger' : 'primary'"
          :loading="acting"
          @click="confirmDecision"
        >
          {{ pendingAction?.action === 'reject' ? '确认驳回' : '确认同意' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.todo-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.todo-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.todo-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.summary {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
  gap: 8px 16px;
  margin: 0;
}

.summary dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.summary dd {
  margin: 0;
  font-weight: 500;
}

.todo-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

@media (max-width: 768px) {
  .todo-actions :deep(.el-button) {
    flex: 1 1 calc(50% - 4px);
    margin-left: 0;
  }
}
</style>
