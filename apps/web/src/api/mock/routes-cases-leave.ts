import type {
  CaseType,
  LeaveApplication,
  LeaveBalance,
  LeavePreview,
  LifecycleCase,
  SubmitLeaveRequest,
  WorkflowInstance,
} from '@/api/types'
import type { CaseCreateBodies } from '@/api/cases'
import { LEAVE_TYPES } from './db'
import type { MockLeaveDraft, MockWorkflowTask, TenantDataset } from './db'
import { MockProblem } from './types'
import {
  bodyOf,
  created,
  define,
  nowIso,
  ok,
  paginate,
  readPage,
  requireCapability,
  requireIdempotency,
  requireIfMatch,
  requireString,
  requireTenant,
  createEntityId,
} from './routes-core'

/* -------------------------------- 入转离办理 ------------------------------- */

const CASE_FAMILIES: { path: string; caseType: CaseType; label: string }[] = [
  { path: 'onboarding-cases', caseType: 'onboarding', label: '入职' },
  { path: 'probation-reviews', caseType: 'probation', label: '转正' },
  { path: 'offboarding-cases', caseType: 'offboarding', label: '离职' },
]

function findCase(dataset: TenantDataset, caseId: string, caseType: CaseType): LifecycleCase {
  const item = dataset.cases.find((entry) => entry.caseId === caseId && entry.caseType === caseType)
  if (!item) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  return item
}

function workflowHr(dataset: TenantDataset): { membershipId: string | null; displayName: string } {
  const member = dataset.members.find(
    (item) => item.status === 'active' && item.roles.some((role) => role.name.includes('HR')),
  )
  return { membershipId: member?.membershipId ?? null, displayName: member?.displayName ?? '人事审批人' }
}

function workflowManager(dataset: TenantDataset): { membershipId: string | null; displayName: string } {
  const member =
    dataset.members.find((item) => item.status === 'active' && item.roles.some((role) => role.name === '部门经理')) ??
    dataset.members.find((item) => item.status === 'active')
  return { membershipId: member?.membershipId ?? null, displayName: member?.displayName ?? '直属上级' }
}

function membershipIdByName(dataset: TenantDataset, name: string | null): string | null {
  if (!name) return workflowHr(dataset).membershipId
  const member = dataset.members.find((item) => item.displayName === name && item.status === 'active')
  return member?.membershipId ?? workflowHr(dataset).membershipId
}

function syncCaseFromInstance(dataset: TenantDataset, instance: WorkflowInstance): void {
  const item = dataset.cases.find((entry) => entry.caseId === instance.subjectId)
  if (!item) return
  if (instance.status === 'completed') {
    item.status = 'approved'
    item.allowedActions = ['complete_case']
  } else if (instance.status === 'rejected') {
    item.status = 'rejected'
    item.allowedActions = ['update_case', 'submit_workflow']
  }
  item.version += 1
  item.updatedAt = nowIso()
}

