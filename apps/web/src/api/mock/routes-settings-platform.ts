import type { AiTenantSettings, DataScopeRule, Member, PlatformUsage, Role } from '@/api/types'
import type { TenantDataset } from './db'
import { MockProblem } from './types'
import {
  bodyOf,
  created,
  createEntityId,
  define,
  nowIso,
  ok,
  paginate,
  readPage,
  requireCapability,
  requireIdempotency,
  requireIfMatch,
  requirePlatform,
  requirePlatformCapability,
  requireString,
  requireTenant,
  maskEmail,
} from './routes-core'

/* ------------------------------ 设置与审计 ------------------------------ */

define('GET', '/v1/tenants/:tenantId/members', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.member.write')
  return ok({ items: tenant.dataset.members })
})

define('POST', '/v1/tenants/:tenantId/invitations', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.member.write')
  requireIdempotency(ctx)
  const body = bodyOf<{ email?: string; roleId?: string; employeeId?: string | null; displayName?: string }>(ctx)
  const email = requireString(body.email, 'email')
  const roleId = body.roleId ?? 'role_employee'
  const role = tenant.dataset.roles.find((item) => item.roleId === roleId)
  if (!role) throw new MockProblem(422, 'VALIDATION_FAILED', '角色不存在。')
  const member: Member = {
    membershipId: createEntityId('mem'),
    displayName: body.displayName ?? email.split('@')[0] ?? '待接受邀请',
    phone: { value: null, masked: false },
    email: { value: maskEmail(email), masked: true },
    roles: [{ roleId: role.roleId, name: role.name }],
    status: 'invited',
    employeeId: body.employeeId ?? null,
    joinedAt: nowIso().slice(0, 10),
    version: 1,
  }
  tenant.dataset.members.push(member)
  role.memberCount += 1
  return created(member)
})

define('GET', '/v1/tenants/:tenantId/permissions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  return ok({ items: ctx.db.permissionCatalog })
})

function findRole(dataset: TenantDataset, roleId: string): Role {
  const role = dataset.roles.find((item) => item.roleId === roleId)
  if (!role) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  return role
}

define('GET', '/v1/tenants/:tenantId/roles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  return ok({ items: tenant.dataset.roles })
})

define('POST', '/v1/tenants/:tenantId/roles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  requireIdempotency(ctx)
  const body = bodyOf<{ code?: string; name?: string; description?: string; permissionCodes?: string[] }>(ctx)
  const role: Role = {
    roleId: createEntityId('role'),
    code: requireString(body.code, 'code'),
    name: requireString(body.name, 'name'),
    description: body.description ?? '',
    system: false,
    permissionCodes: body.permissionCodes ?? [],
    memberCount: 0,
    version: 1,
  }
  tenant.dataset.roles.push(role)
  return created(role)
})

define('PATCH', '/v1/tenants/:tenantId/roles/:roleId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  const role = findRole(tenant.dataset, ctx.params.roleId)
  if (role.system) throw new MockProblem(409, 'SYSTEM_ROLE_IMMUTABLE', '系统角色的固定信息不可修改。')
  requireIfMatch(ctx, role.version)
  const body = bodyOf<{ name?: string; description?: string }>(ctx)
  if (body.name !== undefined) role.name = requireString(body.name, 'name')
  if (body.description !== undefined) role.description = body.description
  role.version += 1
  return ok(role)
})

define('PUT', '/v1/tenants/:tenantId/roles/:roleId/permissions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  const role = findRole(tenant.dataset, ctx.params.roleId)
  if (role.system) throw new MockProblem(409, 'SYSTEM_ROLE_IMMUTABLE', '系统角色的固定权限不可改写。')
  const body = bodyOf<{ permissionCodes?: string[] }>(ctx)
  if (!Array.isArray(body.permissionCodes)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', 'permissionCodes 必须是数组。')
  }
  role.permissionCodes = [...body.permissionCodes]
  role.version += 1
  return ok(role)
})

