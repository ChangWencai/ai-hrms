<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as performanceApi from '@/api/performance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { ApiError, toApiError } from '@/utils/apiError'
import type { PerformanceCycle } from '@/api/types'
import type { PerformanceGoal, PerformanceReview } from '@/api/performance'
import { useSessionStore } from '@/stores/session'
import ReviewCreateDialog from '@/features/performance/ReviewCreateDialog.vue'
import ReviewResultDialog from '@/features/performance/ReviewResultDialog.vue'
import StatusTag from '@/components/StatusTag.vue'
import { metaOf, PERFORMANCE_STATUS_META } from '@/utils/status'

const route = useRoute()
const session = useSessionStore()
const writable = computed(() => session.can('performance.review.write'))
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const cycles = ref<PerformanceCycle[]>([])
const reviews = ref<PerformanceReview[]>([])
const reviewCreateVisible = ref(false)
const reviewVisible = ref(false)
const selectedReview = ref<PerformanceReview | null>(null)
const cycleBusy = ref(false)
const distributionCycle = ref<PerformanceCycle | null>(null)
const distribution = ref<performanceApi.PerformanceDistribution | null>(null)
const distributionError = ref<ApiError | null>(null)
const distributionVisible = ref(false)
const distributionLoading = ref(false)
const cycleStatus = (cycleId: string) => cycles.value.find((item) => item.cycleId === cycleId)?.status
const archived = (review: PerformanceReview) => cycleStatus(review.cycleId) === 'closed'
const isReviewer = (review: PerformanceReview) => review.reviewerMembershipId === session.activeMembership?.membershipId
const noteWritable = computed(() => writable.value && reviews.value.some((item) => item.reviewId === noteReviewId.value && isReviewer(item) && !archived(item)))

function openReview(review: PerformanceReview): void {
  selectedReview.value = review
  reviewVisible.value = true
}

function replaceReview(review: PerformanceReview): void {
  const index = reviews.value.findIndex((item) => item.reviewId === review.reviewId)
  if (index < 0) reviews.value.unshift(review)
  else reviews.value.splice(index, 1, review)
}

async function reviewCreated(review: PerformanceReview): Promise<void> {
  ElMessage.success('评价草稿已创建')
  if (isReviewer(review)) {
    replaceReview(review)
    openReview(review)
  }
  await load()
}

async function showDistribution(cycle: PerformanceCycle): Promise<void> {
  const tenant = tenantId.value
  distributionCycle.value = cycle
  distribution.value = null
  distributionError.value = null
  distributionVisible.value = true
  distributionLoading.value = true
  try {
    const data = await performanceApi.getPerformanceDistribution(tenant, cycle.cycleId)
    if (tenant === tenantId.value && distributionCycle.value?.cycleId === cycle.cycleId) distribution.value = data
  } catch (error) {
    if (tenant === tenantId.value && distributionCycle.value?.cycleId === cycle.cycleId) distributionError.value = toApiError(error)
  } finally {
    if (tenant === tenantId.value && distributionCycle.value?.cycleId === cycle.cycleId) distributionLoading.value = false
  }
}

// 目标管理:目标只能由主管确认,确认后结构性字段锁定,仅可更新进度。
const goalVisible = ref(false)
const goalSaving = ref(false)
const activeReview = ref<PerformanceReview | null>(null)
const goalMode = ref<'add' | 'edit' | 'result' | null>(null)
const goalDraft = ref({ goalId: '', title: '', description: '', target: '', result: '' })
const goalError = ref<ApiError | null>(null)
const goalWritable = computed(() => writable.value && activeReview.value?.status === 'draft' && isReviewer(activeReview.value) && !archived(activeReview.value))
const noteError = ref<ApiError | null>(null)
let noteSequence = 0

// 面谈记录:一次评价可有多条,只追加不覆盖。
const noteVisible = ref(false)
const noteReviewId = ref('')
const noteSaving = ref(false)
const notes = ref<performanceApi.InterviewNote[]>([])
const noteForm = ref({ interviewedAt: '', summary: '', agreements: '', nextSteps: '' })

async function openNotes(review: PerformanceReview): Promise<void> {
  notes.value = []
  noteReviewId.value = review.reviewId
  noteForm.value = { interviewedAt: '', summary: '', agreements: '', nextSteps: '' }
  noteVisible.value = true
  await loadNotes()
}

