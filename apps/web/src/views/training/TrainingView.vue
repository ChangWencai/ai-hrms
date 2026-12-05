<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as trainingApi from '@/api/training'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'
import { metaOf, TRAINING_STATUS_META } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { TrainingCourse, TrainingEnrollment, TrainingSession } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const courses = ref<TrainingCourse[]>([])
const enrollments = ref<TrainingEnrollment[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const form = ref({ code: '', title: '', deliveryType: 'online', durationMinutes: 60, instructorName: '' })

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [courseResult, enrollmentResult] = await Promise.all([
      trainingApi.listTrainingCourses(tenantId.value),
      trainingApi.listTrainingEnrollments(tenantId.value),
    ])
    courses.value = courseResult.items
    enrollments.value = enrollmentResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 场次与报名:课程的场次展开后可报名 */
const activeCourse = ref<TrainingCourse | null>(null)
const sessions = ref<TrainingSession[]>([])
const sessionLoading = ref(false)
const sessionDialog = ref(false)
const sessionForm = ref({ code: '', startsAt: '', endsAt: '', capacity: 0 })

function courseRowClass({ row }: { row: TrainingCourse }): string {
  return row.courseId === activeCourse.value?.courseId ? 'is-selected' : ''
}

function openSessionDialog(): void {
  sessionForm.value = { code: '', startsAt: '', endsAt: '', capacity: 0 }
  sessionDialog.value = true
}

async function createSession(): Promise<void> {
  if (!activeCourse.value) return
  saving.value = true
  try {
    await trainingApi.createTrainingSession(tenantId.value, activeCourse.value.courseId, {
      code: sessionForm.value.code,
      startsAt: sessionForm.value.startsAt,
      endsAt: sessionForm.value.endsAt,
      capacity: Number(sessionForm.value.capacity) || undefined,
    })
    sessionDialog.value = false
    ElMessage.success('场次已创建')
    await openSessions(activeCourse.value)
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function openSessions(course: TrainingCourse): Promise<void> {
  activeCourse.value = course
  sessionLoading.value = true
  localError.value = null
  try {
    sessions.value = (await trainingApi.listTrainingSessions(tenantId.value, course.courseId)).items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    sessionLoading.value = false
  }
}

async function enroll(session: TrainingSession): Promise<void> {
  try {
    await trainingApi.enrollTrainingSession(tenantId.value, session.sessionId)
    ElMessage.success('报名成功')
    await load()
    if (activeCourse.value) await openSessions(activeCourse.value)
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function complete(enrollment: TrainingEnrollment): Promise<void> {
  try {
    await trainingApi.completeTrainingEnrollment(tenantId.value, enrollment.enrollmentId)
    ElMessage.success('已记录完成')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function createCourse(): Promise<void> {
  saving.value = true
  try {
    await trainingApi.createTrainingCourse(tenantId.value, {
      code: form.value.code,
      title: form.value.title,
      deliveryType: form.value.deliveryType,
      durationMinutes: Number(form.value.durationMinutes) || undefined,
      instructorName: form.value.instructorName || undefined,
    })
    dialogVisible.value = false
    ElMessage.success('课程已创建')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function publish(course: TrainingCourse): Promise<void> {
  try {
    await trainingApi.publishTrainingCourse(tenantId.value, course.courseId)
    ElMessage.success('课程已发布')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

onMounted(load)
</script>

<template>
  <div class="training-view">
    <PageHeader title="培训" description="课程、场次与本人报名">
      <template #actions>
        <el-button size="small" type="primary" @click="dialogVisible = true">新建课程</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <template v-else>
      <section class="flat-section">
        <h2 class="flat-section__title">课程</h2>
        <EmptyState v-if="courses.length === 0" title="还没有课程" description="创建课程后发布，即可安排场次与报名。" />
        <el-table
          v-else
          :data="courses"
          size="small"
          :row-class-name="courseRowClass"
          @row-click="openSessions"
        >
          <el-table-column prop="courseCode" label="代码" min-width="120" />
          <el-table-column prop="title" label="标题" min-width="220" />
          <el-table-column prop="deliveryType" label="授课方式" min-width="120" />
          <el-table-column prop="durationMinutes" label="时长(分钟)" min-width="110" />
          <el-table-column prop="instructorName" label="讲师" min-width="140">
            <template #default="{ row }">{{ row.instructorName ?? '—' }}</template>
          </el-table-column>
          <el-table-column prop="sessionCount" label="场次" width="80" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }"><StatusTag :meta="metaOf(TRAINING_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="操作" width="110">
            <template #default="{ row }">
              <el-button v-if="row.allowedActions.includes('publish')" link type="primary" @click="publish(row)">发布</el-button>
              <el-button link type="primary" @click="openSessions(row)">场次</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      <section v-if="activeCourse" class="flat-section">
        <div class="training-view__header">
          <h2 class="flat-section__title">{{ activeCourse.title }} · 场次</h2>
          <el-button v-if="activeCourse.status === 'active'" size="small" type="primary" @click="openSessionDialog">新增场次</el-button>
        </div>
        <el-skeleton v-if="sessionLoading" :rows="2" animated />
        <EmptyState v-else-if="sessions.length === 0" title="暂无场次" description="课程发布后可安排场次。" />
        <el-table v-else :data="sessions" size="small">
          <el-table-column prop="sessionCode" label="场次" width="160" />
          <el-table-column label="时间" width="260">
            <template #default="{ row }">{{ formatDateTime(row.startsAt) }} – {{ formatDateTime(row.endsAt) }}</template>
          </el-table-column>
          <el-table-column label="报名/容量" width="120">
            <template #default="{ row }">{{ row.enrolled }}/{{ row.capacity ?? '不限' }}</template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }"><StatusTag :meta="metaOf(TRAINING_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="操作">
            <template #default="{ row }">
              <el-button link type="primary" @click="enroll(row)">报名</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      <section class="flat-section">
        <h2 class="flat-section__title">我的报名</h2>
        <EmptyState v-if="enrollments.length === 0" title="暂无报名" description="报名记录会显示在这里。" />
        <el-table v-else :data="enrollments" size="small">
          <el-table-column prop="courseTitle" label="课程" width="220" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(TRAINING_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column prop="result" label="成绩" width="120" />
          <el-table-column label="操作" width="120">
            <template #default="{ row }">
              <el-button v-if="row.status !== 'completed'" link type="primary" @click="complete(row)">完成学习</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      <el-dialog v-model="sessionDialog" title="新增场次" width="480px">
        <el-form label-width="96px">
          <el-form-item label="场次编码"><el-input v-model="sessionForm.code" placeholder="例：2026Q1-01" /></el-form-item>
          <el-form-item label="开始时间">
            <el-date-picker v-model="sessionForm.startsAt" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" />
          </el-form-item>
          <el-form-item label="结束时间">
            <el-date-picker v-model="sessionForm.endsAt" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" />
          </el-form-item>
          <el-form-item label="容量">
            <el-input-number v-model="sessionForm.capacity" :min="0" :max="999" />
            <span class="training-view__hint">0 表示不限</span>
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="sessionDialog = false">取消</el-button>
          <el-button
            type="primary"
            :loading="saving"
            :disabled="!sessionForm.code || !sessionForm.startsAt || !sessionForm.endsAt"
            @click="createSession"
          >
            创建
          </el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="dialogVisible" title="新建课程" width="480px">
        <el-form label-width="96px">
          <el-form-item label="课程代码"><el-input v-model="form.code" /></el-form-item>
          <el-form-item label="课程标题"><el-input v-model="form.title" /></el-form-item>
          <el-form-item label="授课方式">
            <el-select v-model="form.deliveryType">
              <el-option label="线上" value="online" />
              <el-option label="线下" value="offline" />
              <el-option label="混合" value="blended" />
            </el-select>
          </el-form-item>
          <el-form-item label="时长(分钟)"><el-input-number v-model="form.durationMinutes" :min="0" :max="600" /></el-form-item>
          <el-form-item label="讲师"><el-input v-model="form.instructorName" placeholder="选填" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="dialogVisible = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="createCourse">创建</el-button>
        </template>
      </el-dialog>
    </template>
  </div>
</template>

<style scoped>
.training-view__section {
  margin-bottom: 16px;
}
.training-view__title {
  font-weight: 600;
}
:deep(.el-table__row) {
  cursor: pointer;
}

.training-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.training-view__hint {
  margin-left: 8px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>
