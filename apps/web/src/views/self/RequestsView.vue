<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import * as leaveApi from '@/api/leave'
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

async function reload(): Promise<void> {
  list.reset()
  await list.loadFirst()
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