define('PUT', '/v1/tenants/:tenantId/memberships/:membershipId/roles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  const member = tenant.dataset.members.find((item) => item.membershipId === ctx.params.membershipId)
  if (!member) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  const body = bodyOf<{ roleIds?: string[] }>(ctx)
  if (!Array.isArray(body.roleIds)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', 'roleIds 必须是数组。')
  }
  const roles = body.roleIds.map((roleId) => findRole(tenant.dataset, roleId))
  member.roles = roles.map((role) => ({ roleId: role.roleId, name: role.name }))
  member.version += 1
  const capabilities = new Set<string>()
  for (const role of roles) {
    for (const code of role.permissionCodes) capabilities.add(code)
  }
  for (const user of ctx.db.users) {
    for (const membership of user.memberships) {
      if (membership.membershipId === member.membershipId) {
        membership.roleCodes = roles.map((role) => role.code)
        membership.capabilityCodes = [...capabilities]
        membership.policyVersion = 'policy-' + tenant.dataset.tenantId + '-v' + Date.now()
      }
    }
  }
  return ok(member)
})

const DEFAULT_DATA_SCOPES: DataScopeRule[] = [
  { resourceCode: 'people.employee', resourceName: '员工档案', scopeType: 'department', scopeConfig: [] },
  { resourceCode: 'attendance.leave', resourceName: '假勤记录', scopeType: 'department', scopeConfig: [] },
  { resourceCode: 'workflow.task', resourceName: '审批任务', scopeType: 'self', scopeConfig: [] },
  { resourceCode: 'audit.event', resourceName: '审计记录', scopeType: 'tenant', scopeConfig: [] },
]

define('GET', '/v1/tenants/:tenantId/roles/:roleId/data-scopes', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  findRole(tenant.dataset, ctx.params.roleId)
  return ok({ items: DEFAULT_DATA_SCOPES })
})

define('PUT', '/v1/tenants/:tenantId/roles/:roleId/data-scopes', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.role.write')
  const role = findRole(tenant.dataset, ctx.params.roleId)
  const body = bodyOf<{ items?: DataScopeRule[] }>(ctx)
  if (!Array.isArray(body.items)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', 'items 必须是数组。')
  }
  const allowed = new Set(['self', 'department', 'organization', 'tenant'])
  for (const item of body.items) {
    if (!allowed.has(item.scopeType)) {
      throw new MockProblem(422, 'VALIDATION_FAILED', 'scopeType 仅允许 self、department、organization 或 tenant。')
    }
  }
  role.version += 1
  return ok({ items: body.items })
})

define('GET', '/v1/tenants/:tenantId/settings/ai', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.ai_config.write')
  return ok(tenant.dataset.aiSettings)
})

define('PATCH', '/v1/tenants/:tenantId/settings/ai', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.ai_config.write')
  const settings = tenant.dataset.aiSettings
  requireIfMatch(ctx, settings.version)
  const body = bodyOf<Partial<AiTenantSettings>>(ctx)
  if (body.modelConfigId !== undefined) settings.modelConfigId = body.modelConfigId
  if (body.modelName !== undefined) settings.modelName = body.modelName
  if (body.features !== undefined) settings.features = body.features
  if (body.allowedDataCategories !== undefined) settings.allowedDataCategories = body.allowedDataCategories
  settings.version += 1
  return ok(settings)
})

define('GET', '/v1/tenants/:tenantId/audit/events', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.audit.read')
  const from = ctx.query.get('from')
  const to = ctx.query.get('to')
  const actionCode = ctx.query.get('actionCode')
  const outcome = ctx.query.get('outcome')
  const category = ctx.query.get('category')
  let events = tenant.dataset.auditEvents.slice()
  if (from) events = events.filter((item) => item.occurredAt >= from)
  if (to) events = events.filter((item) => item.occurredAt <= to)
  if (actionCode) events = events.filter((item) => item.actionCode.includes(actionCode))
  if (outcome) events = events.filter((item) => item.outcome === outcome)
  if (category) events = events.filter((item) => item.category === category)
  events = events.sort((left, right) => right.occurredAt.localeCompare(left.occurredAt))
  return ok(paginate(events, readPage(ctx)))
})

/* --------------------------------- 平台 --------------------------------- */

define('GET', '/v1/platform/tenants', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.tenant.read')
  return ok({ items: ctx.db.platformTenants })
})

define('GET', '/v1/platform/tenants/:tenantId/usage', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.usage.read')
  const tenant = ctx.db.platformTenants.find((item) => item.tenantId === ctx.params.tenantId)
  if (!tenant) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  const usage = ctx.db.platformUsage.get(ctx.params.tenantId) as PlatformUsage | undefined
  if (!usage) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '暂无该租户的用量数据。')
  return ok(usage)
})

