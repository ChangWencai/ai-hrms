export interface NavItem {
  label: string
  to: string
  capability?: string
  module?: string
  icon?: string
  /** 一级导航在顶栏直接展示;未标记的归入「更多」下拉。 */
  primary?: boolean
  children?: NavItem[]
}

/** 多能力取交集：路由声明多个能力时全部满足才可访问 */
export function canAccess(capabilities: readonly string[], required?: string | string[]): boolean {
  if (!required) return true
  const list = Array.isArray(required) ? required : [required]
  if (list.length === 0) return true
  return list.every((code) => capabilities.includes(code))
}

export function filterNavItems(items: readonly NavItem[], capabilities: readonly string[]): NavItem[] {
  const result: NavItem[] = []
  for (const item of items) {
    const children = item.children ? filterNavItems(item.children, capabilities) : undefined
    const allowed = canAccess(capabilities, item.capability)
    if (children && children.length > 0) {
      result.push({ ...item, children })
    } else if (allowed && (!item.children || item.children.length === 0)) {
      result.push({ ...item, ...(children ? { children } : {}) })
    }
  }
  return result
}

/** 服务端 allowedActions 与能力快照的共同判定：对象级动作以服务端为准 */
export function hasAction(allowedActions: readonly string[] | undefined, action: string): boolean {
  if (!allowedActions) return false
  return allowedActions.includes(action)
}
