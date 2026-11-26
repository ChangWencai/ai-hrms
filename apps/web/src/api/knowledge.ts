import { apiGet, apiPost, apiPut, getCursorPage, tenantPath } from './client'
import { createIdempotencyKey } from '@/utils/id'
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

export function listKnowledgeBases(tenantId: string): Promise<{ items: KnowledgeBase[] }> {
  return apiGet<{ items: KnowledgeBase[] }>(tenantPath(tenantId, '/knowledge/bases'))
}

export function listDocuments(
  tenantId: string,
  query: { cursor?: string | null; pageSize?: number; knowledgeBaseId?: string | null } = {},
): Promise<CursorPage<KnowledgeDocument>> {
  return getCursorPage<KnowledgeDocument>(tenantPath(tenantId, '/knowledge/documents'), {
    cursor: query.cursor ?? null,
    pageSize: query.pageSize ?? 20,
    knowledgeBaseId: query.knowledgeBaseId,
  })
}

export function uploadDocument(
  tenantId: string,
  body: UploadDocumentRequest,
): Promise<UploadDocumentResponse> {
  return apiPost<UploadDocumentResponse>(tenantPath(tenantId, '/knowledge/documents:upload'), body, {
    idempotencyKey: createIdempotencyKey(),
  })
}

export function finalizeDocument(
  tenantId: string,
  documentId: string,
  body: { contentSha256: string; mimeType: string; size: number },
): Promise<KnowledgeDocument> {
  return apiPost<KnowledgeDocument>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId) + '/actions/finalize'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function retryDocument(tenantId: string, documentId: string): Promise<KnowledgeDocument> {
  return apiPost<KnowledgeDocument>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId) + '/actions/retry'),
    {},
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function replaceDocumentAcl(
  tenantId: string,
  documentId: string,
  body: { subjectType: 'members' | 'roles' | 'departments'; subjectIds: string[] },
): Promise<KnowledgeDocument> {
  return apiPut<KnowledgeDocument>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId) + '/acl'),
    body,
    { idempotencyKey: createIdempotencyKey() },
  )
}

export function getDocument(tenantId: string, documentId: string): Promise<KnowledgeDocument> {
  return apiGet<KnowledgeDocument>(
    tenantPath(tenantId, '/knowledge/documents/' + encodeURIComponent(documentId)),
  )
}

export function searchKnowledge(tenantId: string, body: KnowledgeSearchRequest): Promise<{ items: Citation[] }> {
  return apiPost<{ items: Citation[] }>(tenantPath(tenantId, '/knowledge/search'), body)
}

export function getCitation(tenantId: string, citationId: string): Promise<CitationDetail> {
  return apiGet<CitationDetail>(tenantPath(tenantId, '/knowledge/citations/' + encodeURIComponent(citationId)))
}