define('GET', '/v1/platform/tenants/:tenantId', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.tenant.read')
  const tenant = ctx.db.platformTenants.find((item) => item.tenantId === ctx.params.tenantId)
  if (!tenant) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  return ok(tenant)
})

define('GET', '/v1/tenants/:tenantId/settings/notifications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.settings.read')
  return ok({ items: notificationSettingsOf(tenant) })
})

define('PATCH', '/v1/tenants/:tenantId/settings/notifications', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.settings.write')
  const body = (ctx.body ?? {}) as { categories?: { categoryCode?: string; enabled?: boolean }[] }
  const known = new Set(['task_assigned', 'instance_result'])
  for (const item of body.categories ?? []) {
    if (!item.categoryCode || !known.has(item.categoryCode)) {
      throw new MockProblem(422, 'VALIDATION_FAILED', '未知的通知分类：' + String(item.categoryCode))
    }
  }
  tenant.dataset.notificationSettings = {
    ...(tenant.dataset.notificationSettings ?? {}),
    ...Object.fromEntries((body.categories ?? []).map((item) => [String(item.categoryCode), Boolean(item.enabled)])),
  }
  return ok({ items: notificationSettingsOf(tenant) })
})

/** 通知分类开关的当前状态,缺失表示启用 */
function notificationSettingsOf(tenant: { dataset: { notificationSettings?: Record<string, boolean> } }) {
  const states = tenant.dataset.notificationSettings ?? {}
  return [
    { categoryCode: 'task_assigned', label: '待办提醒', description: '有待办需要我处理时通知我', enabled: states.task_assigned ?? true },
    { categoryCode: 'instance_result', label: '审批结果', description: '我提交的申请被通过、拒绝或撤销时通知我', enabled: states.instance_result ?? true },
  ]
}


define('GET', '/v1/tenants/:tenantId/legal-entities', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.legal_entity.read')
  return ok({ items: tenant.dataset.legalEntities ?? [] })
})

define('POST', '/v1/tenants/:tenantId/legal-entities', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.legal_entity.write')
  const body = (ctx.body ?? {}) as { code?: string; name?: string; countryCode?: string }
  const record = {
    id: createEntityId('le'),
    code: String(body.code ?? ''),
    name: String(body.name ?? ''),
    countryCode: String(body.countryCode ?? 'CN'),
    status: 'active',
  }
  tenant.dataset.legalEntities = [...(tenant.dataset.legalEntities ?? []), record]
  return created(record)
})

define('GET', '/v1/tenants/:tenantId/job-levels', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.job_level.read')
  return ok({ items: tenant.dataset.jobLevels ?? [] })
})

define('POST', '/v1/tenants/:tenantId/job-levels', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.job_level.write')
  const body = (ctx.body ?? {}) as { code?: string; name?: string; rankOrder?: number }
  const record = {
    id: createEntityId('jl'),
    code: String(body.code ?? ''),
    name: String(body.name ?? ''),
    rankOrder: Number(body.rankOrder ?? 0),
    status: 'active',
  }
  tenant.dataset.jobLevels = [...(tenant.dataset.jobLevels ?? []), record]
  return created(record)
})

define('GET', '/v1/tenants/:tenantId/leave-types', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave_type.read')
  return ok({ items: tenant.dataset.leaveTypeConfigs ?? [] })
})

define('POST', '/v1/tenants/:tenantId/leave-types', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.leave_type.write')
  const body = (ctx.body ?? {}) as { code?: string; name?: string; unitCode?: string; paid?: boolean }
  const record = {
    leaveTypeId: createEntityId('lt'),
    code: String(body.code ?? ''),
    name: String(body.name ?? ''),
    unitCode: String(body.unitCode ?? 'day'),
    paid: Boolean(body.paid),
    status: 'active',
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
  }
  tenant.dataset.leaveTypeConfigs = [...(tenant.dataset.leaveTypeConfigs ?? []), record]
  return created(record)
})


define('GET', '/v1/tenants/:tenantId/attendance/policies', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.policy.read')
  return ok({ items: tenant.dataset.attendancePolicies ?? [] })
})

