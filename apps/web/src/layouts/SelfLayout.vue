<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { House, List, Document, User } from '@element-plus/icons-vue'
import { useSessionStore } from '@/stores/session'
import { selfNav } from '@/router/nav'
import { canAccess } from '@/utils/permissions'
import type { NavItem } from '@/utils/permissions'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const visibleNav = computed(() => selfNav.filter((item) => canAccess(session.capabilities, item.capability)))
const activePath = computed(() => {
  if (route.path === '/self') return '/self'
  const matched = selfNav.find((item) => item.to !== '/self' && route.path.startsWith(item.to))
  return matched?.to ?? '/self'
})
const icons: Record<string, unknown> = { home: House, document: Document, checklist: List, user: User }

function go(item: NavItem): void {
  void router.push(item.to)
}
</script>

<template>
  <div class="self-shell">
    <header class="self-header">
      <div class="self-header-inner">
        <div class="identity">
          <strong>{{ session.displayName || '员工自助' }}</strong>
          <span class="muted small">{{ session.activeMembership?.tenantName ?? '未选择企业' }}</span>
        </div>
        <el-dropdown trigger="click" @command="(command: string) => command === 'logout' ? session.logout().then(() => router.replace('/login')) : router.push(command)">
          <el-button text>我的</el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="/self/profile">我的档案</el-dropdown-item>
              <el-dropdown-item command="/self/preferences">AI 偏好</el-dropdown-item>
              <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </header>

    <main class="self-main">
      <router-view />
    </main>

    <nav class="self-nav h5-only" aria-label="员工自助主导航">
      <button
        v-for="item in visibleNav"
        :key="item.to"
        class="nav-item"
        :class="{ active: activePath === item.to }"
        type="button"
        @click="go(item)"
      >
        <el-icon><component :is="icons[item.icon ?? 'home']" /></el-icon>
        <span>{{ item.label }}</span>
      </button>
    </nav>

    <nav class="self-tabs h5-hide" aria-label="员工自助主导航">
      <button
        v-for="item in visibleNav"
        :key="item.to"
        class="tab-item"
        :class="{ active: activePath === item.to }"
        type="button"
        @click="go(item)"
      >
        {{ item.label }}
      </button>
    </nav>
  </div>
</template>

<style scoped>
.self-shell {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--ui-bg);
}

.self-header {
  background: var(--ui-surface);
  border-bottom: 1px solid var(--ui-line);
  position: sticky;
  top: 0;
  z-index: 10;
}

.self-header-inner {
  max-width: 880px;
  margin: 0 auto;
  padding: 12px 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.identity {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.self-main {
  flex: 1;
  width: 100%;
  max-width: 880px;
  margin: 0 auto;
  padding: 16px;
  min-width: 0;
}

.self-tabs {
  display: flex;
  justify-content: center;
  gap: 8px;
  padding: 8px 16px 20px;
}

.tab-item {
  min-height: 44px;
  border: 1px solid var(--ui-line);
  background: var(--ui-surface);
  border-radius: 999px;
  padding: 6px 16px;
  font-size: 14px;
  color: var(--ui-ink);
  cursor: pointer;
  transition: color 160ms ease, background-color 160ms ease, border-color 160ms ease;
}

.tab-item:hover {
  border-color: #f3c9b8;
  color: var(--ui-accent-deep);
  background: var(--ui-accent-soft);
}

.tab-item.active {
  border-color: var(--ui-accent);
  color: var(--ui-accent-deep);
  background: var(--ui-accent-soft);
}

.self-nav {
  position: sticky;
  bottom: 0;
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  background: var(--ui-surface);
  border-top: 1px solid var(--ui-line);
  padding: 6px 0 calc(6px + env(safe-area-inset-bottom));
  z-index: 20;
}

.nav-item {
  border: none;
  background: transparent;
  display: flex;
  min-height: 44px;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  padding: 6px 0;
  font-size: 12px;
  color: var(--ui-ink-soft);
  cursor: pointer;
  transition: color 160ms ease, background-color 160ms ease;
}

.nav-item:hover {
  color: var(--ui-accent-deep);
  background: var(--ui-accent-soft);
}

.nav-item.active {
  color: var(--ui-accent);
  font-weight: 600;
}

@media (max-width: 768px) {
  .self-main {
    padding: 12px;
    padding-bottom: 24px;
  }
}
</style>
