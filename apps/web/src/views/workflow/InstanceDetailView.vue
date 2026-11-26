<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as workflowApi from '@/api/workflow'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { INSTANCE_STATUS_META, NODE_STATE_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { WorkflowInstance, WorkflowTask } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const instance = ref<WorkflowInstance | null>(null)
const pendingTask = ref<WorkflowTask | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const acting = ref(false)
const comment = ref('')
const decisionVisible = ref(false)
const decisionAction = ref<'approve' | 'reject'>('approve')

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const instanceId = computed(() => {
  const value = route.params.instanceId
  return typeof value === 'string' ? value : ''
})
const canAct = computed(() => (instance.value?.allowedActions.length ?? 0) > 0)

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    instance.value = await workflowApi.getWorkflowInstance(tenantId.value, instanceId.value)
    if (canAct.value) {
      const page = await workflowApi.listWorkflowTasks(tenantId.value, { pageSize: 100 })
      pendingTask.value = page.items.find((item) => item.instanceId === instanceId.value && item.status === 'pending') ?? null
    } else {
      pendingTask.value = null
    }
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openDecision(action: 'approve' | 'reject'): void {
  decisionAction.value = action
  comment.value = ''
  decisionVisible.value = true
}

async function submitDecision(): Promise<void> {
  if (!pendingTask.value) return
  if (decisionAction.value === 'reject' && !comment.value.trim()) {
    ElMessage.warning('驳回时请填写申请人可见的原因')
    return
  }
  if (decisionAction.value === 'approve') {
    try {
      await ElMessageBox.confirm('结论：同意。确认后任务将转交下一节点或结束流程。', '确认审批结论？', {
        confirmButtonText: '确认同意',
        cancelButtonText: '返回',
        type: 'info',
      })
    } catch {
      return
    }
  }
  acting.value = true
  try {
    await workflowApi.actOnTask(tenantId.value, pendingTask.value.taskId, {
      actionCode: decisionAction.value,
      comment: comment.value.trim() || undefined,
      expectedInstanceVersion: instance.value?.version ?? 0,
      expectedTaskVersion: pendingTask.value.version,
    })
    ElMessage.success('处理成功')
    decisionVisible.value = false
    await load()
  } catch (caught) {
    const apiError = toApiError(caught)
    ElMessage.error(apiError.userMessage)
    await load()
  } finally {
    acting.value = false
  }
}

onMounted(load)
void session
void router
</script>

<template>
  <div class="page">
    <el-breadcrumb separator="/">
      <el-breadcrumb-item :to="{ name: 'workflow-tasks', params: { tenantId } }">我的待办</el-breadcrumb-item>
      <el-breadcrumb-item>审批详情</el-breadcrumb-item>
    </el-breadcrumb>

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="instance" class="detail-layout">
      <div class="section-stack">
        <section class="card">
          <PageHeader :title="instance.subjectTitle" :description="'申请人：' + instance.applicantName">
            <template #actions>
              <StatusTag :meta="INSTANCE_STATUS_META[instance.status] ?? { label: instance.status, tone: 'info', icon: 'info' }" />
              <el-button @click="load">刷新</el-button>
            </template>
          </PageHeader>
          <dl class="detail-grid">
            <div v-for="field in instance.summaryFields" :key="field.label">
              <dt>{{ field.label }}</dt>
              <dd>{{ field.value }}</dd>
            </div>
            <div><dt>当前节点</dt><dd>{{ instance.currentNodeName }}</dd></div>
            <div><dt>启动时间</dt><dd>{{ formatDateTime(instance.startedAt) }}</dd></div>
          </dl>
        </section>

        <section class="card">
          <div class="card-title">
            <span>流程时间线</span>
            <span class="muted small">只读观察者仅见记录</span>
          </div>
          <ol class="timeline">
            <li v-for="node in instance.nodes" :key="node.nodeCode" class="timeline-item">
              <div class="node-head">
                <strong>{{ node.nodeName }}</strong>
                <StatusTag :meta="NODE_STATE_META[node.state] ?? { label: node.state, tone: 'info', icon: 'info' }" size="small" />
              </div>
              <p class="muted small">
                {{ node.assigneeName ?? '待分配' }}
                <span v-if="node.decidedAt"> · {{ formatDateTime(node.decidedAt) }}</span>
              </p>
              <p v-if="node.comment" class="comment">意见：{{ node.comment }}</p>
            </li>
          </ol>
        </section>
      </div>

      <aside class="card action-panel">
        <div class="card-title">可执行动作</div>
        <template v-if="canAct">
          <p class="muted small">作为当前任务受派人，你可以同意或驳回；其他节点仅可查看。</p>
          <el-input
            v-model="comment"
            type="textarea"
            :rows="2"
            maxlength="200"
            placeholder="审批意见（驳回必填）"
            class="comment-input"
          />
          <div class="stack-actions">
            <el-button type="primary" @click="openDecision('approve')">同意</el-button>
            <el-button @click="openDecision('reject')">驳回</el-button>
          </div>
        </template>
        <template v-else>
          <p class="muted small">当前节点已完成或你不是受派人，仅可查看。</p>
          <el-alert
            v-if="instance.status === 'running'"
            title="任务已由其他人处理时，刷新会显示实际决定。"
            type="info"
            :closable="false"
            show-icon
          />
        </template>
      </aside>
    </div>

    <el-skeleton v-else-if="loading" :rows="6" animated />

    <el-dialog v-model="decisionVisible" :title="decisionAction === 'reject' ? '确认驳回？' : '确认同意？'" width="480px">
      <p class="muted small">
        对象：{{ instance?.subjectTitle }}<br />
        节点：{{ instance?.currentNodeName }}<br />
        结论：{{ decisionAction === 'approve' ? '同意' : '驳回' }}<br />
        <span v-if="comment.trim()">意见：{{ comment.trim() }}</span>
      </p>
      <el-alert
        v-if="decisionAction === 'reject'"
        title="驳回即结束流程，意见会回到申请详情；请确认结论与原因。"
        type="warning"
        :closable="false"
        show-icon
        class="confirm-note"
      />
      <template #footer>
        <el-button @click="decisionVisible = false">返回</el-button>
        <el-button :type="decisionAction === 'reject' ? 'danger' : 'primary'" :loading="acting" @click="submitDecision">
          {{ decisionAction === 'reject' ? '确认驳回' : '确认同意' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.detail-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 300px;
  gap: 16px;
  align-items: start;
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

.action-panel {
  position: sticky;
  top: 76px;
}

.comment-input {
  margin-bottom: 10px;
}

.confirm-note {
  margin-top: 10px;
}

@media (max-width: 1024px) {
  .detail-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .action-panel {
    position: static;
  }
}
</style>
