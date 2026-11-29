import type {
  ActiveMembership,
  AuthSession,
  CursorPage,
  Department,
  EmployeeDirectoryItem,
  EmployeeProfile,
  MaskedField,
  PermissionSnapshot,
  Position,
  Role,
  SessionResponse,
  SessionUser,
  SwitchTenantResponse,
} from '@/api/types'
import {
  exceedsRegistrationPasswordLimit,
  isRegistrationOwnerName,
  isRegistrationPhone,
  isRegistrationTenantName,
  meetsRegistrationPasswordPolicy,
  MOCK_PHONE_VERIFICATION_CODE,
  normalizeRegistrationPhone,
  registrationMessages,
} from '@/api/registrationValidation'
import { createEntityId } from '@/utils/id'
import { getMockDb, LEAVE_TYPES } from './db'
import type { MockDb, MockMembership, MockSession, MockUser, TenantDataset } from './db'
import { MockProblem } from './types'
import type { MockContext, MockHandler, MockRoute } from './types'

/* --------------------------------- 基础工具 --------------------------------- */

export const mockRoutes: MockRoute[] = []

function define(method: string, path: string, handler: MockHandler): void {
  const paramNames: string[] = []
  const pattern = path
    .split('/')
    .map((segment) => {
      if (segment.startsWith(':')) {
        paramNames.push(segment.slice(1))
        return '([^/]+)'
      }
      return segment.replace(/[.*+?^$()|[\]{}\\]/g, '\\$&')
    })
    .join('/')
  mockRoutes.push({ method, pattern: new RegExp('^' + pattern + '$'), paramNames, handler })
}

const nowIso = (): string => new Date().toISOString()
const cloneJson = <T>(value: T): T => JSON.parse(JSON.stringify(value)) as T

function bodyOf<T>(ctx: MockContext): T {
  return (ctx.body ?? {}) as T
}

function requireString(value: unknown, field: string): string {
  if (typeof value !== 'string' || value.trim() === '') {
    throw new MockProblem(422, 'VALIDATION_FAILED', '请检查标记的字段后重试。', {
      errors: [{ field, code: 'REQUIRED', message: '该字段必填。' }],
    })
  }
  return value
}

function requireSession(ctx: MockContext): MockSession {
  if (!ctx.session) throw new MockProblem(401, 'AUTHENTICATION_REQUIRED', '登录状态已失效，请重新登录。')
  return ctx.session
}

function userOf(db: MockDb, session: MockSession): MockUser {
  const user = db.users.find((item) => item.userId === session.userId)
  if (!user) throw new MockProblem(401, 'AUTHENTICATION_REQUIRED', '用户不存在。')
  return user
}

function requireIdempotency(ctx: MockContext): string {
  const key = ctx.headers['idempotency-key']
  if (!key) {
    throw new MockProblem(400, 'VALIDATION_FAILED', '写操作必须携带 Idempotency-Key 请求头。', {
      errors: [{ field: 'Idempotency-Key', code: 'REQUIRED', message: '缺少幂等键。' }],
    })
  }
  return key
}

function requireIfMatch(ctx: MockContext, currentVersion: number): void {
  const header = ctx.headers['if-match']
  if (!header) {
    throw new MockProblem(412, 'PRECONDITION_FAILED', '缺少 If-Match 请求头，无法确认资源版本。', {
      currentVersion: String(currentVersion),
    })
  }
  const expected = header.replace(/^W\//, '').replace(/"/g, '')
  if (expected !== String(currentVersion)) {
    throw new MockProblem(412, 'RESOURCE_VERSION_CONFLICT', '资源已被其他人修改，请加载新版本后重试。', {
      currentVersion: String(currentVersion),
    })
  }
}

interface TenantContext {
  db: MockDb
  dataset: TenantDataset
  membership: MockMembership
  session: MockSession
  user: MockUser
}

function requireTenant(ctx: MockContext): TenantContext {
  const session = requireSession(ctx)
  const user = userOf(ctx.db, session)
  const tenantId = ctx.params.tenantId
  const active = user.memberships.find((item) => item.tenantId === tenantId && item.status === 'active')
  if (!active) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '当前身份不属于该企业，或成员状态已失效。')
  }
  if (session.activeTenantId !== tenantId) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '当前活动企业与此路径不一致，请切换企业后重试。')
  }
  const dataset = ctx.db.datasets.get(tenantId)
  if (!dataset) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '企业不存在。')
  return { db: ctx.db, dataset, membership: active, session, user }
}

