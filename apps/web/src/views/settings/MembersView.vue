<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as settingsApi from '@/api/settings'
import type { CreatedInvitation, MemberListItem, MemberRoleOption } from '@/api/settings'
import { mockEnabled } from '@/api/client'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDateTime } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'
import SensitiveValue from '@/components/SensitiveValue.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'

const route = useRoute()
const session = useSessionStore()
const isMock = mockEnabled()
const members = ref<MemberListItem[]>([])
const roles = ref<MemberRoleOption[]>([])
const nextCursor = ref<string | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const inviteVisible = ref(false)
const roleVisible = ref(false)
const roleTarget = ref<MemberListItem | null>(null)
const saving = ref(false)
const inviteForm = reactive({ email: '', roleId: '' })
const invitation = ref<CreatedInvitation | null>(null)
const selectedRoleIds = ref<string[]>([])

/** 宽屏:点行在右侧就地展示成员详情,不弹窗。 */
const wide = ref(false)
const selectedMember = ref<MemberListItem | null>(null)
let wideQuery: MediaQueryList | null = null

function handleWideChange(event: MediaQueryListEvent): void {
  wide.value = event.matches
  if (!event.matches) selectedMember.value = null
}

function selectMember(row: MemberListItem): void {
  if (!wide.value) return
  selectedMember.value = row
}

function rowClassName({ row }: { row: MemberListItem }): string {
  return row.membershipId === selectedMember.value?.membershipId ? 'is-selected' : ''
}

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const canReadMembers = computed(() => session.can(isMock ? 'tenant.member.write' : 'tenant.member.read'))
const canReadRoles = computed(() => session.can(isMock ? 'tenant.role.write' : 'tenant.role.read'))
const canInvite = computed(() => canReadRoles.value && session.can('tenant.member.write'))
const canAssignRoles = computed(() => canReadRoles.value && session.can(isMock ? 'tenant.role.write' : 'tenant.member.write'))
const activeRoles = computed(() => roles.value.filter((role) => role.active))
const inviteRoles = computed(() => activeRoles.value.filter((role) => role.code !== 'owner' && role.code !== 'sys_owner'))

async function load(): Promise<void> {
  const tenant = tenantId.value
  if (!tenant) return
  loading.value = true
  error.value = null
  try {
    const [memberResponse, roleResponse] = await Promise.allSettled([
      canReadMembers.value ? settingsApi.listMembers(tenant) : undefined,
      canReadRoles.value ? settingsApi.listMemberRoles(tenant) : undefined,
    ])
    if (tenant !== tenantId.value) return
    members.value = memberResponse.status === 'fulfilled' ? memberResponse.value?.items ?? [] : []
    nextCursor.value = memberResponse.status === 'fulfilled' ? memberResponse.value?.page.nextCursor ?? null : null
    roles.value = roleResponse.status === 'fulfilled' ? roleResponse.value ?? [] : []
    const failure = [memberResponse, roleResponse].find((response) => response.status === 'rejected')
    if (failure?.status === 'rejected') error.value = toApiError(failure.reason)
  } finally {
    if (tenant === tenantId.value) loading.value = false
  }
}

async function loadMore(): Promise<void> {
  if (!canReadMembers.value || !nextCursor.value || loading.value) return
  const tenant = tenantId.value
  loading.value = true
  try {
    const response = await settingsApi.listMembers(tenant, nextCursor.value)
    if (tenant !== tenantId.value) return
    members.value.push(...response.items)
    nextCursor.value = response.page.nextCursor
  } catch (caught) {
    if (tenant === tenantId.value) ElMessage.error(toApiError(caught).userMessage)
  } finally {
    if (tenant === tenantId.value) loading.value = false
  }
}

function openInvite(): void {
  inviteForm.roleId = ''
  inviteVisible.value = true
}

