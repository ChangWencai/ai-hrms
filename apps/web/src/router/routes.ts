import type { RouteRecordRaw } from 'vue-router'
import { captureBrowserInvitation, INVITATION_ENTRY_PATH, INVITATION_ROUTE } from '@/features/invitations/pending'
import AuthLayout from '@/layouts/AuthLayout.vue'
import EnterpriseLayout from '@/layouts/EnterpriseLayout.vue'
import SelfLayout from '@/layouts/SelfLayout.vue'
import PlatformLayout from '@/layouts/PlatformLayout.vue'
import MobileLayout from '@/layouts/MobileLayout.vue'

captureBrowserInvitation(import.meta.env.BASE_URL)

// 移动端 H5 路由树(PRD 5.2「支持 PC Web 和移动端 H5」)。
// 复用同一套会话与 API 层,仅提供员工高频操作的移动视图。
const mobileChildren: RouteRecordRaw[] = [
  {
    path: '',
    name: 'mobile-home',
    component: () => import('@/views/mobile/MobileHomeView.vue'),
    meta: { capability: 'employee.self.read', title: '工作台', layout: 'mobile' },
  },
  {
    path: 'leave',
    name: 'mobile-leave',
    component: () => import('@/views/mobile/MobileLeaveView.vue'),
    meta: { capability: 'attendance.leave.create_self', title: '请假', layout: 'mobile' },
  },
  {
    path: 'attendance',
    name: 'mobile-attendance',
    component: () => import('@/views/mobile/MobileAttendanceView.vue'),
    meta: { capability: 'attendance.record.read_self', title: '考勤', layout: 'mobile' },
  },
  {
    path: 'payslip',
    name: 'mobile-payslip',
    component: () => import('@/views/mobile/MobilePayslipView.vue'),
    meta: { capability: 'payroll.payslip.read_self', title: '工资单', layout: 'mobile' },
  },
  {
    path: 'profile',
    name: 'mobile-profile',
    component: () => import('@/views/mobile/MobileProfileView.vue'),
    meta: { capability: 'employee.self.read', title: '我的', layout: 'mobile' },
  },
]