/** 自助类权限只作用于本人数据，所有活动成员隐式持有；与后端语义一致。 */
const SELF_SCOPED_CAPABILITIES = new Set([
  'notification.read',
  'employee.self.read',
  'attendance.leave.read_self',
  'attendance.leave.create_self',
  'attendance.record.read_self',
  'attendance.punch.create_self',
  'ai.memory.manage',
  'payroll.payslip.read_self',
])

function requireCapability(tenant: TenantContext, code: string): void {
  if (tenant.membership.capabilityCodes.includes(code) || SELF_SCOPED_CAPABILITIES.has(code)) {
    return
  }
  throw new MockProblem(403, 'PERMISSION_DENIED', '缺少权限：' + code + '。')
}

function requirePlatform(ctx: MockContext): MockUser {
  const session = requireSession(ctx)
  const user = userOf(ctx.db, session)
  if (!session.platform || !user.isPlatformAdmin) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '平台接口只允许平台身份访问。')
  }
  return user
}

function requirePlatformCapability(user: MockUser, code: string): void {
  if (!user.platformCapabilities.includes(code)) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '缺少平台权限：' + code + '。')
  }
}

interface PageOptions {
  pageSize: number
  offset: number
}

function readPage(ctx: MockContext): PageOptions {
  const raw = Number(ctx.query.get('pageSize') ?? '20')
  const pageSize = Number.isFinite(raw) && raw > 0 ? Math.min(Math.floor(raw), 200) : 20
  const cursor = ctx.query.get('cursor')
  let offset = 0
  if (cursor) {
    const match = /^offset:(\d+)$/.exec(cursor)
    if (!match) throw new MockProblem(400, 'VALIDATION_FAILED', '游标无效，请重新查询。')
    offset = Number(match[1])
  }
  return { pageSize, offset }
}

function paginate<T>(items: T[], page: PageOptions): CursorPage<T> {
  const slice = items.slice(page.offset, page.offset + page.pageSize)
  const nextOffset = page.offset + slice.length
  return {
    items: slice,
    page: { pageSize: page.pageSize, nextCursor: nextOffset < items.length ? 'offset:' + nextOffset : null },
  }
}

const ok = (body: unknown, status = 200): { status: number; body: unknown } => ({ status, body })
const created = (
  body: unknown,
  headers: Record<string, string> = {},
): { status: number; body: unknown; headers: Record<string, string> } => ({ status: 201, body, headers })
const noContent = (): { status: number; body: null } => ({ status: 204, body: null })

/* ------------------------------- 身份与会话 ------------------------------- */

function toMembershipSummary(membership: MockMembership): ActiveMembership {
  return {
    tenantId: membership.tenantId,
    tenantName: membership.tenantName,
    membershipId: membership.membershipId,
    displayName: membership.displayName,
    status: membership.status,
    legalEntityName: null,
  }
}

function toSessionUser(user: MockUser): SessionUser {
  return {
    userId: user.userId,
    displayName: user.displayName,
    phone: user.phone,
    email: user.email,
    isPlatformAdmin: user.isPlatformAdmin,
    platformCapabilities: [...user.platformCapabilities],
  }
}

function buildPermissions(
  membership: MockMembership | null,
  user: MockUser,
  platform: boolean,
): PermissionSnapshot {
  if (platform) {
    return {
      capabilityCodes: [...user.platformCapabilities],
      modules: ['platform'],
      policyVersion: 'policy-platform-v1',
    }
  }
  return {
    capabilityCodes: membership ? [...membership.capabilityCodes] : [],
    modules: membership ? [...membership.modules] : [],
    policyVersion: membership?.policyVersion ?? 'policy-none-v1',
  }
}

