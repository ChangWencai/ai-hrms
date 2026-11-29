import type {
  AiConfirmation,
  AiConversation,
  AiRunEvent,
  AiRunSummary,
  Citation,
  KnowledgeDocument,
  UploadDocumentRequest,
  UploadDocumentResponse,
} from '@/api/types'
import type { MockLeaveDraft, MockRun, TenantDataset } from './db'
import { MockProblem } from './types'
import {
  bodyOf,
  created,
  createEntityId,
  define,
  nowIso,
  ok,
  paginate,
  readPage,
  requireCapability,
  requireIdempotency,
  requireString,
  requireTenant,
} from './routes-core'
import { buildLeaveApplicationFromDraft } from './routes-cases-leave'

/* -------------------------------- 知识库 -------------------------------- */

const uploads = new WeakMap<KnowledgeDocument, {
  token: string
  expiresAt: string
  mimeType: string
  byteSize?: number
  digest?: string
}>()

function advanceDocument(document: KnowledgeDocument): void {
  if (document.status !== 'queued' && document.status !== 'processing') return
  const age = Date.now() - new Date(document.updatedAt).getTime()
  if (age < 1500) return
  document.status = 'ready'
  document.indexStatus = 'ready'
  document.updatedAt = nowIso()
  document.allowedActions = ['replace_acl', 'upload_version', 'disable']
}

function findDocument(dataset: TenantDataset, documentId: string): KnowledgeDocument {
  const document = dataset.documents.find((item) => item.documentId === documentId)
  if (!document) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  advanceDocument(document)
  return document
}

define('GET', '/v1/tenants/:tenantId/knowledge/bases', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.read')
  return ok({ items: tenant.dataset.knowledgeBases })
})

define('GET', '/v1/tenants/:tenantId/knowledge/documents', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.read')
  const knowledgeBaseIds = ctx.query.get('knowledgeBaseIds')?.split(',')
  let documents = tenant.dataset.documents.slice()
  if (knowledgeBaseIds) documents = documents.filter((item) => knowledgeBaseIds.includes(item.knowledgeBaseId))
  for (const document of documents) advanceDocument(document)
  documents = documents.sort((left, right) => right.updatedAt.localeCompare(left.updatedAt))
  return ok(paginate(documents, readPage(ctx)))
})

define('POST', '/v1/tenants/:tenantId/knowledge/documents:upload', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.write')
  requireIdempotency(ctx)
  const body = bodyOf<UploadDocumentRequest>(ctx)
  const knowledgeBaseId = requireString(body.knowledgeBaseId, 'knowledgeBaseId')
  const knowledgeBase = tenant.dataset.knowledgeBases.find((item) => item.knowledgeBaseId === knowledgeBaseId)
  if (!knowledgeBase) throw new MockProblem(422, 'VALIDATION_FAILED', '知识库不存在。')
  const title = requireString(body.title, 'title')
  const documentId = createEntityId('doc')
  const fileObjectId = createEntityId('obj')
  const visibility = body.visibility ?? 'tenant'
  if (visibility !== 'tenant' && visibility !== 'restricted') {
    throw new MockProblem(422, 'INVALID_VISIBILITY', '可见范围仅支持 tenant 或 restricted。')
  }
  const mimeType = requireString(body.mimeType, 'mimeType')
  if (!['text/plain', 'text/markdown', 'text/x-markdown', 'text/csv'].includes(mimeType)) {
    throw new MockProblem(422, 'UNSUPPORTED_MIME', '请选择 TXT、Markdown 或 CSV 文件。')
  }
  const byteSize = body.byteSize
  if (!Number.isSafeInteger(byteSize) || byteSize <= 0) {
    throw new MockProblem(422, 'INVALID_SIZE', '文件大小必须为正数。')
  }
  const token = createEntityId('upload')
  const expiresAt = new Date(Date.now() + 15 * 60 * 1000).toISOString()
  const document: KnowledgeDocument = {
    documentId,
    knowledgeBaseId,
    knowledgeBaseName: knowledgeBase.name,
    title,
    version: 1,
    status: 'uploading',
    indexStatus: 'pending',
    visibility,
    aclSummary: visibility === 'tenant' ? '全员可见' : '0 条授权',
    effectiveFrom: body.effectiveFrom ?? nowIso().slice(0, 10),
    effectiveTo: null,
    updatedAt: nowIso(),
    failureReason: null,
    allowedActions: [],
    fileObjectId,
    uploadUrl: `/v1/tenants/${encodeURIComponent(ctx.params.tenantId)}/files/${fileObjectId}/content`,
  }
  uploads.set(document, { token, expiresAt, mimeType })
  tenant.dataset.documents.unshift(document)
  knowledgeBase.documentCount += 1
  const response: UploadDocumentResponse = {
    documentId,
    fileObjectId,
    uploadUrl: document.uploadUrl ?? '',
    expiresAt,
    requiredHeaders: { 'Content-Type': mimeType, 'X-Upload-Token': token },
  }
  return created(response)
})

