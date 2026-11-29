import { apiGet, apiPost, apiPut, tenantPath, toPageParams } from './client'
import { createIdempotencyKey } from '@/utils/id'
import { ApiError } from '@/utils/apiError'
import type {
  Citation,
  CitationDetail,
  CursorPage,
  KnowledgeBase,
  KnowledgeDocument,
  KnowledgeSearchRequest,
  UploadDocumentRequest,
  UploadDocumentResponse,
} from './types'

type DocumentResponse = KnowledgeDocument | {
  documentId: string
  knowledgeBaseId: string
  title: string
  versionNo: number
  processingStatus: 'draft' | 'queued' | 'indexed' | 'failed'
  visibility: 'tenant' | 'restricted'
  acl: unknown[]
  effectiveFrom?: string
  effectiveTo?: string
  updatedAt: string
  allowedActions: string[]
}

function displayDocument(body: DocumentResponse): KnowledgeDocument {
  if (!('processingStatus' in body)) return body
  const { processingStatus, visibility } = body
  return {
    ...body,
    knowledgeBaseName: '',
    version: body.versionNo,
    status: processingStatus === 'indexed' ? 'ready' : processingStatus,
    indexStatus: processingStatus === 'indexed' ? 'ready' : processingStatus === 'failed' ? 'failed' : 'pending',
    aclSummary: visibility === 'tenant' ? '全员可见' : `${body.acl.length} 条授权`,
    effectiveFrom: body.effectiveFrom ?? '',
    effectiveTo: body.effectiveTo ?? null,
    failureReason: null,
    fileObjectId: null,
    uploadUrl: null,
  }
}

export function listKnowledgeBases(tenantId: string): Promise<{ items: KnowledgeBase[] }> {
  return apiGet<{ items: KnowledgeBase[] }>(tenantPath(tenantId, '/knowledge/bases'))
}

export async function listDocuments(
  tenantId: string,
  query: { cursor?: string | null; pageSize?: number; knowledgeBaseId?: string | null } = {},
): Promise<CursorPage<KnowledgeDocument>> {
  const params = toPageParams({ cursor: query.cursor, pageSize: query.pageSize, knowledgeBaseIds: query.knowledgeBaseId })
  const response = await apiGet<{ items: DocumentResponse[]; page?: CursorPage<KnowledgeDocument>['page'] }>(
    tenantPath(tenantId, '/knowledge/documents'), { params },
  )
  return { items: response.items.map(displayDocument), page: response.page ?? { pageSize: query.pageSize ?? 20, nextCursor: null } }
}

export function uploadDocument(
  tenantId: string,
  body: UploadDocumentRequest,
): Promise<UploadDocumentResponse> {
  return apiPost<UploadDocumentResponse>(tenantPath(tenantId, '/knowledge/documents:upload'), body, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export async function finalizeDocument(
  tenantId: string,
  documentId: string,
  body: { contentSha256: string; mimeType: string; byteSize: number },
): Promise<KnowledgeDocument> {
  return displayDocument(await apiPost<DocumentResponse>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId) + '/actions/finalize'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  ))
}

const mimeTypes: Readonly<Record<string, string>> = {
  txt: 'text/plain',
  md: 'text/markdown',
  markdown: 'text/markdown',
  csv: 'text/csv',
}

export async function uploadKnowledgeFile(
  tenantId: string,
  metadata: Omit<UploadDocumentRequest, 'mimeType' | 'byteSize'>,
  file: File,
): Promise<KnowledgeDocument> {
  const extension = /\.([a-z]+)$/i.exec(file.name)?.[1].toLowerCase() ?? ''
  const mimeType = Object.hasOwn(mimeTypes, extension) ? mimeTypes[extension] : undefined
  if (!mimeType || !file.size) {
    throw new ApiError({ status: 422, detail: '请选择非空的 TXT、Markdown 或 CSV 文件。' })
  }
  if (!globalThis.crypto?.subtle) {
    throw new ApiError({ status: 422, detail: '计算文件摘要需要 HTTPS 或本机地址，请通过安全地址打开系统。' })
  }
  const bytes = await file.arrayBuffer()
  const fileMetadata = { mimeType, byteSize: bytes.byteLength }
  const hash = await crypto.subtle.digest('SHA-256', bytes)
  const contentSha256 = Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, '0')).join('')
  const receipt = await uploadDocument(tenantId, { ...metadata, ...fileMetadata })
  const embeddedUrl = tenantPath(tenantId, `/files/${encodeURIComponent(receipt.fileObjectId)}/content`)
  if (receipt.uploadUrl === embeddedUrl) {
    await apiPut<void>(embeddedUrl, bytes, { headers: receipt.requiredHeaders })
  } else {
    const url = new URL(receipt.uploadUrl)
    if (url.protocol !== 'https:' || url.username || url.password) {
      throw new Error('上传地址无效。')
    }
    const response = await fetch(url, {
      method: 'PUT', body: bytes, headers: receipt.requiredHeaders, credentials: 'omit', redirect: 'error',
    })
    if (!response.ok) throw new ApiError({ status: response.status, detail: '文件传输失败，请重新上传。' })
  }
  return finalizeDocument(tenantId, receipt.documentId, { ...fileMetadata, contentSha256 })
}

export async function retryDocument(tenantId: string, documentId: string): Promise<KnowledgeDocument> {
  return displayDocument(await apiPost<DocumentResponse>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId) + '/actions/retry'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  ))
}

export async function replaceDocumentAcl(
  tenantId: string,
  documentId: string,
  body: { subjectType: 'members' | 'roles' | 'departments'; subjectIds: string[] },
): Promise<KnowledgeDocument> {
  const principalType = { members: 'membership', roles: 'role', departments: 'department' }[body.subjectType]
  return displayDocument(await apiPut<DocumentResponse>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId) + '/acl'),
    { grants: body.subjectIds.map((principalId) => ({ principalId, principalType })) },
    { idempotencyKey: createIdempotencyKey() },
  ))
}

export async function getDocument(tenantId: string, documentId: string): Promise<KnowledgeDocument> {
  return displayDocument(await apiGet<DocumentResponse>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId)),
  ))
}

export function searchKnowledge(tenantId: string, body: KnowledgeSearchRequest): Promise<{ items: Citation[] }> {
  return apiPost<{ items: Citation[] }>(tenantPath(tenantId, '/knowledge/search'), body)
}

export function getCitation(tenantId: string, citationId: string): Promise<CitationDetail> {
  return apiGet<CitationDetail>(tenantPath(tenantId, '/knowledge/citations/' + encodeURIComponent(citationId)))
}
