import { afterEach, expect, it, vi } from 'vitest'
import type { AxiosAdapter } from 'axios'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ElOption, ElSelect } from 'element-plus'
import { http } from '@/api/client'
import { inviteMember, listMemberRoles, listMembers, replaceMemberRoles } from '@/api/settings'
import { useSessionStore } from '@/stores/session'
import MembersView from '@/views/settings/MembersView.vue'
import { freshApp, globalPlugins, loginAs } from './helpers'

const originalAdapter = http.defaults.adapter

afterEach(() => {
  http.defaults.adapter = originalAdapter
  vi.unstubAllEnvs()
})

it('uses Go member and role contracts and sends only supported invitation fields', async () => {
  vi.stubEnv('VITE_USE_MOCK', 'false')
  const base = '/v1/tenants/t_123'
  const adapter = vi.fn<AxiosAdapter>(
    async (config) => {
      let status = 200
      let data: unknown
      switch (`${config.method} ${config.url}`) {
        case `get ${base}/memberships`:
          expect(config.params).toEqual({ pageSize: 20, cursor: 'next' })
          data = { items: [{ membershipId: 'mem_456', displayName: '管理员', roles: ['owner'], status: 'active' }], page: { pageSize: 20, nextCursor: null } }
          break
        case `get ${base}/roles`:
          data = { items: [{ id: 'role_1', code: 'employee', name: '普通员工', status: 'active' }, { id: 'role_2', code: 'custom', name: '旧角色', status: 'disabled' }] }
          break
        case `post ${base}/invitations`:
          expect(JSON.parse(config.data)).toEqual({ email: 'person@example.test', roleId: 'role_1' })
          expect(config.headers.get('Idempotency-Key')).toBeTruthy()
          status = 201
          data = { invitationId: 'inv_789', email: 'person@example.test', roleId: 'role_1', status: 'pending', expiresAt: '2026-12-01T12:00:00Z' }
          break
        case `put ${base}/memberships/mem_456/roles`:
          expect(JSON.parse(config.data)).toEqual({ roleIds: ['role_1'] })
          status = 204
          break
        default:
          throw new Error(`Unexpected request: ${config.method} ${config.url}`)
      }
      return { config, status, statusText: '', headers: {}, data }
    },
  )
  http.defaults.adapter = adapter
  expect((await listMembers('t_123', 'next')).items[0].roles).toEqual(['owner'])
  const roles = await listMemberRoles('t_123')
  expect(roles.map((role) => [role.roleId, role.active])).toEqual([['role_1', true], ['role_2', false]])
  await expect(inviteMember('t_123', {
    email: 'person@example.test', roleId: roles[0].roleId, employeeId: null, displayName: 'mock only',
  })).resolves.toMatchObject({ invitationId: 'inv_789', status: 'pending' })
  await expect(replaceMemberRoles('t_123', 'mem_456', [roles[0].roleId])).resolves.toBeUndefined()
  expect(adapter).toHaveBeenCalledTimes(4)
})

it('requires the administrator to choose a role for the first invitation', async () => {
  vi.stubEnv('VITE_USE_MOCK', 'false')
  freshApp()
  useSessionStore().permissions.capabilityCodes = ['tenant.member.read', 'tenant.member.write', 'tenant.role.read']
  const adapter = vi.fn<AxiosAdapter>(async (config) => {
    const [path] = config.url!.split('/').slice(-1)
    const data = path === 'memberships'
      ? { items: [], page: { pageSize: 20, nextCursor: null } }
      : path === 'roles'
        ? { items: [
            { id: 'role_1', code: 'owner', name: '所有者', status: 'active' },
            { id: 'role_2', code: 'tenant_admin', name: '企业管理员', status: 'active' },
            { id: 'role_3', code: 'employee', name: '普通员工', status: 'active' },
          ] }
        : { invitationId: 'inv_456', status: 'pending', expiresAt: '2026-12-01T12:00:00Z' }
    return { config, status: config.method === 'post' ? 201 : 200, statusText: '', headers: {}, data }
  })
  http.defaults.adapter = adapter
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/t/:tenantId/settings/members', component: MembersView }],
  })
  await router.push('/t/t_123/settings/members')
  const wrapper = mount(MembersView, { global: { plugins: [router, ...globalPlugins] } })
  try {
    await flushPromises()
    expect(wrapper.findAll('.el-empty')).toHaveLength(1)
    expect(wrapper.findAll('.el-table')).toHaveLength(0)
    const button = (label: string) => wrapper.findAll('button').find((item) => item.text() === label)!
    await button('邀请成员').trigger('click')
    await wrapper.get('input[placeholder="name@company.com"]').setValue('person@example.test')
    expect(button('发送邀请').attributes()).toHaveProperty('disabled')
    expect(wrapper.findAllComponents(ElOption).map((option) => option.props('value'))).toEqual(['role_2', 'role_3'])
    wrapper.getComponent(ElSelect).vm.$emit('update:modelValue', 'role_3')
    await flushPromises()
    await button('发送邀请').trigger('click')
    await flushPromises()
    const inviteRequest = adapter.mock.calls.find(([config]) => config.method === 'post')?.[0]
    expect(JSON.parse(inviteRequest!.data)).toEqual({ email: 'person@example.test', roleId: 'role_3' })
    expect(wrapper.text()).toContain('inv_456')
    expect(wrapper.text()).toContain('邀请邮件中的加入链接')
  } finally {
    wrapper.unmount()
  }
})

it('works with the existing shared mock, including its pending member row', async () => {
  freshApp()
  const session = await loginAs('13800000000')
  const tenantId = session.session.activeMembership!.tenantId
  const role = (await listMemberRoles(tenantId)).find((item) => item.code === 'sys_employee')!
  const result = await inviteMember(tenantId, { email: 'person@example.test', roleId: role.roleId })
  expect(result).toMatchObject({ status: 'invited' })
  const list = await listMembers(tenantId)
  expect(list.page.nextCursor).toBeNull()
  expect(list.items).toContainEqual(result)

  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/t/:tenantId/settings/members', component: MembersView }],
  })
  await router.push(`/t/${tenantId}/settings/members`)
  const wrapper = mount(MembersView, { global: { plugins: [router, ...globalPlugins] } })
  try {
    await flushPromises()
    expect(wrapper.findAll('.member-mobile-card').length).toBeGreaterThan(0)
    expect(wrapper.find('.member-mobile-card').text()).toContain('分配角色')
  } finally {
    wrapper.unmount()
  }
})