for (const family of CASE_FAMILIES) {
  define('POST', '/v1/tenants/:tenantId/' + family.path, (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.manage')
    const { dataset, membership } = tenant
    requireIdempotency(ctx)
    let employeeId: string
    let employeeName: string
    let effectiveOn: string
    let summaryFields: LifecycleCase['summaryFields']
    if (family.caseType === 'onboarding') {
      const body = bodyOf<CaseCreateBodies['onboarding']>(ctx)
      const entity = dataset.legalEntities?.find((item) => item.id === body.legalEntityId && item.status === 'active')
      const department = dataset.departments.find((item) => item.departmentId === body.departmentId && item.status === 'active')
      const position = dataset.positions.find((item) => item.positionId === body.positionId && item.status === 'active')
      if (!entity || !department || !position) {
        throw new MockProblem(422, 'VALIDATION_FAILED', '请选择有效的法人主体、部门和岗位。')
      }
      if ('employeeId' in body) {
        const existing = dataset.employees.find((item) => item.employeeId === body.employeeId)
        if (!existing) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '员工不存在。')
        employeeId = existing.employeeId
        employeeName = existing.displayName
      } else {
        employeeId = createEntityId('emp')
        employeeName = requireString(body.newEmployee?.displayName, 'newEmployee.displayName')
      }
      effectiveOn = requireString(body.targetStartOn, 'targetStartOn')
      if (body.probationEndsOn && body.probationEndsOn <= effectiveOn) {
        throw new MockProblem(422, 'VALIDATION_FAILED', '试用期结束日期必须晚于入职日期。')
      }
      summaryFields = [
        { label: '法人主体', value: entity.name }, { label: '部门', value: department.name },
        { label: '岗位', value: position.name }, { label: '预计入职日', value: effectiveOn },
      ]
    } else {
      const body = bodyOf<CaseCreateBodies['probation'] | CaseCreateBodies['offboarding']>(ctx)
      const employmentId = requireString(body.employmentId, 'employmentId')
      const employee = dataset.employees.find((person) => person.employments.some((item) => item.employmentId === employmentId))
      const employment = employee?.employments.find((item) => item.employmentId === employmentId)
      if (!employee || !employment) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '用工关系不存在。')
      employeeId = employee.employeeId
      employeeName = employee.displayName
      if ('requestedLastDay' in body) {
        if (employment.status === 'terminated') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该用工关系已结束。')
        effectiveOn = requireString(body.requestedLastDay, 'requestedLastDay')
        if (effectiveOn < employment.hiredOn) throw new MockProblem(422, 'VALIDATION_FAILED', '离职日不能早于入职日。')
        summaryFields = [{ label: '申请离职日', value: effectiveOn }, { label: '离职原因', value: body.reasonCode ?? '' }]
      } else {
        if (family.caseType === 'offboarding') requireString(undefined, 'requestedLastDay')
        if (employment.status !== 'probation') throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该用工关系当前不在试用期。')
        effectiveOn = body.dueOn ?? nowIso().slice(0, 10)
        summaryFields = [{ label: '评价截止日期', value: effectiveOn }, { label: '试用期评价', value: body.evaluation ?? '' }]
      }
    }
    const item: LifecycleCase = {
      caseId: createEntityId({ onboarding: 'onb', probation: 'prb', offboarding: 'off' }[family.caseType]),
      caseType: family.caseType, status: 'draft', employeeId, employeeName, effectiveOn,
      ownerName: membership.displayName, workflowInstanceId: null, missingItems: [],
      checklist: family.caseType === 'offboarding' ? [
        { code: 'handover', label: '工作交接', done: false, required: true },
        { code: 'assets_return', label: '资产归还', done: false, required: false },
        { code: 'account_disable', label: '账号停用', done: false, required: false },
      ] : [],
      summaryFields, updatedAt: nowIso(), version: 1, allowedActions: ['update_case', 'submit_workflow'],
    }
    dataset.cases.unshift(item)
    return created(item)
  })

  define('GET', '/v1/tenants/:tenantId/' + family.path, (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.read')
    const status = ctx.query.get('status')
    let cases = tenant.dataset.cases.filter((item) => item.caseType === family.caseType)
    if (status) cases = cases.filter((item) => item.status === status)
    cases = cases.slice().sort((left, right) => right.updatedAt.localeCompare(left.updatedAt))
    return ok(paginate(cases, readPage(ctx)))
  })

  define('GET', '/v1/tenants/:tenantId/' + family.path + '/:caseId', (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.read')
    return ok(findCase(tenant.dataset, ctx.params.caseId, family.caseType))
  })

  define('PATCH', '/v1/tenants/:tenantId/' + family.path + '/:caseId', (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.manage')
    const item = findCase(tenant.dataset, ctx.params.caseId, family.caseType)
    requireIfMatch(ctx, item.version)
    if (item.status !== 'draft' && item.status !== 'rejected') {
      throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '只有草稿或被退回的办理可以修改。')
    }
    // 与后端 PATCH 请求体一致:入职用 targetStartOn,转正用 dueOn,离职用 requestedLastDay。
    const body = bodyOf<{
      targetStartOn?: string
      employmentType?: string
      probationEndsOn?: string | null
      dueOn?: string
      evaluation?: string | null
      decisionCode?: string | null
      requestedLastDay?: string
      reasonCode?: string
      reason?: string | null
    }>(ctx)
    const dateField =
      family.caseType === 'onboarding' ? body.targetStartOn : family.caseType === 'probation' ? body.dueOn : body.requestedLastDay
    if (dateField) item.effectiveOn = dateField
    item.version += 1
    item.updatedAt = nowIso()
    return ok(item)
  })

  define('POST', '/v1/tenants/:tenantId/' + family.path + '/:caseId/actions/submit', (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.manage')
    requireIdempotency(ctx)
    const item = findCase(tenant.dataset, ctx.params.caseId, family.caseType)
    if (item.status === 'blocked') {
      throw new MockProblem(409, 'WORKFLOW_START_BLOCKED', '审批流程缺少合格审批人，请管理员修复后重试。')
    }
    if (item.status !== 'draft') {
      throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '当前办理状态不允许提交。')
    }
    const instanceId = createEntityId('wfi')
    const nodeName = family.caseType === 'onboarding' ? 'HR 审批' : '部门经理评价'
    const hr = workflowHr(tenant.dataset)
    const instance: WorkflowInstance = {
      instanceId,
      subjectType: family.caseType + '_case',
      subjectId: item.caseId,
      subjectTitle: item.employeeName + ' · ' + family.label + '办理 ' + item.effectiveOn,
      applicantName: item.ownerName,
      status: 'running',
      currentNodeName: nodeName,
      version: 1,
      startedAt: nowIso(),
      nodes: [
        { nodeCode: 'approval', nodeName, state: 'pending', assigneeName: hr.displayName, decidedAt: null, comment: null },
      ],
      allowedActions: [],
      summaryFields: [{ label: '生效日期', value: item.effectiveOn }],
    }
    tenant.dataset.workflowInstances.set(instanceId, instance)
    tenant.dataset.workflowTasks.unshift({
      taskId: createEntityId('wft'),
      assigneeMembershipId: hr.membershipId ?? '',
      instanceId,
      subjectType: family.caseType + '_case',
      subjectId: item.caseId,
      subjectTitle: item.employeeName + ' · ' + family.label + '办理 ' + item.effectiveOn,
      nodeName,
      applicantName: item.ownerName,
      status: 'pending',
      dueAt: new Date(Date.now() + 3 * 24 * 60 * 60 * 1000).toISOString(),
      createdAt: nowIso(),
      version: 1,
      allowedActions: ['approve', 'reject'],
      summaryFields: [{ label: '生效日期', value: item.effectiveOn }],
    })
    item.status = 'pending_approval'
    item.workflowInstanceId = instanceId
    item.version += 1
    item.updatedAt = nowIso()
    item.allowedActions = []
    return ok(item)
  })

  define('POST', '/v1/tenants/:tenantId/' + family.path + '/:caseId/actions/complete', (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.manage')
    requireIdempotency(ctx)
    const item = findCase(tenant.dataset, ctx.params.caseId, family.caseType)
    if (item.status !== 'approved') {
      throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '审批通过后才能完成办理。')
    }
    if (family.caseType === 'offboarding' && item.checklist.some((entry) => entry.required && !entry.done)) {
      throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '请先完成必需的离职交接清单。')
    }
    item.status = 'completed'
    item.version += 1
    item.updatedAt = nowIso()
    item.allowedActions = []
    return ok(item)
  })

  define('POST', '/v1/tenants/:tenantId/' + family.path + '/:caseId/actions/retry-workflow-start', (ctx) => {
    const tenant = requireTenant(ctx)
    requireCapability(tenant, 'employee.lifecycle.manage')
    requireIdempotency(ctx)
    const item = findCase(tenant.dataset, ctx.params.caseId, family.caseType)
    if (item.status !== 'blocked') {
      throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '只有启动受阻的办理可以重试。')
    }
    // 与后端一致:重试成功后直接进入待审批,而不是退回草稿。
    item.status = 'pending_approval'
    item.workflowStartStatus = 'started'
    item.version += 1
    item.updatedAt = nowIso()
    item.allowedActions = []
    return ok(item)
  })
}

