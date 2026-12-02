<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as settingsApi from '@/api/notificationSettings'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { NotificationCategory } from '@/api/notificationSettings'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const categories = ref<NotificationCategory[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await settingsApi.getNotificationSettings(tenantId.value)
    categories.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 切换后立即保存,失败则回滚开关状态。 */
async function toggle(category: NotificationCategory): Promise<void> {
  const previous = category.enabled
  category.enabled = !previous
  saving.value = true
  localError.value = null
  try {
    const result = await settingsApi.updateNotificationSettings(tenantId.value, [
      { categoryCode: category.categoryCode, enabled: category.enabled },
    ])
    categories.value = result.items
    ElMessage.success('通知配置已保存')
  } catch (error) {
    category.enabled = previous
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="notification-settings-view">
    <PageHeader title="通知配置" description="按类别控制站内通知是否投递；关闭后该类通知不再产生。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="3" animated />

    <el-card v-else shadow="never">
      <el-empty v-if="categories.length === 0" description="暂无通知类别" :image-size="72" />
      <template v-else>
        <el-table class="notification-settings-view__desktop" :data="categories" size="small">
          <el-table-column prop="label" label="类别" width="180" />
          <el-table-column prop="description" label="说明" />
          <el-table-column label="启用" width="110">
            <template #default="{ row }">
              <el-switch
                :model-value="row.enabled"
                :loading="saving"
                :aria-label="`启用${row.label}`"
                @change="toggle(row)"
              />
            </template>
          </el-table-column>
        </el-table>

        <div class="notification-settings-view__mobile">
          <article v-for="category in categories" :key="category.categoryCode" class="notification-category">
            <div class="notification-category__head">
              <strong>{{ category.label }}</strong>
              <el-switch
                :model-value="category.enabled"
                :loading="saving"
                :aria-label="`启用${category.label}`"
                @change="toggle(category)"
              />
            </div>
            <p>{{ category.description }}</p>
          </article>
        </div>
      </template>
    </el-card>
  </div>
</template>

<style scoped>
.notification-settings-view__mobile {
  display: none;
}

.notification-category {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 14px 0;
  border-bottom: 1px solid var(--ui-line);
}

.notification-category:first-child {
  padding-top: 0;
}

.notification-category:last-child {
  padding-bottom: 0;
  border-bottom: 0;
}

.notification-category__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  color: var(--ui-ink);
  font-size: 14px;
}

.notification-category p {
  margin: 0;
  color: var(--ui-ink-soft);
  font-size: 13px;
  line-height: 1.6;
}

@media (max-width: 768px) {
  .notification-settings-view__desktop {
    display: none;
  }

  .notification-settings-view__mobile {
    display: flex;
    flex-direction: column;
  }
}
</style>
