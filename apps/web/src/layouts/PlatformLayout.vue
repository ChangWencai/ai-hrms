<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useSessionStore } from '@/stores/session'
import { enterpriseLanding } from '@/router/landing'
import { ElMessage } from 'element-plus'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const active = computed(() => route.path)
const links = computed(() => [
  { to: '/platform/tenants', label: '租户' },
  ...(session.canPlatform('platform.usage.read') ? [{ to: '/platform/usage', label: '资源用量' }] : []),
])
const memberships = computed(() => session.memberships.filter(({ status }) => status === 'active'))
const switching = ref(false)

async function enterTenant(tenantId: string): Promise<void> {
  if (switching.value) return
  switching.value = true
  try {
    if (await session.switchTenant(tenantId)) await router.replace(enterpriseLanding(session, tenantId))
    else ElMessage.error(session.error?.userMessage ?? '无法切换到该企业。')
  } finally {
    switching.value = false
  }
}

async function logout(): Promise<void> {
  await session.logout()
  await router.replace('/login')
}
</script>

<template>
  <div class="platform-shell">
    <header class="platform-header">
      <div class="brand">
        <span class="badge">平台</span>
        <strong>SaaS 运营</strong>
      </div>
      <nav class="links">
        <router-link v-for="link in links" :key="link.to" :to="link.to" class="link" :class="{ active: active === link.to }">
          {{ link.label }}
        </router-link>
      </nav>
      <el-dropdown v-if="memberships.length" :disabled="switching" @command="enterTenant">
        <el-button text>进入企业</el-button>
        <template #dropdown>
          <el-dropdown-menu>
            <el-dropdown-item v-for="member in memberships" :key="member.membershipId" :command="member.tenantId">
              {{ member.tenantName }}
            </el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
      <el-button text @click="logout">退出</el-button>
    </header>
    <main class="platform-main">
      <p class="muted small platform-note">
        平台身份不携带企业人事权限；若同时是企业成员，需通过该成员身份进入企业空间。
      </p>
      <router-view />
    </main>
  </div>
</template>

<style scoped>
.platform-shell {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  background: #f8fafc;
}

.platform-header {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 12px 20px;
  background: #0f172a;
  color: #e2e8f0;
  flex-wrap: wrap;
}

.brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

.badge {
  background: #334155;
  border-radius: 6px;
  padding: 2px 8px;
  font-size: 12px;
}

.links {
  display: flex;
  gap: 8px;
  margin-left: auto;
}

.link {
  color: #cbd5e1;
  padding: 4px 10px;
  border-radius: 8px;
}

.link.active {
  background: #1e293b;
  color: #fff;
}

.platform-main {
  width: 100%;
  max-width: 1080px;
  margin: 0 auto;
  padding: 16px;
  min-width: 0;
}

.platform-note {
  margin-bottom: 12px;
}
</style>
