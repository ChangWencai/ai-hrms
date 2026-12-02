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

/**
 * 可视化流程设计器(PRD P2「可视化流程设计器」)。
 *
 * 以节点卡片 + 连接线的方式呈现审批顺序:点击卡片编辑,拖拽或上下移动调整顺序,
 * 支持新增与删除节点。保存时发布新版本,运行中的审批继续使用旧版本。
 */
const templates = [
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
const activeIndex = ref(0)
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const draggingIndex = ref<number | null>(null)

const assigneeOptions = [
  { value: 'direct_manager', label: '直属上级', hint: '按用工关系自动解析' },
  { value: 'permission', label: '按权限指派', hint: '拥有该权限的成员可审批' },
  { value: 'membership', label: '指定成员', hint: '固定指派到某个成员' },
]

const activeNode = computed(() => nodes.value[activeIndex.value] ?? null)

/** 节点类型 → 视觉标记,便于在画布上区分负责人口径。 */
const nodeTone: Record<string, string> = {
  direct_manager: 'manager',
  permission: 'permission',
  membership: 'member',
}

function assigneeLabel(type: string): string {
  return assigneeOptions.find((item) => item.value === type)?.label ?? type
}

function nodeSummary(node: workflowApi.WorkflowTemplateNode): string {
  if (node.assigneeType === 'permission') return node.permissionCode || '未填写权限码'
  if (node.assigneeType === 'membership') return node.membershipId || '未填写成员标识'
  return '按用工关系解析直属上级'
}

/** 即时校验:返回第一个问题,全部通过时返回空字符串。 */
const validationError = computed(() => {
  if (nodes.value.length === 0) return '至少需要一个审批节点'
  for (let index = 0; index < nodes.value.length; index++) {
    const node = nodes.value[index]
    if (!node.name?.trim()) return '第 ' + (index + 1) + ' 个节点缺少名称'
    if (node.assigneeType === 'permission' && !node.permissionCode?.trim()) {
      return '第 ' + (index + 1) + ' 个节点选择了按权限指派,但未填写权限码'
    }
    if (node.assigneeType === 'membership' && !node.membershipId?.trim()) {
      return '第 ' + (index + 1) + ' 个节点选择了指定成员,但未填写成员标识'
    }
  }
  const codes = nodes.value.map((node) => node.code)
  if (new Set(codes).size !== codes.length) return '节点编码存在重复'
  return ''
})

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await workflowApi.getWorkflowTemplate(tenantId.value, selected.value)
    config.value = result
    nodes.value = result.nodes.map((node) => ({ ...node }))
    activeIndex.value = 0
  } catch (error) {
    localError.value = toApiError(error)
    config.value = null
    nodes.value = []
  } finally {
    loading.value = false
  }
}

function addNode(): void {
  const nextNumber = nodes.value.length + 1
  nodes.value = [
    ...nodes.value,
    {
      code: 'node_' + Date.now().toString(36),
      name: '审批节点 ' + nextNumber,
      assigneeType: 'permission',
      permissionCode: '',
      dueInHours: 48,
    },
  ]
  activeIndex.value = nodes.value.length - 1
}

function removeNode(index: number): void {
  if (nodes.value.length <= 1) {
    localError.value = toApiError(new Error('至少保留一个审批节点'))
    return
  }
  nodes.value = nodes.value.filter((_, position) => position !== index)
  if (activeIndex.value >= nodes.value.length) activeIndex.value = nodes.value.length - 1
}

function moveNode(index: number, delta: number): void {
  const target = index + delta
  if (target < 0 || target >= nodes.value.length) return
  const list = [...nodes.value]
  const [item] = list.splice(index, 1)
  list.splice(target, 0, item)
  nodes.value = list
  activeIndex.value = target
}

function onDragStart(index: number): void {
  draggingIndex.value = index
}

function onDrop(targetIndex: number): void {
  const source = draggingIndex.value
  draggingIndex.value = null
  if (source === null || source === targetIndex) return
  const list = [...nodes.value]
  const [item] = list.splice(source, 1)
  list.splice(targetIndex, 0, item)
  nodes.value = list
  activeIndex.value = targetIndex
}