define('POST', '/v1/tenants/:tenantId/attendance/policies/:policyId/versions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.policy.write')
  const body = (ctx.body ?? {}) as { rules?: Record<string, unknown>; effectiveFrom?: string }
  const list = tenant.dataset.attendancePolicies ?? []
  const policy = list.find((item) => item.policyId === ctx.params.policyId)
  if (!policy) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '考勤规则不存在。')
  const version = {
    versionId: createEntityId('apv'),
    versionNo: (policy.versions?.length ?? 0) + 1,
    rules: {
      timezone: String(body.rules?.timezone ?? 'Asia/Shanghai'),
      workdays: (body.rules?.workdays as number[]) ?? [1, 2, 3, 4, 5],
      workStart: String(body.rules?.workStart ?? '09:00'),
      workEnd: String(body.rules?.workEnd ?? '18:00'),
    },
    effectiveFrom: String(body.effectiveFrom ?? new Date().toISOString().slice(0, 10)),
  }
  policy.versions = [...(policy.versions ?? []), version]
  policy.currentVersion = version
  return created(policy)
})


define('GET', '/v1/tenants/:tenantId/payroll/pay-structures', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  return ok({ items: tenant.dataset.payStructures ?? [] })
})

define('POST', '/v1/tenants/:tenantId/payroll/pay-structures', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const body = (ctx.body ?? {}) as { code?: string; name?: string; effectiveFrom?: string }
  const record = {
    structureId: createEntityId('ps'),
    code: String(body.code ?? ''),
    name: String(body.name ?? ''),
    versionNo: 1,
    status: 'draft',
    effectiveFrom: body.effectiveFrom ? String(body.effectiveFrom) : undefined,
    createdAt: new Date().toISOString(),
  }
  tenant.dataset.payStructures = [...(tenant.dataset.payStructures ?? []), record]
  return created(record)
})

define('POST', '/v1/tenants/:tenantId/payroll/pay-structures/:structureId/actions/activate', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const list = tenant.dataset.payStructures ?? []
  const target = list.find((item) => item.structureId === ctx.params.structureId)
  if (!target) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '薪资结构不存在。')
  target.status = 'active'
  return ok(target)
})

define('GET', '/v1/tenants/:tenantId/payroll/compensation-records', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  return ok({ items: tenant.dataset.compensationRecords ?? [] })
})

define('POST', '/v1/tenants/:tenantId/payroll/compensation-records', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const record = {
    compensationId: createEntityId('comp'),
    employmentId: String(body.employmentId ?? ''),
    structureId: String(body.structureId ?? ''),
    components: (body.components as unknown[]) ?? [],
    currency: String(body.currency ?? 'CNY'),
    validFrom: String(body.validFrom ?? new Date().toISOString().slice(0, 10)),
    status: 'active',
    createdAt: new Date().toISOString(),
  }
  tenant.dataset.compensationRecords = [...(tenant.dataset.compensationRecords ?? []), record]
  return created(record)
})


define('GET', '/v1/tenants/:tenantId/payroll/contribution-rules', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  return ok({ items: tenant.dataset.contributionRules ?? [] })
})

define('POST', '/v1/tenants/:tenantId/payroll/contribution-rules', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const record = {
    ruleId: createEntityId('cr'),
    regionCode: String(body.regionCode ?? ''),
    ruleCode: String(body.ruleCode ?? ''),
    versionNo: 1,
    parameters: body.parameters ?? {},
    effectiveFrom: String(body.effectiveFrom ?? new Date().toISOString().slice(0, 10)),
    status: 'active',
  }
  tenant.dataset.contributionRules = [...(tenant.dataset.contributionRules ?? []), record]
  return created(record)
})

define('POST', '/v1/tenants/:tenantId/payroll/statutory-profiles', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const record = {
    profileId: createEntityId('sp'),
    employmentId: String(body.employmentId ?? ''),
    regionCode: String(body.regionCode ?? ''),
    baseAmount: String(body.baseAmount ?? ''),
    housingFundBase: String(body.housingFundBase ?? ''),
    validFrom: String(body.validFrom ?? new Date().toISOString().slice(0, 10)),
  }
  tenant.dataset.statutoryProfiles = [...(tenant.dataset.statutoryProfiles ?? []), record]
  return created(record)
})

define('GET', '/v1/tenants/:tenantId/payroll/statutory-profiles:effective', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'payroll.manage')
  const employmentId = ctx.query.get('employmentId') ?? ''
  const found = (tenant.dataset.statutoryProfiles ?? []).find((item) => item.employmentId === employmentId)
  if (!found) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '该员工暂无生效社保档案。')
  return ok(found)
})


