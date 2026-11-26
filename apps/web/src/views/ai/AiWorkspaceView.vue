<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Promotion, Plus, RefreshLeft } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useAiStore } from '@/stores/ai'
import { submitFeedback } from '@/api/ai'
import { toApiError } from '@/utils/apiError'
import { useSessionStore } from '@/stores/session'
import { enterpriseLanding } from '@/router/landing'
import AiRunStatusPanel from '@/components/AiRunStatusPanel.vue'
import ConfirmationCard from '@/components/ConfirmationCard.vue'
import CitationDrawer from '@/components/CitationDrawer.vue'
import StatusTag from '@/components/StatusTag.vue'
import { formatDateTime, relativeTime } from '@/utils/format'
import { AI_RUN_STATUS_META } from '@/utils/status'
import type { Citation } from '@/api/types'

const route = useRoute()
const router = useRouter()
const ai = useAiStore()
const session = useSessionStore()

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const prompt = ref('')
const citationOpen = ref(false)
const activeCitation = ref<Citation | null>(null)
const deciding = ref(false)
const messageListRef = ref<HTMLElement | null>(null)

const assistantMessages = computed(() => ai.runState?.messages ?? [])
const citations = computed(() => ai.runState?.citations ?? [])
const runMeta = computed(() => (ai.runState ? AI_RUN_STATUS_META[ai.runState.status] : null))
const canConfirm = computed(() => Boolean(ai.runState?.confirmation) && !deciding.value)

async function scrollToBottom(): Promise<void> {
  await nextTick()
  if (messageListRef.value) messageListRef.value.scrollTop = messageListRef.value.scrollHeight
}

async function send(): Promise<void> {
  const text = prompt.value.trim()
  if (!text) return
  const ok = await ai.send(tenantId.value, text)
  if (ok) {
    prompt.value = ''
    await scrollToBottom()
  }
}

async function confirmAction(): Promise<void> {
  deciding.value = true
  try {
    const ok = await ai.confirm(tenantId.value)
    if (ok) ElMessage.success('已确认并提交，业务回执见下方结果')
    else if (ai.error) ElMessage.error(ai.error.userMessage)
  } finally {
    deciding.value = false
  }
}

async function rejectAction(): Promise<void> {
  try {
    await ElMessageBox.confirm('拒绝后不会创建任何业务单据，可在需要时重新发起。', '确认拒绝本次操作？', {
      confirmButtonText: '确认拒绝',
      cancelButtonText: '返回',
      type: 'warning',
    })
  } catch {
    return
  }
  deciding.value = true
  try {
    await ai.rejectConfirmation(tenantId.value)
    ElMessage.info('已拒绝本次操作，未创建业务单据')
  } finally {
    deciding.value = false
  }
}

async function cancelRun(): Promise<void> {
  const ok = await ai.cancel(tenantId.value)
  if (ok) ElMessage.info('已请求取消；已提交的业务仍以领域服务最终状态为准')
}

function openCitation(citation: Citation): void {
  activeCitation.value = citation
  citationOpen.value = true
}

async function newConversation(): Promise<void> {
  await ai.createConversation(tenantId.value)
}

async function refreshRun(): Promise<void> {
  if (!ai.runState) return
  await ai.reloadRun(tenantId.value, ai.runState.runId)
}

async function openRunFromQuery(): Promise<void> {
  const runId = route.query.runId
  if (typeof runId === 'string' && runId) {
    await ai.restoreRun(tenantId.value, runId)
  }
}

const feedbackSent = ref('')

