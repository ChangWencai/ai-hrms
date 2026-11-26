<script setup lang="ts">
defineProps<{
  description: string
  actionLabel?: string
}>()
const emit = defineEmits<{ action: [] }>()
</script>

<template>
  <div class="empty-state">
    <el-empty :description="description" :image-size="72">
      <el-button v-if="actionLabel" type="primary" plain @click="emit('action')">{{ actionLabel }}</el-button>
    </el-empty>
  </div>
</template>