define('GET', '/v1/tenants/:tenantId/employment-documents', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.contract.read')
  const employmentId = ctx.query.get('employmentId') ?? ''
  const items = (tenant.dataset.employmentDocuments ?? []).filter((item) => item.employmentId === employmentId)
  return ok({ items })
})

define('GET', '/v1/tenants/:tenantId/employment-documents:expiring', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.contract.read')
  const items = (tenant.dataset.employmentDocuments ?? []).filter((item) => item.expiringSoon)
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/employment-documents', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.contract.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const record = {
    documentId: createEntityId('edoc'),
    employmentId: String(body.employmentId ?? ''),
    fileObjectId: String(body.fileObjectId ?? ''),
    documentType: String(body.documentType ?? 'contract'),
    documentNo: body.documentNo ? String(body.documentNo) : undefined,
    signedOn: body.signedOn ? String(body.signedOn) : undefined,
    validFrom: body.validFrom ? String(body.validFrom) : undefined,
    validTo: body.validTo ? String(body.validTo) : undefined,
    status: 'active',
    expiringSoon: false,
  }
  tenant.dataset.employmentDocuments = [...(tenant.dataset.employmentDocuments ?? []), record]
  return created(record)
})


define('GET', '/v1/tenants/:tenantId/attendance/records', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.record.read')
  // 与后端一致:该接口返回原始打卡流水,且必须指定用工关系。
  const employmentId = ctx.query.get('employmentId') ?? ''
  if (!employmentId) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '请指定员工用工关系。', {
      errors: [{ field: 'employmentId', code: 'REQUIRED', message: '该字段必填。' }],
    })
  }
  const limit = Number(ctx.query.get('limit') ?? 50)
  const items = (tenant.dataset.attendancePunches ?? [])
    .filter((item) => item.employmentId === employmentId)
    .slice(0, Number.isFinite(limit) ? limit : 50)
  return ok({ items })
})


define('GET', '/v1/tenants/:tenantId/performance/templates', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  return ok({ items: tenant.dataset.performanceTemplates ?? [] })
})

define('POST', '/v1/tenants/:tenantId/performance/templates', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const sections = ((body.sections as Record<string, unknown>[]) ?? []).map((item, index) => ({
    sectionId: createEntityId('sec'),
    code: String(item.code ?? ''),
    title: String(item.title ?? ''),
    sectionType: String(item.sectionType ?? 'goals'),
    weight: item.weight === undefined ? undefined : Number(item.weight),
    sortOrder: index + 1,
  }))
  const record = {
    templateId: createEntityId('ptpl'),
    code: String(body.code ?? ''),
    name: String(body.name ?? ''),
    versionNo: 1,
    status: 'active',
    sections,
    createdAt: new Date().toISOString(),
  }
  tenant.dataset.performanceTemplates = [...(tenant.dataset.performanceTemplates ?? []), record]
  return created(record)
})


define('GET', '/v1/tenants/:tenantId/training/courses/:courseId/sessions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  const items = (tenant.dataset.trainingSessions ?? []).filter((item) => item.courseId === ctx.params.courseId)
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/training/sessions/:sessionId/enrollments', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  const session = (tenant.dataset.trainingSessions ?? []).find((item) => item.sessionId === ctx.params.sessionId)
  if (!session) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '场次不存在。')
  const record = {
    enrollmentId: createEntityId('enr'),
    sessionId: String(session.sessionId),
    courseId: String(session.courseId),
    courseTitle: String(session.courseTitle ?? ''),
    status: 'enrolled',
    employmentId: String((ctx.body as { employmentId?: string } | null)?.employmentId ?? 'empl_101'),
    allowedActions: ['complete'],
    createdAt: new Date().toISOString(),
  }
  tenant.dataset.trainingEnrollments = [...(tenant.dataset.trainingEnrollments ?? []), record]
  session.enrolled = Number(session.enrolled ?? 0) + 1
  return created(record)
})

define('POST', '/v1/tenants/:tenantId/training/enrollments/:enrollmentId/actions/complete', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'training.course.read')
  const record = (tenant.dataset.trainingEnrollments ?? []).find((item) => item.enrollmentId === ctx.params.enrollmentId)
  if (!record) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '报名记录不存在。')
  record.status = 'completed'
  return ok(record)
})


