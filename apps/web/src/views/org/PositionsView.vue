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
import SensitiveValue from '@/components/SensitiveValue.vue'
import type { Position } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const positions = ref<Position[]>([])
const loading = ref(false)
const error = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const editing = ref<Position | null>(null)
const saving = ref(false)
const form = reactive({ name: '', code: '', level: '' })

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const canWrite = computed(() => session.can('org.position.write'))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const response = await orgApi.getPositions(tenantId.value)
    positions.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  editing.value = null
  Object.assign(form, { name: '', code: '', level: '' })
  dialogVisible.value = true
}

function openEdit(row: Position): void {
  editing.value = row
  Object.assign(form, { name: row.name, code: row.code, level: row.level ?? '' })
  dialogVisible.value = true
}

async function save(): Promise<void> {
  if (!form.name || !form.code) {
    ElMessage.warning('请填写岗位名称与编码')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      const updated = await orgApi.updatePosition(
        tenantId.value,
        editing.value.positionId,
        { name: form.name, level: form.level || null },
        editing.value.version,
      )
      positions.value = positions.value.map((item) => (item.positionId === updated.positionId ? updated : item))
      ElMessage.success('岗位已更新')
    } else {
      const created = await orgApi.createPosition(tenantId.value, {
        name: form.name,
        code: form.code,
        level: form.level || null,
      })
      positions.value = [...positions.value, created]
      ElMessage.success('岗位已创建')
    }
    dialogVisible.value = false
  } catch (caught) {
    const apiError = toApiError(caught)
    if (apiError.isVersionConflict) await load()
    ElMessage.error(apiError.userMessage)
  } finally {
    saving.value = false
  }
}

async function toggleStatus(row: Position): Promise<void> {
  const nextStatus = row.status === 'active' ? 'disabled' : 'active'
  const actionText = nextStatus === 'disabled' ? '停用' : '启用'
  try {
    await ElMessageBox.confirm(
      actionText + '岗位「' + row.name + '」将影响在岗 ' + row.headcount + ' 人的岗位展示与后续任职录入。',
      actionText + '岗位？',
      { confirmButtonText: '确认' + actionText, cancelButtonText: '取消', type: 'warning' },
    )
  } catch {
    return
  }
  try {
    const updated = await orgApi.updatePosition(tenantId.value, row.positionId, { status: nextStatus }, row.version)
    positions.value = positions.value.map((item) => (item.positionId === updated.positionId ? updated : item))
    ElMessage.success('已' + actionText)
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
    await load()
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="岗位" description="岗位目录按租户维护；停用前展示影响人数。">
      <template #actions>
        <el-button v-if="canWrite" type="primary" @click="openCreate">新增岗位</el-button>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="load" />

    <div class="card">
      <div class="table-scroll">
        <el-table :data="positions" v-loading="loading" size="small" row-key="positionId">
          <el-table-column prop="name" label="岗位名称" min-width="160" />
          <el-table-column prop="code" label="编码" width="120" />
          <el-table-column label="职级" width="100">
            <template #default="{ row }">{{ row.level ?? '—' }}</template>
          </el-table-column>
          <el-table-column label="在岗人数" width="100">
            <template #default="{ row }">{{ row.headcount }} 人</template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag :type="row.status === 'active' ? 'success' : 'info'" size="small">
                {{ row.status === 'active' ? '启用中' : '已停用' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="160" fixed="right">
            <template #default="{ row }">
              <el-button v-if="canWrite" text size="small" type="primary" @click="openEdit(row)">编辑</el-button>
              <el-button v-if="canWrite" text size="small" @click="toggleStatus(row)">
                {{ row.status === 'active' ? '停用' : '启用' }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-if="!loading && positions.length === 0" description="还没有岗位" :image-size="72" />
    </div>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑岗位' : '新增岗位'" width="440px">
      <el-form label-position="top">
        <el-form-item label="岗位名称"><el-input v-model="form.name" maxlength="30" /></el-form-item>
        <el-form-item label="岗位编码"><el-input v-model="form.code" :disabled="Boolean(editing)" maxlength="20" /></el-form-item>
        <el-form-item label="职级"><el-input v-model="form.level" maxlength="10" placeholder="例如 P6" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">{{ editing ? '保存修改' : '创建岗位' }}</el-button>
      </template>
    </el-dialog>

    <p class="muted small">岗位与职级只描述任职关系，不包含薪酬数据；薪酬字段由独立权限控制。</p>
    <SensitiveValue :field="null" empty-text="薪酬相关字段不在本视图返回" />
  </div>
</template>
