import type { AnalyticsMetricDefinition, AnalyticsMetricResult } from '@/api/types'
import type { TenantDataset } from './db'
import { MockProblem } from './types'
import { define, ok, requireCapability, requireTenant } from './routes-core'

/* ------------------------------ 分析报表 ------------------------------ */

const CATALOG: AnalyticsMetricDefinition[] = [
  { code: 'workforce.headcount', name: '在职人数', description: '当前在职员工数，按部门拆分', unit: '人', dimension: 'department', source: 'employments, job_assignments', permission: 'analytics.metric.read' },
  { code: 'workforce.new_hires', name: '入职人数', description: '期间内入职人数，按月拆分', unit: '人', dimension: 'month', source: 'employments', permission: 'analytics.metric.read' },
  { code: 'workforce.exits', name: '离职人数', description: '期间内离职人数，按月拆分', unit: '人', dimension: 'month', source: 'employments', permission: 'analytics.metric.read' },
  { code: 'attendance.leave_days', name: '请假时长', description: '期间内请假折算天数，按假期类型拆分', unit: '天', dimension: 'leave_type', source: 'leave_applications', permission: 'analytics.metric.read' },
  { code: 'ai.tokens', name: 'AI Token 用量', description: '期间内模型调用消耗的输入与输出 Token，按日拆分', unit: 'Token', dimension: 'day', source: 'ai_usage_records', permission: 'analytics.metric.read' },
  { code: 'payroll.cost_by_department', name: '部门人力成本', description: '期间内已发布工资单的应发合计，按部门与币种拆分', unit: '各币种', dimension: 'department', source: 'payslips, job_assignments', permission: 'analytics.metric.read' },
  { code: 'attendance.pending_leave', name: '待审批请假', description: '期间内仍待审批的请假申请数', unit: '件', dimension: 'none', source: 'leave_applications', permission: 'analytics.metric.read' },
]

function headcountMetric(dataset: TenantDataset): AnalyticsMetricResult {
  const byDepartment = new Map<string, number>()
  for (const employee of dataset.employees) {
    const assignment = employee.assignments.find((item) => !item.effectiveTo) ?? employee.assignments[0]
    const label = assignment?.departmentName ?? '未分配部门'
    byDepartment.set(label, (byDepartment.get(label) ?? 0) + 1)
  }
  const points = [...byDepartment.entries()]
    .sort((left, right) => left[0].localeCompare(right[0]))
    .map(([label, count]) => ({ dimension: 'department:' + label, dimensionLabel: label, value: String(count), unit: '人' }))
  const total = points.reduce((sum, item) => sum + Number(item.value), 0)
  return { code: 'workforce.headcount', name: '在职人数', unit: '人', dimension: 'department', total: String(total), points, calculatedFrom: '企业实时业务数据', caliber: 'employments, job_assignments' }
}

function monthMetric(code: string, name: string, months: Map<string, number>, unit: string): AnalyticsMetricResult {
  const points = [...months.entries()]
    .sort((left, right) => left[0].localeCompare(right[0]))
    .map(([label, count]) => ({ dimension: 'month:' + label, dimensionLabel: label, value: String(count), unit }))
  const total = points.reduce((sum, item) => sum + Number(item.value), 0)
  return { code, name, unit, dimension: 'month', total: String(total), points, calculatedFrom: '企业实时业务数据', caliber: 'employments' }
}

define('GET', '/v1/tenants/:tenantId/analytics/catalog', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'analytics.metric.read')
  return ok({ items: CATALOG })
})