define('PATCH', '/v1/tenants/:tenantId/offboarding-cases/:caseId/checklist', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.lifecycle.manage')
  const item = findCase(tenant.dataset, ctx.params.caseId, 'offboarding')
  requireIfMatch(ctx, item.version)
  if (item.status !== 'approved') {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '只有审批通过的离职办理可以更新清单。')
  }
  const body = bodyOf<{ code?: string; done?: boolean }>(ctx)
  const code = requireString(body.code, 'code')
  const checklistItem = item.checklist.find((entry) => entry.code === code)
  if (!checklistItem || typeof body.done !== 'boolean') {
    throw new MockProblem(422, 'VALIDATION_FAILED', '请提供有效的清单项目和完成状态。')
  }
  checklistItem.done = body.done
  item.missingItems = item.checklist.filter((entry) => entry.required && !entry.done).map((entry) => entry.label)
  item.version += 1
  item.updatedAt = nowIso()
  return ok(item)
})

/* --------------------------------- 假勤 --------------------------------- */

function computeDays(startAt: string, endAt: string): string {
  const start = new Date(startAt.slice(0, 10) + 'T00:00:00')
  const end = new Date(endAt.slice(0, 10) + 'T00:00:00')
  const startTime = start.getTime()
  const endTime = end.getTime()
  if (Number.isNaN(startTime) || Number.isNaN(endTime)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '请检查请假时间格式。', {
      errors: [{ field: 'startAt', code: 'INVALID_DATE', message: '时间格式应为 RFC 3339。' }],
    })
  }
  if (endTime < startTime) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '结束时间必须晚于开始时间。', {
      errors: [{ field: 'endAt', code: 'MUST_BE_AFTER_START', message: '结束时间必须晚于开始时间。' }],
    })
  }
  let days = 0
  const cursor = new Date(startTime)
  while (cursor.getTime() <= endTime) {
    const weekday = cursor.getDay()
    if (weekday !== 0 && weekday !== 6) days += 1
    cursor.setDate(cursor.getDate() + 1)
  }
  if (days === 0) days = 1
  return days.toFixed(2)
}