const enterpriseChildren: RouteRecordRaw[] = [
  {
    path: '',
    name: 'tenant-home',
    component: () => import('@/views/tenant/TenantHomeView.vue'),
    meta: { title: '首页', layout: 'enterprise' },
  },
  {
    path: 'ai',
    name: 'ai-workspace',
    component: () => import('@/views/ai/AiWorkspaceView.vue'),
    meta: { capability: 'ai.use', title: 'AI 工作台', group: 'AI', layout: 'enterprise' },
  },
  {
    path: 'ai/tasks',
    name: 'ai-tasks',
    component: () => import('@/views/ai/AiTasksView.vue'),
    meta: { capability: 'ai.use', title: '任务中心', group: 'AI', layout: 'enterprise' },
  },
  {
    path: 'org/departments',
    name: 'org-departments',
    component: () => import('@/views/org/DepartmentsView.vue'),
    meta: { capability: 'org.department.read', title: '组织架构', group: '组织人事', layout: 'enterprise' },
  },
  {
    path: 'org/positions',
    name: 'org-positions',
    component: () => import('@/views/org/PositionsView.vue'),
    meta: { capability: 'org.position.read', title: '岗位', group: '组织人事', layout: 'enterprise' },
  },
  {
    path: 'people',
    name: 'people',
    component: () => import('@/views/people/PeopleListView.vue'),
    meta: { capability: 'employee.profile.read', title: '员工目录', group: '组织人事', layout: 'enterprise' },
  },
  {
    path: 'people/cases',
    name: 'people-cases',
    component: () => import('@/views/people/CasesListView.vue'),
    meta: { capability: 'employee.lifecycle.read', title: '入转离办理', group: '组织人事', layout: 'enterprise' },
  },
  {
    path: 'people/documents',
    name: 'people-documents',
    component: () => import('@/views/people/EmploymentDocumentsView.vue'),
    meta: { capability: 'employee.contract.read', title: '员工材料', group: '员工', layout: 'enterprise' },
  },
  {
    path: 'people/certificates',
    name: 'people-certificates',
    component: () => import('@/views/people/CertificatesView.vue'),
    meta: { capability: 'employee.document.write', title: '证明开具', group: '员工', layout: 'enterprise' },
  },
  {
    path: 'people/cases/:caseId',
    name: 'people-case-detail',
    component: () => import('@/views/people/CaseDetailView.vue'),
    meta: { capability: 'employee.lifecycle.read', title: '办理详情', group: '组织人事', layout: 'enterprise' },
  },
  {
    path: 'people/:employeeId',
    name: 'people-detail',
    component: () => import('@/views/people/PersonDetailView.vue'),
    meta: { capability: 'employee.profile.read', title: '员工档案', group: '组织人事', layout: 'enterprise' },
  },
  {
    path: 'workflow/templates',
    name: 'workflow-templates',
    component: () => import('@/views/workflow/TemplateConfigView.vue'),
    meta: { capability: 'workflow.template.read', title: '审批流程配置', group: '工作流', layout: 'enterprise' },
  },
  {
    path: 'workflow/tasks',
    name: 'workflow-tasks',
    component: () => import('@/views/workflow/TasksView.vue'),
    meta: { capability: 'workflow.task.read', title: '我的待办', group: '工作流', layout: 'enterprise' },
  },
  {
    path: 'workflow/instances/:instanceId',
    name: 'workflow-instance',
    component: () => import('@/views/workflow/InstanceDetailView.vue'),
    meta: { capability: 'workflow.instance.read', title: '审批详情', group: '工作流', layout: 'enterprise' },
  },
  {
    path: 'recruitment',
    name: 'recruitment',
    component: () => import('@/views/recruitment/RecruitmentView.vue'),
    meta: { capability: 'recruitment.requisition.read', title: '招聘', group: '人才', layout: 'enterprise' },
  },
  {
    path: 'attendance',
    name: 'attendance',
    component: () => import('@/views/attendance/AttendanceView.vue'),
    meta: { capability: 'attendance.record.read', title: '考勤结果', group: '假勤', layout: 'enterprise' },
  },
  {
    path: 'attendance/schedules',
    name: 'attendance-schedules',
    component: () => import('@/views/attendance/ScheduleView.vue'),
    meta: { capability: 'attendance.schedule.read', title: '排班管理', group: '假勤', layout: 'enterprise' },
  },
  {
    path: 'attendance/requests',
    name: 'attendance-requests',
    component: () => import('@/views/attendance/AttendanceView.vue'),
    meta: { capability: 'attendance.overtime.read', title: '加班与出差', group: '假勤', layout: 'enterprise' },
  },
  {
    path: 'attendance/adjustments',
    name: 'attendance-adjustments',
    component: () => import('@/views/attendance/AttendanceView.vue'),
    meta: { capability: 'attendance.adjustment.read', title: '补卡申请', group: '假勤', layout: 'enterprise' },
  },
  {
    path: 'payroll/statutory',
    name: 'payroll-statutory',
    component: () => import('@/views/payroll/StatutoryView.vue'),
    meta: { capability: 'payroll.manage', title: '社保公积金', group: '薪酬', layout: 'enterprise' },
  },
  {
    path: 'payroll/config',
    name: 'payroll-config',
    component: () => import('@/views/payroll/PayrollConfigView.vue'),
    meta: { capability: 'payroll.manage', title: '薪酬配置', group: '薪酬', layout: 'enterprise' },
  },
  {
    path: 'payroll',
    name: 'payroll',
    component: () => import('@/views/payroll/PayrollView.vue'),
    meta: { capability: 'payroll.record.read', title: '薪酬', group: '薪酬', layout: 'enterprise' },
  },
  {
    path: 'performance/templates',
    name: 'performance-templates',
    component: () => import('@/views/performance/PerformanceTemplateView.vue'),
    meta: { capability: 'performance.review.write', title: '绩效模板', group: '绩效', layout: 'enterprise' },
  },
  {
    path: 'performance',
    name: 'performance',
    component: () => import('@/views/performance/PerformanceView.vue'),
    meta: { capability: 'performance.review.read', title: '绩效', group: '绩效', layout: 'enterprise' },
  },
  {
    path: 'training',
    name: 'training',
    component: () => import('@/views/training/TrainingView.vue'),
    meta: { capability: 'training.course.read', title: '培训', group: '培训', layout: 'enterprise' },
  },
  {
    path: 'ai-evaluations',
    name: 'ai-evaluations',
    component: () => import('@/views/ai/AiEvaluationsView.vue'),
    meta: { capability: 'ai.use', title: 'AI 评测', group: '智能', layout: 'enterprise' },
  },
  {
    path: 'ai-governance',
    name: 'ai-governance',
    component: () => import('@/views/ai/AiGovernanceView.vue'),
    meta: { capability: 'ai.use', title: 'AI 治理', group: '智能', layout: 'enterprise' },
  },
  {
    path: 'analytics/risks',
    name: 'analytics-risks',
    component: () => import('@/views/analytics/RiskInsightsView.vue'),
    meta: { capability: 'analytics.risk.read', title: '主动风险提醒', group: '数据', layout: 'enterprise' },
  },
  {
    path: 'analytics',
    name: 'analytics',
    component: () => import('@/views/analytics/AnalyticsView.vue'),
    meta: { capability: 'analytics.metric.read', title: '数据分析', group: '数据', layout: 'enterprise' },
  },
  {
    path: 'notifications',
    name: 'notifications',
    component: () => import('@/views/notifications/NotificationsView.vue'),
    meta: { capability: 'notification.read', title: '通知中心', group: '工作台', layout: 'enterprise' },
  },
  {
    path: 'knowledge',
    name: 'knowledge',
    component: () => import('@/views/knowledge/KnowledgeView.vue'),
    meta: { capability: 'knowledge.document.read', title: '知识库', group: '知识库', layout: 'enterprise' },
  },
  {
    path: 'knowledge/documents/:documentId',
    name: 'knowledge-document',
    component: () => import('@/views/knowledge/DocumentDetailView.vue'),
    meta: { capability: 'knowledge.document.read', title: '文档详情', group: '知识库', layout: 'enterprise' },
  },
  {
    path: 'attendance/records',
    name: 'attendance-records',
    component: () => import('@/views/attendance/AttendanceRecordsView.vue'),
    meta: { capability: 'attendance.record.read', title: '考勤记录', group: '假勤', layout: 'enterprise' },
  },
  {
    path: 'attendance/policy',
    name: 'attendance-policy',
    component: () => import('@/views/attendance/AttendancePolicyView.vue'),
    meta: { capability: 'attendance.policy.read', title: '考勤规则', group: '假勤', layout: 'enterprise' },
  },
  {
    path: 'settings/integration',
    name: 'settings-integration',
    component: () => import('@/views/settings/IntegrationView.vue'),
    meta: { capability: 'integration.webhook.read', title: '外部集成', group: '系统设置', layout: 'enterprise' },
  },
  {
    path: 'settings/subscription',
    name: 'settings-subscription',
    component: () => import('@/views/billing/SubscriptionView.vue'),
    meta: { capability: 'tenant.subscription.read', title: '订阅与套餐', group: '设置', layout: 'enterprise' },
  },
  {
    path: 'settings/org',
    name: 'settings-org',
    component: () => import('@/views/settings/OrgSettingsView.vue'),
    meta: { capability: 'org.legal_entity.write', title: '组织基础配置', group: '设置', layout: 'enterprise' },
  },
  {
    path: 'settings/members',
    name: 'settings-members',
    component: () => import('@/views/settings/MembersView.vue'),
    meta: { capability: 'tenant.member.write', title: '成员', group: '设置', layout: 'enterprise' },
  },
  {
    path: 'settings/roles',
    name: 'settings-roles',
    component: () => import('@/views/settings/RolesView.vue'),
    meta: { capability: 'tenant.role.write', title: '角色与权限', group: '设置', layout: 'enterprise' },
  },
  {
    path: 'settings/notifications',
    name: 'settings-notifications',
    component: () => import('@/views/settings/NotificationSettingsView.vue'),
    meta: { capability: 'tenant.settings.write', title: '通知配置', group: '设置', layout: 'enterprise' },
  },
  {
    path: 'settings/ai',
    name: 'settings-ai',
    component: () => import('@/views/settings/AiSettingsView.vue'),
    meta: { capability: 'tenant.ai_config.write', title: 'AI 配置', group: '设置', layout: 'enterprise' },
  },
  {
    path: 'audit/ai',
    name: 'audit-ai',
    component: () => import('@/views/audit/AuditAiView.vue'),
    meta: { capability: 'ai.audit.read', title: 'AI 审计', group: '审计', layout: 'enterprise' },
  },
]

