import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory } from 'vue-router'
import type { Router } from 'vue-router'
import ElementPlus from 'element-plus'
import { resetMockDb } from '@/api/mock'
import { resetAuthTokenForTests } from '@/api/authToken'
import { useSessionStore } from '@/stores/session'
import type { AuthSession } from '@/api/types'

export function freshApp(): void {
  resetMockDb()
  resetAuthTokenForTests()
  setActivePinia(createPinia())
}

export function makeRouter(): Router {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: { template: '<div>home</div>' } },
      { path: '/login', name: 'login', component: { template: '<div>login</div>' } },
      { path: '/self/leave/new', name: 'self-leave-new', component: { template: '<div>leave</div>' } },
      { path: '/self/requests', name: 'self-requests', component: { template: '<div>requests</div>' } },
      { path: '/t/:tenantId/people', name: 'people', component: { template: '<div>people</div>' } },
      { path: '/forbidden', name: 'forbidden', component: { template: '<div>forbidden</div>' } },
    ],
  })
}

export const globalPlugins = [ElementPlus]

export async function loginAs(phone = '13900000000', password = 'aihr-demo'): Promise<AuthSession> {
  const session = useSessionStore()
  return session.login({ phone, password })
}