async function invite(): Promise<void> {
  if (!canInvite.value || saving.value) return
  if (!inviteForm.email.trim()) {
    ElMessage.warning('请输入受邀人邮箱')
    return
  }
  if (!inviteRoles.value.some((role) => role.roleId === inviteForm.roleId)) {
    ElMessage.warning('请选择初始角色')
    return
  }
  const tenant = tenantId.value
  saving.value = true
  try {
    const result = await settingsApi.inviteMember(tenant, {
      email: inviteForm.email.trim(),
      roleId: inviteForm.roleId,
    })
    if (tenant !== tenantId.value) return
    inviteVisible.value = false
    inviteForm.email = ''
    if ('invitationId' in result) {
      invitation.value = result
    } else {
      ElMessage.success('模拟邀请已创建')
      await load()
    }
  } catch (caught) {
    if (tenant === tenantId.value) ElMessage.error(toApiError(caught).userMessage)
  } finally {
    if (tenant === tenantId.value) saving.value = false
  }
}

function roleName(role: MemberListItem['roles'][number]): string {
  return typeof role === 'string' ? roles.value.find((item) => item.code === role)?.name ?? role : role.name
}

function openRoleDialog(member: MemberListItem): void {
  if (!canAssignRoles.value) return
  const roleIds = member.roles.map((role) =>
    typeof role === 'string' ? roles.value.find((item) => item.code === role)?.roleId : role.roleId,
  )
  if (roleIds.some((id) => !activeRoles.value.some((role) => role.roleId === id))) {
    ElMessage.warning('成员有无法识别或已停用的角色，暂不能完整替换角色')
    return
  }
  roleTarget.value = member
  selectedRoleIds.value = roleIds.filter((id): id is string => Boolean(id))
  roleVisible.value = true
}

async function saveRoles(): Promise<void> {
  if (!canAssignRoles.value || !roleTarget.value || !selectedRoleIds.value.length || saving.value) return
  const tenant = tenantId.value
  saving.value = true
  try {
    await settingsApi.replaceMemberRoles(tenant, roleTarget.value.membershipId, selectedRoleIds.value)
    if (tenant !== tenantId.value) return
    ElMessage.success('角色已更新，策略版本递增；旧能力快照与未执行 AI Tool 会在下次授权时失效')
    roleVisible.value = false
    await load()
  } catch (caught) {
    if (tenant === tenantId.value) ElMessage.error(toApiError(caught).userMessage)
  } finally {
    if (tenant === tenantId.value) saving.value = false
  }
}

onMounted(() => {
  wideQuery = window.matchMedia('(min-width: 1280px)')
  wide.value = wideQuery.matches
  wideQuery.addEventListener('change', handleWideChange)
})

onBeforeUnmount(() => {
  wideQuery?.removeEventListener('change', handleWideChange)
})

watch(tenantId, () => {
  members.value = []
  roles.value = []
  nextCursor.value = null
  invitation.value = null
  inviteVisible.value = false
  inviteForm.email = ''
  roleVisible.value = false
  roleTarget.value = null
  saving.value = false
  void load()
}, { immediate: true })
</script>

