<script setup lang="ts">
import { onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useSessionStore } from '@/stores/session'
import { enterpriseLanding } from '@/router/landing'

const router = useRouter()
const session = useSessionStore()

onMounted(async () => {
  const tenantId = session.tenantId
  if (tenantId) await router.replace(enterpriseLanding(session, tenantId))
  else await router.replace('/select-tenant')
})
</script>

<template>
  <div class="page">
    <el-skeleton :rows="3" animated />
  </div>
</template>
