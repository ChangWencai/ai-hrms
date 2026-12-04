<script setup lang="ts">
import { computed } from 'vue'
import {
  Bell,
  Calendar,
  CircleCheck,
  CircleClose,
  Clock,
  Document,
  EditPen,
  InfoFilled,
  Loading,
  Lock,
  Promotion,
  RemoveFilled,
  WarningFilled,
} from '@element-plus/icons-vue'
import type { Component } from 'vue'
import type { StatusIcon, StatusMeta, StatusTone } from '@/utils/status'

const props = defineProps<{
  meta: StatusMeta
  size?: 'small' | 'default'
}>()

const ICONS: Record<StatusIcon, Component> = {
  clock: Clock,
  check: CircleCheck,
  close: CircleClose,
  warning: WarningFilled,
  info: InfoFilled,
  loading: Loading,
  edit: EditPen,
  document: Document,
  lock: Lock,
  bell: Bell,
  calendar: Calendar,
  promotion: Promotion,
  remove: RemoveFilled,
}

const TONE_CLASS: Record<StatusTone, string> = {
  primary: 'tone-primary',
  success: 'tone-success',
  warning: 'tone-warning',
  danger: 'tone-danger',
  info: 'tone-info',
  neutral: 'tone-neutral',
}

const iconComponent = computed(() => ICONS[props.meta.icon] ?? InfoFilled)
</script>

<template>
  <span class="status-tag" :class="[TONE_CLASS[meta.tone], size === 'small' ? 'is-small' : '']">
    <el-icon class="status-icon"><component :is="iconComponent" /></el-icon>
    <!-- 文字与图标同时呈现，不只依赖颜色 -->
    <span class="status-label">{{ meta.label }}</span>
  </span>
</template>

<style scoped>
.status-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 12px;
  line-height: 20px;
  white-space: nowrap;
  border: 1px solid transparent;
}

.status-tag.is-small {
  font-size: 12px;
  padding: 0 6px;
}

.status-icon {
  font-size: 13px;
}

.tone-primary {
  color: var(--ui-accent-deep);
  background: var(--ui-accent-soft);
  border-color: #f3c9b8;
}

.tone-success {
  color: #15803d;
  background: #f0fdf4;
  border-color: #bbf7d0;
}

.tone-warning {
  color: #b45309;
  background: #fffbeb;
  border-color: #fde68a;
}

.tone-danger {
  color: #b91c1c;
  background: #fef2f2;
  border-color: #fecaca;
}

.tone-info {
  color: #0e7490;
  background: #ecfeff;
  border-color: #a5f3fc;
}

.tone-neutral {
  color: #4b5563;
  background: #f3f4f6;
  border-color: var(--ui-line);
}
</style>
