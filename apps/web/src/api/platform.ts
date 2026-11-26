import { apiGet } from './client'
import type { PlatformTenant, PlatformUsage } from './types'

export function listPlatformTenants(): Promise<{ items: PlatformTenant[] }> {
  return apiGet<{ items: PlatformTenant[] }>('/v1/platform/tenants')
}

export function getPlatformTenant(tenantId: string): Promise<PlatformTenant> {
  return apiGet<PlatformTenant>('/v1/platform/tenants/' + encodeURIComponent(tenantId))
}

export function getPlatformUsage(tenantId: string): Promise<PlatformUsage> {
  return apiGet<PlatformUsage>('/v1/platform/tenants/' + encodeURIComponent(tenantId) + '/usage')
}
