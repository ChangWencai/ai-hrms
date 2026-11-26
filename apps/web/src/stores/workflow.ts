import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import * as workflowApi from '@/api/workflow'
import { toApiError } from '@/utils/apiError'
import { registerTenantResetter } from '@/stores/resetRegistry'
import type { ApiError } from '@/utils/apiError'
import type { WorkflowTask } from '@/api/types'

export const useWorkflowStore = defineStore('workflow', () => {
  const pendingTasks = ref<WorkflowTask[]>([])
  const loading = ref(false)
  const error = ref<ApiError | null>(null)

  const pendingCount = computed(() => pendingTasks.value.length)

  async function loadPending(tenantId: string): Promise<void> {
    loading.value = true
    error.value = null
    try {
      const page = await workflowApi.listWorkflowTasks(tenantId, { status: 'pending', pageSize: 50 })
      pendingTasks.value = page.items
    } catch (caught) {
      error.value = toApiError(caught)
    } finally {
      loading.value = false
    }
  }

  async function act(
    tenantId: string,
    task: WorkflowTask,
    actionCode: 'approve' | 'reject',
    comment?: string,
  ): Promise<WorkflowTask | null> {
    error.value = null
    try {
      const updated = await workflowApi.actOnTask(tenantId, task.taskId, {
        actionCode,
        comment,
        expectedInstanceVersion: task.version,
        expectedTaskVersion: task.version,
      })
      pendingTasks.value = pendingTasks.value.filter((item) => item.taskId !== task.taskId)
      return updated
    } catch (caught) {
      error.value = toApiError(caught)
      return null
    }
  }

  function clear(): void {
    pendingTasks.value = []
    loading.value = false
    error.value = null
  }

  registerTenantResetter(clear)

  return { pendingTasks, loading, error, pendingCount, loadPending, act, clear }
})
