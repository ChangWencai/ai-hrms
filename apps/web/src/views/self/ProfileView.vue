<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as employeeApi from '@/api/employees'
import * as leaveApi from '@/api/leave'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDays } from '@/utils/format'
import { EMPLOYMENT_STATUS_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import SensitiveValue from '@/components/SensitiveValue.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { EmployeeProfile, LeaveBalance } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const profile = ref<EmployeeProfile | null>(null)
const balances = ref<LeaveBalance[]>([])
const selectedEmploymentId = ref('')
const loading = ref(false)
const error = ref<ApiError | null>(null)

const tenantId = computed(() => session.tenantId ?? '')
const multiEmployment = computed(() => (profile.value?.employments.length ?? 0) > 1)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  error.value = null
  try {
    profile.value = await employeeApi.getSelfProfile(tenantId.value, selectedEmploymentId.value || undefined)
    if (!selectedEmploymentId.value && profile.value.employments.length > 0) {
      selectedEmploymentId.value = profile.value.employments[0].employmentId
      profile.value = await employeeApi.getSelfProfile(tenantId.value, selectedEmploymentId.value)
    }
    const accounts = await leaveApi.getLeaveAccounts(tenantId.value)
    balances.value = accounts.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

watch(selectedEmploymentId, () => {
  void load()
})

onMounted(load)
void ElMessage
void route
</script>

<template>
  <div class="page">
    <ErrorNotice :error="error" :on-retry="load" />

    <section v-if="profile" class="card">
      <div class="profile-head">
        <div>
          <h1>{{ profile.displayName }}</h1>
          <p class="muted small">本人由认证成员推导；改 URL 或搜索条件不能取得同事信息。</p>
        </div>
        <StatusTag
          v-if="profile.employments.find((item) => item.employmentId === selectedEmploymentId)"
          :meta="EMPLOYMENT_STATUS_META[profile.employments.find((item) => item.employmentId === selectedEmploymentId)!.status]"
        />
      </div>

      <el-select
        v-if="multiEmployment"
        v-model="selectedEmploymentId"
        placeholder="选择用工关系"
        style="max-width: 380px; margin-bottom: 12px"
      >
        <el-option
          v-for="employment in profile.employments"
          :key="employment.employmentId"
          :label="employment.legalEntityName + ' · ' + employment.employmentNumber"
          :value="employment.employmentId"
        />
      </el-select>

      <dl class="profile-grid">
        <div><dt>工号</dt><dd>{{ profile.employeeNumber ?? '—' }}</dd></div>
        <div><dt>法人主体</dt><dd>{{ profile.legalEntityName ?? '—' }}</dd></div>
        <div><dt>部门</dt><dd>{{ profile.departmentName ?? '—' }}</dd></div>
        <div><dt>岗位</dt><dd>{{ profile.positionName ?? '—' }}</dd></div>
        <div><dt>入职日期</dt><dd>{{ profile.hiredOn ? formatDate(profile.hiredOn) : '—' }}</dd></div>
        <div><dt>手机号</dt><dd><SensitiveValue :field="profile.contact.phone" /></dd></div>
        <div><dt>工作邮箱</dt><dd><SensitiveValue :field="profile.contact.email" /></dd></div>
        <div><dt>证件号</dt><dd><SensitiveValue :field="profile.sensitive.idCardNumber" /></dd></div>
      </dl>
    </section>

    <section class="card">
      <div class="card-title">
        <span>我的假期余额</span>
        <router-link class="small" to="/self/leave/new">去请假</router-link>
      </div>
      <div class="balances">
        <div v-for="balance in balances" :key="balance.leaveTypeCode" class="balance-card">
          <span class="muted small">{{ balance.leaveTypeName }}</span>
          <strong>{{ formatDays(balance.availableDays) }}</strong>
        </div>
        <el-empty v-if="balances.length === 0" description="暂无可用假期账户" :image-size="48" />
      </div>
      <p class="muted small">余额以考勤服务实时返回为准；预览与提交时服务端会重新校验。</p>
    </section>

    <section class="card">
      <div class="card-title">办理入口</div>
      <div class="stack-actions">
        <el-button @click="router.push('/self/requests')">我的申请与审批进度</el-button>
        <el-button @click="router.push('/self/policies')">问制度</el-button>
        <el-button @click="router.push('/self/preferences')">AI 偏好与记忆</el-button>
      </div>
    </section>

    <el-skeleton v-if="loading && !profile" :rows="5" animated />
  </div>
</template>

<style scoped>
.profile-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}

.profile-head h1 {
  font-size: 22px;
}

.profile-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 14px 24px;
  margin: 0;
}

.profile-grid dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.profile-grid dd {
  margin: 2px 0 0;
  font-weight: 500;
}

.balances {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 12px;
}

.balance-card {
  border: 1px solid var(--aihr-border);
  border-radius: 10px;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
}

.balance-card strong {
  font-size: 18px;
}
</style>
