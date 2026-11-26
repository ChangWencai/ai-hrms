<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import StatusTag from './StatusTag.vue'
import { formatDateTime } from '@/utils/format'
import type { AiConfirmation } from '@/api/types'

const props = defineProps<{
  confirmation: AiConfirmation
  submitting: boolean
  disabled?: boolean
}>()

const emit = defineEmits<{
  confirm: []
  reject: []
}>()

const router = useRouter()

const expiresText = computed(() => {
  if (props.confirmation.expired) return '确认卡已过期，请重新预览'
  return '有效期至 ' + formatDateTime(props.confirmation.expiresAt)
})

const expired = computed(() => props.confirmation.expired)
function openManualForm(): void {
  void router.push('/self/leave/new')
}
</script>

<template>
  <div class="confirmation-card" :class="{ expired }">
    <div class="card-head">
      <div>
        <p class="field-label">待我确认</p>
        <h3>{{ confirmation.title }}</h3>
      </div>
      <StatusTag :meta="{ label: expired ? '已过期' : '待确认', tone: expired ? 'neutral' : 'warning', icon: 'bell' }" />
    </div>

    <dl class="params">
      <div v-for="item in confirmation.parameters" :key="item.label" class="param">
        <dt>{{ item.label }}</dt>
        <dd>{{ item.value }}</dd>
      </div>
    </dl>

    <p class="impact">业务影响：{{ confirmation.impact }}</p>
    <p class="muted small">
      Tool：<span class="mono">{{ confirmation.toolName }}</span> · {{ expiresText }}
    </p>

    <div class="actions">
      <!-- 主动作写明具体动作，不写“确定” -->
      <el-button type="primary" :loading="submitting" :disabled="expired || disabled" @click="emit('confirm')">
        确认提交请假
      </el-button>
      <el-button :disabled="submitting" @click="emit('reject')">拒绝本次操作</el-button>
      <el-button text @click="openManualForm">改用手工表单</el-button>
    </div>
    <p class="muted small">
      确认只授权提交本卡展示的动作，不能代替审批人在 Workflow 待办中的决定。修改参数需重新预览并获取新卡。
    </p>
  </div>
</template>

<style scoped>
.confirmation-card {
  border: 1px solid #fcd34d;
  background: #fffbeb;
  border-radius: var(--aihr-radius);
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.confirmation-card.expired {
  border-color: var(--aihr-border);
  background: #f8fafc;
}

.card-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
}

.card-head h3 {
  font-size: 16px;
}

.params {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 8px 16px;
  margin: 0;
}

.param dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.param dd {
  margin: 0;
  font-weight: 600;
}

.impact {
  font-size: 14px;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

@media (max-width: 768px) {
  .actions :deep(.el-button) {
    flex: 1 1 100%;
    margin-left: 0;
  }
}
</style>