function balancesOf(dataset: TenantDataset, employeeId: string | null): LeaveBalance[] {
  if (!employeeId) return []
  return dataset.leaveBalances.get(employeeId) ?? []
}

export function buildLeaveApplicationFromDraft(
  dataset: TenantDataset,
  membership: { employeeId: string | null },
  draft: MockLeaveDraft,
): LeaveApplication {
  const leaveType = LEAVE_TYPES.find((item) => item.code === draft.leaveTypeCode)
  if (!leaveType) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '不支持的假种。', {
      errors: [{ field: 'leaveTypeCode', code: 'INVALID_LEAVE_TYPE', message: '不支持的假种。' }],
    })
  }
  const sequence = dataset.leaveApplications.length + 201
  const applicationId = createEntityId('la')
  const application: LeaveApplication = {
    applicationId,
    applicationNumber: 'LA-2026-' + String(sequence).padStart(4, '0'),
    leaveTypeCode: leaveType.code,
    leaveTypeName: leaveType.name,
    startAt: draft.startAt,
    endAt: draft.endAt,
    requestedDays: draft.requestedDays,
    reason: draft.reason,
    status: 'submitted',
    workflowInstanceId: null,
    workflowStartStatus: 'pending',
    workflowStartErrorCode: null,
    workflowStartErrorHint: null,
    version: 1,
    createdAt: nowIso(),
    allowedActions: ['withdraw'],
    approvalSteps: [],
    businessResult: null,
  }
  dataset.leaveApplications.push(application)
  if (membership.employeeId) dataset.leaveOwner.set(applicationId, membership.employeeId)
  return application
}

