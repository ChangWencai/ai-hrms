<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import * as leaveApi from '@/api/leave'
import * as attendanceApi from '@/api/attendance'
import { useSessionStore } from '@/stores/session'
import { useCursorList } from '@/composables/useCursorList'
import { formatDate } from '@/utils/format'
import { LEAVE_STATUS_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CursorPager from '@/components/CursorPager.vue'
import type { LeaveApplication } from '@/api/types'

const router = useRouter()
const session = useSessionStore()
const activeFilter = ref('')

// 加班/出差/补卡申请与请假并列展示,共享同一状态筛选。
const overtimeItems = ref<attendanceApi.OvertimeApplication[]>([])
const tripItems = ref<attendanceApi.BusinessTripApplication[]>([])
const adjustmentItems = ref<attendanceApi.AttendanceAdjustment[]>([])
const otherLoading = ref(false)

const tenantId = computed(() => session.tenantId ?? '')
const filters = [
  { label: '全部', value: '' },
  { label: '待审批', value: 'pending_approval' },
  { label: '已生效', value: 'approved' },
  { label: '已驳回', value: 'rejected' },
]

const list = useCursorList<LeaveApplication>({
  pageSize: 20,
  fetchPage: ({ cursor, pageSize }) =>
    leaveApi.listLeaveApplications(tenantId.value, {
      cursor,
      pageSize,
      status: activeFilter.value || undefined,
    }),
})

async function loadOtherRequests(): Promise<void> {
  if (!tenantId.value) return
  otherLoading.value = true
  try {
    const status = activeFilter.value || undefined
    const [overtime, trips, adjustments] = await Promise.all([
      attendanceApi.listOvertime(tenantId.value, status),
      attendanceApi.listBusinessTrips(tenantId.value, status),
      attendanceApi.listAdjustments(tenantId.value, status),
    ])
    overtimeItems.value = overtime.items
    tripItems.value = trips.items
    adjustmentItems.value = adjustments.items
  } finally {
    otherLoading.value = false
  }
}

async function reload(): Promise<void> {
  list.reset()
  await Promise.all([list.loadFirst(), loadOtherRequests()])
}

function open(item: LeaveApplication): void {
  void router.push({ name: 'self-request-detail', params: { applicationId: item.applicationId } })
}

watch(activeFilter, () => {
  void reload()
})

onMounted(reload)
</script>

<template>
  <div class="page">
    <PageHeader title="我的申请" description="同一单据在此查看审批意见与办理结果。">
      <template #actions>
        <el-button type="primary" @click="router.push('/self/leave/new')">发起请假</el-button>
        <el-button plain @click="router.push('/self/attendance-requests')">加班/出差/补卡</el-button>
      </template>
    </PageHeader>

    <div class="filter-row">
      <el-radio-group v-model="activeFilter" size="small">
        <el-radio-button v-for="filter in filters" :key="filter.value" :value="filter.value">
          {{ filter.label }}
        </el-radio-button>
      </el-radio-group>
    </div>

    <ErrorNotice :error="list.error.value" :on-retry="reload" />

    <div class="request-cards">
      <article v-for="item in list.items.value" :key="item.applicationId" class="card request-card" @click="open(item)">
        <div class="request-head">
          <div>
            <strong class="request-title">{{ item.leaveTypeName }} {{ item.requestedDays }} 天</strong>
            <p class="muted small">{{ item.applicationNumber }}</p>
          </div>
          <StatusTag :meta="LEAVE_STATUS_META[item.status]" />
        </div>
        <p class="request-period">{{ formatDate(item.startAt) }} 至 {{ formatDate(item.endAt) }}</p>
        <p class="muted small">理由：{{ item.reason || '—' }}</p>
        <div class="request-foot">
          <span class="muted small">提交于 {{ formatDate(item.createdAt) }}</span>
          <span class="next-step">{{ item.status === 'pending_approval' ? '等待直属上级审批' : item.status === 'approved' ? '已生效，额度已更新' : item.status === 'rejected' ? '查看驳回意见' : '查看详情' }}</span>
        </div>
      </article>
    </div>

    <template v-if="overtimeItems.length > 0 || tripItems.length > 0 || adjustmentItems.length > 0">
      <h3 class="section-title">加班 / 出差 / 补卡</h3>
      <div class="request-cards" v-loading="otherLoading">
        <article v-for="item in overtimeItems" :key="item.applicationId" class="card request-card">
          <div class="request-head">
            <div>
              <strong class="request-title">加班 {{ (item.requestedMinutes / 60).toFixed(1) }} 小时</strong>
              <p class="muted small">{{ item.applicationNo }}</p>
            </div>
            <el-tag :type="item.status === 'approved' ? 'success' : item.status === 'rejected' ? 'danger' : 'warning'">
              {{ item.status }}
            </el-tag>
          </div>
          <p class="request-period">{{ formatDate(item.startsAt) }} 至 {{ formatDate(item.endsAt) }}</p>
          <p class="muted small">补偿方式：{{ item.compensationType === 'time_off' ? '调休' : '加班费' }}</p>
          <p class="muted small">理由：{{ item.reason || '—' }}</p>
        </article>

        <article v-for="item in tripItems" :key="item.applicationId" class="card request-card">
          <div class="request-head">
            <div>
              <strong class="request-title">出差 {{ item.destination || '' }}</strong>
              <p class="muted small">{{ item.applicationNo }}</p>
            </div>
            <el-tag :type="item.status === 'approved' ? 'success' : item.status === 'rejected' ? 'danger' : 'warning'">
              {{ item.status }}
            </el-tag>
          </div>
          <p class="request-period">{{ formatDate(item.startsAt) }} 至 {{ formatDate(item.endsAt) }}</p>
          <p class="muted small">事由：{{ item.purpose || '—' }}</p>
        </article>

        <article v-for="item in adjustmentItems" :key="item.adjustmentId" class="card request-card">
          <div class="request-head">
            <div>
              <strong class="request-title">补卡 {{ item.requestedPunchType === 'in' ? '上班' : '下班' }}</strong>
              <p class="muted small">{{ formatDate(item.requestedPunchAt) }}</p>
            </div>
            <el-tag :type="item.status === 'approved' ? 'success' : item.status === 'rejected' ? 'danger' : 'warning'">
              {{ item.status }}
            </el-tag>
          </div>
          <p class="muted small">原因：{{ item.reason || '—' }}</p>
        </article>
      </div>
    </template>

    <el-empty
      v-if="!list.loading.value && list.items.value.length === 0"
      :description="activeFilter ? '该状态下没有申请' : '还没有申请记录'"
      :image-size="72"
    >
      <el-button type="primary" plain @click="router.push('/self/leave/new')">发起请假</el-button>
    </el-empty>

    <CursorPager :has-more="list.hasMore.value" :loading="list.loading.value" :loaded="list.loaded.value" @more="list.loadMore" />
  </div>
</template>

<style scoped>
.filter-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.request-cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 12px;
}

.request-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  cursor: pointer;
  min-width: 0;
}

.request-card:hover {
  border-color: var(--aihr-primary);
}

.request-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.request-title {
  font-size: 16px;
}

.request-period {
  font-weight: 500;
}

.request-foot {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  border-top: 1px dashed var(--aihr-border);
  padding-top: 8px;
}

.next-step {
  font-size: 13px;
  color: var(--aihr-primary);
}

@media (max-width: 768px) {
  .request-cards {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>