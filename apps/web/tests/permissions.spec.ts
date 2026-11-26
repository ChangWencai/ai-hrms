import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import CapabilityGate from '@/components/CapabilityGate.vue'
import { canAccess, filterNavItems } from '@/utils/permissions'
import { useSessionStore } from '@/stores/session'
import { freshApp, globalPlugins, loginAs } from './helpers'

describe('能力门控', () => {
  it('未声明能力时默认允许；多能力取交集', () => {
    expect(canAccess([], undefined)).toBe(true)
    expect(canAccess(['a'], 'a')).toBe(true)
    expect(canAccess(['a'], ['a', 'b'])).toBe(false)
    expect(canAccess(['a', 'b'], ['a', 'b'])).toBe(true)
  })

  it('菜单按能力裁剪，父项无可见子项时隐藏', () => {
    const nav = filterNavItems(
      [
        { label: 'AI', to: '/ai', capability: 'ai.chat.use' },
        {
          label: '设置',
          to: '/settings',
          capability: 'settings.member.manage',
          children: [
            { label: '成员', to: '/settings/members', capability: 'settings.member.manage' },
            { label: '角色', to: '/settings/roles', capability: 'settings.role.manage' },
          ],
        },
      ],
      ['ai.chat.use', 'settings.role.manage'],
    )
    expect(nav.map((item) => item.label)).toEqual(['AI', '设置'])
    expect(nav[1].children?.map((item) => item.label)).toEqual(['角色'])
  })

  it('普通员工能力快照不含管理能力', async () => {
    freshApp()
    await loginAs('13900000000')
    const session = useSessionStore()
    expect(session.can('attendance.leave.create_self')).toBe(true)
    expect(session.can('settings.member.manage')).toBe(false)
    expect(session.can('workflow.task.act')).toBe(false)
  })

  it('CapabilityGate 无能力时隐藏入口并展示替代说明', async () => {
    freshApp()
    await loginAs('13900000000')
    const allowed = mount(CapabilityGate, {
      props: { capability: 'attendance.leave.create_self' },
      slots: { default: '<button class="entry">请假</button>' },
      global: { plugins: globalPlugins },
    })
    expect(allowed.find('.entry').exists()).toBe(true)

    const denied = mount(CapabilityGate, {
      props: { capability: 'settings.member.manage', fallback: '无权限' },
      slots: { default: '<button class="entry">设置</button>' },
      global: { plugins: globalPlugins },
    })
    expect(denied.find('.entry').exists()).toBe(false)
    expect(denied.text()).toContain('无权限')
  })
})
