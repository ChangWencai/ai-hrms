<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as orgApi from '@/api/org'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { Department, DepartmentNode } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const departments = ref<Department[]>([])
const selectedId = ref<string | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const editing = ref<Department | null>(null)
const saving = ref(false)
const form = reactive({ name: '', code: '', parentId: null as string | null, managerName: '' })

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const canWrite = computed(() => session.can('org.department.write'))
const selected = computed(() => departments.value.find((item) => item.departmentId === selectedId.value) ?? null)

function buildTree(items: Department[]): DepartmentNode[] {
  const nodes = new Map<string, DepartmentNode>()
  for (const item of items) nodes.set(item.departmentId, { ...item, children: [] })
  const roots: DepartmentNode[] = []
  for (const node of nodes.values()) {
    const parent = node.parentId ? nodes.get(node.parentId) : null
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  return roots
}

const tree = computed(() => buildTree(departments.value))
const peopleInDepartment = computed(() => selected.value?.headcount ?? 0)

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const response = await orgApi.getDepartments(tenantId.value)
    departments.value = response.items
    if (!selectedId.value || !departments.value.some((item) => item.departmentId === selectedId.value)) {
      selectedId.value = departments.value[0]?.departmentId ?? null
    }
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  editing.value = null
  Object.assign(form, { name: '', code: '', parentId: selectedId.value, managerName: '' })
  dialogVisible.value = true
}

function openEdit(): void {
  if (!selected.value) return
  editing.value = selected.value
  Object.assign(form, {
    name: selected.value.name,
    code: selected.value.code,
    parentId: selected.value.parentId,
    managerName: selected.value.managerName ?? '',
  })
  dialogVisible.value = true
}

async function save(): Promise<void> {
  if (!form.name || !form.code) {
    ElMessage.warning('请填写部门名称与编码')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      const updated = await orgApi.updateDepartment(
        tenantId.value,
        editing.value.departmentId,
        { name: form.name, managerName: form.managerName || null },
        editing.value.version,
      )
      departments.value = departments.value.map((item) =>
        item.departmentId === updated.departmentId ? updated : item,
      )
      ElMessage.success('部门已更新')
    } else {
      const created = await orgApi.createDepartment(tenantId.value, {
        name: form.name,
        code: form.code,
        parentId: form.parentId,
        managerName: form.managerName || null,
      })
      departments.value = [...departments.value, created]
      selectedId.value = created.departmentId
      ElMessage.success('部门已创建')
    }
    dialogVisible.value = false
  } catch (caught) {
    const apiError = toApiError(caught)
    if (apiError.isVersionConflict) {
      await ElMessageBox.confirm('部门已被其他人修改，将加载最新版本后比较再提交。', '数据已更新', {
        confirmButtonText: '加载最新版本',
        cancelButtonText: '取消',
      }).catch(() => undefined)
      await load()
    } else {
      ElMessage.error(apiError.userMessage)
    }
  } finally {
    saving.value = false
  }
}

async function toggleStatus(): Promise<void> {
  if (!selected.value) return
  const nextStatus = selected.value.status === 'active' ? 'disabled' : 'active'
  const actionText = nextStatus === 'disabled' ? '停用' : '启用'
  try {
    await ElMessageBox.confirm(
      actionText +
        '「' + selected.value.name + '」将影响 ' + selected.value.headcount + ' 名成员的部门归属展示与审批范围，请确认影响范围后再操作。',
      actionText + '部门？',
      { confirmButtonText: '确认' + actionText, cancelButtonText: '取消', type: 'warning' },
    )
  } catch {
    return
  }
  try {
    const updated = await orgApi.updateDepartment(
      tenantId.value,
      selected.value.departmentId,
      { status: nextStatus },
      selected.value.version,
    )
    departments.value = departments.value.map((item) => (item.departmentId === updated.departmentId ? updated : item))
    ElMessage.success('已' + actionText)
  } catch (caught) {
    const apiError = toApiError(caught)
    ElMessage.error(apiError.userMessage)
    if (apiError.isVersionConflict) await load()
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="组织架构" description="树选部门后查看授权人员与岗位；新增、编辑、停用前展示影响范围。">
      <template #actions>
        <el-button v-if="canWrite" type="primary" @click="openCreate">新增部门</el-button>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="load" />

    <div class="layout">
      <section class="card tree-card">
        <div class="card-title">部门</div>
        <el-skeleton v-if="loading" :rows="5" animated />
        <el-tree
          v-else
          :data="tree"
          node-key="departmentId"
          :props="{ label: 'name', children: 'children' }"
          highlight-current
          :current-node-key="selectedId ?? undefined"
          default-expand-all
          @node-click="(node: DepartmentNode) => (selectedId = node.departmentId)"
        >
          <template #default="{ data }">
            <span class="tree-node">
              <span>{{ data.name }}</span>
              <span class="muted small">{{ data.headcount }} 人</span>
            </span>
          </template>
        </el-tree>
      </section>

      <section class="card detail-card">
        <template v-if="selected">
          <div class="card-title">
            <span>{{ selected.name }}</span>
            <span class="inline-actions">
              <el-button v-if="canWrite" size="small" @click="openEdit">编辑</el-button>
              <el-button v-if="canWrite" size="small" :type="selected.status === 'active' ? 'danger' : 'success'" plain @click="toggleStatus">
                {{ selected.status === 'active' ? '停用' : '启用' }}
              </el-button>
            </span>
          </div>
          <dl class="detail-grid">
            <div><dt>部门编码</dt><dd>{{ selected.code }}</dd></div>
            <div><dt>上级部门</dt><dd>{{ departments.find((item) => item.departmentId === selected?.parentId)?.name ?? '—' }}</dd></div>
            <div><dt>负责人</dt><dd>{{ selected.managerName ?? '未设置' }}</dd></div>
            <div><dt>在岗人数</dt><dd>{{ peopleInDepartment }} 人</dd></div>
            <div><dt>状态</dt><dd>{{ selected.status === 'active' ? '启用中' : '已停用' }}</dd></div>
            <div><dt>路径</dt><dd>{{ selected.path }}</dd></div>
          </dl>
          <el-alert
            title="停用部门会影响其下成员的部门归属展示、数据范围与审批人解析；已发起的流程固定使用启动时的组织快照。"
            type="info"
            :closable="false"
            show-icon
          />
        </template>
        <el-empty v-else description="请选择部门" :image-size="72" />
      </section>
    </div>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑部门' : '新增部门'" width="480px">
      <el-form label-position="top">
        <el-form-item label="部门名称"><el-input v-model="form.name" maxlength="30" /></el-form-item>
        <el-form-item label="部门编码"><el-input v-model="form.code" :disabled="Boolean(editing)" maxlength="20" /></el-form-item>
        <el-form-item label="上级部门">
          <el-select v-model="form.parentId" clearable placeholder="不选则为顶级部门" style="width: 100%">
            <el-option v-for="item in departments" :key="item.departmentId" :label="item.name" :value="item.departmentId" />
          </el-select>
        </el-form-item>
        <el-form-item label="负责人"><el-input v-model="form.managerName" maxlength="20" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">{{ editing ? '保存修改' : '创建部门' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.layout {
  display: grid;
  grid-template-columns: 280px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.tree-node {
  display: flex;
  gap: 8px;
  align-items: center;
}

.detail-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 12px 20px;
  margin: 0 0 16px;
}

.detail-grid dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.detail-grid dd {
  margin: 2px 0 0;
  font-weight: 500;
}

@media (max-width: 768px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