define('PUT', '/v1/tenants/:tenantId/files/:fileObjectId/content', async (ctx) => {
  const tenant = requireTenant(ctx)
  const document = tenant.dataset.documents.find((item) => item.fileObjectId === ctx.params.fileObjectId)
  const session = document && uploads.get(document)
  if (!session) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '上传会话不存在。')
  if (ctx.headers['x-upload-token'] !== session.token || Date.now() >= Date.parse(session.expiresAt)) {
    throw new MockProblem(403, 'INVALID_UPLOAD_TOKEN', '上传令牌无效或已过期。')
  }
  if (Object.prototype.toString.call(ctx.body) !== '[object ArrayBuffer]') {
    throw new MockProblem(422, 'INVALID_CONTENT', '请上传文件字节。')
  }
  const bytes = ctx.body as ArrayBuffer
  if (!bytes.byteLength) throw new MockProblem(422, 'INVALID_CONTENT', '上传内容不能为空。')
  const hash = await crypto.subtle.digest('SHA-256', bytes)
  const digest = Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, '0')).join('')
  if (session.digest && session.digest !== digest) {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该上传会话已完成，不能覆盖内容。')
  }
  session.digest = digest
  session.byteSize = bytes.byteLength
  return { status: 204 }
})

define('POST', '/v1/tenants/:tenantId/knowledge/documents/:documentId/actions/finalize', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.write')
  requireIdempotency(ctx)
  const document = findDocument(tenant.dataset, ctx.params.documentId)
  const body = bodyOf<{ contentSha256?: string; mimeType?: string; byteSize?: number }>(ctx)
  if (!body.contentSha256) {
    throw new MockProblem(422, 'VALIDATION_FAILED', 'finalize 需要内容摘要。', {
      errors: [{ field: 'contentSha256', code: 'REQUIRED', message: '缺少文件摘要。' }],
    })
  }
  const session = uploads.get(document)
  if (!session?.digest) throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '请先上传文件内容。')
  if (session.digest !== body.contentSha256) throw new MockProblem(409, 'CONTENT_HASH_MISMATCH', '文件摘要不一致。')
  if (session.mimeType !== body.mimeType) throw new MockProblem(409, 'MIME_TYPE_MISMATCH', '文件类型不一致。')
  if (session.byteSize !== body.byteSize) throw new MockProblem(409, 'BYTE_SIZE_MISMATCH', '文件大小不一致。')
  document.status = 'queued'
  document.indexStatus = 'pending'
  document.updatedAt = nowIso()
  document.allowedActions = ['replace_acl']
  return { status: 202, body: document }
})

define('POST', '/v1/tenants/:tenantId/knowledge/documents/:documentId/actions/retry', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.write')
  requireIdempotency(ctx)
  const document = findDocument(tenant.dataset, ctx.params.documentId)
  if (document.status !== 'failed') {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '只有处理失败的文档可以重试。')
  }
  document.status = 'queued'
  document.indexStatus = 'pending'
  document.failureReason = null
  document.updatedAt = nowIso()
  document.allowedActions = ['replace_acl']
  return { status: 202, body: document }
})

define('PUT', '/v1/tenants/:tenantId/knowledge/documents/:documentId/acl', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.write')
  requireIdempotency(ctx)
  const document = findDocument(tenant.dataset, ctx.params.documentId)
  const body = bodyOf<{ grants: { principalType: string; principalId: string }[] }>(ctx)
  document.aclSummary = `${body.grants.length} 条授权`
  document.version += 1
  document.updatedAt = nowIso()
  return ok(document)
})

define('GET', '/v1/tenants/:tenantId/knowledge/documents/:documentId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.read')
  return ok(findDocument(tenant.dataset, ctx.params.documentId))
})

