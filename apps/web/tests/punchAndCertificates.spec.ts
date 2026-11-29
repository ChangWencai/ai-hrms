import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as attendanceApi from '@/api/attendance'
import * as certificateApi from '@/api/certificates'
import * as trainingApi from '@/api/training'
import * as billingApi from '@/api/billing'

describe('本人打卡', () => {
  it('上班打卡写入后可查询,重复时间只保留一条', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const employmentId = 'empl_101'
    const first = await attendanceApi.createPunch(tenantId, {
      employmentId,
      punchType: 'out',
      punchedAt: '2026-11-03T10:00:00Z',
    })
    const again = await attendanceApi.createPunch(tenantId, {
      employmentId,
      punchType: 'out',
      punchedAt: '2026-11-03T10:00:00Z',
    })
    expect(again.punchId).toBe(first.punchId)
    const listed = await attendanceApi.listAttendanceRecords(tenantId, { employmentId })
    expect(listed.items.filter((item) => item.punchedAt === first.punchedAt).length).toBe(1)
  })
})

describe('证明开具', () => {
  it('员工申请后可由人事开具', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const request = await certificateApi.requestCertificate(tenantId, {
      certificateType: 'employment_proof',
      purpose: '签证',
    })
    expect(request.status).toBe('submitted')
    const issued = await certificateApi.issueCertificate(tenantId, request.requestId, { validTo: '2026-12-31' })
    expect(issued.status).toBe('issued')
    expect(issued.issuedNo).toBeTruthy()
  })

  it('驳回必须给出原因', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const request = await certificateApi.requestCertificate(tenantId, { certificateType: 'salary_proof' })
    await expect(certificateApi.rejectCertificate(tenantId, request.requestId, '')).rejects.toBeTruthy()
    const rejected = await certificateApi.rejectCertificate(tenantId, request.requestId, '用途说明不完整')
    expect(rejected.status).toBe('rejected')
    expect(rejected.rejectedReason).toBe('用途说明不完整')
  })
})

describe('培训场次', () => {
  it('发布课程后可新增场次并报名', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const course = await trainingApi.createTrainingCourse(tenantId, {
      code: 'TRN-NEW-1',
      title: '新员工安全培训',
      deliveryType: 'online',
    })
    await trainingApi.publishTrainingCourse(tenantId, course.courseId)
    const created = await trainingApi.createTrainingSession(tenantId, course.courseId, {
      code: 'S1',
      startsAt: '2026-12-10T01:00:00Z',
      endsAt: '2026-12-10T02:00:00Z',
      capacity: 10,
    })
    expect(created.sessionCode).toBe('S1')
    const sessions = await trainingApi.listTrainingSessions(tenantId, course.courseId)
    expect(sessions.items.length).toBe(1)
    const enrollment = await trainingApi.enrollTrainingSession(tenantId, created.sessionId)
    expect(enrollment.sessionId).toBe(created.sessionId)
  })
})

describe('平台套餐', () => {
  it('可新建套餐并修改状态', async () => {
    freshApp()
    await loginAs('13600000000')
    const created = await billingApi.createBillingPlan({
      code: 'scale',
      name: '规模版',
      monthlyPriceCents: 59900,
      seatQuota: 200,
      aiRunsPerMonth: 1000,
      aiTokenQuota: 5000000,
    })
    expect(created).toMatchObject({ planCode: 'scale', aiRunsPerMonth: 1000, aiTokenQuota: 5000000 })
    const updated = await billingApi.updateBillingPlan(created.planId, { aiRunsPerMonth: 0, aiTokenQuota: 0, seatQuota: 0, status: 'retired' })
    expect(updated.status).toBe('retired')
    expect(updated.aiRunsPerMonth).toBeUndefined()
    expect(updated.aiTokenQuota).toBeUndefined()
    expect(updated.seatQuota).toBeUndefined()
  })
})
