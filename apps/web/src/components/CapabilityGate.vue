<script setup lang="ts">
import { computed } from 'vue'
import { useSessionStore } from '@/stores/session'

const props = defineProps<{
  capability: string | string[]
  /** 无能力时的替代内容；不提供则整块隐藏入口 */
  fallback?: string
}>()

const session = useSessionStore()
const allowed = computed(() => session.can(props.capability))
</script>

<template>
  <slot v-if="allowed" />
  <div v-else-if="fallback" class="capability-fallback">
    <el-alert :title="fallback" type="info" :closable="false" show-icon />
  </div>
</template>

<style scoped>
.capability-fallback {
  min-width: 0;
}
</style>