<template>
  <div class="page">
    <PageHeader title="成员与授权" description="维护企业成员、邀请与角色；角色变更会递增策略版本。">
      <template #actions>
        <el-button v-if="canInvite" type="primary" :disabled="loading || !inviteRoles.length" @click="openInvite">邀请成员</el-button>
        <el-button :disabled="loading" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="load" />

    <el-alert
      v-if="invitation"
      title="邀请已创建"
      type="success"
      @close="invitation = null"
    >
      <p>请让受邀人打开邀请邮件中的加入链接，登录后验证受邀邮箱并接受邀请。链接仅供受邀人使用。</p>
      <p>邀请编号：{{ invitation.invitationId }} · 有效期至：{{ formatDateTime(invitation.expiresAt) }}</p>
    </el-alert>

    <div v-if="canReadMembers" class="members-layout">
    <section class="flat-section">
      <div class="table-scroll members-desktop-table">
        <el-table
          v-if="members.length > 0 || loading"
          :data="members"
          v-loading="loading"
          size="small"
          row-key="membershipId"
          :row-class-name="rowClassName"
          @row-click="selectMember"
        >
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
          <el-table-column v-if="isMock" label="手机号" min-width="150">
            <template #default="{ row }"><SensitiveValue :field="row.phone" /></template>
          </el-table-column>
          <el-table-column v-if="isMock" label="邮箱" min-width="230">
            <template #default="{ row }"><SensitiveValue :field="row.email" /></template>
          </el-table-column>
          <el-table-column label="角色" min-width="180">
            <template #default="{ row }">
              <el-tag v-for="role in row.roles" :key="typeof role === 'string' ? role : role.roleId" size="small" class="role-tag">{{ roleName(role) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="加入日期" width="120">
            <template #default="{ row }">{{ formatDate(row.joinedAt) }}</template>
          </el-table-column>
          <el-table-column v-if="canAssignRoles" label="操作" width="110" :fixed="wide ? 'right' : false">
            <template #default="{ row }">
              <el-button text size="small" type="primary" :disabled="loading || !activeRoles.length" @click="openRoleDialog(row)">分配角色</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-if="!loading && !error && members.length === 0" description="还没有成员" :image-size="72" />
      <div v-if="members.length > 0" class="members-mobile-list">
        <article v-for="member in members" :key="member.membershipId" class="member-mobile-card">
          <div class="member-mobile-card__head">
            <strong>{{ member.displayName }}</strong>
            <StatusTag
              :meta="member.status === 'active'
                ? { label: '有效', tone: 'success', icon: 'check' }
                : member.status === 'invited'
                  ? { label: '待接受邀请', tone: 'warning', icon: 'clock' }
                  : { label: '已失效', tone: 'neutral', icon: 'remove' }"
            />
          </div>
          <dl class="member-mobile-card__details">
            <div>
              <dt>角色</dt>
              <dd>
                <el-tag v-for="role in member.roles" :key="typeof role === 'string' ? role : role.roleId" size="small" class="role-tag">
                  {{ roleName(role) }}
                </el-tag>
              </dd>
            </div>
            <div v-if="isMock && member.phone">
              <dt>手机号</dt>
              <dd><SensitiveValue :field="member.phone" /></dd>
            </div>
            <div v-if="isMock && member.email">
              <dt>邮箱</dt>
              <dd><SensitiveValue :field="member.email" /></dd>
            </div>
            <div>
              <dt>加入日期</dt>
              <dd>{{ formatDate(member.joinedAt) }}</dd>
            </div>
          </dl>
          <el-button
            v-if="canAssignRoles"
            type="primary"
            plain
            size="small"
            :disabled="loading || !activeRoles.length"
            @click="openRoleDialog(member)"
          >
            分配角色
          </el-button>
        </article>
      </div>
      <el-button v-if="nextCursor" :loading="loading" @click="loadMore">加载更多成员</el-button>
      <p class="muted small">
        账号维护与读取薪酬、证件或 HR 业务资料分别授权；有成员管理能力不代表能查看全部人事资料。
      </p>
    </section>

    <aside v-if="wide" class="member-detail">
      <template v-if="selectedMember">
        <div class="member-detail__head">
          <h2>{{ selectedMember.displayName }}</h2>
          <StatusTag
            :meta="selectedMember.status === 'active'
              ? { label: '有效', tone: 'success', icon: 'check' }
              : selectedMember.status === 'invited'
                ? { label: '待接受邀请', tone: 'warning', icon: 'clock' }
                : { label: '已失效', tone: 'neutral', icon: 'remove' }"
          />
        </div>
        <dl class="member-detail__list">
          <div v-if="isMock && selectedMember.phone"><dt>手机号</dt><dd><SensitiveValue :field="selectedMember.phone" /></dd></div>
          <div v-if="isMock && selectedMember.email"><dt>邮箱</dt><dd><SensitiveValue :field="selectedMember.email" /></dd></div>
          <div><dt>加入日期</dt><dd>{{ formatDate(selectedMember.joinedAt) }}</dd></div>
          <div>
            <dt>角色</dt>
            <dd>
              <el-tag v-for="role in selectedMember.roles" :key="typeof role === 'string' ? role : role.roleId" size="small" class="role-tag">
                {{ roleName(role) }}
              </el-tag>
            </dd>
          </div>
        </dl>
        <div class="member-detail__actions">
          <el-button
            v-if="canAssignRoles"
            type="primary"
            :disabled="loading || !activeRoles.length"
            @click="openRoleDialog(selectedMember)"
          >
            分配角色
          </el-button>
        </div>
      </template>
      <p v-else class="member-detail__empty">选择左侧一名成员查看角色与授权状态。</p>
    </aside>
    </div>

    <el-dialog v-model="inviteVisible" title="邀请成员" width="480px">
      <el-form label-position="top">
        <el-form-item label="受邀邮箱">
          <el-input v-model="inviteForm.email" placeholder="name@company.com" />
        </el-form-item>
        <el-form-item label="初始角色">
          <el-select v-model="inviteForm.roleId" placeholder="请选择初始角色" style="width: 100%">
            <el-option v-for="role in inviteRoles" :key="role.roleId" :label="role.name" :value="role.roleId" />
          </el-select>
        </el-form-item>
      </el-form>
      <p class="muted small">一般成员可选普通员工；请按工作需要授予权限。</p>
      <template #footer>
        <el-button @click="inviteVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!inviteForm.email.trim() || !inviteForm.roleId" @click="invite">发送邀请</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="roleVisible" title="分配角色" width="480px">
      <p v-if="roleTarget" class="muted small">{{ roleTarget.displayName }}</p>
      <el-checkbox-group v-model="selectedRoleIds" class="role-options">
        <el-checkbox v-for="role in activeRoles" :key="role.roleId" :value="role.roleId">
          {{ role.name }}
          <span class="muted small">{{ role.description }}</span>
        </el-checkbox>
      </el-checkbox-group>
      <el-alert title="角色集合完整替换；提交后策略版本递增，旧授权快照失效。" type="info" :closable="false" show-icon />
      <template #footer>
        <el-button @click="roleVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!selectedRoleIds.length" @click="saveRoles">保存角色</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.members-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 20px;
  align-items: start;
}

@media (min-width: 1280px) {
  .members-layout {
    grid-template-columns: minmax(0, 1fr) 340px;
  }
}

:deep(.el-table__row) {
  cursor: pointer;
}

:deep(.el-table__row.is-selected) {
  background: var(--ui-accent-soft);
}

.member-detail {
  position: sticky;
  top: 120px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 20px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
}

.member-detail__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.member-detail__head h2 {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
}

.member-detail__list {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  border-top: 1px solid var(--ui-line);
  padding-top: 12px;
}

.member-detail__list div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}

