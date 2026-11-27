<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as workflowApi from '@/api/workflow'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))

const templates: { code: string; label: string }[] = [
  { code: 'leave_application', label: '请假审批' },
  { code: 'overtime_application', label: '加班审批' },
  { code: 'business_trip_application', label: '出差审批' },
  { code: 'attendance_adjustment', label: '补卡审批' },
  { code: 'employee_onboarding', label: '入职审批' },
  { code: 'employee_offboarding', label: '离职审批' },
]

const selected = ref(templates[0].code)
const config = ref<workflowApi.WorkflowTemplateConfig | null>(null)
const nodes = ref<workflowApi.WorkflowTemplateNode[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)

const assigneeOptions = [
  { value: 'direct_manager', label: '直属上级' },
  { value: 'permission', label: '按权限指派' },
  { value: 'membership', label: '指定成员' },
]

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await workflowApi.getWorkflowTemplate(tenantId.value, selected.value)
    config.value = result
    nodes.value = result.nodes.map((node) => ({ ...node }))
  } catch (error) {
    localError.value = toApiError(error)
    config.value = null
    nodes.value = []
  } finally {
    loading.value = false
  }
}

function move(index: number, delta: number): void {
  const target = index + delta
  if (target < 0 || target >= nodes.value.length) return
  const list = [...nodes.value]
  const [item] = list.splice(index, 1)
  list.splice(target, 0, item)
  nodes.value = list
}

async function save(): Promise<void> {
  if (saving.value) return
  saving.value = true
  localError.value = null
  try {
    const result = await workflowApi.configureWorkflowTemplate(tenantId.value, selected.value, nodes.value)
    config.value = result
    nodes.value = result.nodes.map((node) => ({ ...node }))
    ElMessage.success('审批流程已保存，新版本号 ' + result.versionNo)
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="workflow-template-view">
    <PageHeader
      title="审批流程配置"
      description="配置各类审批的节点负责人与审批顺序。保存后生成新版本，运行中的审批继续使用旧版本。"
    />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="workflow-template-view__picker">
      <el-form label-width="100px">
        <el-form-item label="审批类型">
          <el-select v-model="selected" style="width: 260px" @change="load">
            <el-option v-for="item in templates" :key="item.code" :label="item.label" :value="item.code" />
          </el-select>
          <span v-if="config" class="muted small workflow-template-view__version">当前版本 {{ config.versionNo }}</span>
        </el-form-item>
      </el-form>
    </el-card>

    <el-skeleton v-if="loading" :rows="4" animated />

    <el-card v-else-if="config" shadow="never">
      <template #header><span>审批节点（按顺序执行）</span></template>

      <el-table :data="nodes" size="small">
        <el-table-column type="index" label="#" width="60" />
        <el-table-column label="节点名称" min-width="160">
          <template #default="{ row }">
            <el-input v-model="row.name" placeholder="节点名称" />
          </template>
        </el-table-column>
        <el-table-column label="负责人类型" width="180">
          <template #default="{ row }">
            <el-select v-model="row.assigneeType">
              <el-option v-for="option in assigneeOptions" :key="option.value" :label="option.label" :value="option.value" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column label="权限码 / 成员" min-width="200">
          <template #default="{ row }">
            <el-input
              v-if="row.assigneeType === 'permission'"
              v-model="row.permissionCode"
              placeholder="如 attendance.leave.approve"
            />
            <el-input v-else-if="row.assigneeType === 'membership'" v-model="row.membershipId" placeholder="成员标识 mem_xxx" />
            <span v-else class="muted small">按用工关系自动解析直属上级</span>
          </template>
        </el-table-column>
        <el-table-column label="时限(小时)" width="130">
          <template #default="{ row }">
            <el-input-number v-model="row.dueInHours" :min="1" :max="720" controls-position="right" />
          </template>
        </el-table-column>
        <el-table-column label="顺序" width="120">
          <template #default="{ $index }">
            <el-button link type="primary" :disabled="$index === 0" @click="move($index, -1)">上移</el-button>
            <el-button link type="primary" :disabled="$index === nodes.length - 1" @click="move($index, 1)">下移</el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="workflow-template-view__actions">
        <el-button type="primary" :loading="saving" @click="save">保存并发布新版本</el-button>
        <el-button @click="load">重置</el-button>
      </div>
      <p class="muted small">
        保存会发布新版本：运行中的审批继续使用旧版本，新发起的审批使用新配置。
      </p>
    </el-card>
  </div>
</template>

<style scoped>
.workflow-template-view__picker {
  margin-bottom: 16px;
}

.workflow-template-view__version {
  margin-left: 12px;
}

.workflow-template-view__actions {
  display: flex;
  gap: 8px;
  margin-top: 16px;
}
</style>
