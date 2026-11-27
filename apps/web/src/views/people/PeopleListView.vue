<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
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
  try {
    const response = await orgApi.getDepartments(tenantId.value)
    departments.value = response.items
  } catch {
    departments.value = []
  }
  await list.loadFirst()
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
        <el-table :data="list.items.value" v-loading="list.loading.value" size="small" row-key="employmentId">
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
  </div>
</template>

<style scoped>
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