export function advanceWorkflowStart(dataset: TenantDataset, application: LeaveApplication): void {
  if (application.workflowStartStatus !== 'pending' || application.workflowInstanceId) return
  const age = Date.now() - new Date(application.createdAt).getTime()
  if (age < 1200) return
  const manager = workflowManager(dataset)
  const hr = workflowHr(dataset)
  const instanceId = createEntityId('wfi')
  const instance: WorkflowInstance = {
    instanceId,
    subjectType: 'leave_application',
    subjectId: application.applicationId,
    subjectTitle:
      application.leaveTypeName +
      ' ' +
      application.startAt.slice(0, 10) +
      ' 至 ' +
      application.endAt.slice(0, 10),
    applicantName: '本人',
    status: 'running',
    currentNodeName: '直属上级审批',
    version: 1,
    startedAt: nowIso(),
    nodes: [
      {
        nodeCode: 'direct_manager',
        nodeName: '直属上级审批',
        state: 'pending',
        assigneeName: manager.displayName,
        decidedAt: null,
        comment: null,
      },
      {
        nodeCode: 'hr_approver',
        nodeName: '人事审批',
        state: 'waiting',
        assigneeName: hr.displayName,
        decidedAt: null,
        comment: null,
      },
    ],
    allowedActions: [],
    summaryFields: [
      { label: '假种', value: application.leaveTypeName },
      {
        label: '期间',
        value: application.startAt.slice(0, 10) + ' 至 ' + application.endAt.slice(0, 10),
      },
      { label: '时长', value: application.requestedDays + ' 天' },
    ],
  }
  dataset.workflowInstances.set(instanceId, instance)
  dataset.workflowTasks.unshift({
    taskId: createEntityId('wft'),
    assigneeMembershipId: manager.membershipId ?? '',
    instanceId,
    subjectType: 'leave_application',
    subjectId: application.applicationId,
    subjectTitle: '本人的' + application.leaveTypeName + '申请 ' + application.startAt.slice(0, 10),
    nodeName: '直属上级审批',
    applicantName: '本人',
    status: 'pending',
    dueAt: new Date(Date.now() + 2 * 24 * 60 * 60 * 1000).toISOString(),
    createdAt: nowIso(),
    version: 1,
    allowedActions: ['approve', 'reject'],
    summaryFields: [
      { label: '假种', value: application.leaveTypeName },
      { label: '时长', value: application.requestedDays + ' 天' },
    ],
  })
  application.workflowInstanceId = instanceId
  application.workflowStartStatus = 'started'
  application.status = 'pending_approval'
  application.allowedActions = ['withdraw']
  application.approvalSteps = [
    {
      nodeCode: 'direct_manager',
      nodeName: '直属上级审批',
      assigneeName: manager.displayName,
      status: 'pending',
      decidedAt: null,
      comment: null,
    },
    {
      nodeCode: 'hr_approver',
      nodeName: '人事审批',
      assigneeName: hr.displayName,
      status: 'waiting',
      decidedAt: null,
      comment: null,
    },
  ]
}

function syncLeaveFromInstance(dataset: TenantDataset, instance: WorkflowInstance): void {
  if (instance.subjectType !== 'leave_application') return
  const application = dataset.leaveApplications.find((item) => item.applicationId === instance.subjectId)
  if (!application) return
  application.approvalSteps = instance.nodes.map((node) => ({
    nodeCode: node.nodeCode,
    nodeName: node.nodeName,
    assigneeName: node.assigneeName,
    status:
      node.state === 'approved'
        ? 'approved'
        : node.state === 'rejected'
          ? 'rejected'
          : node.state === 'pending'
            ? 'pending'
            : 'waiting',
    decidedAt: node.decidedAt,
    comment: node.comment,
  }))
  if (instance.status === 'completed') {
    application.status = 'approved'
    application.version += 1
    application.allowedActions = []
    application.businessResult = { effectiveStatus: 'approved', balanceUpdated: true, message: '已批准，余额已更新。' }
  } else if (instance.status === 'rejected') {
    application.status = 'rejected'
    application.version += 1
    application.allowedActions = []
    application.businessResult = {
      effectiveStatus: 'rejected',
      balanceUpdated: false,
      message: '审批未通过，未占用额度。',
    }
  }
}

