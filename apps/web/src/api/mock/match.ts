import type { MatchedRoute, MockRoute } from './types'
import { mockRoutes } from './routes'

export function matchRoute(method: string, pathname: string): MatchedRoute | null {
  for (const route of mockRoutes) {
    if (route.method !== method) continue
    const match = route.pattern.exec(pathname)
    if (!match) continue
    const params: Record<string, string> = {}
    route.paramNames.forEach((name, index) => {
      const value = match[index + 1]
      if (value !== undefined) params[name] = decodeURIComponent(value)
    })
    return { route, params }
  }
  return null
}

export type { MockRoute }
