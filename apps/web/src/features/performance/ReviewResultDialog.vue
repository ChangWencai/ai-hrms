<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { acknowledgePerformanceReview, getPerformanceReview, RATING_LEVELS, submitPerformanceReview } from '@/api/performance'
import type { PerformanceReview, SubmitReviewBody } from '@/api/performance'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { useSessionStore } from '@/stores/session'
import { ApiError, toApiError } from '@/utils/apiError'
import { ElMessage } from 'element-plus'

const props = defineProps<{ tenantId: string; reviewId: string; archived: boolean }>()
const visible = defineModel<boolean>({ required: true })
const emit = defineEmits<{ updated: [review: PerformanceReview] }>()
const session = useSessionStore()
const review = ref<PerformanceReview>()
const form = ref<SubmitReviewBody>({ overallRating: '', narrative: '', ratings: [] })
const loading = ref(false)
const saving = ref(false)
const error = ref<ApiError | null>(null)
const canSubmit = computed(() => !props.archived && session.can('performance.review.write') && review.value?.allowedActions.includes('submit'))
const canAcknowledge = computed(() => !props.archived && review.value?.allowedActions.includes('acknowledge'))
let sequence = 0

async function load(): Promise<void> {
  const current = ++sequence
  loading.value = true
  error.value = null
  review.value = undefined
  try {
    const result = await getPerformanceReview(props.tenantId, props.reviewId)
    if (current !== sequence) return
    review.value = result
    form.value = {
      overallRating: result.overallRating ?? '', narrative: result.narrative ?? '',
      ratings: result.ratings.map(({ sectionId, rating, comments }) => ({ sectionId, rating: rating ?? '', comments: comments ?? '' })),
    }
  } catch (caught) {
    if (current === sequence) error.value = toApiError(caught)
  } finally {
    if (current === sequence) loading.value = false
  }
}

watch([visible, () => props.tenantId, () => props.reviewId], ([open]) => {
  if (open) void load()
  else { sequence++; review.value = undefined; form.value = { overallRating: '', narrative: '', ratings: [] } }
})

async function act(action: 'submit' | 'acknowledge'): Promise<void> {
  if (saving.value || (action === 'submit' ? !canSubmit.value : !canAcknowledge.value)) return
  const body = { ...form.value, ratings: form.value.ratings.filter((item) => item.rating) }
  if (action === 'submit' && (!body.overallRating || !body.ratings.length || form.value.ratings.some((item) => item.comments.trim() && !item.rating))) {
    error.value = new ApiError({ status: 422, detail: '请选择总体等级，至少为一个维度评分；填写评语的维度也需要评分。' })
    return
  }
  const current = sequence
  saving.value = true
  error.value = null
  try {
    const updated = action === 'submit' ? await submitPerformanceReview(props.tenantId, props.reviewId, body)
      : await acknowledgePerformanceReview(props.tenantId, props.reviewId)
    if (current !== sequence) return
    ElMessage.success(action === 'submit' ? '评价已提交' : '评价已确认')
    emit('updated', updated)
    visible.value = false
  } catch (caught) {
    if (current === sequence) error.value = toApiError(caught)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog v-model="visible" :title="canSubmit ? '填写绩效评价' : '绩效评价详情'" width="min(620px, 94vw)"
    :show-close="!saving" :close-on-click-modal="false" :close-on-press-escape="!saving">
    <ErrorNotice v-if="error" :error="error" :on-retry="review ? undefined : load" />
    <el-skeleton v-if="loading" :rows="4" animated />
    <template v-if="review">
      <p>评价对象：{{ review.subjectName || review.subjectEmploymentId }}</p>
      <el-form v-if="canSubmit" label-position="top" @submit.prevent="act('submit')">
        <el-form-item label="总体等级" required><el-select v-model="form.overallRating">
          <el-option v-for="level in RATING_LEVELS" :key="level" :value="level" />
        </el-select></el-form-item>
        <el-form-item label="总体评语"><el-input v-model="form.narrative" type="textarea" /></el-form-item>
        <template v-for="(item, index) in form.ratings" :key="item.sectionId">
          <el-form-item :label="review.ratings[index].title + '等级'"><el-select v-model="item.rating" clearable>
            <el-option v-for="level in RATING_LEVELS" :key="level" :value="level" />
          </el-select></el-form-item>
          <el-form-item :label="review.ratings[index].title + '评语'"><el-input v-model="item.comments" type="textarea" /></el-form-item>
        </template>
      </el-form>
      <template v-else>
        <p>总体等级：{{ review.overallRating || '未评分' }}</p>
        <p v-if="review.narrative">总体评语：{{ review.narrative }}</p>
        <p v-if="review.submittedAt">提交时间：{{ new Date(review.submittedAt).toLocaleString() }}</p>
        <p v-if="review.acknowledgedAt">确认时间：{{ new Date(review.acknowledgedAt).toLocaleString() }}</p>
        <el-table :data="review.ratings" size="small">
          <el-table-column prop="title" label="维度" /><el-table-column prop="rating" label="等级" />
          <el-table-column prop="comments" label="评语" />
        </el-table>
      </template>
    </template>
    <template #footer>
      <el-button :disabled="saving" @click="visible = false">关闭</el-button>
      <el-button v-if="canSubmit" type="primary" :loading="saving" @click="act('submit')">提交评价</el-button>
      <el-button v-if="canAcknowledge" type="primary" :loading="saving" @click="act('acknowledge')">确认已阅</el-button>
    </template>
  </el-dialog>
</template>
