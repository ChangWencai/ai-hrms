import { apiGet, apiPost } from './client'
import type { AuthSession, LoginRequest, RegisterRequest, SessionResponse, SwitchTenantResponse } from './types'

export function login(payload: LoginRequest): Promise<AuthSession> {
  return apiPost<AuthSession>('/v1/session/login', payload)
}

export function register(payload: RegisterRequest): Promise<AuthSession> {
  return apiPost<AuthSession>('/v1/tenant-registrations', payload)
}

export function loadSession(): Promise<SessionResponse> {
  return apiGet<SessionResponse>('/v1/session')
}

export function switchTenant(tenantId: string): Promise<SwitchTenantResponse> {
  return apiPost<SwitchTenantResponse>('/v1/session/tenant', { tenantId })
}

export function logout(): Promise<null> {
  return apiPost<null>('/v1/session/logout')
}
