<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as settingsApi from '@/api/settings'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { PermissionCatalogItem, Role } from '@/api/types'

interface DataScopeDraft {
  resourceCode: string
  resourceName: string
  scopeType: 'self' | 'department' | 'organization' | 'tenant'
}

const route = useRoute()
const session = useSessionStore()
const roles = ref<Role[]>([])
const catalog = ref<PermissionCatalogItem[]>([])
const selectedRoleId = ref('')
const loading = ref(false)
const error = ref<ApiError | null>(null)
const saving = ref(false)
const editingPermissions = ref<string[]>([])
const dataScopes = ref<DataScopeDraft[]>([])
const createVisible = ref(false)
const createForm = reactive({ code: '', name: '', description: '' })

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const selectedRole = computed(() => roles.value.find((item) => item.roleId === selectedRoleId.value) ?? null)
const canEdit = computed(() => session.can('settings.role.manage') && selectedRole.value?.system === false)

const groupedCatalog = computed(() => {
  const groups = new Map<string, PermissionCatalogItem[]>()
  for (const item of catalog.value) {
    const list = groups.get(item.category) ?? []
    list.push(item)
    groups.set(item.category, list)
  }
  return [...groups.entries()].map(([category, items]) => ({ category, items }))
})

function selectRole(role: Role): void {
  selectedRoleId.value = role.roleId
  editingPermissions.value = [...role.permissionCodes]
}

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const [roleResponse, catalogResponse] = await Promise.all([
      settingsApi.listRoles(tenantId.value),
      settingsApi.listPermissionCatalog(tenantId.value),
    ])
    roles.value = roleResponse.items
    catalog.value = catalogResponse.items
    if (!selectedRoleId.value && roles.value.length > 0) selectRole(roles.value[0])
    if (selectedRole.value) editingPermissions.value = [...selectedRole.value.permissionCodes]
    await loadDataScopes()
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function loadDataScopes(): Promise<void> {
  if (!selectedRole.value) {
    dataScopes.value = []
    return
  }
  try {
    const response = await settingsApi.getRoleDataScopes(tenantId.value, selectedRole.value.roleId)
    dataScopes.value = response.items.map((item) => ({
      resourceCode: item.resourceCode,
      resourceName: item.resourceName,
      scopeType: item.scopeType,
    }))
  } catch {
    dataScopes.value = []
  }
}