async function loadNotes(): Promise<void> {
  const current = ++noteSequence
  noteError.value = null
  try {
    const result = await performanceApi.listInterviewNotes(tenantId.value, noteReviewId.value)
    if (current === noteSequence) notes.value = result.items
  } catch (caught) {
    if (current === noteSequence) noteError.value = toApiError(caught)
  }
}

async function saveNote(): Promise<void> {
  if (noteSaving.value || !noteWritable.value) return
  const current = noteSequence
  noteError.value = null
  const form = noteForm.value
  if (!form.summary.trim() && !form.agreements.trim() && !form.nextSteps.trim()) {
    noteError.value = new ApiError({ status: 422, detail: '面谈小结、达成的共识与后续计划至少填写一项' })
    return
  }
  noteSaving.value = true
  try {
    const result = await performanceApi.addInterviewNote(tenantId.value, noteReviewId.value, {
      interviewedAt: form.interviewedAt || undefined,
      summary: form.summary || undefined,
      agreements: form.agreements || undefined,
      nextSteps: form.nextSteps || undefined,
    })
    if (current !== noteSequence) return
    notes.value = result.items
    noteForm.value = { interviewedAt: form.interviewedAt, summary: '', agreements: '', nextSteps: '' }
    ElMessage.success('面谈记录已保存')
  } catch (caught) {
    if (current === noteSequence) noteError.value = toApiError(caught)
  } finally {
    noteSaving.value = false
  }
}

function openGoals(review: PerformanceReview): void {
  activeReview.value = review
  goalMode.value = null
  goalError.value = null
  goalVisible.value = true
}

function editGoal(mode: 'add' | 'edit' | 'result', goal?: PerformanceGoal): void {
  goalMode.value = mode
  goalError.value = null
  goalDraft.value = { goalId: goal?.goalId ?? '', title: goal?.title ?? '', description: '', target: goal?.target ?? '', result: goal?.result ?? '' }
}

async function mutateGoal(action: (tenant: string, review: PerformanceReview) => Promise<PerformanceReview>, message: string): Promise<void> {
  const tenant = tenantId.value
  const review = activeReview.value
  if (!review || !goalWritable.value || goalSaving.value) return
  goalSaving.value = true
  goalError.value = null
  try {
    const updated = await action(tenant, review)
    if (tenant !== tenantId.value) return
    replaceReview(updated)
    if (activeReview.value?.reviewId === updated.reviewId) {
      activeReview.value = updated
      goalMode.value = null
    }
    ElMessage.success(message)
  } catch (error) {
    if (tenant === tenantId.value && activeReview.value?.reviewId === review.reviewId) goalError.value = toApiError(error)
  } finally {
    goalSaving.value = false
  }
}

function confirmGoal(goalId: string): Promise<void> {
  return mutateGoal((tenant, review) => performanceApi.confirmPerformanceGoal(tenant, goalId, review.reviewId), '目标已确认')
}

function saveGoal(): void {
  const { goalId, title, description, target, result } = goalDraft.value
  if (goalMode.value === 'result') {
    if (!result.trim()) {
      goalError.value = new ApiError({ status: 422, detail: '请填写进度结果。' })
      return
    }
    void mutateGoal((tenant, review) => performanceApi.updatePerformanceGoal(tenant, goalId, { result: result.trim() }, review.reviewId), '进度已记录')
  } else {
    if (!title.trim()) {
      goalError.value = new ApiError({ status: 422, detail: '请填写目标标题。' })
      return
    }
    const body = { title: title.trim(), description: description.trim() || undefined, target: target.trim() || undefined }
    if (goalMode.value === 'edit') void mutateGoal((tenant, review) => performanceApi.updatePerformanceGoal(tenant, goalId, body, review.reviewId), '目标已更新')
    if (goalMode.value === 'add') void mutateGoal((tenant, review) => performanceApi.addPerformanceGoal(tenant, review.reviewId, body), '目标已创建')
  }
}
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const cycleError = ref<ApiError | null>(null)
let loadSequence = 0
const form = ref({ code: '', name: '', cycleType: 'quarterly', startsOn: '', endsOn: '' })