function buildSessionResponse(db: MockDb, session: MockSession): SessionResponse {
  const user = userOf(db, session)
  const active =
    user.memberships.find((item) => item.tenantId === session.activeTenantId && item.status === 'active') ?? null
  return {
    user: toSessionUser(user),
    activeMembership: active ? toMembershipSummary(active) : null,
    memberships: user.memberships.map((item) => ({ ...toMembershipSummary(item), status: item.status })),
    permissions: buildPermissions(active, user, session.platform),
  }
}

function authPayload(db: MockDb, session: MockSession): AuthSession {
  return {
    accessToken: session.token,
    refreshToken: session.refreshToken,
    expiresAt: session.expiresAt,
    session: buildSessionResponse(db, session),
  }
}

export function createSession(db: MockDb, user: MockUser, activeTenantId: string | null, platform: boolean): MockSession {
  const session: MockSession = {
    token: 'tok_' + createEntityId('sess'),
    refreshToken: 'ref_' + createEntityId('ref'),
    userId: user.userId,
    activeTenantId,
    expiresAt: new Date(Date.now() + 8 * 60 * 60 * 1000).toISOString(),
    platform,
  }
  db.sessions.set(session.token, session)
  return session
}

const verificationTtlMs = 10 * 60 * 1000
const maxVerificationAttempts = 5
const verificationByDb = new WeakMap<MockDb, Map<string, { expiresAt: number; attempts: number }>>()
const verificationSendWindow = new WeakMap<MockDb, { expiresAt: number; sends: number }>()

function registrationFieldError(field: string, code: string, message: string): never {
  throw new MockProblem(422, 'VALIDATION_FAILED', '请检查标记的字段后重试。', {
    errors: [{ field, code, message }],
  })
}

function registrationPhone(value: unknown): string {
  if (typeof value !== 'string' || !isRegistrationPhone(value)) {
    registrationFieldError('phone', 'INVALID_PHONE', registrationMessages.phone)
  }
  return normalizeRegistrationPhone(value)
}

define('POST', '/v1/session/phone-verifications', (ctx) => {
  // Go limits anonymous requests by source IP. The in-process mock has one source.
  const now = Date.now()
  let window = verificationSendWindow.get(ctx.db)
  if (!window || now >= window.expiresAt) {
    window = { expiresAt: now + 60_000, sends: 0 }
    verificationSendWindow.set(ctx.db, window)
  }
  if (++window.sends > 5) {
    throw new MockProblem(429, 'RATE_LIMITED', '请求过于频繁，请稍后重试。')
  }
  const body = bodyOf<{ phone?: string; purpose?: string }>(ctx)
  const phone = registrationPhone(body.phone)
  const purpose = body.purpose || 'tenant_registration'
  const codes = verificationByDb.get(ctx.db) ?? new Map()
  codes.set(`${purpose}:${phone}`, { expiresAt: Date.now() + verificationTtlMs, attempts: 0 })
  verificationByDb.set(ctx.db, codes)
  return ok({ status: 'queued' }, 202)
})

export function consumePhoneVerification(db: MockDb, phone: string, value: string | undefined, purpose: 'tenant_registration' | 'user_registration'): void {
  const code = value?.trim()
  if (!code) registrationFieldError('verificationCode', 'REQUIRED', '请输入验证码。')
  const codes = verificationByDb.get(db)
  const key = `${purpose}:${phone}`
  const issued = codes?.get(key)
  if (issued && codes) {
    const expired = Date.now() >= issued.expiresAt
    if (!expired && code === MOCK_PHONE_VERIFICATION_CODE) {
      codes.delete(key)
      return
    }
    if (expired || ++issued.attempts >= maxVerificationAttempts) codes.delete(key)
  }
  registrationFieldError('verificationCode', 'INVALID_CODE', '验证码不正确或已过期。')
}

define('POST', '/v1/session/login', (ctx) => {
  const body = bodyOf<{ phone?: string; password?: string }>(ctx)
  const phone = normalizeRegistrationPhone(requireString(body.phone, 'phone'))
  const password = requireString(body.password, 'password')
  const user = ctx.db.users.find((item) => item.phone === phone)
  if (!user || user.password !== password) {
    throw new MockProblem(401, 'AUTHENTICATION_REQUIRED', '手机号或密码不正确。')
  }
  if (user.isPlatformAdmin) {
    return ok(authPayload(ctx.db, createSession(ctx.db, user, null, true)))
  }
  const first = user.memberships.find((item) => item.status === 'active') ?? null
  return ok(authPayload(ctx.db, createSession(ctx.db, user, first?.tenantId ?? null, false)))
})