function matchesQuery(text: string, query: string): boolean {
  if (!query.trim()) return true
  if (text.includes(query)) return true
  const terms = query.split(/\s+/).filter(Boolean)
  if (terms.some((term) => text.includes(term))) return true
  const hits = [...new Set(query.split(''))].filter((char) => text.includes(char))
  return hits.length >= 2
}

define('POST', '/v1/tenants/:tenantId/knowledge/search', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.read')
  const body = bodyOf<{ query?: string; knowledgeBaseIds?: string[]; topK?: number }>(ctx)
  const query = requireString(body.query, 'query')
  const topK = body.topK ?? 5
  const readyDocuments = tenant.dataset.documents.filter(
    (item) => item.status === 'ready' && item.indexStatus === 'ready',
  )
  const allowedBaseIds = body.knowledgeBaseIds && body.knowledgeBaseIds.length > 0 ? body.knowledgeBaseIds : null
  const items: Citation[] = []
  for (const citation of tenant.dataset.citations.values()) {
    if (citation.revoked) continue
    const document = readyDocuments.find((item) => item.documentId === citation.documentId)
    if (!document) continue
    if (allowedBaseIds && !allowedBaseIds.includes(document.knowledgeBaseId)) continue
    if (!matchesQuery(citation.title + ' ' + (citation.section ?? '') + ' ' + citation.excerpt, query)) continue
    items.push(citation)
  }
  return ok({ items: items.slice(0, topK) })
})

define('GET', '/v1/tenants/:tenantId/knowledge/citations/:citationId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'knowledge.document.read')
  const citation = tenant.dataset.citations.get(ctx.params.citationId)
  if (!citation) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  const document = tenant.dataset.documents.find((item) => item.documentId === citation.documentId)
  if (citation.revoked || !document || document.status !== 'ready') {
    return ok({ ...citation, canView: false, reason: '该来源当前不可查看。' })
  }
  return ok({ ...citation, canView: true, reason: null })
})

/* ---------------------------------- AI ---------------------------------- */

function conversationById(dataset: TenantDataset, conversationId: string): AiConversation {
  const conversation = dataset.conversations.find((item) => item.conversationId === conversationId)
  if (!conversation) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此会话。')
  return conversation
}

define('GET', '/v1/tenants/:tenantId/ai/conversations', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const items = tenant.dataset.conversations.slice().sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/ai/conversations', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  requireIdempotency(ctx)
  const conversation: AiConversation = {
    conversationId: createEntityId('conv'),
    title: '新会话',
    updatedAt: nowIso(),
    runCount: 0,
  }
  tenant.dataset.conversations.unshift(conversation)
  tenant.dataset.messages.set(conversation.conversationId, [])
  return created(conversation)
})

define('GET', '/v1/tenants/:tenantId/ai/conversations/:conversationId/messages', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  conversationById(tenant.dataset, ctx.params.conversationId)
  const items = tenant.dataset.messages.get(ctx.params.conversationId) ?? []
  return ok({ items, page: { pageSize: items.length, nextCursor: null } })
})

function detectScript(message: string): MockRun['script'] {
  if (/请假|休假|年假|调休/.test(message)) return 'leave'
  if (/制度|规定|手册|政策|结转|报销/.test(message)) return 'policy'
  return 'generic'
}

function nextRunEventId(run: MockRun): string {
  const numeric = run.events.map((event) => Number(event.id)).filter((value) => Number.isFinite(value))
  return String((numeric.length > 0 ? Math.max(...numeric) : 0) + 1)
}

type DistributiveOmit<T, K extends PropertyKey> = T extends unknown ? Omit<T, K> : never
type RunEventInput = DistributiveOmit<AiRunEvent, 'id'>

function addRunEvent(run: MockRun, event: RunEventInput): void {
  run.events.push({ ...event, id: nextRunEventId(run) } as AiRunEvent)
}

function defaultLeaveDraft(): MockLeaveDraft {
  const today = new Date()
  const day = today.getDay()
  const monday = new Date(today)
  const delta = (8 - day) % 7 || 7
  monday.setDate(today.getDate() + delta)
  const tuesday = new Date(monday)
  tuesday.setDate(monday.getDate() + 1)
  const toDate = (value: Date): string => value.toISOString().slice(0, 10)
  return {
    leaveTypeCode: 'annual',
    leaveTypeName: '年假',
    startAt: toDate(monday) + 'T09:00:00+08:00',
    endAt: toDate(tuesday) + 'T18:00:00+08:00',
    reason: '个人事务',
    requestedDays: '2.00',
    employmentId: null,
  }
}

