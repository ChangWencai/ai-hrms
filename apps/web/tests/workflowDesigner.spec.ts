import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as workflowApi from '@/api/workflow'

/**
 * 可视化流程设计器的数据层行为:节点增删与顺序调整最终以「发布新版本」落地,
 * 且非法节点配置在保存前就会被后端拒绝。
 */
describe('审批流程设计器', () => {
  it('新增节点后保存可发布新版本,节点顺序按设计器排列', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId

    const before = await workflowApi.getWorkflowTemplate(tenantId, 'leave_application')
    const nodes = [
      { code: 'hr_approver', name: '人事审批', assigneeType: 'permission', permissionCode: 'attendance.leave.approve', dueInHours: 8 },
      { code: 'direct_manager', name: '直属上级审批', assigneeType: 'direct_manager', dueInHours: 24 },
      { code: 'node_extra', name: '分管领导审批', assigneeType: 'membership', membershipId: 'mem_9', dueInHours: 72 },
    ]
    const saved = await workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', nodes)
    expect(saved.versionNo).toBe(before.versionNo + 1)
    // 三个节点严格按设计器中的顺序落地。
    expect(saved.nodes.map((node) => node.code)).toEqual(['hr_approver', 'direct_manager', 'node_extra'])
    expect(saved.nodes[2].membershipId).toBe('mem_9')
    expect(saved.nodes[2].dueInHours).toBe(72)
  })

  it('指定成员但缺成员标识时后端拒绝保存', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    await expect(
      workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', [
        { code: 'node_x', name: '分管领导', assigneeType: 'membership' },
      ]),
    ).rejects.toThrow()
  })

  it('删除到只剩一个节点仍可保存,清空则被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const single = await workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', [
      { code: 'direct_manager', name: '直属上级审批', assigneeType: 'direct_manager', dueInHours: 48 },
    ])
    expect(single.nodes.length).toBe(1)
    await expect(workflowApi.configureWorkflowTemplate(tenantId, 'leave_application', [])).rejects.toThrow()
  })
})