define('GET', '/v1/session', (ctx) => {
  const session = requireSession(ctx)
  return ok(buildSessionResponse(ctx.db, session))
})

define('POST', '/v1/session/tenant', (ctx) => {
  const session = requireSession(ctx)
  const body = bodyOf<{ tenantId?: string }>(ctx)
  const tenantId = requireString(body.tenantId, 'tenantId')
  const user = userOf(ctx.db, session)
  const membership = user.memberships.find((item) => item.tenantId === tenantId && item.status === 'active')
  if (!membership) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '你未加入该企业，或成员状态已失效。')
  }
  ctx.db.sessions.delete(session.token)
  const next = createSession(ctx.db, user, tenantId, false)
  const payload: SwitchTenantResponse = {
    accessToken: next.token,
    expiresAt: next.expiresAt,
    activeMembership: toMembershipSummary(membership),
    permissions: buildPermissions(membership, user, false),
  }
  return ok(payload)
})

define('POST', '/v1/session/refresh', (ctx) => {
  const body = bodyOf<{ refreshToken?: string }>(ctx)
  const refreshToken = requireString(body.refreshToken, 'refreshToken')
  const existing = [...ctx.db.sessions.values()].find((item) => item.refreshToken === refreshToken)
  if (!existing) throw new MockProblem(401, 'AUTHENTICATION_REQUIRED', '刷新令牌已失效，请重新登录。')
  const user = userOf(ctx.db, existing)
  ctx.db.sessions.delete(existing.token)
  return ok(authPayload(ctx.db, createSession(ctx.db, user, existing.activeTenantId, existing.platform)))
})

define('POST', '/v1/session/logout', (ctx) => {
  const session = requireSession(ctx)
  ctx.db.sessions.delete(session.token)
  return noContent()
})

define('POST', '/v1/tenant-registrations', (ctx) => {
  const body = bodyOf<{
    tenantName?: string
    ownerName?: string
    phone?: string
    password?: string
    verificationCode?: string
  }>(ctx)
  const tenantName = body.tenantName?.trim() ?? ''
  const ownerName = body.ownerName?.trim() ?? ''
  const password = body.password ?? ''
  if (!isRegistrationTenantName(tenantName)) {
    registrationFieldError('tenantName', 'LENGTH', registrationMessages.tenantName)
  }
  if (!isRegistrationOwnerName(ownerName)) {
    registrationFieldError('ownerName', 'LENGTH', registrationMessages.ownerName)
  }
  const phone = registrationPhone(body.phone)
  if (!meetsRegistrationPasswordPolicy(password)) {
    registrationFieldError('password', 'WEAK_PASSWORD', registrationMessages.password)
  }
  consumePhoneVerification(ctx.db, phone, body.verificationCode, 'tenant_registration')
  if (ctx.db.users.some((item) => item.phone === phone)) {
    throw new MockProblem(409, 'PHONE_ALREADY_REGISTERED', '该手机号已注册，请直接登录。')
  }
  if (exceedsRegistrationPasswordLimit(password)) {
    throw new MockProblem(503, 'DEPENDENCY_UNAVAILABLE', '依赖服务暂时不可用，请稍后重试。')
  }

  const template = ctx.db.users.find((item) => item.userId === 'user_hr')
  const capsTemplate = template?.memberships[0]
  const tenantId = 't_' + String(ctx.db.datasets.size + 1).padStart(2, '0') + '_' + createEntityId('new').slice(-6)
  const membershipId = 'mem_' + createEntityId('m').slice(-10)
  const ownerMembership: MockMembership = {
    tenantId,
    tenantName,
    membershipId,
    displayName: ownerName + ' · 企业所有者',
    status: 'active',
    roleCodes: ['sys_owner'],
    capabilityCodes: capsTemplate ? [...capsTemplate.capabilityCodes] : [],
    modules: capsTemplate ? [...capsTemplate.modules] : ['ai', 'people', 'workflow', 'knowledge', 'settings'],
    policyVersion: 'policy-' + tenantId + '-v1',
    employeeId: null,
  }
  ctx.db.datasets.set(tenantId, createEmptyDataset(tenantId, tenantName, ownerName, membershipId))

  const user: MockUser = {
    userId: 'user_' + createEntityId('u').slice(-8),
    phone,
    password,
    displayName: ownerName,
    email: phone + '@example.com',
    isPlatformAdmin: false,
    platformCapabilities: [],
    memberships: [ownerMembership],
  }
  ctx.db.users.push(user)
  return created(authPayload(ctx.db, createSession(ctx.db, user, tenantId, false)))
})