function leaveScriptEvents(runId: string, draft: MockLeaveDraft, expiresAt: string): AiRunEvent[] {
  const messageId = createEntityId('msg')
  return [
    { id: '1', event: 'run.status', data: { status: 'queued' } },
    { id: '2', event: 'run.status', data: { status: 'running' } },
    { id: '3', event: 'tool.status', data: { stepId: 's1', label: '正在查询假期余额', status: 'running' } },
    { id: '4', event: 'tool.status', data: { stepId: 's1', label: '已读取年假余额', status: 'succeeded' } },
    { id: '5', event: 'tool.status', data: { stepId: 's2', label: '正在预览请假申请', status: 'running' } },
    {
      id: '6',
      event: 'tool.status',
      data: { stepId: 's2', label: '已生成预览：' + draft.requestedDays + ' 天', status: 'succeeded' },
    },
    {
      id: '7',
      event: 'message.delta',
      data: {
        messageId,
        delta:
          '已生成请假预览：' +
          draft.startAt.slice(0, 10) +
          ' 至 ' +
          draft.endAt.slice(0, 10) +
          '，共 ' +
          draft.requestedDays +
          ' 天。确认后提交审批。',
      },
    },
    {
      id: '8',
      event: 'confirmation.required',
      data: {
        requestId: createEntityId('apr'),
        runId,
        title: '确认提交请假申请',
        toolName: 'attendance.leave.submit',
        summary:
          draft.leaveTypeName +
          ' ' +
          draft.requestedDays +
          ' 天 · ' +
          draft.startAt.slice(0, 10) +
          ' 至 ' +
          draft.endAt.slice(0, 10),
        impact:
          '提交后将创建请假申请并预占 ' + draft.requestedDays + ' 天' + draft.leaveTypeName + '额度，进入直属上级审批。',
        parameters: [
          { label: '假种', value: draft.leaveTypeName },
          {
            label: '期间',
            value: draft.startAt.slice(0, 10) + ' 至 ' + draft.endAt.slice(0, 10),
          },
          { label: '时长', value: draft.requestedDays + ' 天' },
        ],
        expiresAt,
        confirmationToken: 'one-time-secret-' + runId,
        actionHash: 'sha256-' + runId + '-action',
        expired: false,
      },
    },
  ]
}

function policyScriptEvents(): AiRunEvent[] {
  const messageId = createEntityId('msg')
  return [
    { id: '1', event: 'run.status', data: { status: 'queued' } },
    { id: '2', event: 'run.status', data: { status: 'running' } },
    { id: '3', event: 'tool.status', data: { stepId: 's1', label: '正在检索企业知识库', status: 'running' } },
    { id: '4', event: 'tool.status', data: { stepId: 's1', label: '已找到 1 条可用引用', status: 'succeeded' } },
    {
      id: '5',
      event: 'citation.added',
      data: {
        citationId: 'cite_101',
        documentId: 'doc_101',
        documentVersion: 3,
        title: '员工手册 2026 版',
        section: '4.2 年假与结转',
        page: 18,
        excerpt: '员工年假当年度未休完的部分，可在次年 3 月 31 日前结转使用，逾期未使用部分自动失效。',
        effectiveFrom: '2026-01-01',
      },
    },
    {
      id: '6',
      event: 'message.delta',
      data: {
        messageId,
        delta:
          '结论：年假当年度未休完的部分可以结转到次年 3 月 31 日前使用。适用条件：在职员工，且需在系统中提交申请。个人余额以考勤服务实时查询为准。',
      },
    },
    {
      id: '7',
      event: 'run.completed',
      data: {
        status: 'succeeded',
        result: {
          message: '已根据《员工手册 2026 版》回答，附 1 条引用。',
          subjectRef: { type: 'citation', id: 'cite_101', label: '员工手册 2026 版 4.2 节' },
        },
      },
    },
  ]
}

function genericScriptEvents(): AiRunEvent[] {
  const messageId = createEntityId('msg')
  return [
    { id: '1', event: 'run.status', data: { status: 'queued' } },
    { id: '2', event: 'run.status', data: { status: 'running' } },
    {
      id: '3',
      event: 'message.delta',
      data: { messageId, delta: '已收到你的请求，正在按你的权限范围处理。' },
    },
    {
      id: '4',
      event: 'run.completed',
      data: { status: 'succeeded', result: { message: '请求已处理。', subjectRef: null } },
    },
  ]
}

