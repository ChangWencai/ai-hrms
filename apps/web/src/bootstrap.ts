import { registerUnauthorizedHandler } from '@/api/authToken'
import { router } from '@/router'
import { useSessionStore } from '@/stores/session'

/** 401 统一回到登录页，只保留安全的站内返回路径 */
export function installAuthBridge(): void {
  registerUnauthorizedHandler(() => {
    const session = useSessionStore()
    session.handleUnauthorized()
    const current = router.currentRoute.value
    if (current.name === 'login') return
    const redirect = current.fullPath.startsWith('/') ? current.fullPath : undefined
    void router.replace({ name: 'login', query: redirect ? { redirect } : {} })
  })
}