async function sendFeedback(messageId: string, rating: number): Promise<void> {
  try {
    const conversationID = ai.activeConversationId
    if (!conversationID) return
    await submitFeedback(tenantId.value, conversationID, { rating, messageId })
    feedbackSent.value = messageId
    ElMessage.success('感谢反馈')
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

onMounted(async () => {
  if (!session.can('ai.chat.use')) {
    await router.replace(enterpriseLanding(session, tenantId.value))
    return
  }
  await ai.loadConversations(tenantId.value)
  await openRunFromQuery()
  const conversationId = route.query.conversationId
  if (typeof conversationId === 'string' && conversationId) {
    await ai.openConversation(tenantId.value, conversationId)
  } else if (ai.conversations.length > 0 && !ai.activeConversationId) {
    await ai.openConversation(tenantId.value, ai.conversations[0].conversationId)
  }
  await scrollToBottom()
})

onBeforeUnmount(() => {
  ai.reset()
})

watch(
  () => ai.conversations.map((item) => item.conversationId).join(','),
  () => {
    void scrollToBottom()
  },
)
</script>

<template>
  <div class="ai-layout">
    <aside class="conversation-panel">
      <div class="panel-head">
        <strong>会话</strong>
        <el-button text :icon="Plus" size="small" @click="newConversation">新建</el-button>
      </div>
      <el-scrollbar class="conversation-list">
        <button
          v-for="conversation in ai.conversations"
          :key="conversation.conversationId"
          type="button"
          class="conversation-item"
          :class="{ active: conversation.conversationId === ai.activeConversationId }"
          @click="ai.openConversation(tenantId, conversation.conversationId)"
        >
          <span class="title">{{ conversation.title }}</span>
          <span class="muted small">{{ relativeTime(conversation.updatedAt) }}</span>
        </button>
        <el-empty v-if="ai.conversations.length === 0" description="还没有会话" :image-size="56" />
      </el-scrollbar>
    </aside>

    <section class="chat-panel">
      <div class="chat-head">
        <div>
          <h1 class="page-title">AI 工作台</h1>
          <p class="page-subtitle">工具状态用业务语言呈现；L1 查询附来源，L3 写入需本人确认。</p>
        </div>
        <div class="inline-actions">
          <el-button v-if="ai.runState && ai.isRunning" size="small" @click="cancelRun">停止 Run</el-button>
          <el-button v-if="ai.runState" size="small" :icon="RefreshLeft" @click="refreshRun">刷新状态</el-button>
          <router-link :to="'/t/' + tenantId + '/ai/tasks'">
            <el-button size="small">任务中心</el-button>
          </router-link>
        </div>
      </div>

      <div ref="messageListRef" class="messages">
        <div v-for="message in ai.messages" :key="message.messageId" class="message" :class="message.role">
          <span class="role">{{ message.role === 'user' ? '我' : 'AI' }}</span>
          <div class="bubble">{{ message.content }}</div>
        </div>

        <div v-if="ai.runState" class="run-block">
          <AiRunStatusPanel :state="ai.runState" :stream-state="ai.streamState" :stream-error="ai.streamError" />

          <div v-for="message in assistantMessages" :key="'run-' + message.messageId" class="message assistant">
            <span class="role">AI</span>
            <div class="bubble">{{ message.content || '正在生成…' }}</div>
            <div class="feedback-actions">
              <el-button size="small" text :disabled="feedbackSent === message.messageId" @click="sendFeedback(message.messageId, 1)">有帮助</el-button>
              <el-button size="small" text :disabled="feedbackSent === message.messageId" @click="sendFeedback(message.messageId, -1)">没帮助</el-button>
            </div>
          </div>

          <div v-if="citations.length > 0" class="citations">
            <p class="field-label">引用来源</p>
            <div class="citation-list">
              <el-button v-for="citation in citations" :key="citation.citationId" size="small" plain @click="openCitation(citation)">
                {{ citation.title }}
                <span v-if="citation.section" class="muted">· {{ citation.section }}</span>
              </el-button>
            </div>
          </div>

          <ConfirmationCard
            v-if="ai.runState.confirmation"
            :confirmation="ai.runState.confirmation"
            :submitting="deciding"
            :disabled="!canConfirm"
            @confirm="confirmAction"
            @reject="rejectAction"
          />

          <div v-else-if="ai.runState.result" class="run-result">
            <div class="result-head">
              <StatusTag v-if="runMeta" :meta="runMeta" />
              <span class="muted small">{{ formatDateTime(ai.runState.updatedAt) }}</span>
            </div>
            <p>{{ ai.runState.result.message }}</p>
            <el-button
              v-if="ai.runState.result.subjectRef"
              size="small"
              type="primary"
              plain
              @click="router.push(ai.runState.result.subjectRef.type === 'leave_application' ? '/self/requests/' + ai.runState.result.subjectRef.id : '/self/requests')"
            >
              打开业务单据
            </el-button>
          </div>

          <el-alert
            v-else-if="ai.runState.error"
            :title="ai.runState.error.message"
            type="error"
            :closable="false"
            show-icon
          />
        </div>

        <div v-if="!ai.runState && ai.messages.length === 0" class="welcome">
          <h2>从哪里开始？</h2>
          <p class="muted">可以问制度，也可以让 AI 预览请假。写入动作会先展示预览卡，再由你确认。</p>
          <div class="examples">
            <el-button plain @click="prompt = '查询我的年假余额，并预览下周一到周二的请假申请。'">预览请假</el-button>
            <el-button plain @click="prompt = '年假可以结转到明年吗？'">问年假结转</el-button>
            <el-button plain @click="prompt = '入职办理还缺哪些材料？'">问入职材料</el-button>
          </div>
        </div>
      </div>

      <el-alert v-if="ai.error" :title="ai.error.userMessage" type="error" :closable="false" show-icon class="compose-error" />

      <div class="composer">
        <el-input
          v-model="prompt"
          type="textarea"
          :rows="2"
          maxlength="500"
          resize="none"
          placeholder="描述你要办的事，例如：查询我的年假余额并预览请假"
          @keydown.enter.exact.prevent="send"
        />
        <el-button type="primary" :icon="Promotion" :loading="ai.sending" @click="send">发送</el-button>
      </div>
      <p class="muted small composer-hint">P0 对话 Run 不接受通用附件；制度文件请由 HR 在知识库上传并完成索引。</p>
    </section>

    <aside class="context-panel h5-hide">
      <div class="panel-head">
        <strong>运行状态说明</strong>
      </div>
      <ul class="state-list">
        <li><StatusTag :meta="AI_RUN_STATUS_META.queued" size="small" /> 已排队，等待模型执行</li>
        <li><StatusTag :meta="AI_RUN_STATUS_META.running" size="small" /> 正在执行工具或生成内容</li>
        <li><StatusTag :meta="AI_RUN_STATUS_META.awaiting_confirmation" size="small" /> 仅发起者可确认</li>
        <li><StatusTag :meta="AI_RUN_STATUS_META.awaiting_approval" size="small" /> 已送审，待 Workflow 决定</li>
        <li><StatusTag :meta="AI_RUN_STATUS_META.succeeded" size="small" /> 用业务回执收束回答</li>
        <li><StatusTag :meta="AI_RUN_STATUS_META.failed" size="small" /> 技术失败，可改用手工表单</li>
      </ul>
      <p class="muted small">
        刷新或断线后从任务中心恢复同一 Run；重复事件按事件 ID 去重，确认令牌只经鉴权连接下发。
      </p>
    </aside>

    <CitationDrawer v-model="citationOpen" :citation="activeCitation" />
  </div>
</template>

<style scoped>
.ai-layout {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr) 240px;
  gap: 16px;
  height: calc(100vh - 96px);
  min-width: 0;
}

.conversation-panel,
.context-panel {
  background: #fff;
  border: 1px solid var(--aihr-border);
  border-radius: var(--aihr-radius);
  padding: 12px;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  overflow: hidden;
}

.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.conversation-list {
  flex: 1;
  min-height: 0;
}

.conversation-item {
  width: 100%;
  text-align: left;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 8px;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  cursor: pointer;
  font: inherit;
  color: inherit;
}

.conversation-item:hover {
  background: #f8fafc;
}

.conversation-item.active {
  background: var(--aihr-primary-soft);
  border-color: #bfdbfe;
}

.conversation-item .title {
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.chat-panel {
  background: #fff;
  border: 1px solid var(--aihr-border);
  border-radius: var(--aihr-radius);
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
}

.chat-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--aihr-border);
}

