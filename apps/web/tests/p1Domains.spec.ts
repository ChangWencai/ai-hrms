import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as recruitmentApi from '@/api/recruitment'
import * as payrollApi from '@/api/payroll'
import * as performanceApi from '@/api/performance'
import * as trainingApi from '@/api/training'

describe('P1 业务域 API', () => {
  it('招聘:创建需求→提交发布→登记候选人→投递', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const requisition = await recruitmentApi.createRequisition(tenantId, { departmentId: 'dept_101', headcount: 2, requirements: '后端' })
    expect(requisition.status).toBe('draft')
    const submitted = await recruitmentApi.submitRequisition(tenantId, requisition.requisitionId)
    expect(submitted.status).toBe('open')
    const candidate = await recruitmentApi.createCandidate(tenantId, { fullName: '张三', phone: '13800001111' })
    expect(candidate.fullName).toBe('张三')
    const application = await recruitmentApi.createApplication(tenantId, {
      candidateId: candidate.candidateId, requisitionId: requisition.requisitionId,
    })
    expect(application.stage).toBe('applied')
    const listed = await recruitmentApi.listApplications(tenantId)
    // 种子数据自带一条申请,新建后共两条。
    expect(listed.items.length).toBe(2)
    expect(listed.items.some((item) => item.applicationId === application.applicationId)).toBe(true)
  })

  it('薪酬:开启薪酬月→核算→审批', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const period = await payrollApi.createPayrollPeriod(tenantId, { year: 2026, month: 3 })
    expect(period.status).toBe('open')
    const run = await payrollApi.runPayroll(tenantId, period.periodId)
    expect(run.status).toBe('calculated')
    const approved = await payrollApi.approvePayrollRun(tenantId, run.runId)
    expect(approved.status).toBe('approved')
    const payslips = await payrollApi.listPayslips(tenantId)
    expect(Array.isArray(payslips.items)).toBe(true)
  })

  it('绩效:创建周期→开启→查询评价', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const cycle = await performanceApi.createPerformanceCycle(tenantId, {
      code: '2026Q4', name: '2026 Q4', cycleType: 'quarterly', startsOn: '2026-10-01', endsOn: '2026-12-31',
    })
    expect(cycle.status).toBe('draft')
    const opened = await performanceApi.openPerformanceCycle(tenantId, cycle.cycleId)
    expect(opened.status).toBe('open')
    const reviews = await performanceApi.listPerformanceReviews(tenantId)
    expect(Array.isArray(reviews.items)).toBe(true)
  })

  it('培训:创建课程→发布→查询报名', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const course = await trainingApi.createTrainingCourse(tenantId, { code: 'SEC101', title: '信息安全', deliveryType: 'online' })
    expect(course.status).toBe('draft')
    const published = await trainingApi.publishTrainingCourse(tenantId, course.courseId)
    expect(published.status).toBe('active')
    const enrollments = await trainingApi.listTrainingEnrollments(tenantId)
    expect(Array.isArray(enrollments.items)).toBe(true)
  })
})