define('GET', '/v1/tenants/:tenantId/ai/runs', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const status = ctx.query.get('status')
  const conversationId = ctx.query.get('conversationId')
  let runs = [...tenant.dataset.runs.values()].map((mock) => mock.run)
  if (status) runs = runs.filter((item) => item.status === status)
  if (conversationId) runs = runs.filter((item) => item.conversationId === conversationId)
  runs = runs.sort((left, right) => right.updatedAt.localeCompare(left.updatedAt))
  const summaries: AiRunSummary[] = runs.map((item) => ({
    runId: item.runId,
    conversationId: item.conversationId,
    title: item.title,
    status: item.status,
    updatedAt: item.updatedAt,
    allowedActions: item.allowedActions,
    subjectRef: item.subjectRef,
  }))
  return ok(paginate(summaries, readPage(ctx)))
})

define('GET', '/v1/tenants/:tenantId/ai/runs/:runId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const mock = tenant.dataset.runs.get(ctx.params.runId)
  if (!mock) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此 Run。')
  return ok(mock.run)
})

define('GET', '/v1/tenants/:tenantId/ai/runs/:runId/events', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const mock = tenant.dataset.runs.get(ctx.params.runId)
  if (!mock) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此 Run。')
  return ok({ items: mock.events })
})

define('POST', '/v1/tenants/:tenantId/ai/conversations/:conversationId/runs', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  requireIdempotency(ctx)
  const conversation = conversationById(tenant.dataset, ctx.params.conversationId)
  const body = bodyOf<{ message?: string }>(ctx)
  const message = requireString(body.message, 'message')
  const runId = createEntityId('run')
  const script = detectScript(message)
  const expiresAt = new Date(Date.now() + 10 * 60 * 1000).toISOString()
  const draft = script === 'leave' ? defaultLeaveDraft() : null
  const events =
    script === 'leave'
      ? leaveScriptEvents(runId, draft as MockLeaveDraft, expiresAt)
      : script === 'policy'
        ? policyScriptEvents()
        : genericScriptEvents()
  const deltaEvent = events.find((event) => event.event === 'message.delta')
  const assistantMessageId = deltaEvent && deltaEvent.event === 'message.delta' ? deltaEvent.data.messageId : null
  const messages = tenant.dataset.messages.get(conversation.conversationId) ?? []
  messages.push({ messageId: createEntityId('msg'), role: 'user', content: message, createdAt: nowIso() })
  if (assistantMessageId) {
    messages.push({ messageId: assistantMessageId, role: 'assistant', content: '', createdAt: nowIso() })
  }
  tenant.dataset.messages.set(conversation.conversationId, messages)
  conversation.updatedAt = nowIso()
  conversation.runCount += 1
  const mock: MockRun = {
    run: {
      runId,
      conversationId: conversation.conversationId,
      title: message.slice(0, 24),
      status: 'queued',
      updatedAt: nowIso(),
      allowedActions: ['cancel'],
      subjectRef: null,
      statusUrl: '/v1/tenants/' + tenant.dataset.tenantId + '/ai/runs/' + runId,
      eventsUrl: '/v1/tenants/' + tenant.dataset.tenantId + '/ai/runs/' + runId + '/events',
      messages: messages.filter((item) => item.role === 'assistant'),
      toolSteps: [],
      citations: [],
      confirmation: null,
      error: null,
      result: null,
    },
    events,
    script,
    terminal: false,
    decision: script === 'leave' ? 'pending' : 'none',
    businessApplicationId: null,
    confirmationDraft: draft,
  }
  tenant.dataset.runs.set(runId, mock)
  return {
    status: 202,
    body: { runId, status: 'queued', statusUrl: mock.run.statusUrl, eventsUrl: mock.run.eventsUrl },
  }
})

define('POST', '/v1/tenants/:tenantId/ai/runs/:runId/actions/cancel', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const mock = tenant.dataset.runs.get(ctx.params.runId)
  if (!mock) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此 Run。')
  if (mock.run.status === 'cancelled') return ok(mock.run)
  if (mock.terminal) throw new MockProblem(409, 'INVALID_STATE_TRANSITION', 'Run 已结束，无法取消。')
  mock.terminal = true
  mock.run.status = 'cancelled'
  mock.run.allowedActions = []
  mock.run.updatedAt = nowIso()
  addRunEvent(mock, { event: 'run.status', data: { status: 'cancelled' } })
  return ok(mock.run)
})

