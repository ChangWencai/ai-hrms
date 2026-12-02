<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as employeeApi from '@/api/employees'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import { EMPLOYMENT_STATUS_META, metaOf } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { EmployeeProfile } from '@/api/types'

const route = useRoute()
const session = useSessionStore()
const tenantId = computed(() => String(route.params.tenantId ?? session.activeMembership?.tenantId ?? ''))

const profile = ref<EmployeeProfile | null>(null)
const error = ref<ApiError | null>(null)
const loading = ref(false)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  error.value = null
  try {
    profile.value = await employeeApi.getSelfProfile(tenantId.value)
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

const currentEmployment = computed(() => profile.value?.employments[0] ?? null)
const currentAssignment = computed(() => profile.value?.assignments[0] ?? null)
const employmentStatus = computed(() => metaOf(EMPLOYMENT_STATUS_META, currentEmployment.value?.status))

onMounted(load)
</script>

<template>
  <div class="m-profile">
    <p v-if="error" class="m-error">{{ error.userMessage }}</p>
    <p v-if="loading" class="m-hint">加载中…</p>

    <template v-else-if="profile">
      <section class="m-card">
        <p class="m-card__title">{{ profile.displayName }}</p>
        <p class="m-hint">
          {{ currentAssignment?.departmentName ?? '未分配部门' }} ·
          {{ currentAssignment?.positionName ?? '未分配岗位' }}
        </p>
      </section>

      <section class="m-card">
        <p class="m-card__title">用工信息</p>
        <dl class="m-facts">
          <div>
            <dt>工号</dt>
            <dd>{{ currentEmployment?.employmentNumber ?? '—' }}</dd>
          </div>
          <div>
            <dt>法人主体</dt>
            <dd>{{ currentEmployment?.legalEntityName ?? '—' }}</dd>
          </div>
          <div>
            <dt>入职日期</dt>
            <dd>{{ currentEmployment?.hiredOn ?? '—' }}</dd>
          </div>
          <div>
            <dt>用工状态</dt>
            <dd>
              <span :class="['m-tag', 'm-tag--status', `m-tag--${employmentStatus.tone}`]">
                {{ employmentStatus.label }}
              </span>
            </dd>
          </div>
          <div>
            <dt>直属上级</dt>
            <dd>{{ currentAssignment?.managerName ?? '—' }}</dd>
          </div>
        </dl>
      </section>

      <section class="m-card">
        <p class="m-card__title">联系方式</p>
        <dl class="m-facts">
          <div>
            <dt>手机号</dt>
            <dd>{{ profile.contact.phone ?? '—' }}</dd>
          </div>
          <div>
            <dt>邮箱</dt>
            <dd>{{ profile.contact.email ?? '—' }}</dd>
          </div>
        </dl>
        <p class="m-hint">证件号、银行卡等敏感字段需在 PC 端查看。</p>
      </section>
    </template>
  </div>
</template>

<style scoped>
.m-profile {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