async function save(): Promise<void> {
  if (saving.value) return
  if (validationError.value) {
    localError.value = toApiError(new Error(validationError.value))
    return
  }
  saving.value = true
  localError.value = null
  try {
    const result = await workflowApi.configureWorkflowTemplate(tenantId.value, selected.value, nodes.value)
    config.value = result
    nodes.value = result.nodes.map((node) => ({ ...node }))
    ElMessage.success('流程已保存，新版本号 ' + result.versionNo)
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="designer">
    <PageHeader
      title="审批流程设计器"
      description="拖拽节点卡片调整审批顺序。保存后发布新版本，运行中的审批继续使用旧版本。"
    />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="designer__toolbar">
      <div class="designer__toolbar-inner">
        <el-select v-model="selected" class="designer__template-select" @change="load">
          <el-option v-for="item in templates" :key="item.code" :label="item.label" :value="item.code" />
        </el-select>
        <span v-if="config" class="muted small">当前版本 v{{ config.versionNo }}</span>
        <div class="designer__toolbar-actions">
          <el-button size="small" @click="addNode">新增节点</el-button>
          <el-button size="small" @click="load">重置</el-button>
          <el-button
            class="designer__publish"
            type="primary"
            size="small"
            :loading="saving"
            :disabled="!!validationError"
            @click="save"
          >
            保存并发布
          </el-button>
        </div>
      </div>
    </el-card>

    <el-skeleton v-if="loading" :rows="5" animated />

    <div v-else class="designer__body">
      <section class="designer__canvas">
        <p class="designer__canvas-tip">审批顺序自上而下，点击卡片可编辑右侧属性。</p>

        <div
          v-for="(node, index) in nodes"
          :key="node.code"
          class="designer__slot"
          draggable="true"
          @dragstart="onDragStart(index)"
          @dragover.prevent
          @drop="onDrop(index)"
        >
          <article
            class="node"
            :class="[
              'node--' + (nodeTone[node.assigneeType] ?? 'manager'),
              { 'node--active': index === activeIndex },
            ]"
            @click="activeIndex = index"
          >
            <header class="node__head">
              <span class="node__order">{{ index + 1 }}</span>
              <span class="node__name">{{ node.name || '未命名节点' }}</span>
              <span class="node__badge">{{ assigneeLabel(node.assigneeType) }}</span>
            </header>
            <p class="node__summary">{{ nodeSummary(node) }}</p>
            <footer class="node__foot">
              <span class="node__due">时限 {{ node.dueInHours ?? 48 }} 小时</span>
              <span class="node__ops">
                <el-button link type="primary" size="small" :disabled="index === 0" @click.stop="moveNode(index, -1)">
                  上移
                </el-button>
                <el-button
                  link
                  type="primary"
                  size="small"
                  :disabled="index === nodes.length - 1"
                  @click.stop="moveNode(index, 1)"
                >
                  下移
                </el-button>
                <el-button link type="danger" size="small" @click.stop="removeNode(index)">删除</el-button>
              </span>
            </footer>
          </article>

          <div v-if="index < nodes.length - 1" class="connector" aria-hidden="true">
            <span class="connector__line" />
            <span class="connector__arrow">▼</span>
          </div>
        </div>

        <div class="designer__terminal">
          <span class="designer__terminal-dot" />
          <span>流程结束</span>
        </div>
      </section>

      <aside class="designer__panel">
        <p class="designer__panel-title">节点属性</p>
        <template v-if="activeNode">
          <el-form label-width="88px" label-position="top">
            <el-form-item label="节点名称">
              <el-input v-model="activeNode.name" placeholder="如：部门负责人审批" />
            </el-form-item>
            <el-form-item label="负责人类型">
              <el-select v-model="activeNode.assigneeType" style="width: 100%">
                <el-option
                  v-for="option in assigneeOptions"
                  :key="option.value"
                  :label="option.label"
                  :value="option.value"
                />
              </el-select>
            </el-form-item>
            <el-form-item v-if="activeNode.assigneeType === 'permission'" label="权限码">
              <el-input v-model="activeNode.permissionCode" placeholder="如 attendance.leave.approve" />
            </el-form-item>
            <el-form-item v-if="activeNode.assigneeType === 'membership'" label="成员标识">
              <el-input v-model="activeNode.membershipId" placeholder="如 mem_xxxx" />
            </el-form-item>
            <el-form-item label="处理时限（小时）">
              <el-input-number v-model="activeNode.dueInHours" :min="1" :max="720" controls-position="right" />
            </el-form-item>
          </el-form>
          <p class="muted small">
            负责人类型说明：{{ assigneeOptions.find((item) => item.value === activeNode?.assigneeType)?.hint }}
          </p>
        </template>
        <p v-else class="muted small">在左侧选择一个节点后编辑属性。</p>

        <el-alert
          v-if="validationError"
          type="warning"
          :closable="false"
          show-icon
          :title="validationError"
          class="designer__validation"
        />
      </aside>
    </div>
  </div>
</template>

<style scoped>
.designer__toolbar {
  margin-bottom: 16px;
}

.designer__toolbar-inner {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.designer__template-select {
  width: 220px;
  max-width: 100%;
}

.designer__toolbar-actions {
  margin-left: auto;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.designer__body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 320px;
  gap: 16px;
  align-items: start;
}

.designer__canvas {
  background: var(--ui-bg);
  border: 1px dashed var(--ui-line-strong);
  border-radius: 12px;
  padding: 20px 16px 28px;
}

.designer__canvas-tip {
  margin: 0 0 14px;
  font-size: 12px;
  color: var(--ui-ink-soft);
}

.designer__slot {
  display: flex;
  flex-direction: column;
  align-items: center;
}

.node {
  width: 100%;
  max-width: 520px;
  padding: 12px 14px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-left: 4px solid var(--ui-line-strong);
  border-radius: 10px;
  cursor: grab;
  transition: box-shadow 0.15s ease, border-color 0.15s ease;
}

.node:hover {
  box-shadow: 0 2px 8px rgba(16, 24, 40, 0.08);
}

.node--active {
  border-color: var(--ui-accent);
  box-shadow: 0 0 0 3px var(--ui-focus-ring);
}

.node--manager {
  border-left-color: var(--ui-accent);
}

.node--permission {
  border-left-color: #7c3aed;
}

.node--member {
  border-left-color: #059669;
}

.node__head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.node__order {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  font-size: 12px;
  color: #ffffff;
  background: var(--ui-accent);
  border-radius: 50%;
}

.node__name {
  font-weight: 600;
  font-size: 14px;
}

.node__badge {
  margin-left: auto;
  padding: 2px 8px;
  font-size: 12px;
  color: var(--ui-ink-soft);
  background: #f2f4f7;
  border-radius: 10px;
}

.node__summary {
  margin: 6px 0 8px;
  font-size: 12px;
  color: var(--ui-ink-soft);
  word-break: break-all;
}

.node__foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.node__ops {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
}

.node__ops .el-button + .el-button {
  margin-left: 0;
}

.node__due {
  font-size: 12px;
  color: var(--ui-ink-soft);
}

.connector {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  padding: 2px 0;
}

.connector__line {
  width: 2px;
  height: 18px;
  background: var(--ui-line-strong);
}

.connector__arrow {
  font-size: 10px;
  color: var(--ui-line-strong);
}

.designer__terminal {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  margin-top: 8px;
  font-size: 12px;
  color: var(--ui-ink-soft);
}

.designer__terminal-dot {
  width: 8px;
  height: 8px;
  background: #059669;
  border-radius: 50%;
}

.designer__panel {
  position: sticky;
  top: 16px;
  padding: 16px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: 12px;
  box-shadow: var(--ui-shadow-sm);
}

.designer__panel-title {
  margin: 0 0 12px;
  font-size: 14px;
  font-weight: 600;
}

.designer__validation {
  margin-top: 12px;
}

@media (max-width: 960px) {
  .designer__body {
    grid-template-columns: minmax(0, 1fr);
  }

  .designer__panel {
    position: static;
  }
}

@media (max-width: 600px) {
  .designer__toolbar-inner {
    align-items: stretch;
  }

  .designer__template-select {
    width: 100%;
  }

  .designer__toolbar-actions {
    width: 100%;
    margin-left: 0;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .designer__toolbar-actions .el-button {
    width: 100%;
    min-width: 0;
    margin: 0;
  }

  .designer__toolbar-actions .designer__publish {
    grid-column: 1 / -1;
  }

  .designer__canvas {
    padding: 16px 12px 20px;
  }

  .node {
    max-width: none;
    padding: 12px;
  }

  .node__due,
  .node__ops {
    width: 100%;
  }

  .node__ops {
    justify-content: flex-end;
  }

  .designer__panel {
    padding: 14px;
  }
}
</style>
