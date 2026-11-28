import { apiGet, apiPost, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
import type { TrainingCourse, TrainingEnrollment, TrainingSession } from './types'

export function listTrainingCourses(tenantId: string): Promise<{ items: TrainingCourse[] }> {
  return apiGet<{ items: TrainingCourse[] }>(tenantPath(tenantId, '/training/courses'))
}

export function createTrainingCourse(
  tenantId: string,
  body: {
    code: string
    title: string
    deliveryType: string
    durationMinutes?: number
    description?: string
    /** 讲师姓名(后端加密存储) */
    instructorName?: string
  },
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

/** 课程场次列表 */
export function listTrainingSessions(tenantId: string, courseId: string): Promise<{ items: TrainingSession[] }> {
  return apiGet<{ items: TrainingSession[] }>(
    tenantPath(tenantId, '/training/courses/' + encodeURIComponent(courseId) + '/sessions'),
  )
}

/** 新建课程场次 */
export function createTrainingSession(
  tenantId: string,
  courseId: string,
  body: { code: string; startsAt: string; endsAt: string; timezone?: string; capacity?: number; objectives?: string },
): Promise<TrainingSession> {
  return apiPost<TrainingSession>(
    tenantPath(tenantId, '/training/courses/' + encodeURIComponent(courseId) + '/sessions'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

/** 报名(不传 employmentId 即本人报名) */
export function enrollTrainingSession(
  tenantId: string,
  sessionId: string,
  employmentId?: string,
): Promise<TrainingEnrollment> {
  return apiPost<TrainingEnrollment>(
    tenantPath(tenantId, '/training/sessions/' + encodeURIComponent(sessionId) + '/enrollments'),
    employmentId ? { employmentId } : {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

/** 完成学习记录 */
export function completeTrainingEnrollment(
  tenantId: string,
  enrollmentId: string,
  result?: string,
): Promise<TrainingEnrollment> {
  return apiPost<TrainingEnrollment>(
    tenantPath(tenantId, '/training/enrollments/' + encodeURIComponent(enrollmentId) + '/actions/complete'),
    result ? { result } : {},
  )
}