define('GET', '/v1/tenants/:tenantId/leave-accounts', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave.read_self')
  const items = balancesOf(tenant.dataset, tenant.membership.employeeId)
  return ok({ items, leaveTypes: LEAVE_TYPES })
})

define('POST', '/v1/tenants/:tenantId/leave-applications:preview', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave.create_self')
  const body = bodyOf<{ leaveTypeCode?: string; startAt?: string; endAt?: string; reason?: string }>(ctx)
  const leaveTypeCode = requireString(body.leaveTypeCode, 'leaveTypeCode')
  const startAt = requireString(body.startAt, 'startAt')
  const endAt = requireString(body.endAt, 'endAt')
  const requestedDays = computeDays(startAt, endAt)
  const balance = balancesOf(tenant.dataset, tenant.membership.employeeId).find(
    (item) => item.leaveTypeCode === leaveTypeCode,
  )
  if (!balance) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '该假种不适用于当前用工关系。', {
      errors: [{ field: 'leaveTypeCode', code: 'LEAVE_TYPE_NOT_APPLICABLE', message: '不支持的假种。' }],
    })
  }
  const warnings: string[] = []
  if (Number(requestedDays) > Number(balance.availableDays)) {
    warnings.push('本次申请 ' + requestedDays + ' 天，超过当前可用余额 ' + balance.availableDays + ' 天，请调整时段。')
  }
  const preview: LeavePreview = {
    leaveTypeCode,
    requestedDays,
    availableDays: balance.availableDays,
    balanceVersion: balance.balanceVersion,
    policyVersion: balance.policyVersion,
    warnings,
  }
  return ok(preview)
})

define('POST', '/v1/tenants/:tenantId/leave-applications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave.create_self')
  requireIdempotency(ctx)
  const body = bodyOf<SubmitLeaveRequest>(ctx)
  const leaveTypeCode = requireString(body.leaveTypeCode, 'leaveTypeCode')
  const startAt = requireString(body.startAt, 'startAt')
  const endAt = requireString(body.endAt, 'endAt')
  const expectedBalanceVersion = requireString(body.expectedBalanceVersion, 'expectedBalanceVersion')
  const expectedPolicyVersion = requireString(body.expectedPolicyVersion, 'expectedPolicyVersion')
  if (!tenant.membership.employeeId) {
    throw new MockProblem(422, 'SELF_EMPLOYMENT_MISSING', '当前成员未关联员工档案，无法提交请假。')
  }
  const balances = balancesOf(tenant.dataset, tenant.membership.employeeId)
  const balance = balances.find((item) => item.leaveTypeCode === leaveTypeCode)
  if (!balance) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '该假种不适用于当前用工关系。', {
      errors: [{ field: 'leaveTypeCode', code: 'LEAVE_TYPE_NOT_APPLICABLE', message: '不支持的假种。' }],
    })
  }
  if (balance.balanceVersion !== expectedBalanceVersion || balance.policyVersion !== expectedPolicyVersion) {
    throw new MockProblem(409, 'PREVIEW_STALE', '余额或规则已更新，请重新预览并确认。')
  }
  const requestedDays = computeDays(startAt, endAt)
  if (Number(requestedDays) > Number(balance.availableDays)) {
    throw new MockProblem(
      422,
      'LEAVE_BALANCE_INSUFFICIENT',
      '可用余额不足：当前可用 ' + balance.availableDays + ' 天，本次申请 ' + requestedDays + ' 天。',
      { errors: [{ field: 'endAt', code: 'LEAVE_BALANCE_INSUFFICIENT', message: '可用余额不足。' }] },
    )
  }
  const application = buildLeaveApplicationFromDraft(tenant.dataset, tenant.membership, {
    leaveTypeCode,
    leaveTypeName: balance.leaveTypeName,
    startAt,
    endAt,
    reason: body.reason ?? '',
    requestedDays,
    employmentId: body.employmentId ?? null,
  })
  return created(application, {
    Location:
      '/v1/tenants/' +
      tenant.dataset.tenantId +
      '/leave-applications/' +
      application.applicationId,
  })
})

