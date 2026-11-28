import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as recruitmentApi from '@/api/recruitment'

describe('招聘面试与 Offer 闭环', () => {
  it('申请→安排面试→提交反馈', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const requisition = await recruitmentApi.createRequisition(tenantId, { departmentId: 'dept_101', headcount: 1 })
    await recruitmentApi.submitRequisition(tenantId, requisition.requisitionId)
    const candidate = await recruitmentApi.createCandidate(tenantId, { fullName: '李四', phone: '13800002222' })
    const application = await recruitmentApi.createApplication(tenantId, {
      candidateId: candidate.candidateId,
      requisitionId: requisition.requisitionId,
    })

    const interview = await recruitmentApi.scheduleInterview(tenantId, application.applicationId, {
      round: 1,
      type: 'video',
      startAt: '2026-12-01T02:00:00Z',
      endAt: '2026-12-01T03:00:00Z',
    })
    expect(interview.round).toBe(1)
    expect(interview.status).toBe('scheduled')

    const withFeedback = await recruitmentApi.submitInterviewFeedback(tenantId, interview.interviewId, {
      recommendation: 'hire',
      feedback: '技术扎实',
    })
    expect(withFeedback.feedback.length).toBe(1)
    expect(withFeedback.status).toBe('completed')

    const listed = await recruitmentApi.listInterviews(tenantId, application.applicationId)
    expect(listed.items.length).toBe(1)
  })

  it('创建→发放→接受 Offer 后申请进入 hired', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const requisition = await recruitmentApi.createRequisition(tenantId, { departmentId: 'dept_101', headcount: 1 })
    await recruitmentApi.submitRequisition(tenantId, requisition.requisitionId)
    const candidate = await recruitmentApi.createCandidate(tenantId, { fullName: '王五', phone: '13800003333' })
    const application = await recruitmentApi.createApplication(tenantId, {
      candidateId: candidate.candidateId,
      requisitionId: requisition.requisitionId,
    })

    const offer = await recruitmentApi.createOffer(tenantId, application.applicationId, {
      compensation: '30000',
      currency: 'CNY',
      expiresAt: '2026-12-31',
    })
    expect(offer.status).toBe('draft')

    const issued = await recruitmentApi.issueOffer(tenantId, offer.offerId)
    expect(issued.status).toBe('issued')
    expect(issued.allowedActions).toContain('respond')

    const accepted = await recruitmentApi.respondOffer(tenantId, offer.offerId, true)
    expect(accepted.status).toBe('accepted')

    const applications = await recruitmentApi.listApplications(tenantId)
    const hired = applications.items.find((item) => item.applicationId === application.applicationId)
    expect(hired?.stage).toBe('hired')
  })
})

describe('招聘申请阶段流转', () => {
  it('按 allowedActions 逐级推进,拒绝后不可再流转', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const requisition = await recruitmentApi.createRequisition(tenantId, { departmentId: 'dept_101', headcount: 1 })
    await recruitmentApi.submitRequisition(tenantId, requisition.requisitionId)
    const candidate = await recruitmentApi.createCandidate(tenantId, { fullName: '王五', phone: '13800003333' })
    const application = await recruitmentApi.createApplication(tenantId, {
      candidateId: candidate.candidateId,
      requisitionId: requisition.requisitionId,
    })
    expect(application.allowedActions).toContain('advance:screening')

    const screening = await recruitmentApi.advanceApplication(tenantId, application.applicationId, { stage: 'screening' })
    expect(screening.stage).toBe('screening')
    const interview = await recruitmentApi.advanceApplication(tenantId, application.applicationId, { stage: 'interview' })
    expect(interview.stage).toBe('interview')
    const rejected = await recruitmentApi.advanceApplication(tenantId, application.applicationId, {
      stage: 'rejected',
      reasonCode: 'skills_mismatch',
    })
    expect(rejected.status).toBe('rejected')
    expect(rejected.allowedActions).toEqual([])
  })
})
