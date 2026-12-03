<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Search } from '@element-plus/icons-vue'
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
let keywordTimer: ReturnType<typeof setTimeout> | null = null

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

function cancelKeywordSearch(): void {
  if (keywordTimer !== null) clearTimeout(keywordTimer)
  keywordTimer = null
}

function searchNow(): void {
  cancelKeywordSearch()
  void reload()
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

watch(keyword, () => {
  cancelKeywordSearch()
  keywordTimer = setTimeout(() => {
    keywordTimer = null
    void reload()
  }, 250)
})

watch([departmentId, status], searchNow)

function clearFilters(): void {
  cancelKeywordSearch()
  keyword.value = ''
  departmentId.value = ''
  status.value = ''
}

onMounted(async () => {
  wideQuery = window.matchMedia('(min-width: 1280px)')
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
  cancelKeywordSearch()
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
    <div class="card filter-panel">
      <div class="filters filter-grid">
        <div class="filter-field filters__search">
          <label for="people-search">姓名或工号</label>
          <el-input
            id="people-search"
            v-model="keyword"
            aria-label="搜索姓名或工号"
            placeholder="输入姓名或工号"
            clearable
            @keyup.enter="searchNow"
          >
            <template #prefix><el-icon><Search /></el-icon></template>
          </el-input>
        </div>
        <div class="filter-field filters__department">
          <label for="people-department">部门</label>
          <el-select id="people-department" v-model="departmentId" aria-label="按部门筛选" placeholder="全部部门" clearable>
            <el-option v-for="item in departments" :key="item.departmentId" :label="item.name" :value="item.departmentId" />
          </el-select>
        </div>
        <div class="filter-field filters__status">
          <label for="people-status">用工状态</label>
          <el-select id="people-status" v-model="status" aria-label="按用工状态筛选" placeholder="全部用工状态">
            <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
          </el-select>
        </div>
      </div>

      <ErrorNotice :error="list.error.value" :on-retry="reload" />

      <div v-if="list.items.value.length > 0 || list.loading.value" class="people-results">
        <div class="people-table table-scroll">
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

        <div
          class="people-mobile-list"
          :class="{ 'is-loading': list.loading.value }"
          aria-label="员工列表"
          v-loading="list.loading.value"
          element-loading-text="正在加载员工"
        >
          <article v-for="row in list.items.value" :key="row.employmentId" class="people-mobile-card">
            <header class="people-mobile-card__head">
              <div class="people-mobile-card__name">
                <strong>{{ row.displayName }}</strong>
                <el-tag v-if="row.duplicateName" size="small" type="info">姓名相同</el-tag>
              </div>
              <StatusTag :meta="metaOf(EMPLOYMENT_STATUS_META, row.employmentStatus)" size="small" />
            </header>

            <dl class="people-mobile-card__facts">
              <div>
                <dt>工号</dt>
                <dd>{{ row.employeeNumber }}</dd>
              </div>
              <div class="people-mobile-card__entity">
                <dt>法人主体</dt>
                <dd>{{ row.legalEntityName }}</dd>
              </div>
              <div>
                <dt>部门</dt>
                <dd>{{ row.departmentName ?? '—' }}</dd>
              </div>
              <div>
                <dt>岗位</dt>
                <dd>{{ row.positionName ?? '—' }}</dd>
              </div>
              <div>
                <dt>入职日</dt>
                <dd>{{ formatDate(row.hiredOn) }}</dd>
              </div>
            </dl>

            <el-button class="people-mobile-card__action" @click="openProfile(row)">查看档案</el-button>
          </article>
        </div>
      </div>
      <el-empty
        v-if="!list.loading.value && list.items.value.length === 0"
        :description="keyword || departmentId || status ? '没有匹配的员工，试试清空筛选' : '目录中还没有员工'"
        :image-size="72"
      >
        <el-button v-if="keyword || departmentId || status" @click="clearFilters">清空筛选</el-button>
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
:deep(.el-table__row.is-selected > td.el-table__cell) {
  background: var(--ui-accent-soft);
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

@media (min-width: 1280px) {
  .people-layout {
    grid-template-columns: minmax(0, 1fr) 340px;
  }
}

.detail-panel {
  position: sticky;
  top: 112px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 20px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
  box-shadow: var(--ui-shadow-sm);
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

/* 员工目录的筛选区:紧凑一行,只作用于本页,不改全局 .filter-grid。 */
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 10px;
  margin-bottom: 12px;
  padding: 10px 12px;
  background: #fbfbfa;
  border-bottom: 1px solid var(--ui-line);
}

.filters .filter-field label {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--ui-ink-soft);
}

.filters__search {
  flex: 1 1 220px;
}

.filters__department,
.filters__status {
  flex: 0 0 150px;
}

.people-mobile-list {
  display: none;
}

.people-mobile-list.is-loading {
  min-height: 120px;
}

.people-mobile-card {
  min-width: 0;
  padding: 14px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: 10px;
  box-shadow: var(--ui-shadow-sm);
}

.people-mobile-card__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.people-mobile-card__name {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--ui-ink);
  font-size: 15px;
}

.people-mobile-card__facts {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin: 14px 0;
  padding-top: 12px;
  border-top: 1px solid var(--ui-line);
}

.people-mobile-card__facts > div {
  display: grid;
  gap: 3px;
  min-width: 0;
}

.people-mobile-card__facts dt {
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.people-mobile-card__facts dd {
  margin: 0;
  overflow-wrap: anywhere;
  color: var(--ui-ink);
  font-size: 13px;
  line-height: 1.5;
}

.people-mobile-card__entity {
  grid-column: 1 / -1;
}

.people-mobile-card__action {
  width: 100%;
  min-height: 44px;
}

:deep(.filters .el-input__prefix) {
  color: var(--ui-ink-faint);
}

.name-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

@container (max-width: 42rem) {
  .filters {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .filters__search,
  .filters .filter-field:first-child {
    grid-column: 1 / -1;
  }
}

@container (max-width: 20rem) {
  .filters {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 768px) {
  .people-table {
    display: none;
  }

  .people-mobile-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
}
</style>
