<script setup lang="ts">
import { computed } from 'vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import { useSessionStore } from '@/stores/session'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

/**
 * 移动端 H5 导航(PRD 5.2「支持 PC Web 和移动端 H5」)。
 *
 * H5 不复制桌面端的完整菜单,只保留员工日常最高频的五项,以底部标签栏呈现。
 */
const tabs = [
  { label: '工作台', to: '/m', name: 'mobile-home' },
  { label: '请假', to: '/m/leave', name: 'mobile-leave' },
  { label: '考勤', to: '/m/attendance', name: 'mobile-attendance' },
  { label: '工资', to: '/m/payslip', name: 'mobile-payslip' },
  { label: '我的', to: '/m/profile', name: 'mobile-profile' },
]

const activeName = computed(() => String(route.name ?? 'mobile-home'))

function go(to: string): void {
  if (route.path !== to) void router.push(to)
}

async function logout(): Promise<void> {
  await session.logout()
  void router.replace('/login')
}
</script>

<template>
  <div class="m-shell">
    <header class="m-header">
      <div class="m-header__identity">
        <strong>{{ session.displayName || '员工自助' }}</strong>
        <span class="m-header__tenant">{{ session.activeMembership?.tenantName ?? '未选择企业' }}</span>
      </div>
      <button class="m-header__logout" type="button" @click="logout">退出</button>
    </header>

    <main class="m-main">
      <RouterView />
    </main>

    <nav class="m-tabs">
      <button
        v-for="tab in tabs"
        :key="tab.name"
        type="button"
        class="m-tabs__item"
        :class="{ 'm-tabs__item--active': activeName === tab.name }"
        @click="go(tab.to)"
      >
        {{ tab.label }}
      </button>
    </nav>
  </div>
</template>

<style scoped>
.m-shell {
  display: flex;
  flex-direction: column;
  min-height: 100vh;
  background: #f5f6f8;
}

.m-header {
  position: sticky;
  top: 0;
  z-index: 10;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: calc(env(safe-area-inset-top, 0px) + 12px) 16px 12px;
  background: #ffffff;
  border-bottom: 1px solid #eceef2;
}

.m-header__identity {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.m-header__tenant {
  font-size: 12px;
  color: #8a92a6;
}

.m-header__logout {
  padding: 6px 12px;
  font-size: 13px;
  color: #4a5468;
  background: #f2f4f7;
  border: none;
  border-radius: 16px;
}

.m-main {
  flex: 1;
  padding: 12px 12px 76px;
}

.m-tabs {
  position: fixed;
  bottom: 0;
  left: 0;
  right: 0;
  display: flex;
  background: #ffffff;
  border-top: 1px solid #eceef2;
  padding-bottom: env(safe-area-inset-bottom, 0px);
}

.m-tabs__item {
  flex: 1;
  padding: 10px 0 12px;
  font-size: 12px;
  color: #8a92a6;
  background: transparent;
  border: none;
}

.m-tabs__item--active {
  color: #2f6fed;
  font-weight: 600;
}
</style>
