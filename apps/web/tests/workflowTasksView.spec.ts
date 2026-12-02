import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus from 'element-plus'
import TasksView from '@/views/workflow/TasksView.vue'
import { freshApp, loginAs } from './helpers'

const { listWorkflowTasks } = vi.hoisted(() => ({
  listWorkflowTasks: vi.fn(),
}))

vi.mock('@/api/workflow', () => ({
  listWorkflowTasks,
  actOnTask: vi.fn(),
}))

describe('我的待办移动端卡片', () => {
  beforeEach(() => {
    freshApp()
    listWorkflowTasks.mockReset().mockResolvedValue({
      items: [{
        taskId: 'task_1',
        instanceId: 'instance_1',
        subjectType: 'leave',
        subjectId: 'leave_1',
        subjectTitle: '韩梅梅 · 年假申请',
        nodeName: '直属主管审批',
        applicantName: '韩梅梅',
        status: 'pending',
        dueAt: '2026-12-02T09:00:00+08:00',
        createdAt: '2026-12-01T09:00:00+08:00',
        version: 1,
        allowedActions: ['approve'],
        summaryFields: [],
      }],
      page: { pageSize: 20, nextCursor: null },
    })
  })

  it('显示完整对象、申请人、节点与截止时间，并避免空表格', async () => {
    await loginAs('13800000000')
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/t/:tenantId/workflow/tasks', component: TasksView },
        { path: '/t/:tenantId/workflow/instances/:instanceId', name: 'workflow-instance', component: { template: '<div />' } },
      ],
    })
    await router.push('/t/t_01/workflow/tasks')
    await router.isReady()

    const wrapper = mount(TasksView, { global: { plugins: [router, ElementPlus] } })
    await flushPromises()

    const card = wrapper.get('.task-mobile-card')
    expect(card.text()).toContain('韩梅梅 · 年假申请')
    expect(card.text()).toContain('韩梅梅 提交')
    expect(card.text()).toContain('直属主管审批')
    expect(card.text()).toContain('截止时间')
    expect(card.text()).toContain('流程详情')
    expect(wrapper.findAll('.el-empty')).toHaveLength(0)

    wrapper.unmount()
  })
})
