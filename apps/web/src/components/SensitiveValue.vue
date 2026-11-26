<script setup lang="ts">
import { Lock } from '@element-plus/icons-vue'
import type { MaskedField } from '@/api/types'

const props = defineProps<{
  field: MaskedField | null | undefined
  label?: string
  emptyText?: string
}>()

const empty = props.emptyText ?? '当前视图不可见'
</script>

<template>
  <span class="sensitive">
    <template v-if="!field || field.value === null">
      <span class="muted">{{ empty }}</span>
    </template>
    <template v-else>
      <span class="value">{{ field.value }}</span>
      <span v-if="field.masked" class="masked-hint" :title="'该字段已按字段策略脱敏'">
        <el-icon><Lock /></el-icon>
        已脱敏
      </span>
    </template>
  </span>
</template>

<style scoped>
.sensitive {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.value {
  word-break: break-all;
}
</style>
