import { ref } from 'vue'
import { defineStore } from 'pinia'

/** 页面级的轻量界面状态：列表筛选与滚动恢复只保留当前视图生命周期 */
export const useUiStore = defineStore('ui', () => {
  const sidebarCollapsed = ref(false)
  const listFilters = ref<Record<string, Record<string, string>>>({})
  const scrollPositions = ref<Record<string, number>>({})

  function setFilter(key: string, filters: Record<string, string>): void {
    listFilters.value = { ...listFilters.value, [key]: { ...filters } }
  }

  function getFilter(key: string): Record<string, string> {
    return listFilters.value[key] ?? {}
  }

  function setScroll(key: string, position: number): void {
    scrollPositions.value = { ...scrollPositions.value, [key]: position }
  }

  function getScroll(key: string): number {
    return scrollPositions.value[key] ?? 0
  }

  function toggleSidebar(): void {
    sidebarCollapsed.value = !sidebarCollapsed.value
  }

  return { sidebarCollapsed, listFilters, scrollPositions, setFilter, getFilter, setScroll, getScroll, toggleSidebar }
})
