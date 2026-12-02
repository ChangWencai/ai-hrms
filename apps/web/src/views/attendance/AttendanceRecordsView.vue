<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as attendanceApi from '@/api/attendance'
import { useEmploymentDirectory } from '@/composables/useEmploymentDirectory'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { ElMessage } from 'element-plus'
import { toApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { ApiError } from '@/utils/apiError'
import type { AttendancePunch } from '@/api/types'

/**
 * 考勤记录:展示原始打卡流水。后端该接口按用工关系查询,
 * 因此必须指定用工关系后再加载。
 */
const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const {
  canReadDirectory,
  employments,
  loading: employeeLoading,
  unavailable: employeeLookupUnavailable,
  load: loadEmployments,
} = useEmploymentDirectory(tenantId)
const employmentId = ref('')
const employmentIdsText = ref('')
const fromDate = ref('')
const toDate = ref('')
const records = ref<AttendancePunch[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const queried = ref(false)

const punchTypeLabels: Record<string, string> = {
  in: '上班',
  out: '下班',
}
const sourceLabels: Record<string, string> = {
  web: '网页',
  mobile: '移动端',
  device: '考勤机',
  adjustment: '补卡',
  import: '导入',
}

function labelOf(map: Record<string, string>, code: string): string {
  return map[code] ?? code
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  const employment = employmentId.value.trim()
    || employmentIdsText.value.trim()
  if (!employment) {
    ElMessage.warning('请先填写用工关系')
    return
  }
  loading.value = true
  localError.value = null
  try {
    const result = await attendanceApi.listAttendanceRecords(tenantId.value, {
      employmentId: employment,
      fromDate: fromDate.value || undefined,
      toDate: toDate.value || undefined,
      limit: 100,
    })
    records.value = result.items
    queried.value = true
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  // 只有明确带了 employmentId 查询参数时才自动加载。
  const fromQuery = route.query.employmentId
  if (typeof fromQuery === 'string' && fromQuery) {
    employmentId.value = fromQuery
    void load()
  }
  if (canReadDirectory.value) void loadEmployments()
})
</script>

<template>
  <div class="attendance-records-view">
    <PageHeader title="考勤记录" description="按用工关系与日期范围查询原始打卡流水（含补卡写入的记录）。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="attendance-records-view__search filter-panel">
      <div class="attendance-records-view__search-fields filter-grid">
        <div class="filter-field attendance-records-view__employee">
          <template v-if="canReadDirectory && !employeeLookupUnavailable">
            <label for="records-employee">员工（必选）</label>
            <el-select
              id="records-employee" v-model="employmentId" filterable clearable
              :loading="employeeLoading" :disabled="employeeLoading" placeholder="搜索姓名、工号或部门"
            >
              <el-option v-for="item in employments" :key="item.employmentId" :label="item.label" :value="item.employmentId" />
            </el-select>
          </template>
          <template v-else>
            <label for="records-employment-id">用工关系编号（必填）</label>
            <el-input id="records-employment-id" v-model="employmentIdsText" placeholder="输入用工关系编号" @keyup.enter="load" />
          </template>
        </div>
        <div class="filter-field">
          <label for="records-from">开始日期</label>
          <el-date-picker id="records-from" v-model="fromDate" type="date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" placeholder="选择日期" />
        </div>
        <div class="filter-field">
          <label for="records-to">结束日期</label>
          <el-date-picker id="records-to" v-model="toDate" type="date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" placeholder="选择日期" />
        </div>
        <div class="filter-actions">
          <el-button type="primary" :loading="loading" @click="load">查询</el-button>
        </div>
      </div>
      <p v-if="employeeLookupUnavailable && canReadDirectory" class="attendance-records-view__hint">
        员工列表暂不可用，请输入用工关系编号。
      </p>
    </el-card>

    <el-skeleton v-if="loading" :rows="4" animated />
    <template v-else>
      <div v-if="queried" class="attendance-records-view__summary">共 {{ records.length }} 条打卡记录</div>
      <el-card shadow="never">
        <template #header><span>打卡流水</span></template>
        <EmptyState
          v-if="records.length === 0"
          title="暂无打卡记录"
          :description="queried ? '该用工关系在此区间没有打卡。' : '选择或填写用工关系后查询。'"
        />
        <el-table v-else :data="records" size="small">
          <el-table-column label="类型" width="100">
            <template #default="{ row }">{{ labelOf(punchTypeLabels, row.punchType) }}</template>
          </el-table-column>
          <el-table-column label="打卡时间" min-width="200">
            <template #default="{ row }">{{ formatDateTime(row.punchedAt) }}</template>
          </el-table-column>
          <el-table-column prop="timezone" label="时区" width="160" />
          <el-table-column label="来源" width="120">
            <template #default="{ row }">{{ labelOf(sourceLabels, row.sourceCode) }}</template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.attendance-records-view__search {
  margin-bottom: 16px;
}

.attendance-records-view__search-fields {
  grid-template-columns: minmax(0, 18rem) repeat(2, minmax(0, 12rem)) max-content;
}

@container (max-width: 43rem) {
  .attendance-records-view__search-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .attendance-records-view__employee,
  .attendance-records-view__search-fields .filter-actions {
    grid-column: 1 / -1;
  }

  .attendance-records-view__search-fields .el-button {
    flex: 1;
  }
}

@container (max-width: 21rem) {
  .attendance-records-view__search-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}

.attendance-records-view__hint {
  margin-top: 10px;
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.attendance-records-view__summary {
  margin-bottom: 12px;
  font-weight: 600;
}
</style>
