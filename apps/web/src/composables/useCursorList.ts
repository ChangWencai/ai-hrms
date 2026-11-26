import { computed, ref } from 'vue'
import type { Ref } from 'vue'
import type { CursorPage } from '@/api/types'
import { ApiError, toApiError } from '@/utils/apiError'

export interface CursorPageQuery {
  cursor: string | null
  pageSize: number
}

export interface CursorListOptions<T> {
  pageSize?: number
  fetchPage: (query: CursorPageQuery) => Promise<CursorPage<T>>
}

export interface CursorList<T> {
  items: Ref<T[]>
  nextCursor: Ref<string | null>
  loading: Ref<boolean>
  loaded: Ref<boolean>
  error: Ref<ApiError | null>
  hasMore: Ref<boolean>
  loadFirst: () => Promise<void>
  loadMore: () => Promise<void>
  reset: () => void
}

/** 游标分页列表：改筛选先 reset，加载中丢弃过期响应 */
export function useCursorList<T>(options: CursorListOptions<T>): CursorList<T> {
  const items = ref([]) as Ref<T[]>
  const nextCursor = ref<string | null>(null)
  const loading = ref(false)
  const loaded = ref(false)
  const error = ref<ApiError | null>(null)
  const pageSize = options.pageSize ?? 20
  let generation = 0

  const hasMore = computed(() => nextCursor.value !== null)

  async function fetchPage(generationAtStart: number, cursor: string | null): Promise<void> {
    loading.value = true
    error.value = null
    try {
      const page = await options.fetchPage({ cursor, pageSize })
      if (generationAtStart !== generation) return
      items.value = cursor === null ? page.items.slice() : [...items.value, ...page.items]
      nextCursor.value = page.page.nextCursor
      loaded.value = true
    } catch (caught) {
      if (generationAtStart !== generation) return
      error.value = toApiError(caught)
    } finally {
      if (generationAtStart === generation) loading.value = false
    }
  }

  async function loadFirst(): Promise<void> {
    generation += 1
    nextCursor.value = null
    await fetchPage(generation, null)
  }

  async function loadMore(): Promise<void> {
    if (loading.value || !hasMore.value) return
    await fetchPage(generation, nextCursor.value)
  }

  function reset(): void {
    generation += 1
    items.value = []
    nextCursor.value = null
    loaded.value = false
    loading.value = false
    error.value = null
  }

  return { items, nextCursor, loading, loaded, error, hasMore, loadFirst, loadMore, reset }
}