define('GET', '/v1/tenants/:tenantId/leave-applications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave.read_self')
  const employeeId = tenant.membership.employeeId
  if (!employeeId) return ok(paginate([], readPage(ctx)))
  const status = ctx.query.get('status')
  let items = tenant.dataset.leaveApplications.filter(
    (item) => tenant.dataset.leaveOwner.get(item.applicationId) === employeeId,
  )
  for (const item of items) advanceWorkflowStart(tenant.dataset, item)
  if (status) items = items.filter((item) => item.status === status)
  items = items.slice().sort((left, right) => right.createdAt.localeCompare(left.createdAt))
  return ok(paginate(items, readPage(ctx)))
})

define('GET', '/v1/tenants/:tenantId/leave-applications/:applicationId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave.read_self')
  const application = tenant.dataset.leaveApplications.find((item) => item.applicationId === ctx.params.applicationId)
  const owner = tenant.dataset.leaveOwner.get(ctx.params.applicationId)
  if (!application || owner !== tenant.membership.employeeId) {
    throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  }
  advanceWorkflowStart(tenant.dataset, application)
  return ok(application)
})

define('POST', '/v1/tenants/:tenantId/leave-applications/:applicationId/actions/withdraw', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave.create_self')
  requireIdempotency(ctx)
  const application = tenant.dataset.leaveApplications.find((item) => item.applicationId === ctx.params.applicationId)
  const owner = tenant.dataset.leaveOwner.get(ctx.params.applicationId)
  if (!application || owner !== tenant.membership.employeeId) {
    throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  }
  requireIfMatch(ctx, application.version)
  if (application.status !== 'submitted' && application.status !== 'pending_approval') {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '当前申请状态不允许撤回。')
  }
  application.status = 'withdrawn'
  application.version += 1
  application.allowedActions = []
  if (application.workflowInstanceId) {
    const instance = tenant.dataset.workflowInstances.get(application.workflowInstanceId)
    if (instance) {
      instance.status = 'cancelled'
      instance.version += 1
    }
    for (const task of tenant.dataset.workflowTasks) {
      if (task.instanceId === application.workflowInstanceId && task.status === 'pending') {
        task.status = 'cancelled'
        task.version += 1
        task.allowedActions = []
      }
    }
  }
  return ok(application)
})

/* -------------------------------- 工作流 -------------------------------- */

function taskAllowedActions(task: MockWorkflowTask, membershipId: string): string[] {
  if (task.status !== 'pending') return []
  return task.assigneeMembershipId === membershipId ? ['approve', 'reject'] : []
}

function findWorkflowInstance(dataset: TenantDataset, instanceId: string): WorkflowInstance {
  const instance = dataset.workflowInstances.get(instanceId)
  if (!instance) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  return instance
}

define('GET', '/v1/tenants/:tenantId/workflows/tasks', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'workflow.task.read')
  const status = ctx.query.get('status')
  const scope = ctx.query.get('scope') ?? 'assigned'
  let tasks = tenant.dataset.workflowTasks.slice()
  if (scope === 'assigned') {
    tasks = tasks.filter((item) => item.assigneeMembershipId === tenant.membership.membershipId)
  }
  if (status) tasks = tasks.filter((item) => item.status === status)
  tasks = tasks.sort((left, right) => right.createdAt.localeCompare(left.createdAt))
  const page = paginate(tasks, readPage(ctx))
  const items = page.items.map((task) => {
    const { assigneeMembershipId: _assignee, ...publicTask } = task
    return { ...publicTask, allowedActions: taskAllowedActions(task, tenant.membership.membershipId) }
  })
  return ok({ ...page, items })
})

define('GET', '/v1/tenants/:tenantId/workflows/instances/:instanceId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'workflow.instance.read')
  const instance = findWorkflowInstance(tenant.dataset, ctx.params.instanceId)
  const pendingTask = tenant.dataset.workflowTasks.find(
    (task) => task.instanceId === instance.instanceId && task.status === 'pending',
  )
  const allowedActions =
    pendingTask && pendingTask.assigneeMembershipId === tenant.membership.membershipId
      ? ['approve', 'reject']
      : []
  return ok({ ...instance, allowedActions })
})

