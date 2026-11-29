<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as caseApi from '@/api/cases'
import { useSessionStore } from '@/stores/session'
import { useCursorList } from '@/composables/useCursorList'
import { formatDate } from '@/utils/format'
import { CASE_STATUS_META, metaOf } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CursorPager from '@/components/CursorPager.vue'
import CaseCreateDialog from '@/features/people/CaseCreateDialog.vue'
import type { CaseType, LifecycleCase } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const createVisible = ref(false)

const initialType = typeof route.query.type === 'string' && ['onboarding', 'probation', 'offboarding'].includes(route.query.type)
  ? (route.query.type as CaseType)
  : 'onboarding'
const activeType = ref<CaseType>(initialType)
const statusFilter = ref('')

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

const list = useCursorList<LifecycleCase>({
  pageSize: 20,
  fetchPage: ({ cursor, pageSize }) =>
    caseApi.listCases(tenantId.value, activeType.value, {
      cursor,
      pageSize,
      status: statusFilter.value || undefined,
    }),
})

const tabs = [
  { key: 'onboarding', label: '入职' },
  { key: 'probation', label: '转正' },
  { key: 'offboarding', label: '离职' },
] as const

const statusOptions = [
  { label: '全部状态', value: '' },
  { label: '草稿', value: 'draft' },
  { label: '待审批', value: 'pending_approval' },
  { label: '已通过', value: 'approved' },
  { label: '已完成', value: 'completed' },
  { label: '已驳回', value: 'rejected' },
]

async function reload(): Promise<void> {
  list.reset()
  await list.loadFirst()
}

function switchType(type: CaseType): void {
  activeType.value = type
  void router.replace({ query: { type } })
}

function openCase(item: LifecycleCase): void {
  void router.push({
    name: 'people-case-detail',
    params: { tenantId: tenantId.value, caseId: item.caseId },
    query: { type: item.caseType },
  })
}

function onCreated(item: LifecycleCase): void {
  ElMessage.success('办理草稿已创建')
  openCase(item)
}

watch([activeType, statusFilter], () => {
  void reload()
})

onMounted(reload)
</script>

<template>
  <div class="page">
    <PageHeader title="入转离办理" description="办理清单、缺失资料、经办人、审批进度与生效日期集中呈现。">
      <template #actions>
        <el-button v-if="session.can('employee.lifecycle.manage')" type="primary" @click="createVisible = true">
          发起{{ tabs.find((tab) => tab.key === activeType)?.label }}
        </el-button>
      </template>
    </PageHeader>

    <div class="card">
      <el-tabs :model-value="activeType" @update:model-value="(value: string | number) => switchType(value as CaseType)">
        <el-tab-pane v-for="tab in tabs" :key="tab.key" :label="tab.label" :name="tab.key" />
      </el-tabs>

      <div class="filters">
        <el-select v-model="statusFilter" style="max-width: 180px">
          <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
        </el-select>
      </div>

      <ErrorNotice :error="list.error.value" :on-retry="reload" />

      <div class="table-scroll">
        <el-table :data="list.items.value" v-loading="list.loading.value" size="small" row-key="caseId">
          <el-table-column prop="employeeName" label="员工" width="120" />
          <el-table-column label="生效日期" width="120">
            <template #default="{ row }">{{ formatDate(row.effectiveOn) }}</template>
          </el-table-column>
          <el-table-column prop="ownerName" label="经办人" width="110" />
          <el-table-column label="缺失资料" min-width="180">
            <template #default="{ row }">
              <span v-if="row.missingItems.length === 0" class="muted">无</span>
              <span v-else class="warning-text">{{ row.missingItems.join('、') }}</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="130">
            <template #default="{ row }">
              <StatusTag :meta="metaOf(CASE_STATUS_META, row.status)" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button text type="primary" size="small" @click="openCase(row)">办理</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-if="!list.loading.value && list.items.value.length === 0" description="暂无办理记录" :image-size="72" />
      <CursorPager :has-more="list.hasMore.value" :loading="list.loading.value" :loaded="list.loaded.value" @more="list.loadMore" />
    </div>
    <CaseCreateDialog v-model="createVisible" :tenant-id="tenantId" :type="activeType" @created="onCreated" />
  </div>
</template>

<style scoped>
.filters {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.warning-text {
  color: #b45309;
}
</style>