define('POST', '/v1/tenants/:tenantId/ai/runs/:runId/confirmations/:requestId/actions/decide', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  requireIdempotency(ctx)
  const mock = tenant.dataset.runs.get(ctx.params.runId)
  if (!mock) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此 Run。')
  const body = bodyOf<{ decision?: string; confirmationToken?: string; expectedActionHash?: string }>(ctx)
  const decision = requireString(body.decision, 'decision')
  if (decision !== 'confirmed' && decision !== 'rejected') {
    throw new MockProblem(422, 'VALIDATION_FAILED', 'decision 仅支持 confirmed 或 rejected。')
  }
  const confirmation: AiConfirmation | null = mock.run.confirmation
  if (!confirmation || confirmation.requestId !== ctx.params.requestId) {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '当前没有待确认动作，请重新预览。')
  }
  if (mock.run.status !== 'awaiting_confirmation') {
    throw new MockProblem(409, 'INVALID_STATE_TRANSITION', '该确认卡已失效，请重新预览。')
  }
  if (confirmation.expired || new Date(confirmation.expiresAt).getTime() < Date.now()) {
    throw new MockProblem(409, 'CONFIRMATION_EXPIRED', '确认卡已过期，请重新预览。')
  }
  if (body.confirmationToken !== confirmation.confirmationToken) {
    throw new MockProblem(403, 'PERMISSION_DENIED', '确认令牌无效。')
  }
  if (body.expectedActionHash !== confirmation.actionHash) {
    throw new MockProblem(409, 'ACTION_HASH_MISMATCH', '动作参数已变化，请重新预览后确认。')
  }
  mock.run.confirmation = null
  if (decision === 'rejected') {
    mock.terminal = true
    mock.run.status = 'rejected'
    mock.run.allowedActions = []
    mock.run.updatedAt = nowIso()
    addRunEvent(mock, {
      event: 'run.rejected',
      data: { decisionType: 'user_confirmation', message: '你已拒绝本次操作，未创建业务单据。' },
    })
    return ok({ runId: mock.run.runId, status: 'rejected', businessRef: null })
  }

  mock.decision = 'confirmed'
  mock.run.status = 'running'
  mock.run.updatedAt = nowIso()
  addRunEvent(mock, { event: 'run.status', data: { status: 'running' } })
  addRunEvent(mock, { event: 'tool.status', data: { stepId: 's3', label: '正在提交请假申请', status: 'running' } })

  let businessRef: { type: string; id: string; label: string } | null = null
  if (mock.script === 'leave' && mock.confirmationDraft) {
    const application = buildLeaveApplicationFromDraft(tenant.dataset, tenant.membership, mock.confirmationDraft)
    mock.businessApplicationId = application.applicationId
    businessRef = {
      type: 'leave_application',
      id: application.applicationId,
      label: '请假申请 ' + application.applicationNumber,
    }
    addRunEvent(mock, { event: 'tool.status', data: { stepId: 's3', label: '请假申请已提交', status: 'succeeded' } })
    addRunEvent(mock, {
      event: 'message.delta',
      data: {
        messageId: createEntityId('msg'),
        delta:
          '请假申请已提交（' + application.applicationNumber + '），当前状态：已提交 · 正在启动审批。',
      },
    })
  }
  mock.terminal = true
  mock.run.status = 'succeeded'
  mock.run.allowedActions = []
  mock.run.updatedAt = nowIso()
  mock.run.subjectRef = businessRef
  addRunEvent(mock, {
    event: 'run.completed',
    data: {
      status: 'succeeded',
      result: {
        message: businessRef ? '请假申请已提交，等待直属上级审批。' : '动作已完成。',
        subjectRef: businessRef,
      },
    },
  })
  return ok({ runId: mock.run.runId, status: 'succeeded', businessRef })
})

define('GET', '/v1/tenants/:tenantId/ai/memory', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.memory.manage')
  return ok({ items: tenant.dataset.memories })
})

define('POST', '/v1/tenants/:tenantId/ai/memory', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.memory.manage')
  requireIdempotency(ctx)
  const body = bodyOf<{ key?: string; value?: string; consent?: boolean }>(ctx)
  if (!body.consent) {
    throw new MockProblem(422, 'CONSENT_REQUIRED', '必须获得明确同意后才能保存偏好记忆。')
  }
  const memory = {
    memoryId: createEntityId('aim'),
    key: requireString(body.key, 'key'),
    value: requireString(body.value, 'value'),
    consentedAt: nowIso(),
    updatedAt: nowIso(),
  }
  tenant.dataset.memories.push(memory)
  return created(memory)
})

