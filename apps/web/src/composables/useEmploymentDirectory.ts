import { computed, ref, toValue, watch } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import * as employeeApi from '@/api/employees'
import { useSessionStore } from '@/stores/session'

export interface EmploymentOption {
  employmentId: string
  label: string
}

export function useEmploymentDirectory(tenantId: MaybeRefOrGetter<string>) {
  const session = useSessionStore()
  const canReadDirectory = computed(() => session.can('employee.profile.read'))
  const employments = ref<EmploymentOption[]>([])
  const loading = ref(false)
  const unavailable = ref(false)
  const loaded = ref(false)
  let requestVersion = 0

  watch(
    () => toValue(tenantId),
    () => {
      requestVersion += 1
      employments.value = []
      loading.value = false
      unavailable.value = false
      loaded.value = false
    },
  )

  async function load(): Promise<void> {
    const currentTenantId = toValue(tenantId)
    if (!canReadDirectory.value || !currentTenantId || loading.value || loaded.value) return

    loading.value = true
    unavailable.value = false
    const version = ++requestVersion
    try {
      const items: Awaited<ReturnType<typeof employeeApi.listEmployees>>['items'] = []
      let cursor: string | null = null
      do {
        const result = await employeeApi.listEmployees(currentTenantId, { pageSize: 200, cursor })
        items.push(...result.items)
        cursor = result.page.nextCursor
      } while (cursor)

      if (version !== requestVersion) return
      employments.value = items.map((item) => ({
        employmentId: item.employmentId,
        label: `${item.displayName} · ${item.employeeNumber} · ${item.departmentName ?? '未分配部门'}`,
      }))
      unavailable.value = items.length === 0
      loaded.value = true
    } catch {
      if (version !== requestVersion) return
      employments.value = []
      unavailable.value = true
      loaded.value = true
    } finally {
      if (version === requestVersion) loading.value = false
    }
  }

  return { canReadDirectory, employments, loading, unavailable, load }
}