async function load(): Promise<void> {
  const tenant = tenantId.value
  const current = ++loadSequence
  if (!tenant) return
  loading.value = true
  localError.value = null
  try {
    const [cycleResult, reviewResult] = await Promise.all([
      performanceApi.listPerformanceCycles(tenant),
      performanceApi.listPerformanceReviews(tenant),
    ])
    if (current !== loadSequence) return
    cycles.value = cycleResult.items
    reviews.value = reviewResult.items
  } catch (error) {
    if (current === loadSequence) localError.value = toApiError(error)
  } finally {
    if (current === loadSequence) loading.value = false
  }
}

function startCycle(): void {
  cycleError.value = null
  form.value = { code: '', name: '', cycleType: 'quarterly', startsOn: '', endsOn: '' }
  dialogVisible.value = true
}

async function createCycle(): Promise<void> {
  if (saving.value || !writable.value) return
  const tenant = tenantId.value
  const body = { ...form.value, code: form.value.code.trim(), name: form.value.name.trim() }
  if (!body.code || !body.name || !body.startsOn || !body.endsOn || body.startsOn > body.endsOn) {
    cycleError.value = new ApiError({ status: 422, detail: '请填写周期代码、名称和日期，结束日期不能早于开始日期。' })
    return
  }
  saving.value = true
  cycleError.value = null
  try {
    await performanceApi.createPerformanceCycle(tenant, body)
    if (tenant !== tenantId.value) return
    dialogVisible.value = false
    ElMessage.success('绩效周期已创建')
    await load()
  } catch (error) {
    if (tenant === tenantId.value) cycleError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}

async function changeCycle(cycle: PerformanceCycle, action: 'open' | 'close'): Promise<void> {
  if (cycleBusy.value || !writable.value) return
  const tenant = tenantId.value
  cycleBusy.value = true
  try {
    if (action === 'close') {
      try {
        await ElMessageBox.confirm(`归档「${cycle.name}」后，不能重新开启。`, '归档绩效周期', { type: 'warning', confirmButtonText: '确认归档', cancelButtonText: '取消' })
      } catch { return }
      if (tenant !== tenantId.value) return
      await performanceApi.closePerformanceCycle(tenant, cycle.cycleId)
    } else await performanceApi.openPerformanceCycle(tenant, cycle.cycleId)
    if (tenant !== tenantId.value) return
    ElMessage.success(action === 'close' ? '绩效周期已归档' : '绩效周期已开启')
    await load()
  } catch (error) {
    if (tenant === tenantId.value) ElMessage.error(toApiError(error).detail)
  } finally {
    cycleBusy.value = false
  }
}

watch(tenantId, () => {
  cycles.value = []
  reviews.value = []
  dialogVisible.value = reviewCreateVisible.value = reviewVisible.value = goalVisible.value = noteVisible.value = distributionVisible.value = false
  selectedReview.value = activeReview.value = distributionCycle.value = null
  noteSequence++
  notes.value = []
  void load()
}, { immediate: true })
</script>

<template>
  <div class="performance-view">
    <PageHeader title="绩效" description="评价周期、评价进度与等级结果">
      <template #actions>
        <el-button v-if="writable" size="small" type="primary" @click="startCycle">新建周期</el-button>
        <el-button v-if="writable" size="small" :disabled="!cycles.some((item) => item.status === 'open')" @click="reviewCreateVisible = true">新建评价</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" :on-retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <template v-else>
      <section class="performance-view__section">
        <h2 class="performance-view__title">绩效周期</h2>
        <EmptyState v-if="cycles.length === 0" title="还没有绩效周期" description="创建周期并开启后即可录入评价。" />
        <el-table v-else :data="cycles" size="small">
          <el-table-column prop="code" label="代码" min-width="120" />
          <el-table-column prop="name" label="名称" min-width="180" />
          <el-table-column prop="cycleType" label="类型" min-width="110" />
          <el-table-column label="区间" min-width="200">
            <template #default="{ row }">{{ row.startsOn }} ~ {{ row.endsOn }}</template>
          </el-table-column>
          <el-table-column prop="reviewCount" label="评价数" width="100" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }"><StatusTag :meta="metaOf(PERFORMANCE_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="操作" width="200">
            <template #default="{ row }">
              <el-button v-if="writable && row.allowedActions.includes('open')" link type="primary" :disabled="cycleBusy" @click="changeCycle(row, 'open')">开启</el-button>
              <el-button v-if="writable && row.status === 'open'" link type="primary" :disabled="cycleBusy" @click="changeCycle(row, 'close')">归档</el-button>
              <el-button link type="primary" @click="showDistribution(row)">等级分布</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      <section class="performance-view__section">
        <h2 class="performance-view__title">评价</h2>
        <EmptyState v-if="reviews.length === 0" title="暂无评价" description="周期开启后主管与本人可提交评价。" />
        <el-table v-else :data="reviews" size="small">
          <el-table-column prop="subjectName" label="评价对象" min-width="140" />
          <el-table-column label="周期" min-width="150"><template #default="{ row }">{{ cycles.find((item) => item.cycleId === row.cycleId)?.name ?? row.cycleId }}</template></el-table-column>
          <el-table-column prop="reviewType" label="类型" width="100" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(PERFORMANCE_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column prop="overallRating" label="总体等级" width="100" />
          <el-table-column label="操作" width="220">
            <template #default="{ row }">
              <el-button link type="primary" @click="openReview(row)">{{ !archived(row) && writable && row.allowedActions.includes('submit') ? '填写评价' : !archived(row) && row.allowedActions.includes('acknowledge') ? '查看并确认' : '查看详情' }}</el-button>
              <el-button link type="primary" @click="openGoals(row)">目标</el-button>
              <el-button link type="primary" @click="openNotes(row)">面谈</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      <el-dialog v-model="dialogVisible" title="新建绩效周期" width="min(480px, 94vw)" :show-close="!saving" :close-on-click-modal="false" :close-on-press-escape="!saving">
        <ErrorNotice v-if="cycleError" :error="cycleError" />
        <el-form label-width="96px">
          <el-form-item label="代码"><el-input v-model="form.code" placeholder="2026Q4" /></el-form-item>
          <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
          <el-form-item label="类型">
            <el-select v-model="form.cycleType">
              <el-option label="月度" value="monthly" />
              <el-option label="季度" value="quarterly" />
              <el-option label="半年" value="half_yearly" />
              <el-option label="年度" value="annual" />
            </el-select>
          </el-form-item>
          <el-form-item label="开始日期"><el-date-picker v-model="form.startsOn" type="date" value-format="YYYY-MM-DD" /></el-form-item>
          <el-form-item label="结束日期"><el-date-picker v-model="form.endsOn" type="date" value-format="YYYY-MM-DD" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button :disabled="saving" @click="dialogVisible = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="createCycle">创建</el-button>
        </template>
      </el-dialog>
    </template>
  </div>

    <ReviewCreateDialog v-model="reviewCreateVisible" :tenant-id="tenantId" :cycles="cycles" @created="reviewCreated" />
    <ReviewResultDialog v-model="reviewVisible" :tenant-id="tenantId" :review-id="selectedReview?.reviewId ?? ''"
      :archived="selectedReview ? archived(selectedReview) : false" @updated="replaceReview" />

    <el-dialog v-model="distributionVisible" :title="(distributionCycle?.name ?? '') + ' · 等级分布'" width="min(480px, 94vw)">
      <ErrorNotice v-if="distributionError" :error="distributionError" :on-retry="() => distributionCycle && showDistribution(distributionCycle)" />
      <el-skeleton v-else-if="distributionLoading" :rows="3" animated />
      <template v-else-if="distribution">
        <p>评价总数 {{ distribution.total }}，已提交或已确认 {{ distribution.submitted }}。</p>
        <el-table :data="performanceApi.RATING_LEVELS.map((level) => ({ level, count: distribution?.counts[level] ?? 0 }))" size="small">
          <el-table-column prop="level" label="等级" /><el-table-column prop="count" label="评价数" />
        </el-table>
      </template>
    </el-dialog>

    <el-dialog v-model="goalVisible" title="绩效目标" width="min(720px, 94vw)" :show-close="!goalSaving" :close-on-click-modal="false" :close-on-press-escape="!goalSaving">
      <ErrorNotice v-if="goalError" :error="goalError" />
      <el-alert type="info" :closable="false" show-icon title="目标确认后锁定；评价提交前仍可记录进度与结果。" />
      <el-button v-if="goalWritable" class="goal-control" type="primary" plain size="small" :disabled="goalSaving" @click="editGoal('add')">新增目标</el-button>
      <el-table :data="activeReview?.goals ?? []" size="small" class="goal-control">
        <el-table-column prop="title" label="目标" min-width="130" />
        <el-table-column prop="target" label="目标值" min-width="90" />
        <el-table-column prop="result" label="进度结果" min-width="110" />
        <el-table-column label="状态" width="110">
          <template #default="{ row }"><StatusTag :meta="metaOf(PERFORMANCE_STATUS_META, row.status)" size="small" /></template>
        </el-table-column>
        <el-table-column v-if="goalWritable" label="操作" width="170">
          <template #default="{ row }">
            <el-button v-if="row.status === 'draft' && activeReview?.reviewType === 'manager'" link type="primary" :disabled="goalSaving" @click="confirmGoal(row.goalId)">确认</el-button>
            <el-button v-if="row.status === 'draft'" link type="primary" :disabled="goalSaving" @click="editGoal('edit', row)">编辑</el-button>
            <el-button link type="primary" :disabled="goalSaving" @click="editGoal('result', row)">记录进度</el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-form v-if="goalMode && goalWritable" label-width="100px" class="goal-control" @submit.prevent="saveGoal">
        <template v-if="goalMode !== 'result'">
          <el-form-item label="目标标题" required><el-input v-model="goalDraft.title" maxlength="255" /></el-form-item>
          <el-form-item :label="goalMode === 'edit' ? '更新描述' : '目标描述'"><el-input v-model="goalDraft.description" type="textarea" /></el-form-item>
          <el-form-item label="目标值"><el-input v-model="goalDraft.target" /></el-form-item>
        </template>
        <el-form-item v-else label="进度结果" required><el-input v-model="goalDraft.result" type="textarea" /></el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="goalSaving" @click="saveGoal">保存目标</el-button>
          <el-button :disabled="goalSaving" @click="goalMode = null">取消</el-button>
        </el-form-item>
      </el-form>
      <template #footer><el-button :disabled="goalSaving" @click="goalVisible = false">关闭</el-button></template>
    </el-dialog>

    <el-dialog v-model="noteVisible" title="绩效面谈记录" width="min(600px, 94vw)" :show-close="!noteSaving" :close-on-click-modal="false" :close-on-press-escape="!noteSaving">
      <ErrorNotice v-if="noteError" :error="noteError" :on-retry="loadNotes" />
      <el-alert type="info" :closable="false" show-icon title="面谈记录只追加不覆盖，历史会谈内容会一直保留。" />
      <el-table :data="notes" size="small" class="note-table">
        <el-table-column prop="interviewedAt" label="日期" width="120" />
        <el-table-column prop="summary" label="小结" min-width="140" />
        <el-table-column prop="agreements" label="共识" min-width="140" />
        <el-table-column prop="nextSteps" label="后续" min-width="140" />
      </el-table>
      <el-form v-if="noteWritable" label-width="90px" class="note-form">
        <el-form-item label="面谈日期">
          <el-date-picker v-model="noteForm.interviewedAt" value-format="YYYY-MM-DD" />
        </el-form-item>
        <el-form-item label="面谈小结">
          <el-input v-model="noteForm.summary" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="达成共识">
          <el-input v-model="noteForm.agreements" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="后续计划">
          <el-input v-model="noteForm.nextSteps" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="noteSaving" @click="saveNote">保存记录</el-button>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button :disabled="noteSaving" @click="noteVisible = false">关闭</el-button>
      </template>
    </el-dialog>
</template>

<style scoped>
.performance-view__section :deep(.el-empty) {
  align-items: flex-start;
  padding: 12px 0 20px;
  text-align: left;
}

.performance-view__section :deep(.el-empty__description) {
  text-align: left;
}

.performance-view__section {
  padding: 20px 0 24px;
  border-top: 1px solid var(--ui-line);
}

.performance-view__section:first-of-type {
  border-top: 0;
  padding-top: 8px;
}
.goal-control, .note-form, .note-table {
  margin-top: 12px;
}
.performance-view__title {
  margin: 0 0 12px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ui-ink-soft);
  letter-spacing: 0.02em;
}
</style>
