import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { TrainingCourse, TrainingEnrollment } from './types'

export function listTrainingCourses(tenantId: string): Promise<{ items: TrainingCourse[] }> {
  return apiGet<{ items: TrainingCourse[] }>(tenantPath(tenantId, '/training/courses'))
}

export function createTrainingCourse(
  tenantId: string,
  body: { code: string; title: string; deliveryType: string; durationMinutes?: number; description?: string },
): Promise<TrainingCourse> {
  return apiPost<TrainingCourse>(tenantPath(tenantId, '/training/courses'), body, { idempotencyKey: createIdempotencyKey() })
}

export function publishTrainingCourse(tenantId: string, courseId: string): Promise<TrainingCourse> {
  return apiPost<TrainingCourse>(
    tenantPath(tenantId, '/training/courses/' + encodeURIComponent(courseId) + '/actions/publish'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function listTrainingEnrollments(tenantId: string): Promise<{ items: TrainingEnrollment[] }> {
  return apiGet<{ items: TrainingEnrollment[] }>(tenantPath(tenantId, '/training/enrollments'))
}