define('POST', '/v1/tenants/:tenantId/employments/:employmentId/assignments', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.lifecycle.manage')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const reason = String(body.changeReasonCode ?? 'transfer')
  const allowed = ['transfer', 'promotion', 'demotion', 'position', 'manager', 'organization']
  if (!allowed.includes(reason)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '变动原因仅支持 transfer、promotion、demotion、position、manager 或 organization。')
  }
  const effectiveFrom = String(body.effectiveFrom ?? new Date().toISOString().slice(0, 10))
  const closed = new Date(effectiveFrom)
  closed.setDate(closed.getDate() - 1)
  const previousClosedOn = closed.toISOString().slice(0, 10)
  const assignment = {
    assignmentId: createEntityId('ja'),
    departmentName: '目标部门',
    positionName: '目标岗位',
    managerName: null,
    effectiveFrom,
    effectiveTo: null,
  }
  tenant.dataset.assignments = [...(tenant.dataset.assignments ?? []), assignment]
  return created({
    assignmentId: assignment.assignmentId,
    employmentId: ctx.params.employmentId,
    departmentId: 'dept_mock',
    positionId: 'pos_mock',
    effectiveFrom,
    previousClosedOn,
    changeReasonCode: reason,
  })
})


define('GET', '/v1/tenants/:tenantId/shifts', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.policy.read')
  return ok({ items: tenant.dataset.shifts ?? [] })
})

define('POST', '/v1/tenants/:tenantId/shifts', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.policy.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const record = {
    shiftId: createEntityId('sh'),
    code: String(body.code ?? ''),
    name: String(body.name ?? ''),
    startLocalTime: String(body.startLocalTime ?? '09:00'),
    endLocalTime: String(body.endLocalTime ?? '18:00'),
    crossesMidnight: false,
    breakMinutes: Number(body.breakMinutes ?? 0),
    timezone: String(body.timezone ?? 'Asia/Shanghai'),
    status: 'active',
    workMinutes: 480,
  }
  tenant.dataset.shifts = [...(tenant.dataset.shifts ?? []), record]
  return created(record)
})

define('GET', '/v1/tenants/:tenantId/shift-schedules', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.policy.read')
  return ok({ items: tenant.dataset.shiftSchedules ?? [] })
})

define('POST', '/v1/tenants/:tenantId/shift-schedules', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'attendance.policy.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const items = ((body.employmentIds as string[]) ?? []).map((employmentId) => ({
    scheduleId: createEntityId('sch'),
    employmentId,
    shiftId: String(body.shiftId ?? ''),
    workDate: String(body.fromDate ?? ''),
    slot: 'primary',
    status: 'assigned',
  }))
  tenant.dataset.shiftSchedules = [...(tenant.dataset.shiftSchedules ?? []), ...items]
  return created({ items })
})


define('PATCH', '/v1/tenants/:tenantId/performance/goals/:goalId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const goal = (tenant.dataset.performanceGoals ?? []).find((item) => item.goalId === ctx.params.goalId)
  if (!goal) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '目标不存在。')
  if (goal.status === 'confirmed' && (body.title || body.description || body.target)) {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '目标已确认,不能再修改标题、描述或目标值。')
  }
  if (body.title) goal.title = String(body.title)
  if (body.result) goal.result = String(body.result)
  return ok({ goals: tenant.dataset.performanceGoals ?? [] })
})

define('POST', '/v1/tenants/:tenantId/performance/goals/:goalId/actions/confirm', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const goal = (tenant.dataset.performanceGoals ?? []).find((item) => item.goalId === ctx.params.goalId)
  if (!goal) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '目标不存在。')
  goal.status = 'confirmed'
  return ok({ goals: tenant.dataset.performanceGoals ?? [] })
})


define('GET', '/v1/tenants/:tenantId/performance/reviews/:reviewId/interview-notes', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.read')
  const items = (tenant.dataset.interviewNotes ?? []).filter((item) => item.reviewId === ctx.params.reviewId)
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/performance/reviews/:reviewId/interview-notes', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'performance.review.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const summary = String(body.summary ?? '')
  const agreements = String(body.agreements ?? '')
  const nextSteps = String(body.nextSteps ?? '')
  if (!summary && !agreements && !nextSteps) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '面谈小结、达成的共识与后续计划至少填写一项。')
  }
  const record = {
    noteId: createEntityId('pnote'),
    reviewId: ctx.params.reviewId,
    interviewedAt: String(body.interviewedAt ?? new Date().toISOString().slice(0, 10)),
    summary,
    agreements,
    nextSteps,
    createdAt: new Date().toISOString(),
  }
  tenant.dataset.interviewNotes = [...(tenant.dataset.interviewNotes ?? []), record]
  return created({ items: tenant.dataset.interviewNotes })
})


