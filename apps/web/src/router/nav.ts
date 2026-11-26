import type { NavItem } from '@/utils/permissions'

export function enterpriseNav(tenantId: string): NavItem[] {
  const base = '/t/' + tenantId
  return [
    { label: 'AI 工作台', to: base + '/ai', capability: 'ai.chat.use', icon: 'sparkles' },
    { label: '任务中心', to: base + '/ai/tasks', capability: 'ai.chat.use', icon: 'list' },
    {
      label: '组织人事',
      to: base + '/people',
      capability: 'people.directory.read',
      icon: 'users',
      children: [
        { label: '员工目录', to: base + '/people', capability: 'people.directory.read' },
        { label: '入转离办理', to: base + '/people/cases', capability: 'people.case.read' },
        { label: '组织架构', to: base + '/org/departments', capability: 'org.department.read' },
        { label: '岗位', to: base + '/org/positions', capability: 'org.position.read' },
      ],
    },
    {
      label: '工作流',
      to: base + '/workflow/tasks',
      capability: 'workflow.task.read',
      icon: 'checklist',
    },
    {
      label: '知识库',
      to: base + '/knowledge',
      capability: 'knowledge.document.read',
      icon: 'book',
    },
    {
      label: '设置',
      to: base + '/settings/members',
      capability: 'settings.member.manage',
      icon: 'settings',
      children: [
        { label: '成员', to: base + '/settings/members', capability: 'settings.member.manage' },
        { label: '角色与权限', to: base + '/settings/roles', capability: 'settings.role.manage' },
        { label: 'AI 配置', to: base + '/settings/ai', capability: 'settings.ai.manage' },
        { label: 'AI 审计', to: base + '/audit/ai', capability: 'audit.ai.read' },
      ],
    },
  ]
}

export const selfNav: NavItem[] = [
  { label: '工作台', to: '/self', icon: 'home' },
  { label: '办事', to: '/self/requests', icon: 'document' },
  { label: '待办', to: '/self/todo', icon: 'checklist' },
  { label: '我的', to: '/self/profile', icon: 'user' },
]
