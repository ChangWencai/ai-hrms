<script setup lang="ts">
import { ref, watch } from 'vue'
import { getSelfProfile, listEmployees } from '@/api/employees'
import { createPerformanceReview, listPerformanceTemplates } from '@/api/performance'
import type { CreateReviewBody, PerformanceReview } from '@/api/performance'
import { listMembers } from '@/api/settings'
import type { PerformanceCycle, PerformanceTemplate } from '@/api/types'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { useSessionStore } from '@/stores/session'
import { ApiError, toApiError } from '@/utils/apiError'

const props = defineProps<{ tenantId: string; cycles: PerformanceCycle[] }>()
const visible = defineModel<boolean>({ required: true })
const emit = defineEmits<{ created: [review: PerformanceReview] }>()
const session = useSessionStore()
const blank = (): CreateReviewBody => ({ cycleId: '', templateId: '', subjectEmploymentId: '', reviewType: 'manager' })
const form = ref(blank())
const templates = ref<PerformanceTemplate[]>([])
const subjects = ref<{ id: string; name: string }[]>([])
const reviewers = ref<{ id: string; name: string }[]>([])
const lookupError = ref<ApiError | null>(null)
const saveError = ref<ApiError | null>(null)
const loading = ref(false)
const saving = ref(false)
let sequence = 0

async function load(): Promise<void> {
  const current = ++sequence
  const { tenantId } = props
  const { reviewType } = form.value
  loading.value = true
  lookupError.value = null
  async function getSubjects() {
    if (reviewType === 'self') {
      if (!session.can('employee.self.read')) return []
      const profile = await getSelfProfile(tenantId)
      return profile.employments.map((item) => ({ id: item.employmentId, name: `${profile.displayName} · ${item.employmentNumber} · ${item.legalEntityName}` }))
    }
    if (!session.can('employee.profile.read')) return []
    const options: { id: string; name: string }[] = []
    let cursor: string | null = null
    do {
      const result = await listEmployees(tenantId, { cursor, pageSize: 100 })
      options.push(...result.items.map((item) => ({ id: item.employmentId, name: `${item.displayName} · ${item.employeeNumber} · ${item.legalEntityName}` })))
      cursor = result.page.nextCursor
    } while (cursor && current === sequence)
    return options
  }
  async function getReviewers() {
    const options: { id: string; name: string }[] = []
    if (reviewType === 'self' || !session.can('tenant.member.read')) return options
    let cursor: string | undefined
    do {
      const result = await listMembers(tenantId, cursor)
      options.push(...result.items.filter((item) => item.status === 'active').map((item) => ({ id: item.membershipId, name: item.displayName })))
      cursor = result.page.nextCursor ?? undefined
    } while (cursor && current === sequence)
    return options
  }
  try {
    const [templateResult, subjectOptions, reviewerOptions] = await Promise.all([listPerformanceTemplates(tenantId), getSubjects(), getReviewers()])
    if (current !== sequence) return
    templates.value = templateResult.items.filter((item) => item.status === 'active')
    subjects.value = subjectOptions
    reviewers.value = reviewerOptions
    if (subjectOptions.length === 1 && !form.value.subjectEmploymentId) form.value.subjectEmploymentId = subjectOptions[0].id
    if (templates.value.length === 1 && !form.value.templateId) form.value.templateId = templates.value[0].templateId
  } catch (error) {
    if (current === sequence) lookupError.value = toApiError(error)
  } finally {
    if (current === sequence) loading.value = false
  }
}

watch([visible, () => props.tenantId], ([open]) => {
  if (!open) { sequence++; return }
  const cycles = props.cycles.filter((item) => item.status === 'open')
  form.value = { ...blank(), cycleId: cycles.length === 1 ? cycles[0].cycleId : '',
    reviewType: session.can('employee.profile.read') ? 'manager' : 'self' }
  subjects.value = []
  reviewers.value = []
  templates.value = []
  saveError.value = null
  void load()
})

function changeType(): void {
  form.value.subjectEmploymentId = ''
  form.value.reviewerMembershipId = undefined
  subjects.value = []
  reviewers.value = []
  saveError.value = null
  void load()
}

async function save(): Promise<void> {
  if (saving.value || loading.value || lookupError.value || !session.can('performance.review.write')) return
  const { tenantId } = props
  const body = { ...form.value, reviewerMembershipId: form.value.reviewType === 'self' ? undefined : form.value.reviewerMembershipId || undefined }
  if (!body.cycleId || !body.templateId || !body.subjectEmploymentId) {
    saveError.value = new ApiError({ status: 422, detail: '请选择绩效周期、模板和评价对象。' })
    return
  }
  saving.value = true
  saveError.value = null
  try {
    const review = await createPerformanceReview(tenantId, body)
    if (props.tenantId !== tenantId || !visible.value) return
    visible.value = false
    emit('created', review)
  } catch (error) {
    if (props.tenantId === tenantId) saveError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog v-model="visible" title="新建绩效评价" width="min(520px, 94vw)" :show-close="!saving"
    :close-on-click-modal="false" :close-on-press-escape="!saving">
    <ErrorNotice v-if="lookupError" :error="lookupError" :on-retry="load" />
    <ErrorNotice v-if="saveError" :error="saveError" />
    <el-form v-loading="loading" label-position="top" @submit.prevent="save">
      <el-form-item label="进行中的周期" required><el-select v-model="form.cycleId" no-data-text="请先开启绩效周期">
        <el-option v-for="item in cycles.filter((cycle) => cycle.status === 'open')" :key="item.cycleId" :label="item.name" :value="item.cycleId" />
      </el-select></el-form-item>
      <el-form-item label="评价模板" required><el-select v-model="form.templateId" no-data-text="请先创建绩效模板">
        <el-option v-for="item in templates" :key="item.templateId" :label="item.name" :value="item.templateId" />
      </el-select></el-form-item>
      <el-form-item label="评价类型" required><el-select v-model="form.reviewType" @change="changeType">
        <el-option v-if="session.can('employee.self.read')" label="自评" value="self" />
        <el-option v-if="session.can('employee.profile.read')" label="主管评价" value="manager" />
        <el-option v-if="session.can('employee.profile.read')" label="同事评价" value="peer" />
      </el-select></el-form-item>
      <el-form-item label="评价对象" required><el-select v-model="form.subjectEmploymentId" filterable no-data-text="暂无可选用工关系">
        <el-option v-for="item in subjects" :key="item.id" :label="item.name" :value="item.id" />
      </el-select></el-form-item>
      <el-form-item v-if="reviewers.length" label="评价人（默认当前成员）"><el-select v-model="form.reviewerMembershipId" clearable filterable>
        <el-option v-for="item in reviewers" :key="item.id" :label="item.name" :value="item.id" />
      </el-select></el-form-item>
    </el-form>
    <template #footer>
      <el-button :disabled="saving" @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" :disabled="loading || !!lookupError" @click="save">创建评价草稿</el-button>
    </template>
  </el-dialog>
</template>
