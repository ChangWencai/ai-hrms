import { readonly, ref } from 'vue'
import type { InvitationProof } from '@/api/invitations'

export const INVITATION_ENTRY_PATH = '/join'
export const INVITATION_ROUTE = 'accept-invitation'

// Keep the proof outside router state, Pinia and browser storage. Reloading the
// clean page requires opening or pasting the original email link again.
let pending: InvitationProof | null = null
let nextInvitationVersion = 0
const version = ref<number | null>(null)
export const pendingInvitationVersion = readonly(version)

export function readPendingInvitation(): InvitationProof | null {
  return pending
}

export function clearPendingInvitation(): void {
  pending = null
  version.value = null
}

export function captureInvitationFragment(fragment: string): boolean {
  const params = new URLSearchParams(fragment.replace(/^#/, ''))
  const [tenantId, invitationId, token] = ['tenantId', 'invitationId', 'token'].map((key) => {
    const values = params.getAll(key)
    return values.length === 1 && /^[A-Za-z0-9_-]{1,256}$/.test(values[0]) ? values[0] : ''
  })
  pending = tenantId && invitationId && token ? { tenantId, invitationId, token } : null
  version.value = pending ? ++nextInvitationVersion : null
  return pending !== null
}

export function capturePastedInvitation(value: string, entry: string): boolean {
  try {
    const expected = new URL(entry, window.location.origin)
    const link = new URL(value.trim(), expected.origin)
    if (link.origin !== expected.origin || link.pathname !== expected.pathname || link.search || link.username || link.password) return false
    return captureInvitationFragment(link.hash)
  } catch {
    return false
  }
}

// Run before createWebHistory reads the initial location. A router redirect
// would retain the original URL on route.redirectedFrom and history state.
export function captureBrowserInvitation(base: string): void {
  if (typeof window === 'undefined') return
  const { location, history } = window
  if (location.pathname !== `${base.replace(/\/$/, '')}${INVITATION_ENTRY_PATH}`) return
  if (!location.hash && !location.search) return
  const fragment = location.hash
  history.replaceState(history.state, '', location.pathname)
  captureInvitationFragment(fragment)
}
