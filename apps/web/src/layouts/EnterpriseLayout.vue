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
const primaryItems = computed(() => navItems.value.filter((item) => item.primary))
const moreItems = computed(() => navItems.value.filter((item) => !item.primary))
const pendingCount = computed(() => workflow.pendingCount)
const activeMemberships = computed(() => session.memberships.filter((item) => item.status === 'active'))
const tenantName = computed(() => session.activeMembership?.tenantName ?? '')

/** 命中的一级模块:取匹配路径最长的一项,保证详情页仍停在本模块。 */
const activeModule = computed<NavItem | undefined>(() => {
  const path = route.path
  let best: NavItem | undefined
  let bestLength = -1
  for (const item of navItems.value) {
    for (const target of [item.to, ...(item.children ?? []).map((child) => child.to)]) {
      if ((path === target || path.startsWith(target + '/')) && target.length > bestLength) {
        best = item
        bestLength = target.length
      }
    }
  }
  return best
})

const tabs = computed(() => activeModule.value?.children ?? [])

function isModuleActive(item: NavItem): boolean {
  return activeModule.value?.to === item.to
}

function isTabActive(to: string): boolean {
  return route.path === to || route.path.startsWith(to + '/')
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
  <div class="app-shell">
    <header class="app-bar">
      <div class="app-bar__left">
        <button
          type="button"
          class="app-mobile-trigger"
          aria-label="打开导航"
          @click="drawerOpen = true"
        >
          <el-icon><MenuIcon /></el-icon>
        </button>
        <router-link :to="'/t/' + tenantId" class="app-brand">
          <span class="app-brand__tenant">{{ tenantName }}</span>
          <span class="app-brand__product">AI Native HR</span>
        </router-link>
        <nav class="app-nav" aria-label="主导航">
          <router-link
            v-for="item in primaryItems"
            :key="item.to"
            :to="item.to"
            class="app-nav__item"
            :class="{ 'is-active': isModuleActive(item) }"
          >
            {{ item.label }}
          </router-link>
          <el-dropdown v-if="moreItems.length > 0" trigger="click" placement="bottom-start">
            <button type="button" class="app-nav__item app-nav__more" :class="{ 'is-active': moreItems.some(isModuleActive) }">
              更多
              <el-icon><ArrowDown /></el-icon>
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-for="item in moreItems" :key="item.to" :command="item.to" @click="navigate(item.to)">
                  {{ item.label }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </nav>
      </div>

      <div class="app-bar__right">
        <router-link
          v-if="session.can('workflow.task.read')"
          :to="'/t/' + tenantId + '/workflow/tasks'"
          class="app-todo"
        >
          待办
          <span v-if="pendingCount > 0" class="app-todo__count">{{ pendingCount > 99 ? '99+' : pendingCount }}</span>
        </router-link>

        <el-dropdown v-if="activeMemberships.length > 1" trigger="click" @command="handleTenantCommand">
          <button type="button" class="app-user" aria-label="切换企业">
            <span class="app-user__label app-user__label--full">切换企业</span>
            <span class="app-user__label app-user__label--compact">企业</span>
            <el-icon><ArrowDown /></el-icon>
          </button>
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
          <button type="button" class="app-user">
            <span class="app-user__label app-user__label--name">{{ session.displayName }}</span>
            <el-icon><ArrowDown /></el-icon>
          </button>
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
    </header>

    <div v-if="tabs.length > 0" class="app-tabs">
      <nav class="app-tabs__inner" aria-label="模块内导航">
        <router-link
          v-for="tab in tabs"
          :key="tab.to"
          :to="tab.to"
          class="app-tabs__item"
          :class="{ 'is-active': isTabActive(tab.to) }"
        >
          {{ tab.label }}
        </router-link>
      </nav>
    </div>

    <main class="app-main">
      <section v-if="route.query.welcome === '1' && tenantId" class="app-welcome" aria-labelledby="welcome-title">
        <h2 id="welcome-title">{{ tenantName }}已创建</h2>
        <p>你已进入企业空间。可以先设置组织架构，或邀请同事加入。</p>
        <div class="app-welcome__actions">
          <el-button
            v-if="session.can(['org.department.read', 'org.department.write'])"
            type="primary"
            @click="navigate('/t/' + tenantId + '/org/departments')"
          >
            设置组织架构
          </el-button>
          <el-button v-if="session.can('tenant.member.write')" @click="navigate('/t/' + tenantId + '/settings/members')">
            邀请同事
          </el-button>
          <el-button text @click="router.replace({ query: { ...route.query, welcome: undefined } })">稍后再说</el-button>
        </div>
      </section>
      <router-view />
    </main>

    <el-drawer v-model="drawerOpen" direction="ltr" size="260px" title="导航">
      <div class="drawer-nav">
        <template v-for="item in navItems" :key="item.to">
          <button type="button" class="drawer-link" @click="navigate(item.to)">{{ item.label }}</button>
          <button
            v-for="child in item.children ?? []"
            :key="child.to"
            type="button"
            class="drawer-link drawer-link--child"
            @click="navigate(child.to)"
          >
            {{ child.label }}
          </button>
        </template>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.app-shell {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--ui-bg);
  color: var(--ui-ink);
}

.app-bar {
  position: sticky;
  top: 0;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  height: 56px;
  padding: 0 24px;
  background: var(--ui-surface);
  border-bottom: 1px solid var(--ui-line);
}

.app-bar__left {
  display: flex;
  align-items: center;
  gap: 28px;
  min-width: 0;
}

.app-brand {
  display: flex;
  flex-direction: column;
  line-height: 1.2;
  text-decoration: none;
  color: inherit;
}

.app-brand__tenant {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: 0.01em;
  white-space: nowrap;
}

.app-brand__product {
  font-size: 11px;
  color: var(--ui-ink-soft);
  letter-spacing: 0.06em;
  text-transform: uppercase;
}

.app-nav {
  display: flex;
  align-items: center;
  gap: 4px;
}

.app-nav__item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 56px;
  padding: 0 12px;
  border: 0;
  border-bottom: 2px solid transparent;
  background: none;
  color: var(--ui-ink-soft);
  font-family: inherit;
  font-size: 14px;
  text-decoration: none;
  cursor: pointer;
  white-space: nowrap;
}