const selfChildren: RouteRecordRaw[] = [
  {
    path: '',
    name: 'self-home',
    component: () => import('@/views/self/SelfHomeView.vue'),
    meta: { capability: 'employee.self.read', title: '工作台', layout: 'self' },
  },
  {
    path: 'leave/new',
    name: 'self-leave-new',
    component: () => import('@/views/self/LeaveNewView.vue'),
    meta: { capability: 'attendance.leave.create_self', title: '请假', layout: 'self' },
  },
  {
    path: 'attendance-requests',
    name: 'self-attendance-requests',
    component: () => import('@/views/self/SelfAttendanceRequestView.vue'),
    meta: { capability: 'attendance.overtime.create_self', title: '假勤申请', layout: 'self' },
  },
  {
    path: 'certificates',
    name: 'self-certificates',
    component: () => import('@/views/self/SelfCertificateView.vue'),
    meta: { capability: 'employee.self.read', title: '证明申请', layout: 'self' },
  },
  {
    path: 'requests',
    name: 'self-requests',
    component: () => import('@/views/self/RequestsView.vue'),
    meta: { capability: 'attendance.leave.read_self', title: '我的申请', layout: 'self' },
  },
  {
    path: 'requests/:applicationId',
    name: 'self-request-detail',
    component: () => import('@/views/self/RequestDetailView.vue'),
    meta: { capability: 'attendance.leave.read_self', title: '申请详情', layout: 'self' },
  },
  {
    path: 'todo',
    name: 'self-todo',
    component: () => import('@/views/self/SelfTodoView.vue'),
    meta: { capability: 'workflow.task.read', title: '待我审批', layout: 'self' },
  },
  {
    path: 'policies',
    name: 'self-policies',
    component: () => import('@/views/self/SelfPoliciesView.vue'),
    meta: { capability: 'knowledge.document.read', title: '问制度', layout: 'self' },
  },
  {
    path: 'profile',
    name: 'self-profile',
    component: () => import('@/views/self/ProfileView.vue'),
    meta: { capability: 'employee.self.read', title: '我的档案', layout: 'self' },
  },
  {
    path: 'payslips',
    name: 'self-payslips',
    component: () => import('@/views/self/SelfPayslipView.vue'),
    meta: { capability: 'payroll.payslip.read_self', title: '我的工资单', layout: 'self' },
  },
  {
    path: 'preferences',
    name: 'self-preferences',
    component: () => import('@/views/self/PreferencesView.vue'),
    meta: { capability: 'employee.self.read', title: 'AI 偏好', layout: 'self' },
  },
]

