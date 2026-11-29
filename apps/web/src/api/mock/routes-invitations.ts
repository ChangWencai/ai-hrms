import type { Member } from '@/api/types'
import type { MockDb, MockMembership } from './db'
import type { MockContext } from './types'
import { MockProblem } from './types'
import { bodyOf, consumePhoneVerification, createSession, createEntityId, created, define, maskEmail, noContent, nowIso, ok, requireCapability, requireIdempotency, requireSession, requireString, requireTenant, toMembershipSummary } from './routes-core'
import { exceedsRegistrationPasswordLimit, isRegistrationOwnerName, isRegistrationPhone, meetsRegistrationPasswordPolicy, normalizeRegistrationPhone } from '@/api/registrationValidation'

const CODE = '123456'
const CODE_TTL_MS = 10 * 60 * 1000
interface CodeChallenge { expiresAt: number; attempts: number }
interface MockInvitation {
  invitationId: string
  tenantId: string
  email: string
  roleId: string
  employeeId?: string
  token: string
  status: 'pending' | 'accepted'
  expiresAt: string
}
interface InvitationState {
  challenges: Map<string, CodeChallenge>
  verifiedEmails: Map<string, string>
  invitations: Map<string, MockInvitation>
}
const stateByDb = new WeakMap<MockDb, InvitationState>()
function state(db: MockDb): InvitationState {
  let value = stateByDb.get(db)
  if (!value) {
    value = { challenges: new Map(), verifiedEmails: new Map(), invitations: new Map() }
    stateByDb.set(db, value)
  }
  return value
}

// A mock mailbox for tests and local development; the create API never returns the proof.
export function mockInvitationLink(db: MockDb, invitationId: string): string | undefined {
  const invite = state(db).invitations.get(invitationId)
  if (!invite) return undefined
  const { tenantId, token } = invite
  return `/join#${new URLSearchParams({ tenantId, invitationId, token })}`
}

function issueCode(ctx: MockContext, key: string): void {
  state(ctx.db).challenges.set(key, { expiresAt: Date.now() + CODE_TTL_MS, attempts: 0 })
}

function consumeCode(ctx: MockContext, key: string, value: string): void {
  const challenges = state(ctx.db).challenges
  const issued = challenges.get(key)
  if (issued && Date.now() < issued.expiresAt && value.trim() === CODE) {
    challenges.delete(key)
    return
  }
  if (issued && (Date.now() >= issued.expiresAt || ++issued.attempts >= 5)) challenges.delete(key)
  throw new MockProblem(422, 'VALIDATION_FAILED', '验证码不正确或已过期。')
}

function emailOf(value: unknown): string {
  const email = requireString(value, 'email').trim().toLowerCase()
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) throw new MockProblem(422, 'VALIDATION_FAILED', '请输入有效的邮箱地址。')
  return email
}

define('POST', '/v1/user-registrations', (ctx) => {
  const body = bodyOf<{ displayName?: string; phone?: string; password?: string; verificationCode?: string }>(ctx)
  const displayName = requireString(body.displayName, 'displayName').trim()
  const phone = normalizeRegistrationPhone(requireString(body.phone, 'phone'))
  const password = requireString(body.password, 'password')
  if (!isRegistrationOwnerName(displayName) || !isRegistrationPhone(phone) || !meetsRegistrationPasswordPolicy(password) || exceedsRegistrationPasswordLimit(password)) {
    throw new MockProblem(422, 'VALIDATION_FAILED', '请检查姓名、手机号和密码。')
  }
  consumePhoneVerification(ctx.db, phone, body.verificationCode, 'user_registration')
  if (ctx.db.users.some((user) => user.phone === phone)) throw new MockProblem(409, 'PHONE_ALREADY_REGISTERED', '该手机号已注册，请直接登录。')
  const userId = createEntityId('user')
  ctx.db.users.push({ userId, displayName, phone, password, email: '', memberships: [], isPlatformAdmin: false, platformCapabilities: [] })
  return created({ userId, displayName, phoneMasked: `${phone.slice(0, 3)}****${phone.slice(-4)}`, createdAt: nowIso() })
})

define('POST', '/v1/session/email-verifications', (ctx) => {
  const { userId } = requireSession(ctx)
  const email = emailOf(bodyOf<{ email?: string }>(ctx).email)
  issueCode(ctx, `email:${userId}:${email}`)
  return ok({ status: 'queued' }, 202)
})

define('POST', '/v1/session/email-verifications:confirm', (ctx) => {
  const { userId } = requireSession(ctx)
  const body = bodyOf<{ email?: string; code?: string }>(ctx)
  const email = emailOf(body.email)
  consumeCode(ctx, `email:${userId}:${email}`, requireString(body.code, 'code'))
  const verified = state(ctx.db).verifiedEmails
  if (verified.has(email) && verified.get(email) !== userId) throw new MockProblem(409, 'EMAIL_ALREADY_BOUND', '该邮箱已绑定其他账号。')
  verified.set(email, userId)
  return noContent()
})

