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
      <div class="platform-actions">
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
      </div>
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
  --platform-header: var(--ui-bar);
  --platform-header-hover: #26272a;
  --platform-header-muted: #b9bcc1;
  min-height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--ui-bg);
}

.platform-header {
  display: flex;
  align-items: center;
  gap: 16px;
  min-height: 64px;
  padding: 10px 20px;
  background: var(--platform-header);
  color: #f2f4f7;
  flex-wrap: wrap;
  box-shadow: 0 1px 2px rgb(16 24 40 / 12%);
}

.brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

.badge {
  color: #ffd9cb;
  background: rgb(228 87 46 / 20%);
  border: 1px solid rgb(228 87 46 / 32%);
  border-radius: 6px;
  padding: 3px 8px;
  font-size: 12px;
  font-weight: 600;
}

.links {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
}

.platform-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.link {
  display: inline-flex;
  align-items: center;
  min-height: 40px;
  padding: 0 12px;
  color: var(--platform-header-muted);
  border: 1px solid transparent;
  border-radius: 8px;
  font-size: 14px;
  font-weight: 500;
  transition: color 160ms ease, background-color 160ms ease, border-color 160ms ease;
}

.link:hover {
  color: #ffffff;
  background: var(--platform-header-hover);
}

.link.active {
  color: #ffffff;
  background: rgb(37 99 235 / 20%);
  border-color: rgb(147 197 253 / 25%);
}

.platform-header :deep(.el-button) {
  min-height: 40px;
  color: #e4e7ec;
  border-radius: 8px;
}

.platform-header :deep(.el-button:hover),
.platform-header :deep(.el-button:focus-visible) {
  color: #ffffff;
  background: var(--platform-header-hover);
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

@media (max-width: 640px) {
  .platform-header {
    gap: 8px;
    padding: 10px 12px;
  }

  .brand {
    flex: 1 1 100%;
  }

  .links {
    order: 1;
    flex: 1 1 auto;
    margin-left: 0;
  }

  .platform-actions {
    order: 2;
    justify-content: flex-end;
  }

  .link {
    min-height: 44px;
    padding-inline: 10px;
  }

  .platform-header :deep(.el-button) {
    min-height: 44px;
  }

  .platform-main {
    padding: 12px;
  }
}
</style>