.messages {
  flex: 1;
  overflow-y: auto;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 0;
}

.message {
  display: flex;
  gap: 8px;
  align-items: flex-start;
}

.message .role {
  flex: 0 0 28px;
  width: 28px;
  height: 28px;
  border-radius: 8px;
  background: #f1f5f9;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.message.user .role {
  background: var(--aihr-primary);
  color: #fff;
}

.bubble {
  background: #f8fafc;
  border-radius: 10px;
  padding: 10px 12px;
  white-space: pre-wrap;
  word-break: break-word;
  max-width: 100%;
}

.message.user .bubble {
  background: var(--aihr-primary-soft);
}

.run-block {
  border: 1px solid var(--aihr-border);
  border-radius: 10px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.citations {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.citation-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.run-result {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.result-head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.welcome {
  margin: auto;
  text-align: center;
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-width: 480px;
}

.examples {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: center;
}

.composer {
  display: flex;
  gap: 8px;
  align-items: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--aihr-border);
}

.compose-error {
  margin: 0 16px;
}

.composer-hint {
  padding: 0 16px 10px;
}

.state-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 13px;
  color: var(--aihr-text-muted);
}

@media (max-width: 1100px) {
  .ai-layout {
    grid-template-columns: 180px minmax(0, 1fr);
    height: auto;
  }

  .context-panel {
    display: none;
  }

  .conversation-panel {
    max-height: calc(100vh - 96px);
  }
}

@media (max-width: 768px) {
  .ai-layout {
    grid-template-columns: minmax(0, 1fr);
    height: auto;
  }

  .conversation-panel {
    max-height: 160px;
  }
}
</style>
