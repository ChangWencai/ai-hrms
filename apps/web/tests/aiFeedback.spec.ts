import { describe, expect, it } from 'vitest'
import { freshApp, loginAs } from './helpers'
import * as aiApi from '@/api/ai'

describe('AI 回答反馈', () => {
  it('提交差评并保留评论', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const conversation = await aiApi.createConversation(tenantId)
    const feedback = await aiApi.submitFeedback(tenantId, conversation.conversationId, {
      rating: -1,
      comment: '答案与制度不符',
    })
    expect(feedback.rating).toBe(-1)
    expect(feedback.comment).toBe('答案与制度不符')
    expect(feedback.conversationId).toBe(conversation.conversationId)
  })

  it('评分越界被拒绝', async () => {
    freshApp()
    const session = await loginAs('13800000000')
    const tenantId = session.session.activeMembership!.tenantId
    const conversation = await aiApi.createConversation(tenantId)
    await expect(aiApi.submitFeedback(tenantId, conversation.conversationId, { rating: 3 })).rejects.toMatchObject({
      status: 422,
    })
  })
})
