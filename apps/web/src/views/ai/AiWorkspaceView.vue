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

/** 状态条的一句话说明:替换原来占据整列的图例。 */
const runStripText = computed(() => {
  switch (ai.runState?.status) {
    case 'queued':
      return '已排队，等待模型执行'
    case 'running':
      return '正在执行工具或生成回答'
    case 'awaiting_confirmation':
      return '等你确认这次写入'
    case 'awaiting_approval':
      return '已送审，等待审批结果'
    case 'succeeded':
      return '已完成'
    case 'failed':
      return '技术失败，可改用手工表单'
    case 'rejected':
      return '已拒绝，或审批未通过'
    case 'cancelled':
      return '已停止'
    default:
      return ''
  }
})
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
  if (!session.can('ai.use')) {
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

      <div v-if="ai.runState && runMeta" class="run-strip">
        <StatusTag :meta="runMeta" size="small" />
        <span class="run-strip__text">{{ runStripText }}</span>
      </div>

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

    <aside class="context-panel">
      <div class="context-panel__head">本次运行</div>
      <template v-if="ai.runState">
        <AiRunStatusPanel :state="ai.runState" :stream-state="ai.streamState" :stream-error="ai.streamError" />
        <div v-if="citations.length > 0" class="context-citations">
          <div class="context-panel__head">引用来源</div>
          <button
            v-for="citation in citations"
            :key="citation.citationId"
            type="button"
            class="context-citation"
            @click="openCitation(citation)"
          >
            {{ citation.title }}
            <span v-if="citation.section">{{ citation.section }}</span>
          </button>
        </div>
      </template>
      <p v-else class="context-panel__empty">提问后，这里显示工具步骤、引用和运行状态。</p>
    </aside>

    <CitationDrawer v-model="citationOpen" :citation="activeCitation" />
  </div>
</template>

<style scoped>
.run-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
  padding: 6px 10px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
  background: var(--ui-surface);
}

.run-strip__text {
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.ai-layout {
  display: grid;
  grid-template-columns: 248px minmax(0, 1fr);
  gap: 20px;
  height: calc(100vh - 132px);
  min-width: 0;
}

.conversation-panel {
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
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
  background: #f1efeb;
  border-color: var(--ui-line-strong);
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
  padding: 24px 24px 16px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-height: 0;
  /* 消息少时贴底,避免整块空白堆在对话区中部。 */
  justify-content: flex-end;
}

.message {
  display: flex;
  gap: 8px;
  align-items: flex-start;
}

.message .role {
  flex: 0 0 24px;
  width: 24px;
  height: 24px;
  border-radius: 4px;
  background: #ecebe7;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.message.user .role {
  background: var(--ui-ink);
  color: #fff;
}

.bubble {
  padding: 2px 0;
  white-space: pre-wrap;
  word-break: break-word;
  max-width: 68ch;
  font-size: 15px;
  line-height: 1.75;
}

.message.user .bubble {
  max-width: 60ch;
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

/* 宽屏:把横向空间用于上下文(运行状态与引用),不让对话区独自拉长留白。 */
@media (min-width: 1400px) {
  .ai-layout {
    grid-template-columns: 248px minmax(0, 1fr) 320px;
  }

  .run-strip {
    display: none;
  }
}

.context-panel {
  display: none;
}

@media (min-width: 1400px) {
  .context-panel {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-line);
    border-radius: var(--ui-radius);
    overflow: auto;
  }
}

.context-panel__head {
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--ui-ink-soft);
}

.context-panel__empty {
  margin: 0;
  font-size: 13px;
  line-height: 1.7;
  color: var(--ui-ink-faint);
}

.context-citations {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 12px;
  border-top: 1px solid var(--ui-line);
}

.context-citation {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 10px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
  background: none;
  color: var(--ui-ink);
  font-family: inherit;
  font-size: 13px;
  text-align: left;
  cursor: pointer;
}

.context-citation:hover {
  border-color: var(--ui-line-strong);
  background: #f7f6f3;
}

.context-citation span {
  color: var(--ui-ink-soft);
  font-size: 12px;
}

@media (max-width: 1100px) {
  .ai-layout {
    grid-template-columns: 180px minmax(0, 1fr);
    height: auto;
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