function createEmptyDataset(
  tenantId: string,
  tenantName: string,
  ownerName: string,
  ownerMembershipId: string,
): TenantDataset {
  const template = getMockDb().datasets.get('t_01')
  const roles: Role[] = template ? template.roles.map((role) => ({ ...cloneJson(role), memberCount: 0 })) : []
  return {
    tenantId,
    tenantName,
    departments: [
      {
        departmentId: 'dep_root',
        parentId: null,
        name: '总部',
        code: 'HQ',
        managerName: ownerName,
        headcount: 1,
        path: '总部',
        status: 'active',
        version: 1,
      },
    ],
    positions: [],
    employees: [],
    leaveTypes: LEAVE_TYPES,
    leaveBalances: new Map(),
    leaveApplications: [],
    leaveOwner: new Map(),
    workflowTasks: [],
    workflowInstances: new Map(),
    knowledgeBases: [],
    documents: [],
    citations: new Map(),
    cases: [],
    members: [
      {
        membershipId: ownerMembershipId,
        displayName: ownerName,
        phone: { value: '138****0000', masked: true },
        email: { value: 'owner@example.com', masked: true },
        roles: [{ roleId: 'role_owner', name: '企业所有者' }],
        status: 'active',
        employeeId: null,
        joinedAt: nowIso().slice(0, 10),
        version: 1,
      },
    ],
    roles,
    aiSettings: {
      modelConfigId: 'model_cfg_approved_01',
      modelName: '已批准模型 · 企业版',
      features: [],
      allowedDataCategories: [],
      version: 1,
    },
    auditEvents: [],
    conversations: [],
    messages: new Map(),
    runs: new Map(),
    memories: [],
    notifications: [],
  }
}

/* --------------------------------- 组织 --------------------------------- */

function findDepartment(dataset: TenantDataset, departmentId: string): Department {
  const department = dataset.departments.find((item) => item.departmentId === departmentId)
  if (!department) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  return department
}

define('GET', '/v1/tenants/:tenantId/departments', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.department.read')
  return ok({ items: tenant.dataset.departments })
})

define('POST', '/v1/tenants/:tenantId/departments', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.department.write')
  requireIdempotency(ctx)
  const body = bodyOf<{ name?: string; code?: string; parentId?: string | null; managerName?: string | null }>(ctx)
  const name = requireString(body.name, 'name')
  const code = requireString(body.code, 'code')
  const parent = body.parentId ? findDepartment(tenant.dataset, body.parentId) : null
  const department: Department = {
    departmentId: createEntityId('dep'),
    parentId: parent?.departmentId ?? null,
    name,
    code,
    managerName: body.managerName ?? null,
    headcount: 0,
    path: parent ? parent.path + ' / ' + name : name,
    status: 'active',
    version: 1,
  }
  tenant.dataset.departments.push(department)
  return created(department)
})

define('PATCH', '/v1/tenants/:tenantId/departments/:departmentId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.department.write')
  const department = findDepartment(tenant.dataset, ctx.params.departmentId)
  requireIfMatch(ctx, department.version)
  const body = bodyOf<{ name?: string; managerName?: string | null; status?: 'active' | 'disabled' }>(ctx)
  if (body.name !== undefined) department.name = requireString(body.name, 'name')
  if (body.managerName !== undefined) department.managerName = body.managerName
  if (body.status !== undefined) department.status = body.status
  department.version += 1
  return ok(department)
})