async function savePermissions(): Promise<void> {
  if (!selectedRole.value) return
  saving.value = true
  try {
    const updated = await settingsApi.replaceRolePermissions(
      tenantId.value,
      selectedRole.value.roleId,
      editingPermissions.value,
    )
    roles.value = roles.value.map((item) => (item.roleId === updated.roleId ? updated : item))
    ElMessage.success('权限集合已替换')
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

async function saveDataScopes(): Promise<void> {
  if (!selectedRole.value) return
  saving.value = true
  try {
    await settingsApi.replaceRoleDataScopes(
      tenantId.value,
      selectedRole.value.roleId,
      dataScopes.value.map((item) => ({
        resourceCode: item.resourceCode,
        scopeType: item.scopeType,
        scopeConfig: [],
      })),
    )
    ElMessage.success('数据范围已替换')
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

async function createRole(): Promise<void> {
  if (!createForm.code.trim() || !createForm.name.trim()) {
    ElMessage.warning('请填写角色编码与名称')
    return
  }
  saving.value = true
  try {
    const created = await settingsApi.createRole(tenantId.value, {
      code: createForm.code.trim(),
      name: createForm.name.trim(),
      description: createForm.description.trim(),
      permissionCodes: [],
    })
    roles.value = [...roles.value, created]
    selectRole(created)
    createVisible.value = false
    Object.assign(createForm, { code: '', name: '', description: '' })
    ElMessage.success('自定义角色已创建')
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

async function renameRole(): Promise<void> {
  if (!selectedRole.value || selectedRole.value.system) return
  try {
    const { value } = await ElMessageBox.prompt('输入新的角色名称', '重命名角色', {
      inputValue: selectedRole.value.name,
      confirmButtonText: '保存',
      cancelButtonText: '取消',
    })
    const updated = await settingsApi.updateRole(
      tenantId.value,
      selectedRole.value.roleId,
      { name: value },
      selectedRole.value.version,
    )
    roles.value = roles.value.map((item) => (item.roleId === updated.roleId ? updated : item))
    ElMessage.success('角色已更新')
  } catch (caught) {
    if (caught instanceof Error && caught.name !== 'ElementPlusError') {
      ElMessage.error(toApiError(caught).userMessage)
    }
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="角色与权限" description="角色只解释默认工作内容；数据范围与字段策略由服务端下发。">
      <template #actions>
        <el-button type="primary" @click="createVisible = true">新建角色</el-button>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="load" />

    <div class="layout">
      <section class="card role-list">
        <div class="card-title">角色</div>
        <button
          v-for="role in roles"
          :key="role.roleId"
          type="button"
          class="role-item"
          :class="{ active: role.roleId === selectedRoleId }"
          @click="selectRole(role)"
        >
          <span>{{ role.name }}</span>
          <span class="muted small">{{ role.system ? '系统角色' : '自定义' }} · {{ role.memberCount }} 人</span>
        </button>
      </section>

      <section v-if="selectedRole" class="card">
        <div class="card-title">
          <span>{{ selectedRole.name }}</span>
          <span class="inline-actions">
            <el-button v-if="!selectedRole.system" size="small" @click="renameRole">重命名</el-button>
            <el-button size="small" type="primary" :loading="saving" :disabled="!canEdit" @click="savePermissions">保存权限</el-button>
          </span>
        </div>
        <p class="muted small">
          {{ selectedRole.description }}
          <span class="mono"> · {{ selectedRole.code }}</span>
        </p>
        <el-alert
          v-if="selectedRole.system"
          title="系统角色的固定权限不可改写；需要差异授权时请创建自定义角色。"
          type="info"
          :closable="false"
          show-icon
          class="role-alert"
        />

        <div class="permission-groups">
          <div v-for="group in groupedCatalog" :key="group.category" class="permission-group">
            <p class="field-label">{{ group.category }}</p>
            <el-checkbox-group v-model="editingPermissions" :disabled="!canEdit" class="permission-options">
              <el-checkbox v-for="item in group.items" :key="item.code" :value="item.code" :label="item.code">
                {{ item.name }}
              </el-checkbox>
            </el-checkbox-group>
          </div>
        </div>

        <div class="data-scopes">
          <div class="card-title">数据范围</div>
          <p class="muted small">本人、授权部门、指定组织、全租户是不同范围；服务端先按范围过滤再分页。</p>
          <div v-for="scope in dataScopes" :key="scope.resourceCode" class="scope-row">
            <span>{{ scope.resourceName }}</span>
            <el-select v-model="scope.scopeType" size="small" :disabled="!canEdit" style="width: 160px">
              <el-option label="本人" value="self" />
              <el-option label="授权部门" value="department" />
              <el-option label="指定组织" value="organization" />
              <el-option label="全租户" value="tenant" />
            </el-select>
          </div>
          <el-button v-if="canEdit && dataScopes.length > 0" size="small" :loading="saving" @click="saveDataScopes">保存数据范围</el-button>
          <el-empty v-if="dataScopes.length === 0" description="当前角色没有可配置的数据范围" :image-size="48" />
        </div>
      </section>
    </div>

    <el-dialog v-model="createVisible" title="新建自定义角色" width="460px">
      <el-form label-position="top">
        <el-form-item label="角色编码"><el-input v-model="createForm.code" maxlength="30" placeholder="例如 fin_reviewer" /></el-form-item>
        <el-form-item label="角色名称"><el-input v-model="createForm.name" maxlength="20" /></el-form-item>
        <el-form-item label="说明"><el-input v-model="createForm.description" type="textarea" :rows="2" maxlength="100" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="createRole">创建角色</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.layout {
  display: grid;
  grid-template-columns: 240px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.role-item {
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 8px 10px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  cursor: pointer;
  font: inherit;
  color: inherit;
  text-align: left;
}

.role-item.active {
  background: var(--aihr-primary-soft);
  border-color: #bfdbfe;
}

.role-alert {
  margin-bottom: 12px;
}

.permission-groups {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 16px;
}

.permission-options {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 4px 12px;
}

.data-scopes {
  border-top: 1px dashed var(--aihr-border);
  padding-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.scope-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

@media (max-width: 900px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
