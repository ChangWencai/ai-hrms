<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowDown, Menu as MenuIcon } from '@element-plus/icons-vue'
import { useSessionStore } from '@/stores/session'
import { useWorkflowStore } from '@/stores/workflow'
import { enterpriseNav } from '@/router/nav'
import { filterNavItems } from '@/utils/permissions'
import { enterpriseLanding } from '@/router/landing'
import type { NavItem } from '@/utils/permissions'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const workflow = useWorkflowStore()
const drawerOpen = ref(false)

const tenantId = computed(() => session.tenantId ?? '')
const navItems = computed<NavItem[]>(() =>
  tenantId.value ? filterNavItems(enterpriseNav(tenantId.value), session.capabilities) : [],
)
const activeMenu = computed(() => route.path)
const pendingCount = computed(() => workflow.pendingCount)
const activeMemberships = computed(() => session.memberships.filter((item) => item.status === 'active'))

const breadcrumbs = computed(() => {
  const items = route.matched
    .filter((record) => Boolean(record.meta.title))
    .map((record) => ({ title: record.meta.title as string, path: record.path }))
  if (items.length === 0) return [{ title: '企业空间', path: route.path }]
  return items
})

function isGroupActive(item: NavItem): boolean {
  if (route.path === item.to) return true
  return (item.children ?? []).some((child) => route.path.startsWith(child.to))
}

function navigate(to: string): void {
  drawerOpen.value = false
  void router.push(to)
}

async function handleTenantCommand(nextTenantId: string): Promise<void> {
  if (nextTenantId === tenantId.value) return
  const switched = await session.switchTenant(nextTenantId)
  if (switched) {
    await router.push(enterpriseLanding(session, nextTenantId))
    if (session.can('workflow.task.read')) void workflow.loadPending(nextTenantId)
  } else {
    await router.push('/select-tenant')
  }
}

async function handleUserCommand(command: string): Promise<void> {
  if (command === 'logout') {
    await session.logout()
    await router.replace('/login')
    return
  }
  await router.push(command)
}

function loadPending(): void {
  if (tenantId.value && session.can('workflow.task.read')) void workflow.loadPending(tenantId.value)
}

onMounted(loadPending)
watch(tenantId, loadPending)
</script>

