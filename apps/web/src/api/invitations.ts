import { apiPost } from './client'
import { authFromGo, type GoIssuedSession } from './auth'
import type { AuthSession } from './types'

export interface InvitationProof {
  tenantId: string
  invitationId: string
  token: string
}

export interface PersonalRegistration {
  displayName: string
  phone: string
  password: string
  verificationCode: string
}

interface RegisteredUser {
  userId: string
  displayName: string
  phoneMasked: string
  createdAt: string
}

export function registerPersonalAccount(payload: PersonalRegistration): Promise<RegisteredUser> {
  return apiPost('/v1/user-registrations', payload)
}

export function requestInvitationEmailCode(email: string): Promise<{ status: 'queued' }> {
  return apiPost('/v1/session/email-verifications', { email })
}

export function confirmInvitationEmail(email: string, code: string): Promise<unknown> {
  return apiPost('/v1/session/email-verifications:confirm', { email, code })
}

export async function acceptInvitation({ invitationId, tenantId, token }: InvitationProof): Promise<AuthSession> {
  const result = await apiPost<GoIssuedSession>(`/v1/invitations/${encodeURIComponent(invitationId)}/actions/accept`, { tenantId, token })
  if (!result.accessToken || result.activeMembership?.tenantId !== tenantId || result.activeMembership.status !== 'active') {
    throw new Error('未收到受邀企业的有效会话，请返回企业列表确认加入状态。')
  }
  return authFromGo(result)
}