.member-detail__list dt {
  color: var(--ui-ink-soft);
  font-size: 13px;
}

.member-detail__list dd {
  margin: 0;
  font-size: 13px;
  text-align: right;
}

.member-detail__actions {
  padding-top: 4px;
}

.member-detail__empty {
  margin: 0;
  color: var(--ui-ink-faint);
  font-size: 13px;
  line-height: 1.7;
}

.role-tag {
  margin: 2px 4px 2px 0;
}

.role-options {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 12px;
}

.members-mobile-list {
  display: none;
}

@media (max-width: 768px) {
  .members-desktop-table {
    display: none;
  }

  .members-mobile-list {
    display: grid;
    gap: 10px;
  }

  .member-mobile-card {
    min-width: 0;
    padding: 14px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-line);
    border-radius: 9px;
  }

  .member-mobile-card__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    min-width: 0;
  }

  .member-mobile-card__head strong {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .member-mobile-card__details {
    display: grid;
    gap: 9px;
    margin: 12px 0 0;
    padding-top: 10px;
    border-top: 1px solid var(--ui-line);
  }

  .member-mobile-card__details > div {
    display: grid;
    grid-template-columns: 64px minmax(0, 1fr);
    gap: 8px;
    align-items: start;
  }

  .member-mobile-card__details dt {
    color: var(--ui-ink-soft);
    font-size: 13px;
  }

  .member-mobile-card__details dd {
    min-width: 0;
    margin: 0;
    overflow-wrap: anywhere;
    font-size: 13px;
  }

  .member-mobile-card > .el-button {
    width: 100%;
    margin-top: 12px;
  }
}
</style>