<template>
  <el-container class="enterprise-shell">
    <el-aside class="sidebar h5-hide" width="232px">
      <div class="brand">
        <span class="brand-mark">AI</span>
        <div class="brand-text">
          <strong>AI Native HR</strong>
          <span class="muted small">{{ session.activeMembership?.tenantName }}</span>
        </div>
      </div>
      <el-menu :default-active="activeMenu" class="side-menu" router>
        <template v-for="item in navItems" :key="item.to">
          <el-sub-menu v-if="item.children && item.children.length > 0" :index="item.to" :class="{ 'is-group-active': isGroupActive(item) }">
            <template #title>
              <span>{{ item.label }}</span>
            </template>
            <el-menu-item v-for="child in item.children" :key="child.to" :index="child.to">
              {{ child.label }}
            </el-menu-item>
          </el-sub-menu>
          <el-menu-item v-else :index="item.to">{{ item.label }}</el-menu-item>
        </template>
      </el-menu>
    </el-aside>

    <el-container class="workspace">
      <el-header class="topbar">
        <div class="topbar-left">
          <el-button class="menu-button h5-only" text :icon="MenuIcon" aria-label="打开导航" @click="drawerOpen = true" />
          <el-breadcrumb separator="/">
            <el-breadcrumb-item v-for="item in breadcrumbs" :key="item.path">{{ item.title }}</el-breadcrumb-item>
          </el-breadcrumb>
        </div>
        <div class="topbar-right">
          <router-link v-if="session.can('workflow.task.read')" :to="'/t/' + tenantId + '/workflow/tasks'" class="todo-link">
            <el-badge :value="pendingCount" :hidden="pendingCount === 0" :max="99">
              <el-button text>我的待办</el-button>
            </el-badge>
          </router-link>
          <el-dropdown v-if="activeMemberships.length > 1" trigger="click" @command="handleTenantCommand">
            <el-button text>
              切换企业
              <el-icon><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item
                  v-for="item in activeMemberships"
                  :key="item.tenantId"
                  :command="item.tenantId"
                  :disabled="item.tenantId === tenantId"
                >
                  {{ item.tenantName }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <el-dropdown trigger="click" @command="handleUserCommand">
            <el-button text>
              {{ session.displayName }}
              <el-icon><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="/self">员工自助</el-dropdown-item>
                <el-dropdown-item command="/self/profile">个人中心</el-dropdown-item>
                <el-dropdown-item command="/self/preferences">AI 偏好</el-dropdown-item>
                <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </el-header>

      <el-main class="main">
        <section v-if="route.query.welcome === '1' && tenantId" class="card welcome-card" aria-labelledby="welcome-title">
          <h2 id="welcome-title">{{ session.activeMembership?.tenantName }}已创建</h2>
          <p>你已进入企业空间。可以先设置组织架构，或邀请同事加入。</p>
          <div class="welcome-actions">
            <el-button v-if="session.can(['org.department.read', 'org.department.write'])" type="primary" @click="navigate('/t/' + tenantId + '/org/departments')">设置组织架构</el-button>
            <el-button v-if="session.can('tenant.member.write')" @click="navigate('/t/' + tenantId + '/settings/members')">邀请同事</el-button>
            <el-button text @click="router.replace({ query: { ...route.query, welcome: undefined } })">稍后再说</el-button>
          </div>
        </section>
        <router-view />
      </el-main>
    </el-container>

    <el-drawer v-model="drawerOpen" direction="ltr" size="260px" title="导航">
      <div class="drawer-nav">
        <template v-for="item in navItems" :key="item.to">
          <el-button v-if="!item.children || item.children.length === 0" text class="drawer-link" @click="navigate(item.to)">
            {{ item.label }}
          </el-button>
          <div v-else class="drawer-group">
            <p class="field-label">{{ item.label }}</p>
            <el-button v-for="child in item.children" :key="child.to" text class="drawer-link" @click="navigate(child.to)">
              {{ child.label }}
            </el-button>
          </div>
        </template>
      </div>
    </el-drawer>
  </el-container>
</template>

<style scoped>
.welcome-card { margin-bottom: 16px; }
.welcome-card h2 { font-size: 20px; margin: 0; }
.welcome-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.welcome-actions .el-button { margin: 0; }

.enterprise-shell {
  min-height: 100vh;
  background: var(--aihr-bg);
}

.sidebar {
  background: #0f172a;
  color: #e2e8f0;
  display: flex;
  flex-direction: column;
  min-height: 100vh;
  position: sticky;
  top: 0;
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 16px;
}

.brand-mark {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  background: var(--aihr-primary);
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
}

.brand-text {
  display: flex;
  flex-direction: column;
  color: #f8fafc;
  min-width: 0;
}

.side-menu {
  border-right: none;
  background: transparent;
  --el-menu-bg-color: transparent;
  --el-menu-text-color: #cbd5e1;
  --el-menu-hover-bg-color: #1e293b;
  --el-menu-active-color: #ffffff;
  flex: 1;
}

:deep(.el-menu-item),
:deep(.el-sub-menu__title) {
  color: #cbd5e1;
}

:deep(.el-menu-item.is-active) {
  background: #1e293b;
  color: #fff;
  font-weight: 600;
}

.workspace {
  min-width: 0;
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  background: #fff;
  border-bottom: 1px solid var(--aihr-border);
  height: 56px;
  min-width: 0;
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.topbar-left {
  flex: 1;
  overflow: hidden;
}

.todo-link {
  display: inline-flex;
  align-items: center;
}

.main {
  padding: 20px;
  min-width: 0;
  overflow-x: hidden;
}

.drawer-nav {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
}

.drawer-link {
  justify-content: flex-start;
}

.drawer-group {
  width: 100%;
  padding: 8px 0;
}

@media (max-width: 768px) {
  .main {
    padding: 12px;
  }

  .topbar {
    padding: 0 8px;
  }
}
</style>