<script setup lang="ts">
defineProps<{
  hasMore: boolean
  loading: boolean
  loaded: boolean
}>()
const emit = defineEmits<{ more: [] }>()
</script>

<template>
  <div class="cursor-pager">
    <el-button v-if="hasMore" :loading="loading" @click="emit('more')">加载更多</el-button>
    <span v-else-if="loaded" class="muted small">没有更多记录了</span>
  </div>
</template>

<style scoped>
.cursor-pager {
  display: flex;
  justify-content: center;
  padding: 8px 0;
}
</style>