define('GET', '/v1/platform/plans', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.plan.read')
  return ok({ items: ctx.db.billingPlans })
})

define('POST', '/v1/platform/plans', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.plan.manage')
  const body = (ctx.body ?? {}) as {
    code?: string
    name?: string
    description?: string
    monthlyPriceCents?: number
    currency?: string
    seatQuota?: number
    aiTokenQuota?: number
  }
  const code = String(body.code ?? '').trim()
  if (!code) throw new MockProblem(422, 'VALIDATION_FAILED', '套餐代码不能为空。')
  if (ctx.db.billingPlans.some((plan) => plan.planCode === code)) {
    throw new MockProblem(409, 'DUPLICATE_PLAN_CODE', '套餐代码已存在。')
  }
  const plan = {
    planId: createEntityId('plan'),
    planCode: code,
    name: String(body.name ?? code),
    description: body.description ?? '',
    monthlyPriceCents: Number(body.monthlyPriceCents ?? 0),
    currency: body.currency || 'CNY',
    seatQuota: body.seatQuota,
    aiTokenQuota: body.aiTokenQuota,
    status: 'active',
  }
  ctx.db.billingPlans = [...ctx.db.billingPlans, plan]
  return created(plan)
})

define('PATCH', '/v1/platform/plans/:planId', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.plan.manage')
  const plan = ctx.db.billingPlans.find((item) => item.planId === ctx.params.planId)
  if (!plan) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '套餐不存在。')
  const body = (ctx.body ?? {}) as {
    name?: string
    description?: string
    monthlyPriceCents?: number
    seatQuota?: number
    aiTokenQuota?: number
    status?: string
  }
  const updated = {
    ...plan,
    name: body.name ?? plan.name,
    description: body.description ?? plan.description,
    monthlyPriceCents: body.monthlyPriceCents ?? plan.monthlyPriceCents,
    seatQuota: body.seatQuota ?? plan.seatQuota,
    aiTokenQuota: body.aiTokenQuota ?? plan.aiTokenQuota,
    status: body.status ?? plan.status,
  }
  ctx.db.billingPlans = ctx.db.billingPlans.map((item) => (item.planId === updated.planId ? updated : item))
  return ok(updated)
})

define('PUT', '/v1/platform/tenants/:tenantId/subscription', (ctx) => {
  const user = requirePlatform(ctx)
  requirePlatformCapability(user, 'platform.subscription.manage')
  const tenant = requireTenant(ctx)
  const body = (ctx.body ?? {}) as {
    planId?: string
    startsOn?: string
    endsOn?: string
    seatCount?: number
    aiTokenQuota?: number
    renewalMode?: string
  }
  const plan = ctx.db.billingPlans.find((item) => item.planId === body.planId)
  if (!plan) throw new MockProblem(422, 'VALIDATION_FAILED', '套餐不存在。')
  const startsOn = body.startsOn || new Date().toISOString().slice(0, 10)
  const endsOn = body.endsOn || new Date(Date.now() + 365 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10)
  const subscription = {
    subscriptionId: createEntityId('sub'),
    tenantId: tenant.dataset.tenantId,
    planId: plan.planId,
    planCode: plan.planCode,
    planName: plan.name,
    status: 'active',
    startsOn,
    endsOn,
    seatCount: body.seatCount ?? tenant.dataset.members.length,
    aiTokenQuota: body.aiTokenQuota,
    renewalMode: body.renewalMode ?? 'manual',
    version: (tenant.dataset.billingSubscription?.version ?? 0) + 1,
    allowedActions: ['renew'],
    createdAt: nowIso(),
  }
  tenant.dataset.billingSubscription = subscription
  return ok(subscription)
})

define('GET', '/v1/tenants/:tenantId/subscription', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.subscription.read')
  const subscription = tenant.dataset.billingSubscription
  if (!subscription) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '尚未开通订阅。')
  return ok(subscription)
})

