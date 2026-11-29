import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import * as authApi from '@/api/auth'
import { mockEnabled } from '@/api/client'
import {
  clearAccessToken,
  currentEpoch,
  getAccessToken,
  getRefreshToken,
  isStaleEpoch,
  notifyUnauthorized,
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
  let restoring: { epoch: number; pending: Promise<boolean> } | undefined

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

  function canPlatform(code: string): boolean {
    return isPlatform.value && (user.value?.platformCapabilities.includes(code) ?? false)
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
    setAccessToken(auth.accessToken, { refreshToken: auth.refreshToken })
    accessToken.value = auth.accessToken
    applySession(auth.session)
    status.value = 'authenticated'
    error.value = null
    epoch.value = currentEpoch()
  }

  async function openSession(request: () => Promise<AuthSession>, chooseTenant: boolean): Promise<AuthSession> {
    const started = currentEpoch()
    error.value = null
    try {
      const auth = await request()
      if (isStaleEpoch(started)) throw new ApiError({ code: 'STALE_RESPONSE', stale: true })
      applyAuth(auth)
      resetTenantScopedState()
      const activeMemberships = auth.session.memberships.filter((item) => item.status === 'active')
      needsTenantSelection.value = chooseTenant && !isPlatform.value && (
        activeMemberships.length > 1 || (!activeMembership.value && activeMemberships.length === 1)
      )
      return auth
    } catch (caught) {
      const failure = toApiError(caught)
      // The mock's 401 still goes through the shared client's logout handler.
      if (!isStaleEpoch(started) || (mockEnabled() && failure.kind === 'unauthorized' && status.value === 'anonymous')) {
        error.value = failure
      }
      throw failure
    }
  }

  function login(payload: LoginRequest): Promise<AuthSession> {
    return openSession(() => authApi.login(payload), true)
  }

  function register(payload: RegisterRequest): Promise<AuthSession> {
    return openSession(() => authApi.register(payload), false)
  }

  async function restore(): Promise<boolean> {
    const started = currentEpoch()
    if (restoring?.epoch === started) return restoring.pending
    const pending = restoreSession(started)
    restoring = { epoch: started, pending }
    try {
      return await pending
    } finally {
      if (restoring?.pending === pending) restoring = undefined
    }
  }

  async function restoreSession(started: number): Promise<boolean> {
    const token = getAccessToken()
    const refreshToken = mockEnabled() ? null : getRefreshToken()
    if (!token && !refreshToken) return false

    status.value = 'restoring'
    error.value = null
    try {
      let session: SessionResponse | undefined
      if (token) {
        try {
          session = await authApi.loadSession()
        } catch (caught) {
          if (!refreshToken || toApiError(caught).kind !== 'unauthorized') throw caught
        }
      }
      if (isStaleEpoch(started)) return isAuthenticated.value
      if (session && token) {
        accessToken.value = token
        applySession(session)
        status.value = 'authenticated'
      } else if (refreshToken) {
        const auth = await authApi.refresh(refreshToken)
        if (isStaleEpoch(started)) return isAuthenticated.value
        applyAuth(auth)
      }
      needsTenantSelection.value = !isPlatform.value && !activeMembership.value
        && memberships.value.some((membership) => membership.status === 'active')
      return true
    } catch (caught) {
      if (isStaleEpoch(started)) return isAuthenticated.value
      const apiError = toApiError(caught)
      if (apiError.kind === 'unauthorized' || apiError.kind === 'forbidden') {
        handleUnauthorized()
      } else {
        reset()
        error.value = apiError
        status.value = 'anonymous'
      }
      return false
    }
  }

  /** 切换企业成功后清空旧企业的列表缓存、会话与确认卡 */
  async function switchTenant(nextTenantId: string): Promise<boolean> {
    error.value = null
    if (activeMembership.value?.tenantId === nextTenantId) {
      needsTenantSelection.value = false
      return true
    }
    const started = currentEpoch()
    try {
      const response = await authApi.switchTenant(nextTenantId)
      if (isStaleEpoch(started)) return false
      if (response.session) {
        applyAuth({ ...response, session: response.session })
      } else {
        setAccessToken(response.accessToken)
        accessToken.value = response.accessToken
        activeMembership.value = response.activeMembership
        permissions.value = {
          capabilityCodes: [...response.permissions.capabilityCodes],
          modules: [...response.permissions.modules],
          policyVersion: response.permissions.policyVersion,
        }
      }
      needsTenantSelection.value = false
      resetTenantScopedState()
      epoch.value = currentEpoch()
      return true
    } catch (caught) {
      if (!isStaleEpoch(started)) {
        const failure = toApiError(caught)
        if (failure.kind === 'unauthorized') notifyUnauthorized()
        error.value = failure
      }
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
    error.value = null
    resetTenantScopedState()
    epoch.value = currentEpoch()
  }

  async function logout(): Promise<void> {
    const mock = mockEnabled()
    const started = currentEpoch()
    const refreshToken = getRefreshToken()
    // Go revokes by refresh token, so local data can be cleared immediately.
    // The mock route still requires the previous access token.
    if (!mock) handleUnauthorized()
    try {
      await authApi.logout(refreshToken)
    } catch {
      /* 退出失败也要清理本地会话 */
    }
    if (mock && !isStaleEpoch(started)) handleUnauthorized()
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
    canPlatform,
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
