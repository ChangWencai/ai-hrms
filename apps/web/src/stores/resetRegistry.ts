/** 企业切换或退出登录时，注册在案的租户级状态会被清空 */
const resetters = new Set<() => void>()

export function registerTenantResetter(reset: () => void): void {
  resetters.add(reset)
}

export function resetTenantScopedState(): void {
  for (const reset of resetters) reset()
}
