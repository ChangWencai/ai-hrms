<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Calendar, ChatDotRound, Document } from '@element-plus/icons-vue'
import { useSessionStore } from '@/stores/session'
import { useWorkflowStore } from '@/stores/workflow'
import * as leaveApi from '@/api/leave'
import { formatDate } from '@/utils/format'
import { LEAVE_STATUS_META } from '@/utils/status'
import { toApiError } from '@/utils/apiError'
import { ElMessage } from 'element-plus'
import StatusTag from '@/components/StatusTag.vue'
import type { LeaveApplication } from '@/api/types'
import { ref } from 'vue'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const workflow = useWorkflowStore()
const recent = ref<LeaveApplication[]>([])

const tenantId = computed(() => session.tenantId ?? '')
const canApprove = computed(() => session.can('workflow.task.read'))

const entries = computed(() => {
  const items = [
    { label: '请假', description: '预览余额、时长与规则后提交', to: '/self/leave/new', icon: Calendar, capability: 'attendance.leave.create_self' },
    { label: '加班/出差/补卡', description: '提交本人假勤申请并跟踪审批', to: '/self/attendance-requests', icon: Calendar, capability: 'attendance.overtime.create_self' },
    { label: '问制度', description: '检索企业制度并查看引用', to: '/self/policies', icon: ChatDotRound, capability: 'knowledge.document.read' },
    { label: '我的申请', description: '查看审批进度与办理结果', to: '/self/requests', icon: Document, capability: 'attendance.leave.read_self' },
  ]
  return items.filter((item) => session.can(item.capability))
})

async function loadRecent(): Promise<void> {
  if (!tenantId.value || !session.can('attendance.leave.read_self')) return
  try {
    const page = await leaveApi.listLeaveApplications(tenantId.value, { pageSize: 3 })
    recent.value = page.items
  } catch (caught) {
    // 加载失败与「确实没有申请」是两种情况,不能让界面都显示为空。
    recent.value = []
    ElMessage.error(toApiError(caught).userMessage)
  }
}

onMounted(async () => {
  if (session.can('workflow.task.read')) {
    // 待办加载失败不应阻塞下方内容,单独捕获避免未处理的 Promise 拒绝。
    await workflow.loadPending(tenantId.value).catch(() => undefined)
  }
  await loadRecent()
})

function openRequest(item: LeaveApplication): void {
  void router.push({ name: 'self-request-detail', params: { applicationId: item.applicationId } })
}

void route
</script>

<template>
  <div class="page">
    <section class="greeting">
      <p class="muted small">{{ session.activeMembership?.tenantName ?? '员工自助' }}</p>
      <h1>你好，{{ session.displayName }}</h1>
      <p class="muted">需要办什么事？</p>
    </section>

    <section class="entries">
      <button v-for="entry in entries" :key="entry.to" type="button" class="entry-card" @click="router.push(entry.to)">
        <el-icon class="entry-icon"><component :is="entry.icon" /></el-icon>
        <span class="entry-label">{{ entry.label }}</span>
        <span class="muted small">{{ entry.description }}</span>
      </button>
    </section>

    <section v-if="canApprove && workflow.pendingCount > 0" class="card todo-card">
      <div class="card-title">
        <span>待我审批</span>
        <el-badge :value="workflow.pendingCount" :max="99" />
      </div>
      <p class="muted small">部门经理的审批任务可在此进入，与 Web 待办使用同一任务。</p>
      <el-button type="primary" plain @click="router.push('/self/todo')">去处理审批</el-button>
    </section>

    <section class="card">
      <div class="card-title">
        <span>我的申请</span>
        <router-link to="/self/requests" class="small">全部</router-link>
      </div>
      <div v-if="recent.length === 0" class="empty-state">还没有申请记录</div>
      <ul v-else class="request-list">
        <li v-for="item in recent" :key="item.applicationId" class="request-item" @click="openRequest(item)">
          <div class="request-main">
            <strong>{{ item.leaveTypeName }} {{ item.requestedDays }} 天</strong>
            <span class="muted small">{{ formatDate(item.startAt) }} 至 {{ formatDate(item.endAt) }}</span>
          </div>
          <StatusTag :meta="LEAVE_STATUS_META[item.status]" size="small" />
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
.greeting {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.greeting h1 {
  font-size: 22px;
}

.entries {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: 12px;
}

.entry-card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  text-align: left;
  background: #fff;
  border: 1px solid var(--aihr-border);
  border-radius: var(--aihr-radius);
  padding: 16px;
  cursor: pointer;
  font: inherit;
  color: inherit;
  min-width: 0;
}

.entry-card:hover {
  border-color: var(--aihr-primary);
}

.entry-icon {
  font-size: 22px;
  color: var(--aihr-primary);
  margin-bottom: 4px;
}

.entry-label {
  font-size: 16px;
  font-weight: 600;
}

.todo-card {
  border-color: #fcd34d;
  background: #fffbeb;
}

.request-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
}

.request-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px solid var(--aihr-border);
  cursor: pointer;
}

.request-item:last-child {
  border-bottom: none;
}

.request-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
</style>
