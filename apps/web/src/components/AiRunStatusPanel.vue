<script setup lang="ts">
import { computed } from 'vue'
import { CircleCheck, Loading } from '@element-plus/icons-vue'
import StatusTag from './StatusTag.vue'
import { isRunWriteAllowed, runStatusMeta } from '@/utils/aiRun'
import type { AiRunUiState } from '@/utils/aiRun'
import type { StreamState } from '@/stores/ai'

const props = defineProps<{
  state: AiRunUiState
  streamState: StreamState
  streamError?: string | null
}>()

const meta = computed(() => runStatusMeta(props.state.status))
const writeAllowed = computed(() => isRunWriteAllowed(props.state.status))
const connectionLabel = computed(() => {
  switch (props.streamState) {
    case 'connecting':
      return '正在连接事件流'
    case 'reconnecting':
      return '正在重连'
    case 'error':
      return '事件流中断'
    case 'connected':
      return '已连接'
    default:
      return ''
  }
})
</script>

<template>
  <div class="run-status">
    <div class="status-line">
      <StatusTag :meta="meta" />
      <span v-if="streamState === 'connecting' || streamState === 'reconnecting'" class="muted small">
        {{ connectionLabel }}
      </span>
      <span v-else-if="writeAllowed" class="muted small">写操作已锁定，仅可确认本卡片动作</span>
      <span v-else-if="state.status === 'unknown'" class="muted small">状态更新中，相关写操作已禁用</span>
    </div>
    <p v-if="streamError" class="muted small">{{ streamError }}</p>
    <ul v-if="state.toolSteps.length > 0" class="steps">
      <li v-for="step in state.toolSteps" :key="step.stepId">
        <el-icon :class="step.status">
          <Loading v-if="step.status === 'running'" />
          <CircleCheck v-else />
        </el-icon>
        {{ step.label }}
      </li>
    </ul>
  </div>
</template>

<style scoped>
.run-status {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.status-line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.steps {
  margin: 0;
  padding-left: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 4px;
  color: var(--aihr-text-muted);
  font-size: 13px;
}

.steps li {
  display: flex;
  align-items: center;
  gap: 6px;
}
</style>
