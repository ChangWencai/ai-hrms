<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import * as employeeApi from '@/api/employees'
import * as orgApi from '@/api/org'
import { useCursorList } from '@/composables/useCursorList'
import { useSessionStore } from '@/stores/session'
import { formatDate } from '@/utils/format'
import { EMPLOYMENT_STATUS_META, metaOf } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CursorPager from '@/components/CursorPager.vue'
import type { Department, EmployeeDirectoryItem } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const keyword = ref(typeof route.query.keyword === 'string' ? route.query.keyword : '')
const departmentId = ref(typeof route.query.departmentId === 'string' ? route.query.departmentId : '')
const status = ref(typeof route.query.status === 'string' ? route.query.status : '')
const departments = ref<Department[]>([])

/** 宽屏下点行不跳页,右侧就地展示档案摘要。 */
const wide = ref(false)
const selected = ref<EmployeeDirectoryItem | null>(null)
let wideQuery: MediaQueryList | null = null

function handleWideChange(event: MediaQueryListEvent): void {
  wide.value = event.matches
  if (!event.matches) selected.value = null
}

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

// 导出员工目录 CSV:个人数据批量导出,前端按 employee.profile.read 显示入口
const exporting = ref(false)
async function exportDirectory(): Promise<void> {
  if (!tenantId.value || exporting.value) return
  exporting.value = true
  try {
    const { blob, filename } = await employeeApi.exportEmployees(tenantId.value)
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
  } finally {
    exporting.value = false
  }
}

const list = useCursorList<EmployeeDirectoryItem>({
  pageSize: 20,
  fetchPage: ({ cursor, pageSize }) =>
    employeeApi.listEmployees(tenantId.value, {
      cursor,
      pageSize,
      keyword: keyword.value || undefined,
      departmentId: departmentId.value || undefined,
      status: status.value || undefined,
    }),
})

const statusOptions = [
  { label: '全部用工状态', value: '' },
  { label: '试用期', value: 'probation' },
  { label: '在职', value: 'active' },
  { label: '离职办理中', value: 'leaving' },
]

function syncQuery(): void {
  void router.replace({
    query: {
      ...(keyword.value ? { keyword: keyword.value } : {}),
      ...(departmentId.value ? { departmentId: departmentId.value } : {}),
      ...(status.value ? { status: status.value } : {}),
    },
  })
}

async function reload(): Promise<void> {
  list.reset()
  syncQuery()
  await list.loadFirst()
}

function openRow(row: EmployeeDirectoryItem): void {
  if (wide.value) {
    selected.value = row
    return
  }
  void router.push({
    name: 'people-detail',
    params: { tenantId: tenantId.value, employeeId: row.employeeId },
    query: { employmentId: row.employmentId },
  })
}

function rowClassName({ row }: { row: EmployeeDirectoryItem }): string {
  return row.employmentId === selected.value?.employmentId ? 'is-selected' : ''
}

function openProfile(row: EmployeeDirectoryItem): void {
  void router.push({
    name: 'people-detail',
    params: { tenantId: tenantId.value, employeeId: row.employeeId },
    query: { employmentId: row.employmentId },
  })
}

watch([keyword, departmentId, status], () => {
  void reload()
})

onMounted(async () => {
  wideQuery = window.matchMedia('(min-width: 1600px)')
  wide.value = wideQuery.matches
  wideQuery.addEventListener('change', handleWideChange)
  try {
    const response = await orgApi.getDepartments(tenantId.value)
    departments.value = response.items
  } catch {
    departments.value = []
  }
  await list.loadFirst()
  if (wide.value && !selected.value) selected.value = list.items.value[0] ?? null
})

onBeforeUnmount(() => {
  wideQuery?.removeEventListener('change', handleWideChange)
})
</script>

