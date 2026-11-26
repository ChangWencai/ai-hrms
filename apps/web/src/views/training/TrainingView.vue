<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as trainingApi from '@/api/training'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { TrainingCourse, TrainingEnrollment } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const courses = ref<TrainingCourse[]>([])
const enrollments = ref<TrainingEnrollment[]>([])
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const dialogVisible = ref(false)
const form = ref({ code: '', title: '', deliveryType: 'online', durationMinutes: 60 })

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

async function createCourse(): Promise<void> {
  saving.value = true
  try {
    await trainingApi.createTrainingCourse(tenantId.value, {
      code: form.value.code,
      title: form.value.title,
      deliveryType: form.value.deliveryType,
      durationMinutes: Number(form.value.durationMinutes) || undefined,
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
      <el-card shadow="never" class="training-view__section">
        <template #header><span class="training-view__title">课程</span></template>
        <EmptyState v-if="courses.length === 0" title="还没有课程" description="创建课程后发布，即可安排场次与报名。" />
        <el-table v-else :data="courses" size="small">
          <el-table-column prop="courseCode" label="代码" width="120" />
          <el-table-column prop="title" label="标题" width="220" />
          <el-table-column prop="deliveryType" label="授课方式" width="120" />
          <el-table-column prop="durationMinutes" label="时长(分钟)" width="110" />
          <el-table-column prop="sessionCount" label="场次" width="80" />
          <el-table-column prop="status" label="状态" width="100" />
          <el-table-column label="操作" width="110">
            <template #default="{ row }">
              <el-button v-if="row.allowedActions.includes('publish')" link type="primary" @click="publish(row)">发布</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="training-view__section">
        <template #header><span class="training-view__title">我的报名</span></template>
        <EmptyState v-if="enrollments.length === 0" title="暂无报名" description="报名记录会显示在这里。" />
        <el-table v-else :data="enrollments" size="small">
          <el-table-column prop="courseTitle" label="课程" width="220" />
          <el-table-column prop="status" label="状态" width="120" />
          <el-table-column prop="result" label="成绩" width="120" />
        </el-table>
      </el-card>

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
</style>
