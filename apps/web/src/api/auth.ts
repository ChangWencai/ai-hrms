import { apiGet, apiPost, http, mockEnabled } from './client'
import { toApiError } from '@/utils/apiError'
import type {
  AuthSession, LoginRequest, RegisterRequest, SessionResponse, SwitchTenantResponse, TenantMembershipSummary,
} from './types'

// Go IAM returns a flat session, with tokens present only on issuance.
type GoMembership = Omit<TenantMembershipSummary, 'status'> & { status: string }
interface GoSession {
  identityType?: 'user' | 'member' | 'platform'
  user: { id: string; displayName: string }
  activeMembership: GoMembership | null
  memberships: GoMembership[] | null
  permissions?: { codes: string[] | null; policyVersion: string } | null
}
export interface GoIssuedSession extends GoSession {
  accessToken: string
  refreshToken: string
  expiresAt: string
}

type TenantSwitch = SwitchTenantResponse & {
  session?: SessionResponse
  refreshToken?: string
}

function membershipFromGo(membership: GoMembership): TenantMembershipSummary {
  const { status } = membership
  return { ...membership, status: status === 'active' || status === 'invited' ? status : 'disabled' }
}

function sessionFromGo(data: GoSession): SessionResponse {
  const isPlatform = data.identityType === 'platform'
  const codes = data.permissions?.codes ?? []
  return {
    user: {
      userId: data.user.id,
      displayName: data.user.displayName,
      phone: null,
      email: null,
      isPlatformAdmin: isPlatform,
      platformCapabilities: isPlatform ? codes.filter((code) => code.startsWith('platform.')) : [],
    },
    activeMembership: !isPlatform && data.activeMembership ? membershipFromGo(data.activeMembership) : null,
    memberships: (data.memberships ?? []).map(membershipFromGo),
    permissions: {
      capabilityCodes: isPlatform ? [] : codes.filter((code) => !code.startsWith('platform.')),
      modules: [],
      policyVersion: data.permissions?.policyVersion ?? '',
    },
  }
}

export function authFromGo(data: GoIssuedSession): AuthSession {
  return {
    accessToken: data.accessToken,
    refreshToken: data.refreshToken,
    expiresAt: data.expiresAt,
    session: sessionFromGo(data),
  }
}

async function goRequest<T>(method: 'GET' | 'POST', url: string, data?: unknown, authenticated = false): Promise<T> {
  // Handle Go auth errors here so an expired access token can be refreshed
  // and a rejected login does not trigger the global session redirect.
  const response = await http.request<T>({
    method, url, data,
    headers: authenticated ? undefined : { Authorization: false },
    validateStatus: () => true,
  })
  if (response.status < 200 || response.status >= 300) throw toApiError({ response })
  return response.data
}

export async function login(payload: LoginRequest): Promise<AuthSession> {
  const path = '/v1/session/login'
  if (mockEnabled()) return apiPost<AuthSession>(path, payload)
  return authFromGo(await goRequest<GoIssuedSession>('POST', path, payload))
}

export async function register(payload: RegisterRequest): Promise<AuthSession> {
  const path = '/v1/tenant-registrations'
  if (mockEnabled()) return apiPost<AuthSession>(path, payload)
  return authFromGo(await goRequest<GoIssuedSession>('POST', path, payload))
}

export async function loadSession(): Promise<SessionResponse> {
  const path = '/v1/session'
  if (mockEnabled()) return apiGet<SessionResponse>(path)
  return sessionFromGo(await goRequest<GoSession>('GET', path, undefined, true))
}

export async function refresh(refreshToken: string): Promise<AuthSession> {
  return authFromGo(await goRequest<GoIssuedSession>('POST', '/v1/session/refresh', { refreshToken }))
}

export async function switchTenant(tenantId: string): Promise<TenantSwitch> {
  const path = '/v1/session/tenant'
  if (mockEnabled()) return apiPost<SwitchTenantResponse>(path, { tenantId })
  const auth = authFromGo(await goRequest<GoIssuedSession>('POST', path, { tenantId }, true))
  const { activeMembership, permissions } = auth.session
  if (!activeMembership || activeMembership.tenantId !== tenantId || activeMembership.status !== 'active') {
    throw new Error('服务端未返回目标企业的有效成员关系。')
  }
  return { ...auth, activeMembership, permissions }
}

export async function logout(refreshToken: string | null): Promise<null> {
  const path = '/v1/session/logout'
  if (mockEnabled()) return apiPost<null>(path)
  if (refreshToken) await goRequest('POST', path, { refreshToken })
  return null
}