define('GET', '/v1/tenants/:tenantId/subscription/history', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.subscription.read')
  const items = tenant.dataset.billingSubscription ? [tenant.dataset.billingSubscription] : []
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/subscription/actions/renew', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.subscription.write')
  const subscription = tenant.dataset.billingSubscription
  if (!subscription) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '尚未开通订阅。')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const months = Number(body.months ?? 12)
  if (!months || months <= 0 || months > 36) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '续费月数需在 1 到 36 之间。')
  }
  const base = subscription.endsOn ? new Date(subscription.endsOn) : new Date()
  base.setMonth(base.getMonth() + months)
  subscription.endsOn = base.toISOString().slice(0, 10)
  subscription.version = (subscription.version ?? 1) + 1
  return ok(subscription)
})


define('GET', '/v1/tenants/:tenantId/workflows/templates/:templateCode', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'workflow.template.read')
  const config = (tenant.dataset.workflowTemplates ?? {})[ctx.params.templateCode]
  if (!config) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '审批模板不存在。')
  return ok(config)
})

define('PUT', '/v1/tenants/:tenantId/workflows/templates/:templateCode', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'workflow.template.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const nodes = (body.nodes as Record<string, unknown>[]) ?? []
  if (nodes.length === 0) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '审批节点不能为空。')
  }
  for (const node of nodes) {
    if (node.assigneeType === 'permission' && !node.permissionCode) {
      throw new MockProblem(422, 'VALIDATION_FAILED', '按权限指派的节点必须填写权限码。')
    }
    if (node.assigneeType === 'membership' && !node.membershipId) {
      throw new MockProblem(422, 'VALIDATION_FAILED', '指定成员的节点必须填写成员标识。')
    }
  }
  const current = (tenant.dataset.workflowTemplates ?? {})[ctx.params.templateCode]
  const next = {
    templateCode: ctx.params.templateCode,
    name: current?.name ?? '审批模板',
    versionNo: (current?.versionNo ?? 0) + 1,
    nodes: nodes.map((node, index) => ({
      code: String(node.code ?? 'node_' + (index + 1)),
      name: String(node.name ?? '审批节点 ' + (index + 1)),
      assigneeType: String(node.assigneeType ?? 'direct_manager'),
      permissionCode: node.permissionCode ? String(node.permissionCode) : undefined,
      membershipId: node.membershipId ? String(node.membershipId) : undefined,
      dueInHours: Number(node.dueInHours ?? 48),
    })),
    allowedActions: ['configure'],
  }
  tenant.dataset.workflowTemplates = { ...(tenant.dataset.workflowTemplates ?? {}), [ctx.params.templateCode]: next }
  return ok(next)
})


define('GET', '/v1/tenants/:tenantId/invoices', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.invoice.read')
  return ok({ items: tenant.dataset.invoices ?? [] })
})

define('GET', '/v1/tenants/:tenantId/webhook-subscriptions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'integration.webhook.read')
  return ok({ items: tenant.dataset.webhookSubscriptions ?? [] })
})

define('POST', '/v1/tenants/:tenantId/webhook-subscriptions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'integration.webhook.write')
  const body = (ctx.body ?? {}) as Record<string, unknown>
  const name = String(body.name ?? '').trim()
  const targetUrl = String(body.targetUrl ?? '').trim()
  const eventTypes = (body.eventTypes as string[]) ?? []
  if (!name) throw new MockProblem(422, 'VALIDATION_FAILED', '订阅名称不能为空。')
  if (!/^https?:\/\//.test(targetUrl)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '回调地址必须是完整的 http(s) URL。')
  }
  if (eventTypes.length === 0) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '至少订阅一个事件类型。')
  }
  const record = {
    subscriptionId: 'whk_mock_' + Date.now().toString(36),
    name,
    targetUrl,
    eventTypes,
    status: 'active',
    version: 1,
    createdAt: new Date().toISOString(),
  }
  tenant.dataset.webhookSubscriptions = [record, ...(tenant.dataset.webhookSubscriptions ?? [])]
  return ok(record, 201)
})

define('DELETE', '/v1/tenants/:tenantId/webhook-subscriptions/:subscriptionId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'integration.webhook.write')
  tenant.dataset.webhookSubscriptions = (tenant.dataset.webhookSubscriptions ?? []).filter(
    (item) => item.subscriptionId !== ctx.params.subscriptionId,
  )
  return ok(undefined, 204)
})
