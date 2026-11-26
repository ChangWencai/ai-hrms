<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as settingsApi from '@/api/settings'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'
import SensitiveValue from '@/components/SensitiveValue.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { Member, Role } from '@/api/types'

const route = useRoute()
const members = ref<Member[]>([])
const roles = ref<Role[]>([])
const loading = ref(false)
const error = ref<ApiError | null>(null)
const inviteVisible = ref(false)
const roleVisible = ref(false)
const roleTarget = ref<Member | null>(null)
const saving = ref(false)
const inviteForm = reactive({ email: '', roleId: '', displayName: '' })
const selectedRoleIds = ref<string[]>([])

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const [memberResponse, roleResponse] = await Promise.all([
      settingsApi.listMembers(tenantId.value),
      settingsApi.listRoles(tenantId.value),
    ])
    members.value = memberResponse.items
    roles.value = roleResponse.items
    if (!inviteForm.roleId && roles.value.length > 0) inviteForm.roleId = roles.value[0].roleId
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function invite(): Promise<void> {
  if (!inviteForm.email.trim()) {
    ElMessage.warning('请输入受邀人邮箱')
    return
  }
  saving.value = true
  try {
    await settingsApi.inviteMember(tenantId.value, {
      email: inviteForm.email.trim(),
      roleId: inviteForm.roleId,
      displayName: inviteForm.displayName.trim() || undefined,
    })
    ElMessage.success('邀请已创建：受邀人需先登录，再验证邮箱后接受邀请')
    inviteVisible.value = false
    inviteForm.email = ''
    inviteForm.displayName = ''
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

function openRoleDialog(member: Member): void {
  roleTarget.value = member
  selectedRoleIds.value = member.roles.map((role) => role.roleId)
  roleVisible.value = true
}

async function saveRoles(): Promise<void> {
  if (!roleTarget.value) return
  saving.value = true
  try {
    await settingsApi.replaceMemberRoles(tenantId.value, roleTarget.value.membershipId, selectedRoleIds.value)
    ElMessage.success('角色已更新，策略版本递增；旧能力快照与未执行 AI Tool 会在下次授权时失效')
    roleVisible.value = false
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="成员与授权" description="维护企业成员、邀请与角色；角色变更会递增策略版本。">
      <template #actions>
        <el-button type="primary" @click="inviteVisible = true">邀请成员</el-button>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="load" />

    <div class="card">
      <div class="table-scroll">
        <el-table :data="members" v-loading="loading" size="small" row-key="membershipId">
          <el-table-column prop="displayName" label="成员" width="140" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <StatusTag
                :meta="row.status === 'active'
                  ? { label: '有效', tone: 'success', icon: 'check' }
                  : row.status === 'invited'
                    ? { label: '待接受邀请', tone: 'warning', icon: 'clock' }
                    : { label: '已失效', tone: 'neutral', icon: 'remove' }"
              />
            </template>
          </el-table-column>
          <el-table-column label="手机号" min-width="140">
            <template #default="{ row }"><SensitiveValue :field="row.phone" /></template>
          </el-table-column>
          <el-table-column label="邮箱" min-width="180">
            <template #default="{ row }"><SensitiveValue :field="row.email" /></template>
          </el-table-column>
          <el-table-column label="角色" min-width="180">
            <template #default="{ row }">
              <el-tag v-for="role in row.roles" :key="role.roleId" size="small" class="role-tag">{{ role.name }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="加入日期" width="120">
            <template #default="{ row }">{{ formatDate(row.joinedAt) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="110" fixed="right">
            <template #default="{ row }">
              <el-button text size="small" type="primary" @click="openRoleDialog(row)">分配角色</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-if="!loading && members.length === 0" description="还没有成员" :image-size="72" />
      <p class="muted small">
        账号维护与读取薪酬、证件或 HR 业务资料分别授权；有成员管理能力不代表能查看全部人事资料。
      </p>
    </div>

    <el-dialog v-model="inviteVisible" title="邀请成员" width="480px">
      <el-form label-position="top">
        <el-form-item label="受邀邮箱">
          <el-input v-model="inviteForm.email" placeholder="name@company.com" />
        </el-form-item>
        <el-form-item label="显示名称（可选）">
          <el-input v-model="inviteForm.displayName" maxlength="20" />
        </el-form-item>
        <el-form-item label="初始角色">
          <el-select v-model="inviteForm.roleId" style="width: 100%">
            <el-option v-for="role in roles" :key="role.roleId" :label="role.name" :value="role.roleId" />
          </el-select>
        </el-form-item>
      </el-form>
      <p class="muted small">邀请令牌只存哈希并通过邮件发送；接受时校验邮箱身份与目标员工未被占用。</p>
      <template #footer>
        <el-button @click="inviteVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="invite">发送邀请</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="roleVisible" title="分配角色" width="480px">
      <p v-if="roleTarget" class="muted small">{{ roleTarget.displayName }}</p>
      <el-checkbox-group v-model="selectedRoleIds" class="role-options">
        <el-checkbox v-for="role in roles" :key="role.roleId" :value="role.roleId" :label="role.roleId">
          {{ role.name }}
          <span class="muted small">{{ role.description }}</span>
        </el-checkbox>
      </el-checkbox-group>
      <el-alert title="角色集合完整替换；提交后策略版本递增，旧授权快照失效。" type="info" :closable="false" show-icon />
      <template #footer>
        <el-button @click="roleVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveRoles">保存角色</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.role-tag {
  margin: 2px 4px 2px 0;
}

.role-options {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 12px;
}
</style>