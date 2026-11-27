<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as performanceApi from '@/api/performance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { PerformanceCycle, PerformanceReview } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const cycles = ref<PerformanceCycle[]>([])
const reviews = ref<PerformanceReview[]>([])

// 目标管理:目标只能由主管确认,确认后结构性字段锁定,仅可更新进度。
const goalVisible = ref(false)
const goalSaving = ref(false)
const activeReview = ref<PerformanceReview | null>(null)
const goalDraft = ref({ goalId: '', result: '' })

function openGoals(review: PerformanceReview): void {
  activeReview.value = review
  goalDraft.value = { goalId: '', result: '' }
  goalVisible.value = true
}

async function confirmGoal(goalId: string): Promise<void> {
  goalSaving.value = true
  try {
    const updated = await performanceApi.confirmPerformanceGoal(tenantId.value, goalId)
    activeReview.value = updated
    ElMessage.success('目标已确认')
    await load()
  } catch (caught) {
    localError.value = toApiError(caught)
  } finally {
    goalSaving.value = false
  }
}

function startGoalResult(goalId: string): void {
  goalDraft.value = { goalId, result: '' }
}

async function saveGoalResult(): Promise<void> {
  if (!goalDraft.value.goalId) return
  if (goalSaving.value) return
  goalSaving.value = true
  try {
    const updated = await performanceApi.updatePerformanceGoal(tenantId.value, goalDraft.value.goalId, {
      result: goalDraft.value.result,
    })
    activeReview.value = updated
    goalDraft.value = { goalId: '', result: '' }
    ElMessage.success('进度已记录')
    await load()
  } catch (caught) {
    localError.value = toApiError(caught)
  } finally {
    goalSaving.value = false
  }
}
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const form = ref({ code: '', name: '', cycleType: 'quarterly', startsOn: '', endsOn: '' })

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [cycleResult, reviewResult] = await Promise.all([
      performanceApi.listPerformanceCycles(tenantId.value),
      performanceApi.listPerformanceReviews(tenantId.value),
    ])
    cycles.value = cycleResult.items
    reviews.value = reviewResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function createCycle(): Promise<void> {
  saving.value = true
  try {
    await performanceApi.createPerformanceCycle(tenantId.value, form.value)
    dialogVisible.value = false
    ElMessage.success('绩效周期已创建')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function openCycle(cycle: PerformanceCycle): Promise<void> {
  try {
    await performanceApi.openPerformanceCycle(tenantId.value, cycle.cycleId)
    ElMessage.success('绩效周期已开启')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

onMounted(load)
</script>

<template>
  <div class="performance-view">
    <PageHeader title="绩效" description="评价周期、评价进度与等级结果">
      <template #actions>
        <el-button size="small" type="primary" @click="dialogVisible = true">新建周期</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <template v-else>
      <el-card shadow="never" class="performance-view__section">
        <template #header><span class="performance-view__title">绩效周期</span></template>
        <EmptyState v-if="cycles.length === 0" title="还没有绩效周期" description="创建周期并开启后即可录入评价。" />
        <el-table v-else :data="cycles" size="small">
          <el-table-column prop="code" label="代码" width="120" />
          <el-table-column prop="name" label="名称" width="200" />
          <el-table-column prop="cycleType" label="类型" width="120" />
          <el-table-column label="区间" width="220">
            <template #default="{ row }">{{ row.startsOn }} ~ {{ row.endsOn }}</template>
          </el-table-column>
          <el-table-column prop="reviewCount" label="评价数" width="100" />
          <el-table-column prop="status" label="状态" width="100" />
          <el-table-column label="操作" width="120">
            <template #default="{ row }">
              <el-button v-if="row.allowedActions.includes('open')" link type="primary" @click="openCycle(row)">开启</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="performance-view__section">
        <template #header><span class="performance-view__title">评价</span></template>
        <EmptyState v-if="reviews.length === 0" title="暂无评价" description="周期开启后主管与本人可提交评价。" />
        <el-table v-else :data="reviews" size="small">
          <el-table-column prop="subjectName" label="评价对象" width="140" />
          <el-table-column prop="reviewType" label="类型" width="100" />
          <el-table-column prop="status" label="状态" width="120" />
          <el-table-column prop="overallRating" label="总体等级" width="100" />
          <el-table-column label="操作" width="100">
            <template #default="{ row }">
              <el-button link type="primary" @click="openGoals(row)">目标</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-dialog v-model="dialogVisible" title="新建绩效周期" width="480px">
        <el-form label-width="96px">
          <el-form-item label="代码"><el-input v-model="form.code" placeholder="2026Q4" /></el-form-item>
          <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
          <el-form-item label="类型">
            <el-select v-model="form.cycleType">
              <el-option label="季度" value="quarterly" />
              <el-option label="半年" value="half_yearly" />
              <el-option label="年度" value="annual" />
            </el-select>
          </el-form-item>
          <el-form-item label="开始日期"><el-date-picker v-model="form.startsOn" type="date" value-format="YYYY-MM-DD" /></el-form-item>
          <el-form-item label="结束日期"><el-date-picker v-model="form.endsOn" type="date" value-format="YYYY-MM-DD" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="dialogVisible = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="createCycle">创建</el-button>
        </template>
      </el-dialog>
    </template>
  </div>

    <el-dialog v-model="goalVisible" title="绩效目标" width="560px">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        title="目标由主管确认后锁定；确认后仍可记录进度与结果。"
      />
      <el-table :data="activeReview?.goals ?? []" size="small" class="goal-table">
        <el-table-column prop="title" label="目标" min-width="180" />
        <el-table-column prop="status" label="状态" width="110" />
        <el-table-column label="操作" width="180">
          <template #default="{ row }">
            <el-button v-if="row.status === 'draft'" link type="primary" :loading="goalSaving" @click="confirmGoal(row.goalId)">
              确认
            </el-button>
            <el-button link type="primary" @click="startGoalResult(row.goalId)">记录进度</el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-form v-if="goalDraft.goalId" label-width="90px" class="goal-form">
        <el-form-item label="进度结果">
          <el-input v-model="goalDraft.result" type="textarea" :rows="2" placeholder="记录完成情况或关键结果" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="goalSaving" @click="saveGoalResult">保存</el-button>
          <el-button @click="goalDraft = { goalId: '', result: '' }">取消</el-button>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="goalVisible = false">关闭</el-button>
      </template>
    </el-dialog>
</template>

<style scoped>
.performance-view__section {
  margin-bottom: 16px;
}
.performance-view__title {
  font-weight: 600;
}
</style>