define('POST', '/v1/tenants/:tenantId/analytics/queries', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'analytics.metric.read')
  const body = (ctx.body ?? {}) as { metrics?: string[]; fromDate?: string; toDate?: string }
  const metrics = body.metrics ?? []
  if (metrics.length === 0) throw new MockProblem(422, 'VALIDATION_FAILED', '至少选择一个指标。')
  const dataset = tenant.dataset
  const results: AnalyticsMetricResult[] = []
  for (const code of metrics) {
    const definition = CATALOG.find((item) => item.code === code)
    if (!definition) throw new MockProblem(422, 'VALIDATION_FAILED', '存在未定义的指标：' + code)
    if (code === 'workforce.headcount') {
      results.push(headcountMetric(dataset))
    } else if (code === 'workforce.new_hires') {
      const months = new Map<string, number>()
      for (const employee of dataset.employees) {
        for (const employment of employee.employments) {
          const month = employment.hiredOn.slice(0, 7)
          months.set(month, (months.get(month) ?? 0) + 1)
        }
      }
      results.push(monthMetric(code, definition.name, months, definition.unit))
    } else if (code === 'workforce.exits') {
      results.push(monthMetric(code, definition.name, new Map(), definition.unit))
    } else if (code === 'attendance.leave_days') {
      const byType = new Map<string, number>()
      for (const application of dataset.leaveApplications) {
        if (!['approved', 'pending_approval', 'submitted'].includes(application.status)) continue
        const leaveType = dataset.leaveTypes.find((item) => item.code === application.leaveTypeCode)
        const label = leaveType?.name ?? application.leaveTypeCode
        byType.set(label, (byType.get(label) ?? 0) + Number(application.requestedDays ?? 0) * 480)
      }
      const points = [...byType.entries()].map(([label, minutes]) => ({
        dimension: 'leave_type:' + label,
        dimensionLabel: label,
        value: (minutes / 480).toFixed(2),
        unit: '天',
      }))
      const total = points.reduce((sum, item) => sum + Number(item.value), 0).toFixed(2)
      results.push({ code, name: definition.name, unit: '天', dimension: 'leave_type', total, points, calculatedFrom: '企业实时业务数据', caliber: 'leave_applications' })
    } else if (code === 'ai.tokens') {
      const usage = dataset.aiUsage ?? []
      const byDay = new Map<string, number>()
      for (const record of usage) {
        const day = String(record.occurredAt ?? '').slice(0, 10)
        if (!day) continue
        byDay.set(day, (byDay.get(day) ?? 0) + (record.inputTokens ?? 0) + (record.outputTokens ?? 0))
      }
      results.push(monthMetric('ai.tokens', definition.name, byDay, definition.unit))
    } else if (code === 'attendance.pending_leave') {
      const pending = dataset.leaveApplications.filter((item) => ['submitted', 'pending_approval'].includes(item.status)).length
      results.push({
        code, name: definition.name, unit: '件', dimension: 'none', total: String(pending),
        points: [{ dimension: 'status:pending', dimensionLabel: '待审批', value: String(pending), unit: '件' }],
        calculatedFrom: '企业实时业务数据', caliber: 'leave_applications',
      })
    } else if (code === 'payroll.cost_by_department') {
      results.push({
        code, name: definition.name, unit: definition.unit, dimension: 'department',
        total: '按部门与币种分组', points: [],
        calculatedFrom: '薪酬领域人力成本聚合',
        caliber: 'Mock 数据未配置已发布工资单',
      })
    }
  }
  return ok({ from: body.fromDate ?? '', to: body.toDate ?? '', results })
})

define('GET', '/v1/tenants/:tenantId/risk/insights', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'analytics.risk.read')
  return ok({
    from: '2026-11-01',
    to: '2026-11-30',
    notes: '风险项只覆盖有数据支撑的两类信号;统计结果用于提示排查方向,不构成对个人的绩效或能力结论。',
    items: [
      {
        riskId: 'department_exit_rate:dep_102',
        code: 'department_exit_rate',
        severity: 'high',
        title: '研发中心 观察期内离职人数相对在编偏高',
        subjectType: 'department',
        subjectId: 'dep_102',
        subjectName: '研发中心',
        evidence: [
          { label: '观察期', value: '2026-11-01 至 2026-11-30' },
          { label: '部门在编', value: '10 人' },
          { label: '观察期离职', value: '3 人' },
          { label: '离职占比', value: '30.0%' },
        ],
        suggestion: '先核对离职与在编口径是否统计到部门,再结合岗位分布判断是否需要补充招聘或调整编制。',
        uncertainty: '统计只反映人数比例,不区分主动与被动离职,也不代表该部门管理质量有问题;小样本时比例波动很大。',
      },
    ],
  })
})

