import type { NavItem } from '@/utils/permissions'

/**
 * 企业端一级导航:五个高频模块直接放在顶栏,其余收进「更多」。
 *
 * 命名按用户的工作对象来,不用内部域术语(原「数据与通知」拆成「分析」,
 * 「AI 治理」并入「设置」)。每个模块的二级项决定页内标签条。
 */
export function enterpriseNav(tenantId: string): NavItem[] {
  const base = '/t/' + tenantId
  return [
    {
      label: 'AI 工作台',
      to: base + '/ai',
      capability: 'ai.use',
      icon: 'sparkles',
      primary: true,
      children: [
        { label: '对话', to: base + '/ai', capability: 'ai.use' },
        { label: '任务', to: base + '/ai/tasks', capability: 'ai.use' },
      ],
    },
    {
      label: '员工',
      to: base + '/people',
      capability: 'employee.profile.read',
      icon: 'users',
      primary: true,
      children: [
        { label: '员工目录', to: base + '/people', capability: 'employee.profile.read' },
        { label: '入转离办理', to: base + '/people/cases', capability: 'employee.lifecycle.read' },
        { label: '员工材料', to: base + '/people/documents', capability: 'employee.contract.read' },
        { label: '证明开具', to: base + '/people/certificates', capability: 'employee.document.write' },
        { label: '组织架构', to: base + '/org/departments', capability: 'org.department.read' },
        { label: '岗位', to: base + '/org/positions', capability: 'org.position.read' },
      ],
    },
    {
      label: '假勤',
      to: base + '/attendance',
      capability: 'attendance.record.read',
      icon: 'clock',
      primary: true,
      children: [
        { label: '考勤结果', to: base + '/attendance', capability: 'attendance.record.read' },
        { label: '加班与出差', to: base + '/attendance/requests', capability: 'attendance.overtime.read' },
        { label: '补卡申请', to: base + '/attendance/adjustments', capability: 'attendance.adjustment.read' },
        { label: '排班', to: base + '/attendance/schedules', capability: 'attendance.schedule.read' },
        { label: '考勤规则', to: base + '/attendance/policy', capability: 'attendance.policy.read' },
        { label: '打卡记录', to: base + '/attendance/records', capability: 'attendance.record.read' },
      ],
    },
    {
      label: '薪酬',
      to: base + '/payroll',
      capability: 'payroll.record.read',
      icon: 'wallet',
      primary: true,
      children: [
        { label: '薪酬月', to: base + '/payroll', capability: 'payroll.record.read' },
        { label: '薪酬配置', to: base + '/payroll/config', capability: 'payroll.manage' },
        { label: '社保公积金', to: base + '/payroll/statutory', capability: 'payroll.manage' },
      ],
    },
    {
      label: '招聘',
      to: base + '/recruitment',
      capability: 'recruitment.requisition.read',
      icon: 'user',
      primary: true,
    },
    {
      label: '绩效',
      to: base + '/performance',
      capability: 'performance.review.read',
      icon: 'chart',
      children: [
        { label: '绩效评估', to: base + '/performance', capability: 'performance.review.read' },
        { label: '绩效模板', to: base + '/performance/templates', capability: 'performance.review.write' },
      ],
    },
    { label: '培训', to: base + '/training', capability: 'training.course.read', icon: 'book' },
    { label: '知识库', to: base + '/knowledge', capability: 'knowledge.document.read', icon: 'book' },
    {
      label: '分析',
      to: base + '/analytics',
      capability: 'analytics.metric.read',
      icon: 'chart',
      children: [
        { label: '分析看板', to: base + '/analytics', capability: 'analytics.metric.read' },
        { label: '风险提醒', to: base + '/analytics/risks', capability: 'analytics.risk.read' },
        { label: '通知', to: base + '/notifications', capability: 'notification.read' },
      ],
    },
    {
      label: '审批',
      to: base + '/workflow/tasks',
      capability: 'workflow.task.read',
      icon: 'checklist',
      children: [
        { label: '我的待办', to: base + '/workflow/tasks', capability: 'workflow.task.read' },
        { label: '审批流程配置', to: base + '/workflow/templates', capability: 'workflow.template.read' },
      ],
    },
    {
      label: '设置',
      to: base + '/settings/members',
      capability: 'tenant.member.write',
      icon: 'settings',
      children: [
        { label: '成员', to: base + '/settings/members', capability: 'tenant.member.write' },
        { label: '角色与权限', to: base + '/settings/roles', capability: 'tenant.role.write' },
        { label: '组织基础配置', to: base + '/settings/org', capability: 'org.legal_entity.write' },
        { label: 'AI 配置', to: base + '/settings/ai', capability: 'tenant.ai_config.write' },
        { label: 'AI 治理', to: base + '/ai-governance', capability: 'ai.use' },
        { label: 'AI 评测', to: base + '/ai-evaluations', capability: 'ai.use' },
        { label: 'AI 审计', to: base + '/audit/ai', capability: 'ai.audit.read' },
        { label: '通知配置', to: base + '/settings/notifications', capability: 'tenant.settings.write' },
        { label: '订阅与套餐', to: base + '/settings/subscription', capability: 'tenant.subscription.read' },
        { label: '外部集成', to: base + '/settings/integration', capability: 'integration.webhook.read' },
      ],
    },
  ]
}

export const selfNav: NavItem[] = [
  { label: '工作台', to: '/self', icon: 'home' },
  { label: '假勤申请', to: '/self/attendance-requests', icon: 'clock' },
  { label: '证明申请', to: '/self/certificates', icon: 'document' },
  { label: '办事', to: '/self/requests', icon: 'document' },
  { label: '待办', to: '/self/todo', icon: 'checklist' },
  { label: '我的', to: '/self/profile', icon: 'user' },
  { label: '我的工资单', to: '/self/payslips', icon: 'wallet' },
]
