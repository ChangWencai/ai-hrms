/**
 * 访问令牌的进程内生命周期管理。
 * 真实部署应使用 httpOnly refresh cookie；此处为 P0 前端演示，
 * 令牌只存于内存 + sessionStorage（关闭标签页即失效）。
 */

const STORAGE_KEY = 'aihr.web.accessToken'

let accessToken: string | null = null
let epoch = 0
let unauthorizedHandler: (() => void) | null = null
const listeners = new Set<(token: string | null) => void>()

export function getAccessToken(): string | null {
  if (accessToken) return accessToken
  return readStoredToken()
}

export function readStoredToken(): string | null {
  try {
    return globalThis.sessionStorage?.getItem(STORAGE_KEY) ?? null
  } catch {
    return null
  }
}

export function setAccessToken(token: string | null, options: { persist?: boolean } = {}): void {
  accessToken = token
  const persist = options.persist ?? true
  try {
    if (token && persist) globalThis.sessionStorage?.setItem(STORAGE_KEY, token)
    else globalThis.sessionStorage?.removeItem(STORAGE_KEY)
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
  epoch = 0
  unauthorizedHandler = null
  listeners.clear()
  try {
    globalThis.sessionStorage?.clear()
  } catch {
    /* ignore */
  }
}