define('PATCH', '/v1/tenants/:tenantId/ai/memory/:memoryId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.memory.manage')
  const memory = tenant.dataset.memories.find((item) => item.memoryId === ctx.params.memoryId)
  if (!memory) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  const body = bodyOf<{ value?: string }>(ctx)
  memory.value = requireString(body.value, 'value')
  memory.updatedAt = nowIso()
  return ok(memory)
})

define('DELETE', '/v1/tenants/:tenantId/ai/memory/:memoryId', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.memory.manage')
  const index = tenant.dataset.memories.findIndex((item) => item.memoryId === ctx.params.memoryId)
  if (index === -1) throw new MockProblem(404, 'RESOURCE_NOT_FOUND', '无法打开此记录。')
  tenant.dataset.memories.splice(index, 1)
  return { status: 204, body: null }
})

define('POST', '/v1/tenants/:tenantId/ai/conversations/:conversationId/feedback', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const body = bodyOf<{ rating?: number; comment?: string; messageId?: string }>(ctx)
  const rating = Number(body.rating ?? 0)
  if (![-1, 0, 1].includes(rating)) throw new MockProblem(422, 'VALIDATION_FAILED', '评分仅支持 -1、0 或 1。')
  const record = {
    feedbackId: createEntityId('fb'),
    conversationId: ctx.params.conversationId,
    messageId: body.messageId,
    rating,
    comment: body.comment ?? '',
    createdAt: nowIso(),
  }
  tenant.dataset.aiFeedback = [...(tenant.dataset.aiFeedback ?? []), record]
  return created(record)
})

define('GET', '/v1/tenants/:tenantId/ai/guardrails', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const limit = Number(ctx.query.get('limit') ?? 50)
  return ok({ items: (tenant.dataset.aiGuardrails ?? []).slice(0, Number.isFinite(limit) ? limit : 50) })
})

define('GET', '/v1/tenants/:tenantId/ai/evaluations', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const limit = Number(ctx.query.get('limit') ?? 50)
  const items = (tenant.dataset.aiEvaluations ?? []).slice(0, Number.isFinite(limit) ? limit : 50)
  return ok({ items })
})

define('POST', '/v1/tenants/:tenantId/ai/evaluations:run', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.use')
  const body = bodyOf<{ suiteCode?: string; datasetVersion?: string; modelCode?: string; cases?: Record<string, { query?: string; expectedTools?: string[] }> }>(ctx)
  const cases = Object.entries(body.cases ?? {})
  if (cases.length === 0) throw new MockProblem(422, 'VALIDATION_FAILED', '评测用例不能为空。')
  let matched = 0
  for (const [, spec] of cases) {
    const expected = spec.expectedTools ?? []
    const query = spec.query ?? ''
    // Mirrors the mock planner:制度类问题检索知识库,余额类问题查询本人假期。
    const planned = query.includes('制度') || query.includes('规定')
      ? ['knowledge.search']
      : ['attendance.leave_balance.get_self']
    if (expected.every((code) => planned.includes(code))) matched += 1
  }
  const run = {
    runId: createEntityId('eval'),
    suiteCode: body.suiteCode ?? 'default',
    datasetVersion: body.datasetVersion ?? 'v1',
    modelCode: body.modelCode ?? 'mock-planner-v1',
    status: 'completed',
    metrics: { caseCount: cases.length, passRate: matched / cases.length, averageScore: matched / cases.length },
    createdAt: nowIso(),
  }
  tenant.dataset.aiEvaluations = [run, ...(tenant.dataset.aiEvaluations ?? [])]
  return created(run)
})

define('GET', '/v1/tenants/:tenantId/ai/tool-invocations', (ctx) => {
  const tenant = requireTenant(ctx)
  requireCapability(tenant, 'ai.audit.read')
  const limit = Number(ctx.query.get('limit') ?? 50)
  const status = ctx.query.get('status')
  let items = tenant.dataset.aiToolInvocations ?? []
  if (status) items = items.filter((item) => item.status === status)
  return ok({ items: items.slice(0, Number.isFinite(limit) ? limit : 50) })
})

