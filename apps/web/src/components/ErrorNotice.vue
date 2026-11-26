<script setup lang="ts">
import { computed } from 'vue'
import { versionConflictMessage } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'

const props = defineProps<{
  error: ApiError | null
  onRetry?: () => void
}>()

const message = computed(() => {
  if (!props.error) return ''
  return props.error.isVersionConflict ? versionConflictMessage(props.error) : props.error.userMessage
})

const fieldErrors = computed(() => props.error?.fieldErrors ?? [])
const canRetry = computed(() => {
  if (!props.error) return false
  return props.error.isRetryable || props.error.kind === 'stale_response'
})
</script>

<template>
  <div v-if="error" class="error-notice">
    <el-alert :title="message" type="error" :closable="false" show-icon>
      <template v-if="fieldErrors.length > 0" #default>
        <ul class="field-errors">
          <li v-for="item in fieldErrors" :key="item.field + item.code">{{ item.message }}</li>
        </ul>
      </template>
    </el-alert>
    <div class="error-actions">
      <el-button v-if="canRetry && onRetry" size="small" @click="onRetry">重试</el-button>
      <span v-if="error.traceId" class="mono muted">traceId: {{ error.traceId }}</span>
    </div>
  </div>
</template>

<style scoped>
.error-notice {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.field-errors {
  margin: 6px 0 0;
  padding-left: 18px;
}

.error-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}
</style>