define('POST', '/v1/tenants/:tenantId/invitations', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'tenant.member.write')
  requireIdempotency(ctx)
  const body = bodyOf<{ email?: string; roleId?: string; employeeId?: string; displayName?: string }>(ctx)
  const email = emailOf(body.email)
  const { employeeId } = body
  const { tenantId } = tenant.membership
  const role = tenant.dataset.roles.find(({ roleId }) => roleId === (body.roleId ?? 'role_employee'))
  if (!role || role.code === 'sys_owner' || role.code === 'owner') throw new MockProblem(422, 'VALIDATION_FAILED', '不能使用该角色创建邀请。')
  if (employeeId) {
    const employee = tenant.dataset.employees.find((item) => item.employeeId === employeeId)
    if (!employee || employee.contact.email.value?.toLowerCase() !== email || !employee.employments.some(({ status }) => status === 'active' || status === 'probation') || tenant.dataset.members.some((member) => member.employeeId === employeeId && member.status === 'active')) {
      throw new MockProblem(422, 'VALIDATION_FAILED', '该员工档案不可邀请或工作邮箱不匹配。')
    }
  }
  const invitations = state(ctx.db).invitations
  if ([...invitations.values()].some((item) => item.tenantId === tenantId && item.email === email && item.status === 'pending' && Date.parse(item.expiresAt) > Date.now())) {
    throw new MockProblem(409, 'INVITATION_EXISTS', '该邮箱已有待处理邀请。')
  }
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
  const invitationId = member.membershipId
  const expiresAt = new Date(Date.now() + 7 * 24 * 60 * 60 * 1000).toISOString()
  invitations.set(invitationId, { invitationId, tenantId, email, roleId: role.roleId, employeeId, status: 'pending', expiresAt, token: createEntityId('invitation') })
  return created(member)
})

define('POST', '/v1/invitations/:invitationId/actions/accept', (ctx) => {
  const { userId } = requireSession(ctx)
  const body = bodyOf<{ tenantId?: string; token?: string }>(ctx)
  const tenantId = requireString(body.tenantId, 'tenantId')
  const token = requireString(body.token, 'token')
  const { invitations, verifiedEmails } = state(ctx.db)
  const invite = invitations.get(ctx.params.invitationId)
  const dataset = ctx.db.datasets.get(tenantId)
  if (!dataset || !invite || invite.tenantId !== tenantId) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此邀请。')
  if (invite.status !== 'pending' || Date.parse(invite.expiresAt) <= Date.now()) throw new MockProblem(409, 'INVALID_STATE', '邀请已处理或已失效。')
  if (token !== invite.token || verifiedEmails.get(invite.email) !== userId) throw new MockProblem(403, 'PERMISSION_DENIED', '邀请无效，或已验证邮箱与邀请邮箱不一致。')
  const user = ctx.db.users.find((item) => item.userId === userId)
  if (!user) throw new MockProblem(401, 'AUTHENTICATION_REQUIRED', '请重新登录。')
  if (user.memberships.some((item) => item.tenantId === tenantId) || (invite.employeeId && dataset.members.some((member) => member.employeeId === invite.employeeId && member.status === 'active'))) {
    throw new MockProblem(409, 'INVALID_STATE', '账号或员工档案已关联该企业。')
  }
  const role = dataset.roles.find(({ roleId }) => roleId === invite.roleId)
  if (!role) throw new MockProblem(409, 'INVALID_STATE', '邀请指定的角色已失效。')
  const membership: MockMembership = {
    tenantId, tenantName: dataset.tenantName, membershipId: invite.invitationId, displayName: user.displayName,
    status: 'active', roleCodes: [role.code], capabilityCodes: [...role.permissionCodes],
    modules: [], policyVersion: createEntityId('policy'), employeeId: invite.employeeId ?? null,
  }
  user.memberships.push(membership)
  const row = dataset.members.find((item) => item.membershipId === invite.invitationId)
  if (row) Object.assign(row, {
    membershipId: membership.membershipId, displayName: user.displayName, phone: { value: null, masked: true },
    email: { value: maskEmail(invite.email), masked: true }, roles: [{ roleId: role.roleId, name: role.name }],
    status: 'active', employeeId: membership.employeeId, joinedAt: nowIso(), version: row.version + 1,
  })
  invite.status = 'accepted'
  const issued = createSession(ctx.db, user, tenantId, false)
  return ok({
    accessToken: issued.token, refreshToken: issued.refreshToken, expiresAt: issued.expiresAt,
    user: { id: userId, displayName: user.displayName }, activeMembership: toMembershipSummary(membership),
    memberships: user.memberships.map(toMembershipSummary),
    permissions: { codes: membership.capabilityCodes, policyVersion: membership.policyVersion },
  })
})