<template>
  <div class="page">
    <PageHeader title="员工目录" description="目录按用工关系列出工号、法人主体、部门与岗位；同一自然人多行时标明姓名相同。">
      <template #actions>
        <el-button v-if="session.can('employee.lifecycle.read')" @click="router.push('/t/' + tenantId + '/people/cases')">入转离办理</el-button>
        <el-button :loading="exporting" @click="exportDirectory">导出 CSV</el-button>
      </template>
    </PageHeader>

    <div class="people-layout">
    <div class="card">
      <div class="filters">
        <el-input v-model="keyword" placeholder="搜索姓名或工号" clearable style="max-width: 220px" />
        <el-select v-model="departmentId" placeholder="部门" clearable style="max-width: 180px">
          <el-option v-for="item in departments" :key="item.departmentId" :label="item.name" :value="item.departmentId" />
        </el-select>
        <el-select v-model="status" placeholder="用工状态" style="max-width: 160px">
          <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
        </el-select>
      </div>

      <ErrorNotice :error="list.error.value" :on-retry="reload" />

      <div class="table-scroll">
        <el-table
          :data="list.items.value"
          v-loading="list.loading.value"
          size="small"
          row-key="employmentId"
          :row-class-name="rowClassName"
          @row-click="openRow"
        >
          <el-table-column label="姓名" min-width="150">
            <template #default="{ row }">
              <span class="name-cell">
                <span>{{ row.displayName }}</span>
                <el-tag v-if="row.duplicateName" size="small" type="info">姓名相同</el-tag>
              </span>
            </template>
          </el-table-column>
          <el-table-column prop="employeeNumber" label="工号" width="110" />
          <el-table-column prop="legalEntityName" label="法人主体" min-width="180" />
          <el-table-column label="部门" min-width="120">
            <template #default="{ row }">{{ row.departmentName ?? '—' }}</template>
          </el-table-column>
          <el-table-column label="岗位" min-width="120">
            <template #default="{ row }">{{ row.positionName ?? '—' }}</template>
          </el-table-column>
          <el-table-column label="用工状态" width="110">
            <template #default="{ row }">
              <StatusTag :meta="metaOf(EMPLOYMENT_STATUS_META, row.employmentStatus)" />
            </template>
          </el-table-column>
          <el-table-column label="入职日" width="110">
            <template #default="{ row }">{{ formatDate(row.hiredOn) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button text type="primary" size="small" @click="openRow(row)">查看</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty
        v-if="!list.loading.value && list.items.value.length === 0"
        :description="keyword || departmentId || status ? '没有匹配的员工，试试清空筛选' : '目录中还没有员工'"
        :image-size="72"
      >
        <el-button v-if="keyword || departmentId || status" @click="keyword = ''; departmentId = ''; status = ''">清空筛选</el-button>
      </el-empty>
      <CursorPager :has-more="list.hasMore.value" :loading="list.loading.value" :loaded="list.loaded.value" @more="list.loadMore" />
    </div>

    <aside v-if="wide" class="detail-panel">
      <template v-if="selected">
        <div class="detail-panel__head">
          <h2>{{ selected.displayName }}</h2>
          <el-tag v-if="selected.duplicateName" size="small" type="info">姓名相同</el-tag>
        </div>
        <p class="detail-panel__meta">{{ selected.employeeNumber }} · {{ selected.legalEntityName }}</p>
        <dl class="detail-list">
          <div><dt>部门</dt><dd>{{ selected.departmentName ?? '未分配' }}</dd></div>
          <div><dt>岗位</dt><dd>{{ selected.positionName ?? '未分配' }}</dd></div>
          <div><dt>用工状态</dt><dd><StatusTag :meta="metaOf(EMPLOYMENT_STATUS_META, selected.employmentStatus)" /></dd></div>
          <div><dt>入职日</dt><dd>{{ formatDate(selected.hiredOn) }}</dd></div>
        </dl>
        <div class="detail-panel__actions">
          <el-button type="primary" @click="openProfile(selected)">查看档案</el-button>
          <el-button v-if="session.can('employee.lifecycle.read')" @click="router.push('/t/' + tenantId + '/people/cases')">入转离办理</el-button>
        </div>
      </template>
      <p v-else class="detail-panel__empty">选择左侧一名员工查看摘要。</p>
    </aside>
    </div>
  </div>
</template>

<style scoped>
:deep(.el-table__row.is-selected) {
  background: #f1efeb;
}

:deep(.el-table__row) {
  cursor: pointer;
}

.people-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 20px;
  align-items: start;
}

@media (min-width: 1600px) {
  .people-layout {
    grid-template-columns: minmax(0, 1fr) 360px;
  }
}

.detail-panel {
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

.detail-panel__head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.detail-panel__head h2 {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
}

.detail-panel__meta {
  margin: 0;
  color: var(--ui-ink-soft);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.detail-list {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  border-top: 1px solid var(--ui-line);
  padding-top: 12px;
}

.detail-list div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}

.detail-list dt {
  color: var(--ui-ink-soft);
  font-size: 13px;
}

.detail-list dd {
  margin: 0;
  font-size: 13px;
  text-align: right;
}

.detail-panel__actions {
  display: flex;
  gap: 8px;
  padding-top: 4px;
}

.detail-panel__empty {
  margin: 0;
  color: var(--ui-ink-faint);
  font-size: 13px;
  line-height: 1.7;
}

.filters {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.name-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
</style>