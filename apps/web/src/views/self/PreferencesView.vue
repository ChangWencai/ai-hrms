<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as aiApi from '@/api/ai'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { AiMemory } from '@/api/types'

const session = useSessionStore()
const memories = ref<AiMemory[]>([])
const loading = ref(false)
const error = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const editing = ref<AiMemory | null>(null)
const saving = ref(false)
const consent = ref(false)
const form = reactive({ key: '', value: '' })

const tenantId = computed(() => session.tenantId ?? '')
const canManage = computed(() => session.can('ai.memory.manage'))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const response = await aiApi.listMemory(tenantId.value)
    memories.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  editing.value = null
  form.key = ''
  form.value = ''
  consent.value = false
  dialogVisible.value = true
}

function openEdit(memory: AiMemory): void {
  editing.value = memory
  form.key = memory.key
  form.value = memory.value
  consent.value = true
  dialogVisible.value = true
}

async function save(): Promise<void> {
  if (!form.key.trim() || !form.value.trim()) {
    ElMessage.warning('请填写偏好名称与内容')
    return
  }
  if (!editing.value && !consent.value) {
    ElMessage.warning('新增记忆需要你明确同意')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await aiApi.updateMemory(tenantId.value, editing.value.memoryId, { value: form.value.trim() })
      ElMessage.success('偏好已更新')
    } else {
      await aiApi.createMemory(tenantId.value, {
        key: form.key.trim(),
        value: form.value.trim(),
        consent: consent.value,
      })
      ElMessage.success('偏好已保存')
    }
    dialogVisible.value = false
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

async function remove(memory: AiMemory): Promise<void> {
  // 删除的是 AI 记忆原文,不可恢复,先确认。
  try {
    await ElMessageBox.confirm('删除后该条记忆不再参与 AI 回复,且无法恢复。确认删除?', '删除记忆', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await aiApi.deleteMemory(tenantId.value, memory.memoryId)
    memories.value = memories.value.filter((item) => item.memoryId !== memory.memoryId)
    ElMessage.success('已删除该条记忆')
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="AI 偏好" description="这里只保存低敏偏好，不代表业务事实；你可以查看、修改和删除已同意的记忆。" />

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="!canManage" class="card">
      <el-alert title="当前成员没有管理 AI 偏好的能力。" type="info" :closable="false" show-icon />
    </div>

    <template v-else>
      <section class="card">
        <div class="card-title">
          <span>已同意的偏好（{{ memories.length }}）</span>
          <el-button type="primary" @click="openCreate">新增偏好</el-button>
        </div>
        <ul v-if="memories.length > 0" class="memory-list">
          <li v-for="memory in memories" :key="memory.memoryId" class="memory-item">
            <div>
              <strong>{{ memory.key }}</strong>
              <p class="memory-value">{{ memory.value }}</p>
              <p class="muted small">
                同意于 {{ formatDateTime(memory.consentedAt) }} · 更新于 {{ formatDateTime(memory.updatedAt) }}
              </p>
            </div>
            <div class="inline-actions">
              <el-button size="small" @click="openEdit(memory)">修改</el-button>
              <el-button size="small" type="danger" plain @click="remove(memory)">删除</el-button>
            </div>
          </li>
        </ul>
        <el-empty v-else description="还没有保存任何偏好" :image-size="64" />
      </section>

      <section class="card">
        <div class="card-title">边界说明</div>
        <p class="muted small">
          AI 记忆仅用于对话连续性，不会被当作员工档案、假期余额或审批依据。余额、单据与审批结果始终从领域服务实时读取。
        </p>
      </section>
    </template>

    <el-dialog v-model="dialogVisible" :title="editing ? '修改偏好' : '新增偏好'" width="480px">
      <el-form label-position="top">
        <el-form-item label="偏好名称">
          <el-input v-model="form.key" :disabled="Boolean(editing)" maxlength="20" placeholder="例如：回复语言偏好" />
        </el-form-item>
        <el-form-item label="内容">
          <el-input v-model="form.value" type="textarea" :rows="3" maxlength="200" show-word-limit />
        </el-form-item>
        <el-checkbox v-if="!editing" v-model="consent">我同意保存该偏好用于后续对话</el-checkbox>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存偏好</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.memory-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.memory-item {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  border: 1px solid var(--aihr-border);
  border-radius: 10px;
  padding: 12px;
}

.memory-value {
  margin-top: 2px;
}

@media (max-width: 768px) {
  .memory-item {
    flex-direction: column;
  }
}
</style>
