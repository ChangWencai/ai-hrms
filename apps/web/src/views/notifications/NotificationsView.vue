<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as notificationsApi from '@/api/notifications'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { NotificationItem } from '@/api/types'

const route = useRoute()
const items = ref<NotificationItem[]>([])
const unreadCount = ref(0)
const unreadOnly = ref(false)
const loading = ref(false)
const localError = ref<ApiError | null>(null)

const tenantId = computed(() => String(route.params.tenantId ?? ''))
const hasUnread = computed(() => unreadCount.value > 0)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const inbox = await notificationsApi.listNotifications(tenantId.value, {
      unreadOnly: unreadOnly.value,
      limit: 50,
    })
    items.value = inbox.items
    unreadCount.value = inbox.unreadCount
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function markRead(item: NotificationItem): Promise<void> {
  if (item.readAt) return
  try {
    const updated = await notificationsApi.markNotificationRead(tenantId.value, item.notificationId)
    item.readAt = updated.readAt
    unreadCount.value = Math.max(0, unreadCount.value - 1)
    if (unreadOnly.value) items.value = items.value.filter((entry) => entry.notificationId !== item.notificationId)
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function markAll(): Promise<void> {
  try {
    const result = await notificationsApi.markAllNotificationsRead(tenantId.value)
    unreadCount.value = 0
    items.value = unreadOnly.value ? [] : items.value.map((item) => ({ ...item, readAt: item.readAt ?? new Date().toISOString() }))
    ElMessage.success(result.updated > 0 ? `已将 ${result.updated} 条通知标记为已读` : '没有未读通知')
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function toggleUnread(): Promise<void> {
  unreadOnly.value = !unreadOnly.value
  await load()
}

onMounted(load)
</script>

<template>
  <div class="notifications-view">
    <PageHeader title="通知中心" description="待办、审批结果与系统通知">
      <template #actions>
        <el-button size="small" :type="unreadOnly ? 'primary' : 'default'" @click="toggleUnread">
          {{ unreadOnly ? '查看全部' : '只看未读' }}
        </el-button>
        <el-button size="small" :disabled="!hasUnread" @click="markAll">全部已读</el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="hasUnread"
      type="info"
      :closable="false"
      show-icon
      :title="`你有 ${unreadCount} 条未读通知`"
      class="notifications-view__alert"
    />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-skeleton v-else-if="loading" :rows="4" animated />

    <EmptyState v-else-if="items.length === 0" :title="unreadOnly ? '没有未读通知' : '暂无通知'" description="新的待办与审批结果会出现在这里。" />

    <ul v-else class="notifications-view__list">
      <li
        v-for="item in items"
        :key="item.notificationId"
        class="notifications-view__item"
        :class="{ 'is-unread': !item.readAt }"
      >
        <div class="notifications-view__head">
          <span class="notifications-view__title">{{ item.title }}</span>
          <el-tag v-if="!item.readAt" size="small" type="danger" effect="plain">未读</el-tag>
          <span class="notifications-view__time">{{ formatDateTime(item.createdAt) }}</span>
        </div>
        <p class="notifications-view__body">{{ item.body }}</p>
        <div class="notifications-view__actions">
          <router-link v-if="item.deepLink" :to="item.deepLink">
            <el-button link type="primary" size="small">查看详情</el-button>
          </router-link>
          <el-button v-if="!item.readAt" link size="small" @click="markRead(item)">标记已读</el-button>
        </div>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.notifications-view__alert {
  margin-bottom: 16px;
}
.notifications-view__list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.notifications-view__item {
  border: 1px solid var(--el-border-color);
  border-radius: 10px;
  padding: 14px 16px;
  background: var(--el-fill-color-blank);
}
.notifications-view__item.is-unread {
  border-color: var(--el-color-primary-light-5);
  box-shadow: 0 0 0 1px var(--el-color-primary-light-8) inset;
}
.notifications-view__head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.notifications-view__title {
  font-weight: 600;
}
.notifications-view__time {
  margin-left: auto;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.notifications-view__body {
  margin: 8px 0;
  color: var(--el-text-color-regular);
}
.notifications-view__actions {
  display: flex;
  gap: 8px;
}
</style>