define('GET', '/v1/tenants/:tenantId/positions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.position.read')
  return ok({ items: tenant.dataset.positions })
})

define('POST', '/v1/tenants/:tenantId/positions', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.position.write')
  requireIdempotency(ctx)
  const body = bodyOf<{ name?: string; code?: string; level?: string | null }>(ctx)
  const position: Position = {
    positionId: createEntityId('pos'),
    name: requireString(body.name, 'name'),
    code: requireString(body.code, 'code'),
    level: body.level ?? null,
    headcount: 0,
    status: 'active',
    version: 1,
  }
  tenant.dataset.positions.push(position)
  return created(position)
})

define('PATCH', '/v1/tenants/:tenantId/positions/:positionId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'org.position.write')
  const position = tenant.dataset.positions.find((item) => item.positionId === ctx.params.positionId)
  if (!position) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  requireIfMatch(ctx, position.version)
  const body = bodyOf<{ name?: string; level?: string | null; status?: 'active' | 'disabled' }>(ctx)
  if (body.name !== undefined) position.name = requireString(body.name, 'name')
  if (body.level !== undefined) position.level = body.level
  if (body.status !== undefined) position.status = body.status
  position.version += 1
  return ok(position)
})

/* --------------------------------- 员工 --------------------------------- */

function directoryRows(dataset: TenantDataset): EmployeeDirectoryItem[] {
  const counts = new Map<string, number>()
  for (const employee of dataset.employees) {
    counts.set(employee.displayName, (counts.get(employee.displayName) ?? 0) + 1)
  }
  const rows: EmployeeDirectoryItem[] = []
  for (const employee of dataset.employees) {
    for (const employment of employee.employments) {
      rows.push({
        employeeId: employee.employeeId,
        employmentId: employment.employmentId,
        employeeNumber: employment.employeeNumber,
        displayName: employee.displayName,
        legalEntityId: employment.legalEntityId,
        legalEntityName: employment.legalEntityName,
        departmentId: employment.departmentId,
        departmentName: employment.departmentName,
        positionId: employment.positionId,
        positionName: employment.positionName,
        employmentStatus: employment.status,
        hiredOn: employment.hiredOn,
        duplicateName: (counts.get(employee.displayName) ?? 0) > 1,
      })
    }
  }
  return rows.sort((left, right) => left.employeeNumber.localeCompare(right.employeeNumber))
}

function maskPhone(value: string): string {
  return value.replace(/^(\d{3})\d{4}(\d{4})$/, '$1****$2')
}

function maskEmail(value: string): string {
  if (value.includes('***')) return value
  const parts = value.split('@')
  const name = parts[0] ?? ''
  const domain = parts[1]
  if (!domain) return value
  return name.slice(0, 2) + '***@' + domain
}

function buildProfile(
  ctx: MockContext,
  tenant: TenantContext,
  employeeId: string,
  employmentId: string | null,
): EmployeeProfile {
  const employee = tenant.dataset.employees.find((item) => item.employeeId === employeeId)
  if (!employee) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  const isSelf = tenant.membership.employeeId === employeeId
  const selected = employmentId
    ? employee.employments.find((item) => item.employmentId === employmentId) ?? null
    : null
  if (employmentId && !selected) {
    throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开该用工关系。')
  }
  let phone: MaskedField = employee.contact.phone
  let email: MaskedField = employee.contact.email
  if (isSelf) {
    const user = ctx.db.users.find((item) => item.userId === tenant.session.userId)
    phone = { value: user?.phone ?? employee.contact.phone.value, masked: false }
    email = { value: user?.email ?? employee.contact.email.value, masked: false }
  }
  return {
    employeeId: employee.employeeId,
    displayName: employee.displayName,
    version: employee.version,
    selectedEmploymentId: selected?.employmentId ?? null,
    employments: employee.employments.map((employment) => ({
      employmentId: employment.employmentId,
      employmentNumber: employment.employeeNumber,
      legalEntityId: employment.legalEntityId,
      legalEntityName: employment.legalEntityName,
      status: employment.status,
      hiredOn: employment.hiredOn,
      endedOn: employment.endedOn,
    })),
    employeeNumber: selected?.employeeNumber ?? null,
    legalEntityName: selected?.legalEntityName ?? null,
    departmentName: selected?.departmentName ?? null,
    positionName: selected?.positionName ?? null,
    hiredOn: selected?.hiredOn ?? null,
    contact: {
      phone,
      email,
      emergencyContact: employee.contact.emergencyContact,
    },
    sensitive: {
      idCardNumber: employee.sensitive.idCardNumber,
      bankAccount: employee.sensitive.bankAccount,
      salaryBand: employee.sensitive.salaryBand,
    },
    assignments: employee.assignments,
  }
}