export const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'root',
    redirect: '/login',
  },
  {
    // 认证页共用左右分栏外壳:品牌面 + 380px 表单列。
    path: '/',
    component: AuthLayout,
    meta: { layout: 'auth' },
    children: [
      {
        path: 'login',
        name: 'login',
        component: () => import('@/views/auth/LoginView.vue'),
        meta: { public: true, layout: 'auth', title: '登录' },
      },
      {
        path: 'register',
        name: 'register',
        component: () => import('@/views/auth/RegisterView.vue'),
        meta: { public: true, layout: 'auth', title: '企业注册' },
      },
      {
        path: INVITATION_ENTRY_PATH.replace(/^\//, ''),
        name: INVITATION_ROUTE,
        component: () => import('@/views/auth/InvitationView.vue'),
        meta: { public: true, layout: 'auth', title: '加入企业' },
      },
      {
        path: 'select-tenant',
        name: 'select-tenant',
        component: () => import('@/views/auth/SelectTenantView.vue'),
        meta: { layout: 'auth', title: '选择企业' },
      },
    ],
  },
  {
    path: '/t/:tenantId',
    component: EnterpriseLayout,
    children: enterpriseChildren,
    meta: { layout: 'enterprise' },
  },
  {
    path: '/self',
    component: SelfLayout,
    children: selfChildren,
    meta: { layout: 'self' },
  },
  {
    path: '/m',
    component: MobileLayout,
    children: mobileChildren,
    meta: { layout: 'mobile' },
  },
  {
    path: '/platform',
    component: PlatformLayout,
    meta: { platformOnly: true, layout: 'platform' },
    children: [
      {
        path: '',
        name: 'platform-home',
        redirect: '/platform/tenants',
      },
      {
        path: 'tenants',
        name: 'platform-tenants',
        component: () => import('@/views/platform/PlatformTenantsView.vue'),
        meta: { platformOnly: true, title: '租户', layout: 'platform' },
      },
      {
        path: 'usage',
        name: 'platform-usage',
        component: () => import('@/views/platform/PlatformUsageView.vue'),
        meta: { platformOnly: true, title: '资源用量', layout: 'platform' },
      },
    ],
  },
  {
    path: '/forbidden',
    name: 'forbidden',
    component: () => import('@/views/errors/ForbiddenView.vue'),
    meta: { public: true, layout: 'blank', title: '无权限' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/views/errors/NotFoundView.vue'),
    meta: { public: true, layout: 'blank', title: '页面不存在' },
  },
]