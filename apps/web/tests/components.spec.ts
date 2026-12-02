import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import StatusTag from '@/components/StatusTag.vue'
import SensitiveValue from '@/components/SensitiveValue.vue'
import ConfirmationCard from '@/components/ConfirmationCard.vue'
import {
  AI_RUN_STATUS_META,
  ATTENDANCE_STATUS_META,
  BILLING_INVOICE_STATUS_META,
  BILLING_PLAN_STATUS_META,
  LEAVE_STATUS_META,
  metaOf,
  ORGANIZATION_STATUS_META,
  PERFORMANCE_STATUS_META,
  RECRUITMENT_OFFER_STATUS_META,
  RECRUITMENT_STATUS_META,
  TOOL_INVOCATION_STATUS_META,
  TRAINING_STATUS_META,
} from '@/utils/status'
import { globalPlugins, makeRouter } from './helpers'
import type { AiConfirmation } from '@/api/types'

describe('状态与敏感字段组件', () => {
  it('待审批、已驳回、已生效同时呈现文字与图标', () => {
    const cases = [
      { meta: LEAVE_STATUS_META.pending_approval, label: '待审批' },
      { meta: LEAVE_STATUS_META.rejected, label: '已驳回' },
      { meta: LEAVE_STATUS_META.approved, label: '已生效' },
    ]
    for (const item of cases) {
      const wrapper = mount(StatusTag, { props: { meta: item.meta }, global: { plugins: globalPlugins } })
      expect(wrapper.text()).toContain(item.label)
      expect(wrapper.find('.status-icon svg').exists()).toBe(true)
    }
  })

  it('AI 未知状态显示状态更新中', () => {
    const wrapper = mount(StatusTag, { props: { meta: AI_RUN_STATUS_META.unknown }, global: { plugins: globalPlugins } })
    expect(wrapper.text()).toContain('状态更新中')
  })

  it('招聘、培训与绩效状态使用中文语义标签和对应色调', () => {
    const cases = [
      { meta: metaOf(RECRUITMENT_STATUS_META, 'open'), label: '招聘中', tone: 'tone-primary' },
      { meta: metaOf(RECRUITMENT_OFFER_STATUS_META, 'rejected'), label: '审批驳回', tone: 'tone-danger' },
      { meta: metaOf(TRAINING_STATUS_META, 'scheduled'), label: '已安排', tone: 'tone-info' },
      { meta: metaOf(PERFORMANCE_STATUS_META, 'acknowledged'), label: '已确认', tone: 'tone-success' },
      { meta: metaOf(ORGANIZATION_STATUS_META, 'inactive'), label: '已停用', tone: 'tone-neutral' },
      { meta: metaOf(ATTENDANCE_STATUS_META, 'closed'), label: '已汇总', tone: 'tone-success' },
      { meta: metaOf(TOOL_INVOCATION_STATUS_META, 'awaiting_confirmation'), label: '待我确认', tone: 'tone-warning' },
      { meta: metaOf(BILLING_INVOICE_STATUS_META, 'paid'), label: '已支付', tone: 'tone-success' },
      { meta: metaOf(BILLING_PLAN_STATUS_META, 'retired'), label: '已停用', tone: 'tone-neutral' },
    ]
    for (const item of cases) {
      const wrapper = mount(StatusTag, { props: { meta: item.meta }, global: { plugins: globalPlugins } })
      expect(wrapper.text()).toContain(item.label)
      expect(wrapper.classes()).toContain(item.tone)
    }
  })

  it('脱敏字段展示掩码并提示已脱敏', () => {
    const wrapper = mount(SensitiveValue, {
      props: { field: { value: '138****0000', masked: true } },
      global: { plugins: globalPlugins },
    })
    expect(wrapper.text()).toContain('138****0000')
    expect(wrapper.text()).toContain('已脱敏')
  })

  it('不可见字段不输出任何值', () => {
    const wrapper = mount(SensitiveValue, {
      props: { field: { value: null, masked: false } },
      global: { plugins: globalPlugins },
    })
    expect(wrapper.text()).toContain('当前视图不可见')
  })

  it('确认卡的主按钮写明具体动作并可确认/拒绝', async () => {
    const confirmation: AiConfirmation = {
      requestId: 'apr_1',
      runId: 'run_1',
      title: '确认提交请假申请',
      toolName: 'attendance.leave.submit',
      summary: '年假 2.00 天',
      impact: '提交后将创建请假申请并预占 2.00 天年假额度。',
      parameters: [{ label: '假种', value: '年假' }],
      expiresAt: new Date(Date.now() + 60000).toISOString(),
      confirmationToken: 'secret',
      actionHash: 'hash',
      expired: false,
    }
    const router = makeRouter()
    const wrapper = mount(ConfirmationCard, {
      props: { confirmation, submitting: false },
      global: { plugins: [...globalPlugins, router] },
    })
    const buttons = wrapper.findAll('button')
    const primary = buttons.find((button) => button.text().includes('确认提交请假'))
    expect(primary).toBeTruthy()
    expect(wrapper.text()).toContain('Tool：')
    await primary?.trigger('click')
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    const rejectButton = buttons.find((button) => button.text().includes('拒绝本次操作'))
    await rejectButton?.trigger('click')
    expect(wrapper.emitted('reject')).toHaveLength(1)
  })

  it('过期确认卡禁用主按钮', () => {
    const confirmation: AiConfirmation = {
      requestId: 'apr_2',
      runId: 'run_2',
      title: '确认提交请假申请',
      toolName: 'attendance.leave.submit',
      summary: '年假 2 天',
      impact: '预占额度',
      parameters: [],
      expiresAt: new Date(Date.now() - 1000).toISOString(),
      confirmationToken: 'secret',
      actionHash: 'hash',
      expired: true,
    }
    const wrapper = mount(ConfirmationCard, {
      props: { confirmation, submitting: false },
      global: { plugins: [...globalPlugins, makeRouter()] },
    })
    const primary = wrapper.findAll('button').find((button) => button.text().includes('确认提交请假'))
    expect(primary?.attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('确认卡已过期')
  })
})