define('GET', '/v1/tenants/:tenantId/employees', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.profile.read')
  const keyword = (ctx.query.get('keyword') ?? '').trim()
  const departmentId = ctx.query.get('departmentId')
  const status = ctx.query.get('status')
  let rows = directoryRows(tenant.dataset)
  if (departmentId) rows = rows.filter((row) => row.departmentId === departmentId)
  if (status) rows = rows.filter((row) => row.employmentStatus === status)
  if (keyword) {
    rows = rows.filter((row) => row.displayName.includes(keyword) || row.employeeNumber.includes(keyword))
  }
  return ok(paginate(rows, readPage(ctx)))
})

define('GET', '/v1/tenants/:tenantId/employees/self', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.self.read')
  if (!tenant.membership.employeeId) {
    throw new MockProblem(422, 'SELF_EMPLOYEE_MISSING', '当前成员未关联员工档案，请联系管理员。')
  }
  return ok(buildProfile(ctx, tenant, tenant.membership.employeeId, ctx.query.get('employmentId')))
})

define('GET', '/v1/tenants/:tenantId/employees/export', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.profile.read')
  const header = '姓名,法人主体,部门,岗位,任职状态,入职日期,手机号,企业邮箱'
  const rows = tenant.dataset.employees.map((employee) => {
    const name = String(employee.displayName ?? '')
    return [name, '', '', '', 'active', '', '138****0000', ''].join(',')
  })
  return {
    status: 200,
    body: header + '\r\n' + rows.join('\r\n'),
    headers: {
      'Content-Type': 'text/csv; charset=utf-8',
      'Content-Disposition': 'attachment; filename="employees.csv"',
    },
  }
})

define('GET', '/v1/tenants/:tenantId/employees/:employeeId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.profile.read')
  return ok(buildProfile(ctx, tenant, ctx.params.employeeId, ctx.query.get('employmentId')))
})

define('PATCH', '/v1/tenants/:tenantId/employees/:employeeId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'employee.profile.write')
  const employee = tenant.dataset.employees.find((item) => item.employeeId === ctx.params.employeeId)
  if (!employee) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  requireIfMatch(ctx, employee.version)
  const body = bodyOf<{
    displayName?: string
    contact?: { phone?: string; email?: string; emergencyContact?: string }
  }>(ctx)
  if (body.displayName !== undefined) employee.displayName = requireString(body.displayName, 'displayName')
  if (body.contact?.phone) employee.contact.phone = { value: maskPhone(body.contact.phone), masked: true }
  if (body.contact?.email) employee.contact.email = { value: maskEmail(body.contact.email), masked: true }
  if (body.contact?.emergencyContact) {
    employee.contact.emergencyContact = { value: maskPhone(body.contact.emergencyContact), masked: true }
  }
  employee.version += 1
  return ok(buildProfile(ctx, tenant, employee.employeeId, ctx.query.get('employmentId')))
})

/* ------------------------------ 共享导出 ------------------------------ */

export {
  define,
  bodyOf,
  requireString,
  requireSession,
  requireTenant,
  requireCapability,
  requirePlatform,
  requirePlatformCapability,
  requireIdempotency,
  requireIfMatch,
  readPage,
  paginate,
  ok,
  created,
  noContent,
  nowIso,
  maskPhone,
  maskEmail,
  findDepartment,
  toMembershipSummary,
  buildPermissions,
}
export type { TenantContext, PageOptions }
export { createEntityId } from '@/utils/id'
