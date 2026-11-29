<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as integrationApi from '@/api/integration'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import EmptyState from '@/components/EmptyState.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))

/**
 * 外部系统集成(PRD P2「外部系统集成」)。
 *
 * 租户在此配置出站 Webhook:指定回调地址与关注的事件类型,平台在事件发布后
 * 主动推送;请求体附带 HMAC-SHA256 签名,便于接收方校验来源。
 */
const subscriptions = ref<integrationApi.WebhookSubscription[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const form = ref({ name: '', targetUrl: '', secret: '', eventTypes: 'attendance.*' })

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await integrationApi.listWebhookSubscriptions(tenantId.value)
    subscriptions.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

function openDialog(): void {
  form.value = { name: '', targetUrl: '', secret: '', eventTypes: 'attendance.*' }
  dialogVisible.value = true
}

async function submit(): Promise<void> {
  if (saving.value) return
  const secret = form.value.secret.trim()
  if (!secret) {
    ElMessage.warning('请填写签名密钥')
    return
  }
  const eventTypes = form.value.eventTypes
    .split(',')
    .map((item) => item.trim())
    .filter((item) => item.length > 0)
  if (eventTypes.length === 0) {
    ElMessage.warning('请至少填写一个事件类型')
    return
  }
  saving.value = true
  localError.value = null
  try {
    await integrationApi.createWebhookSubscription(tenantId.value, {
      name: form.value.name,
      targetUrl: form.value.targetUrl,
      secret,
      eventTypes,
    })
    ElMessage.success('订阅已创建')
    dialogVisible.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

async function remove(item: integrationApi.WebhookSubscription): Promise<void> {
  try {
    await ElMessageBox.confirm('确认删除订阅「' + item.name + '」？删除后不再推送事件。', '删除订阅', {
      type: 'warning',
    })
  } catch {
    return
  }
  try {
    await integrationApi.deleteWebhookSubscription(tenantId.value, item.subscriptionId)
    ElMessage.success('已删除')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

function statusTag(status?: string): string {
  if (status === 'succeeded') return '成功'
  if (status === 'failed') return '失败'
  return '未投递'
}

onMounted(load)
</script>

<template>
  <div class="integration-view">
    <PageHeader
      title="外部系统集成"
      description="平台将业务事件推送到已获准的 HTTPS 地址。接收方使用签名密钥校验请求。"
    />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never">
      <template #header>
        <div class="integration-view__header">
          <span>订阅列表</span>
          <el-button type="primary" size="small" @click="openDialog">新建订阅</el-button>
        </div>
      </template>

      <el-skeleton v-if="loading" :rows="3" animated />
      <EmptyState
        v-else-if="subscriptions.length === 0"
        title="还没有订阅"
        description="创建订阅后，平台会把关注的事件推送到你的回调地址。"
      />
      <el-table v-else :data="subscriptions" size="small">
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="targetUrl" label="回调地址" min-width="240" show-overflow-tooltip />
        <el-table-column label="事件类型" min-width="180">
          <template #default="{ row }">
            <el-tag v-for="type in row.eventTypes" :key="type" size="small" class="integration-view__tag">{{ type }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="最近投递" width="130">
          <template #default="{ row }">
            <span :class="{ 'text-danger': row.lastStatus === 'failed' }">{{ statusTag(row.lastStatus) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90">
          <template #default="{ row }">
            <el-button link type="danger" size="small" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" title="新建订阅" width="520px">
      <el-form label-width="92px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="如：考勤事件推送" />
        </el-form-item>
        <el-form-item label="回调地址" required>
          <el-input v-model="form.targetUrl" placeholder="https://your-system.example/hooks/hrms" />
        </el-form-item>
        <el-form-item label="签名密钥" required>
          <el-input v-model="form.secret" placeholder="用于生成签名" show-password />
        </el-form-item>
        <el-form-item label="事件类型" required>
          <el-input v-model="form.eventTypes" placeholder="多个用逗号分隔，支持 domain.* 与 *" />
        </el-form-item>
      </el-form>
      <p class="muted small">
        平台只推送已发布的事件；投递失败会记录失败原因并保留游标，下一轮重试同一事件。
      </p>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submit">创建</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.integration-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.integration-view__tag {
  margin-right: 4px;
}

.text-danger {
  color: #b42318;
}
</style>
