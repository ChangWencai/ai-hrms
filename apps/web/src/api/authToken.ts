/**
 * Go 网关通过 JSON 签发令牌。令牌只存于内存和当前标签页的
 * sessionStorage，让页面重载后仍能恢复会话。
 */

const STORAGE_KEY = 'aihr.web.accessToken'
const REFRESH_STORAGE_KEY = 'aihr.web.refreshToken'

let accessToken: string | null = null
let refreshToken: string | null = null
let epoch = 0
let unauthorizedHandler: (() => void) | null = null
const listeners = new Set<(token: string | null) => void>()

export function getAccessToken(): string | null {
  if (accessToken) return accessToken
  return readStoredToken()
}

export function readStoredToken(): string | null {
  return readToken(STORAGE_KEY)
}

export function getRefreshToken(): string | null {
  return refreshToken ?? readToken(REFRESH_STORAGE_KEY)
}

function readToken(key: string): string | null {
  try {
    return globalThis.sessionStorage?.getItem(key) ?? null
  } catch {
    return null
  }
}

function storeToken(key: string, value: string | null): void {
  if (value) globalThis.sessionStorage?.setItem(key, value)
  else globalThis.sessionStorage?.removeItem(key)
}

export function setAccessToken(token: string | null, options: { persist?: boolean; refreshToken?: string } = {}): void {
  accessToken = token
  refreshToken = token ? options.refreshToken ?? null : null
  const persist = options.persist ?? true
  try {
    storeToken(STORAGE_KEY, persist ? accessToken : null)
    storeToken(REFRESH_STORAGE_KEY, persist ? refreshToken : null)
  } catch {
    /* 隐私模式下忽略存储失败 */
  }
  bumpEpoch()
  for (const listener of listeners) listener(token)
}

export function clearAccessToken(): void {
  setAccessToken(null)
}

export function onAccessTokenChange(listener: (token: string | null) => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** 每次登录、退出或切换企业都会递增，用来识别迟到的旧响应 */
export function currentEpoch(): number {
  return epoch
}

export function bumpEpoch(): number {
  epoch += 1
  return epoch
}

export function isStaleEpoch(captured: number): boolean {
  return captured !== epoch
}

export function registerUnauthorizedHandler(handler: () => void): () => void {
  unauthorizedHandler = handler
  return () => {
    if (unauthorizedHandler === handler) unauthorizedHandler = null
  }
}

export function notifyUnauthorized(): void {
  unauthorizedHandler?.()
}

/** 仅供测试：重置模块内状态 */
export function resetAuthTokenForTests(): void {
  accessToken = null
  refreshToken = null
  epoch = 0
  unauthorizedHandler = null
  listeners.clear()
  try {
    globalThis.sessionStorage?.clear()
  } catch {
    /* ignore */
  }
}
