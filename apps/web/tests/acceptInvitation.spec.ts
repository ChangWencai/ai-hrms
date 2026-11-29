import { flushPromises, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { acceptInvitation, confirmInvitationEmail, registerPersonalAccount, requestInvitationEmailCode } from '@/api/invitations'
import { getMockDb } from '@/api/mock/db'
import { mockInvitationLink } from '@/api/mock/routes-invitations'
import { inviteMember } from '@/api/settings'
import { requestPhoneVerification } from '@/api/verification'
import { captureBrowserInvitation, capturePastedInvitation, clearPendingInvitation, readPendingInvitation } from '@/features/invitations/pending'
import { installGuards } from '@/router/guards'
import { routes } from '@/router/routes'
import { useSessionStore } from '@/stores/session'
import InvitationView from '@/views/auth/InvitationView.vue'
import LoginView from '@/views/auth/LoginView.vue'
import { freshApp, loginAs } from './helpers'

const invitedEmail = 'new-person@example.test'
const personal = { displayName: '受邀员工', phone: '13500000001', password: 'StrongPass123', verificationCode: '123456' }

beforeEach(freshApp)
afterEach(() => {
  clearPendingInvitation()
  window.history.replaceState(null, '', '/')
})

async function sendInvitation(email = invitedEmail) {
  const session = useSessionStore()
  await loginAs('13800000000')
  const tenantId = session.tenantId!
  const result = await inviteMember(tenantId, { email, roleId: 'role_employee' })
  expect(result).not.toHaveProperty('token')
  const id = 'membershipId' in result ? result.membershipId : result.invitationId
  const link = mockInvitationLink(getMockDb(), id)!
  await session.logout()
  return link
}

async function verify(email: string): Promise<void> {
  await expect(requestInvitationEmailCode(email)).resolves.toEqual({ status: 'queued' })
  await confirmInvitationEmail(email, '123456')
}

it('removes the external link secret before the router reads browser history', async () => {
  const link = await sendInvitation()
  window.history.replaceState(null, '', link)
  captureBrowserInvitation('/')
  const proof = readPendingInvitation()
  expect(proof?.token).toBeTruthy()
  expect(window.location.pathname + window.location.search + window.location.hash).toBe('/join')
  expect(JSON.stringify(window.history.state)).not.toContain(proof!.token)
  expect(JSON.stringify(window.sessionStorage)).not.toContain(proof!.token)
  expect(capturePastedInvitation('https://other.example' + link, '/join')).toBe(false)
  expect(capturePastedInvitation('/join?token=query-secret', '/join')).toBe(false)
  expect(capturePastedInvitation(`${link}&token=duplicate`, '/join')).toBe(false)
  expect(readPendingInvitation()).toBeNull()
})

it('registers only a user, then checks authentication, purpose, verified email, tenant, token and replay', async () => {
  const link = await sendInvitation()
  expect(capturePastedInvitation(link, '/join')).toBe(true)
  const proof = readPendingInvitation()!
  const tenants = getMockDb().datasets.size
  await expect(acceptInvitation(proof)).rejects.toMatchObject({ status: 401 })
  await requestPhoneVerification(personal.phone, 'tenant_registration')
  await expect(registerPersonalAccount(personal)).rejects.toMatchObject({ status: 422 })
  await requestPhoneVerification(personal.phone, 'user_registration')
  const registered = await registerPersonalAccount(personal)
  expect(registered).toMatchObject({ displayName: personal.displayName, phoneMasked: '135****0001' })
  expect(registered).not.toHaveProperty('accessToken')
  expect(getMockDb().datasets.size).toBe(tenants)
  const session = useSessionStore()
  await session.login(personal)
  expect(session.isAuthenticated).toBe(true)
  expect(session.activeMembership).toBeNull()
  expect(session.memberships).toEqual([])
  await expect(acceptInvitation(proof)).rejects.toMatchObject({ status: 403 })
  await verify('wrong@example.test')
  await expect(acceptInvitation(proof)).rejects.toMatchObject({ status: 403 })
  await verify(invitedEmail)
  await expect(acceptInvitation({ ...proof, tenantId: 't_02' })).rejects.toMatchObject({ status: 404 })
  await expect(acceptInvitation({ ...proof, token: 'forged' })).rejects.toMatchObject({ status: 403 })
  const accepted = await acceptInvitation(proof)
  expect(accepted.session.activeMembership).toMatchObject({ tenantId: proof.tenantId, status: 'active' })
  expect(accepted.session.permissions.capabilityCodes).toContain('employee.self.read')
  expect(accepted.session.permissions.capabilityCodes).not.toContain('tenant.member.write')
  await expect(acceptInvitation(proof)).rejects.toMatchObject({ status: 409 })
})

it('resumes an existing account after login and lands using the accepted tenant session', async () => {
  const link = await sendInvitation()
  const router = createRouter({ history: createMemoryHistory(), routes })
  installGuards(router)
  capturePastedInvitation(link, '/join')
  const proof = readPendingInvitation()!
  await router.push('/join')
  const invite = mount(InvitationView, { global: { plugins: [router, ElementPlus] } })
  await flushPromises()
  const loginPath = invite.get('a').attributes('href')!
  expect(new URL(loginPath, window.location.origin).searchParams.get('redirect')).toBe('/join')
  expect(loginPath).not.toContain(proof.token)
  invite.unmount()
  await router.push(loginPath)
  const login = mount(LoginView, { global: { plugins: [router, ElementPlus] } })
  await login.get('input[autocomplete="tel"]').setValue('13600000000')
  await login.get('button.auth-form__submit').trigger('click')
  await flushPromises()
  expect(router.currentRoute.value.fullPath).toBe('/join')
  login.unmount()
  const resumed = mount(InvitationView, { global: { plugins: [router, ElementPlus] } })
  await resumed.get('input[type="email"]').setValue(invitedEmail)
  await resumed.findAll('button').find((button) => button.text() === '发送邮箱验证码')!.trigger('click')
  await flushPromises()
  await resumed.get('input[autocomplete="one-time-code"]').setValue('123456')
  await resumed.get('form').trigger('submit')
  await flushPromises()
  await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toMatch(/^\/t\/t_01\//))
  expect(useSessionStore().tenantId).toBe(proof.tenantId)
  expect(readPendingInvitation()).toBeNull()
  expect(JSON.stringify(window.sessionStorage)).not.toContain(proof.token)
  resumed.unmount()
})
