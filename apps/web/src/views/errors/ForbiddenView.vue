<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useSessionStore } from '@/stores/session'
import { defaultLanding } from '@/router/landing'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const reasonText = computed(() => {
  if (route.query.reason === 'platform') return '该页面只允许平台身份访问；平台身份不携带企业人事权限。'
  return '当前成员没有访问该页面的能力。导航、深链守卫和按钮使用同一份服务端能力快照。'
})
</script>

<template>
  <section class="card forbidden">
    <el-result icon="warning" title="无权限访问" :sub-title="reasonText">
      <template #extra>
        <div class="inline-actions">
          <el-button type="primary" @click="router.replace(defaultLanding(session))">返回可访问首页</el-button>
          <el-button v-if="!session.isAuthenticated" @click="router.replace('/login')">去登录</el-button>
        </div>
      </template>
    </el-result>
    <p class="muted small">
      直接打开受限路由时先校验能力再取数；无权限页面不会回显已失效的企业、成员或资源信息。
    </p>
  </section>
</template>

<style scoped>
.forbidden {
  max-width: 640px;
  margin: 48px auto;
  text-align: center;
}
</style>
