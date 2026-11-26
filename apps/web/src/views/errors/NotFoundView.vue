<script setup lang="ts">
import { useRouter } from 'vue-router'
const router = useRouter()
</script>

<template>
  <section class="card not-found">
    <el-result icon="info" title="页面不存在" sub-title="链接无效、资源不可见或已被移除。">
      <template #extra>
        <el-button type="primary" @click="router.replace('/')">返回首页</el-button>
      </template>
    </el-result>
  </section>
</template>

<style scoped>
.not-found {
  max-width: 640px;
  margin: 48px auto;
  text-align: center;
}
</style>