define('POST', '/v1/tenants/:tenantId/workflows/tasks/:taskId:act', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'workflow.task.read')
  requireIdempotency(ctx)
  const body = bodyOf<{
    actionCode?: string
    comment?: string
    expectedInstanceVersion?: number
    expectedTaskVersion?: number
  }>(ctx)
  const actionCode = requireString(body.actionCode, 'actionCode')
  if (actionCode !== 'approve' && actionCode !== 'reject') {
    throw new MockProblem(422, 'VALIDATION_FAILED', '不支持的处理动作。', {
      errors: [{ field: 'actionCode', code: 'INVALID_ACTION', message: '仅支持 approve 或 reject。' }],
    })
  }
  if (actionCode === 'reject' && !body.comment) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '驳回时必须填写申请人可见的原因。', {
      errors: [{ field: 'comment', code: 'REQUIRED', message: '请填写驳回原因。' }],
    })
  }
  const task = tenant.dataset.workflowTasks.find((item) => item.taskId === ctx.params.taskId)
  if (!task) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  if (task.assigneeMembershipId !== tenant.membership.membershipId) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '只有当前任务受派人可以处理该审批。')
  }
  if (task.status !== 'pending') {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '任务已被处理，请刷新后查看实际决定。')
  }
  if (body.expectedTaskVersion !== undefined && body.expectedTaskVersion !== task.version) {
    throw new MockProblem(409, 'WORKFLOW_TASK_STALE', '任务版本已变化，请刷新节点后重试。', {
      currentVersion: String(task.version),
    })
  }
  const instance = findWorkflowInstance(tenant.dataset, task.instanceId)
  if (body.expectedInstanceVersion !== undefined && body.expectedInstanceVersion !== instance.version) {
    throw new MockProblem(409, 'WORKFLOW_TASK_STALE', '流程状态已变化，请刷新节点后重试。', {
      currentVersion: String(instance.version),
    })
  }
  const node =
    instance.nodes.find((item) => item.nodeName === task.nodeName && item.state === 'pending') ??
    instance.nodes.find((item) => item.state === 'pending')
  if (!node) throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '当前节点已处理，请刷新。')
  const decidedAt = nowIso()
  node.state = actionCode === 'approve' ? 'approved' : 'rejected'
  node.decidedAt = decidedAt
  node.comment = body.comment ?? null
  task.status = actionCode === 'approve' ? 'approved' : 'rejected'
  task.version += 1
  task.allowedActions = []
  instance.version += 1

  if (actionCode === 'reject') {
    instance.status = 'rejected'
    instance.currentNodeName = '已驳回'
  } else {
    const next = instance.nodes.find((item) => item.state === 'waiting')
    if (next) {
      next.state = 'pending'
      instance.currentNodeName = next.nodeName
      instance.status = 'running'
      tenant.dataset.workflowTasks.unshift({
        taskId: createEntityId('wft'),
        assigneeMembershipId: membershipIdByName(tenant.dataset, next.assigneeName) ?? '',
        instanceId: instance.instanceId,
        subjectType: instance.subjectType,
        subjectId: instance.subjectId,
        subjectTitle: instance.subjectTitle,
        nodeName: next.nodeName,
        applicantName: instance.applicantName,
        status: 'pending',
        dueAt: new Date(Date.now() + 2 * 24 * 60 * 60 * 1000).toISOString(),
        createdAt: nowIso(),
        version: 1,
        allowedActions: ['approve', 'reject'],
        summaryFields: instance.summaryFields,
      })
    } else {
      instance.status = 'completed'
      instance.currentNodeName = '已完成'
    }
  }
  syncLeaveFromInstance(tenant.dataset, instance)
  syncCaseFromInstance(tenant.dataset, instance)
  const { assigneeMembershipId: _assignee, ...publicTask } = task
  return ok({
    ...publicTask,
    instanceStatus: instance.status,
    instanceVersion: instance.version,
    instanceCurrentNode: instance.currentNodeName,
  })
})
