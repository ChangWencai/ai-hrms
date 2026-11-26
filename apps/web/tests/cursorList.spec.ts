import { describe, expect, it } from 'vitest'
import { useCursorList } from '@/composables/useCursorList'
import type { CursorPage } from '@/api/types'

function page(items: number[], nextCursor: string | null): CursorPage<number> {
  return { items, page: { pageSize: 2, nextCursor } }
}

describe('游标分页组合式函数', () => {
  it('首次加载替换列表，加载更多追加', async () => {
    const calls: (string | null)[] = []
    const list = useCursorList<number>({
      pageSize: 2,
      fetchPage: async ({ cursor }) => {
        calls.push(cursor)
        if (!cursor) return page([1, 2], 'offset:2')
        return page([3, 4], null)
      },
    })
    await list.loadFirst()
    expect(list.items.value).toEqual([1, 2])
    expect(list.hasMore.value).toBe(true)
    await list.loadMore()
    expect(list.items.value).toEqual([1, 2, 3, 4])
    expect(list.hasMore.value).toBe(false)
    expect(calls).toEqual([null, 'offset:2'])
  })

  it('改筛选调用 reset 后从第一页重新加载', async () => {
    const list = useCursorList<number>({
      pageSize: 2,
      fetchPage: async ({ cursor }) => (cursor ? page([3, 4], null) : page([1, 2], 'offset:2')),
    })
    await list.loadFirst()
    await list.loadMore()
    list.reset()
    expect(list.items.value).toEqual([])
    expect(list.nextCursor.value).toBeNull()
    await list.loadFirst()
    expect(list.items.value).toEqual([1, 2])
  })

  it('reset 后迟到的旧响应被丢弃', async () => {
    const deferred: { resolve?: (value: CursorPage<number>) => void } = {}
    const list = useCursorList<number>({
      pageSize: 2,
      fetchPage: () =>
        new Promise<CursorPage<number>>((resolve) => {
          deferred.resolve = resolve
        }),
    })
    const pending = list.loadFirst()
    list.reset()
    deferred.resolve?.(page([9, 9], null))
    await pending
    expect(list.items.value).toEqual([])
  })
})