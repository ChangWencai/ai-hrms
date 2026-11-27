import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as workflowApi from '@/api/workflow'

describe('审批流程配置', () => {
  it('可读取并配置审批节点顺序与负责人', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const before = await workflowApi.getWorkflowTemplate(tenantId, 'leave_application')
    expect(before.versionNo).toBe(1)
    expect(before.nodes[0].code).toBe('direct_manager')

    const configured = await workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', [
      { code: 'hr_approver', name: '人事审批', assigneeType: 'permission', permissionCode: 'attendance.leave.approve', dueInHours: 12 },
      { code: 'direct_manager', name: '直属上级审批', assigneeType: 'direct_manager', dueInHours: 12 },
    ])
    // 保存后应生成新版本,且顺序按配置生效。
    expect(configured.versionNo).toBe(2)
    expect(configured.nodes.map((node) => node.code)).toEqual(['hr_approver', 'direct_manager'])
    expect(configured.nodes[0].dueInHours).toBe(12)
  })

  it('按权限指派但缺权限码时被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', [
        { code: 'hr_approver', name: '人事审批', assigneeType: 'permission' },
      ]),
    ).rejects.toThrow()
  })

  it('空节点列表被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', [])).rejects.toThrow()
  })
})
