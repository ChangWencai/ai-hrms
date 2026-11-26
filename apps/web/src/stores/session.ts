import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import * as authApi from '@/api/auth'
import {
  clearAccessToken,
  currentEpoch,
  getAccessToken,
  readStoredToken,
  registerUnauthorizedHandler,
  setAccessToken,
} from '@/api/authToken'
import { ApiError, toApiError } from '@/utils/apiError'
import { resetTenantScopedState } from '@/stores/resetRegistry'
import type {
  ActiveMembership,
  AuthSession,
  LoginRequest,
  PermissionSnapshot,
  RegisterRequest,
  SessionResponse,
  SessionUser,
  TenantMembershipSummary,
} from '@/api/types'

const EMPTY_PERMISSIONS: PermissionSnapshot = { capabilityCodes: [], modules: [], policyVersion: '' }

export const useSessionStore = defineStore('session', () => {
  const status = ref<'anonymous' | 'restoring' | 'authenticated'>('anonymous')
  const accessToken = ref<string | null>(getAccessToken())
  const user = ref<SessionUser | null>(null)
  const activeMembership = ref<ActiveMembership | null>(null)
  const memberships = ref<TenantMembershipSummary[]>([])
  const permissions = ref<PermissionSnapshot>({ ...EMPTY_PERMISSIONS })
  const error = ref<ApiError | null>(null)
  const epoch = ref(currentEpoch())
  const needsTenantSelection = ref(false)

  const isAuthenticated = computed(() => status.value === 'authenticated' && Boolean(accessToken.value))
  const isPlatform = computed(() => user.value?.isPlatformAdmin === true)
  const tenantId = computed(() => activeMembership.value?.tenantId ?? null)
  const capabilities = computed(() => permissions.value.capabilityCodes)
  const displayName = computed(() => user.value?.displayName ?? '')
  const canSwitchTenant = computed(() => memberships.value.filter((item) => item.status === 'active').length > 1)

  function can(required?: string | string[]): boolean {
    if (!required) return true
    const list = Array.isArray(required) ? required : [required]
    if (list.length === 0) return true
    return list.every((code) => capabilities.value.includes(code))
  }

  function canAny(codes: readonly string[]): boolean {
    return codes.some((code) => capabilities.value.includes(code))
  }

  function applySession(session: SessionResponse): void {
    user.value = session.user
    activeMembership.value = session.activeMembership
    memberships.value = session.memberships
    permissions.value = {
      capabilityCodes: [...session.permissions.capabilityCodes],
      modules: [...session.permissions.modules],
      policyVersion: session.permissions.policyVersion,
    }
    epoch.value = currentEpoch()
  }

  function applyAuth(auth: AuthSession): void {
    setAccessToken(auth.accessToken, { persist: true })
    accessToken.value = auth.accessToken
    applySession(auth.session)
    status.value = 'authenticated'
    error.value = null
    epoch.value = currentEpoch()
  }

  async function login(payload: LoginRequest): Promise<AuthSession> {
    error.value = null
    try {
      const auth = await authApi.login(payload)
      applyAuth(auth)
      const activeMemberships = auth.session.memberships.filter((item) => item.status === 'active')
      needsTenantSelection.value = !auth.session.user.isPlatformAdmin && activeMemberships.length > 1
      return auth
    } catch (caught) {
      error.value = toApiError(caught)
      throw error.value
    }
  }

  async function register(payload: RegisterRequest): Promise<AuthSession> {
    error.value = null
    try {
      const auth = await authApi.register(payload)
      applyAuth(auth)
      needsTenantSelection.value = false
      return auth
    } catch (caught) {
      error.value = toApiError(caught)
      throw error.value
    }
  }

  async function restore(): Promise<boolean> {
    if (!readStoredToken() && !accessToken.value) {
      status.value = 'anonymous'
      return false
    }
    status.value = 'restoring'
    try {
      const session = await authApi.loadSession()
      applySession(session)
      accessToken.value = getAccessToken()
      status.value = 'authenticated'
      return true
    } catch (caught) {
      const apiError = toApiError(caught)
      if (apiError.kind === 'unauthorized') {
        clearAccessToken()
        reset()
      } else {
        error.value = apiError
      }
      status.value = 'anonymous'
      return false
    }
  }

  /** 切换企业成功后清空旧企业的列表缓存、会话与确认卡 */
  async function switchTenant(nextTenantId: string): Promise<boolean> {
    if (activeMembership.value?.tenantId === nextTenantId) return true
    try {
      const response = await authApi.switchTenant(nextTenantId)
      setAccessToken(response.accessToken, { persist: true })
      accessToken.value = response.accessToken
      activeMembership.value = response.activeMembership
      permissions.value = {
        capabilityCodes: [...response.permissions.capabilityCodes],
        modules: [...response.permissions.modules],
        policyVersion: response.permissions.policyVersion,
      }
      needsTenantSelection.value = false
      resetTenantScopedState()
      epoch.value = currentEpoch()
      return true
    } catch (caught) {
      error.value = toApiError(caught)
      return false
    }
  }

  function reset(): void {
    user.value = null
    activeMembership.value = null
    memberships.value = []
    permissions.value = { ...EMPTY_PERMISSIONS }
    needsTenantSelection.value = false
  }

  function handleUnauthorized(): void {
    clearAccessToken()
    accessToken.value = null
    status.value = 'anonymous'
    reset()
    resetTenantScopedState()
  }

  async function logout(): Promise<void> {
    try {
      await authApi.logout()
    } catch {
      /* 退出失败也要清理本地会话 */
    }
    clearAccessToken()
    accessToken.value = null
    status.value = 'anonymous'
    reset()
    resetTenantScopedState()
  }

  registerUnauthorizedHandler(handleUnauthorized)

  return {
    status,
    accessToken,
    user,
    activeMembership,
    memberships,
    permissions,
    error,
    epoch,
    needsTenantSelection,
    isAuthenticated,
    isPlatform,
    tenantId,
    capabilities,
    displayName,
    canSwitchTenant,
    can,
    canAny,
    applySession,
    applyAuth,
    login,
    register,
    restore,
    switchTenant,
    logout,
    handleUnauthorized,
    reset,
  }
})