.app-nav__item:hover {
  color: var(--ui-ink);
}

.app-nav__item.is-active {
  color: var(--ui-accent);
  font-weight: 600;
  border-bottom-color: var(--ui-accent);
}

.app-nav__more {
  padding-right: 8px;
}

.app-bar__right {
  display: flex;
  align-items: center;
  gap: 16px;
}

.app-todo {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ui-ink-soft);
  font-size: 14px;
  text-decoration: none;
}

.app-todo:hover {
  color: var(--ui-ink);
}

.app-todo__count {
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 9px;
  background: var(--ui-accent);
  color: #fff;
  font-size: 11px;
  line-height: 18px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}

.app-user {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 6px 8px;
  border: 0;
  background: none;
  color: var(--ui-ink-soft);
  font-family: inherit;
  font-size: 14px;
  cursor: pointer;
}

.app-user__label {
  white-space: nowrap;
}

.app-user:hover {
  color: var(--ui-ink);
}

.app-tabs {
  position: sticky;
  top: 56px;
  z-index: 19;
  background: var(--ui-surface);
  border-bottom: 1px solid var(--ui-line);
}

.app-tabs__inner {
  display: flex;
  gap: 20px;
  max-width: 1680px;
  margin: 0 auto;
  padding: 0 32px;
  overflow-x: auto;
}

.app-tabs__item {
  padding: 10px 0;
  border-bottom: 2px solid transparent;
  color: var(--ui-ink-soft);
  font-size: 13px;
  text-decoration: none;
  white-space: nowrap;
}

.app-tabs__item:hover {
  color: var(--ui-ink);
}

.app-tabs__item.is-active {
  color: var(--ui-accent);
  font-weight: 600;
  border-bottom-color: var(--ui-accent);
}

.app-main {
  flex: 1;
  width: 100%;
  /* 宽屏把横向空间给内容:表格更多列、列表与详情并排,而不是居中留白。 */
  max-width: 1680px;
  margin: 0 auto;
  padding: 28px 32px 64px;
}

.app-welcome {
  margin-bottom: 24px;
  padding: 20px 24px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-left: 3px solid var(--ui-accent);
}

.app-welcome h2 {
  margin: 0 0 6px;
  font-size: 18px;
  font-weight: 600;
}

.app-welcome p {
  margin: 0;
  color: var(--ui-ink-soft);
  font-size: 14px;
}

.app-welcome__actions {
  margin-top: 16px;
  display: flex;
  gap: 8px;
}

.app-mobile-trigger {
  display: none;
}

.drawer-nav {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
}

.drawer-link {
  width: 100%;
  min-height: 44px;
  padding: 8px 10px;
  border-radius: 8px;
  border: 0;
  background: none;
  color: var(--ui-ink);
  font-family: inherit;
  font-size: 14px;
  text-align: left;
  cursor: pointer;
  transition: color 160ms ease, background-color 160ms ease;
}

.drawer-link:hover {
  color: var(--ui-accent-deep);
  background: var(--ui-accent-soft);
}

.drawer-link--child {
  padding-left: 14px;
  color: var(--ui-ink-soft);
  font-size: 13px;
}

@media (max-width: 900px) {
  .app-bar {
    height: 52px;
    padding: 0 16px;
  }

  .app-nav {
    display: none;
  }

  .app-bar__left {
    gap: 8px;
  }

  .app-mobile-trigger {
    display: inline-flex;
    flex: 0 0 44px;
    align-items: center;
    justify-content: center;
    width: 44px;
    height: 44px;
    padding: 0;
    border: 0;
    border-radius: 9px;
    background: transparent;
    color: var(--ui-ink-soft);
    cursor: pointer;
    transition: color 160ms ease, background-color 160ms ease;
  }

  .app-mobile-trigger:hover {
    color: var(--ui-accent-deep);
    background: var(--ui-accent-soft);
  }

  .app-tabs {
    top: 52px;
  }

  .app-tabs__inner {
    padding: 0 16px;
  }

  .app-main {
    padding: 20px 16px calc(48px + env(safe-area-inset-bottom, 0px));
  }
}

@media (max-width: 480px) {
  .app-brand {
    min-width: 0;
    max-width: 84px;
  }

  .app-brand__tenant {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .app-brand__product {
    display: none;
  }

  .app-bar__right {
    gap: 8px;
  }

  .app-todo,
  .app-user__label {
    white-space: nowrap;
  }

  .app-user__label--compact {
    display: none;
  }

  .app-user {
    padding: 6px 4px;
  }
}

@media (max-width: 360px) {
  .app-bar {
    gap: 6px;
    padding: 0 12px;
  }

  .app-bar__left {
    flex: 1 1 auto;
    overflow: hidden;
  }

  .app-bar__right {
    flex: 0 0 auto;
    min-width: max-content;
    gap: 6px;
  }

  .app-brand {
    flex: 1 1 auto;
    max-width: none;
  }

  .app-user {
    gap: 2px;
    padding-right: 2px;
    padding-left: 2px;
  }

  .app-user__label--full {
    display: none;
  }

  .app-user__label--compact {
    display: inline;
  }

  .app-user__label--name {
    max-width: 32px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
}
</style>
