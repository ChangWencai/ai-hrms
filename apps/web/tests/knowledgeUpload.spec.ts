import { createHash, webcrypto } from 'node:crypto'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AxiosAdapter } from 'axios'
import { http } from '@/api/client'
import { finalizeDocument, listKnowledgeBases, uploadDocument, uploadKnowledgeFile } from '@/api/knowledge'
import { freshApp, loginAs } from './helpers'

const contents = new TextEncoder().encode('年假\nPolicy').buffer
const digest = createHash('sha256').update(new Uint8Array(contents)).digest('hex')
const metadata = { title: '年假', knowledgeBaseId: 'kb_test', visibility: 'tenant' as const, effectiveFrom: '2026-11-29' }
const file = { name: 'policy.md', size: contents.byteLength, arrayBuffer: async () => contents } as File

function wireAdapter(failTransfer = false, uploadUrl = '/v1/tenants/ten_test/files/file_test/content') {
  const requests: Parameters<AxiosAdapter>[0][] = []
  const original = http.defaults.adapter
  http.defaults.adapter = async (config) => {
    requests.push(config)
    if (config.method === 'put' && failTransfer) throw new Error('connection lost')
    const data = config.method === 'put' ? undefined : requests.length === 1
      ? { documentId: 'doc_test', fileObjectId: 'file_test', uploadUrl, requiredHeaders: { 'X-Upload-Token': 'token', 'Content-Type': 'text/markdown' } }
      : { documentId: 'doc_test', knowledgeBaseId: 'kb_test', versionNo: 1, processingStatus: 'indexed', visibility: 'tenant', acl: [] }
    return { data, status: 200, statusText: '', headers: {}, config }
  }
  return { requests, uploadUrl, restore: () => { http.defaults.adapter = original } }
}

afterEach(() => vi.unstubAllGlobals())

describe('知识库文件上传', () => {
  it('先创建会话，再按回执上传原始字节，最后提交实际 SHA-256 与字节数', async () => {
    vi.stubGlobal('crypto', webcrypto)
    const { requests, uploadUrl, restore } = wireAdapter()
    try {
      const result = await uploadKnowledgeFile('ten_test', metadata, file)
      expect(requests.map(({ method, url }) => [method, url])).toEqual([
        ['post', '/v1/tenants/ten_test/knowledge/documents:upload'],
        ['put', uploadUrl],
        ['post', '/v1/tenants/ten_test/knowledge/documents/doc_test/actions/finalize'],
      ])
      expect(JSON.parse(requests[0].data)).toEqual({ ...metadata, mimeType: 'text/markdown', byteSize: contents.byteLength })
      expect(requests[1].headers.get('X-Upload-Token')).toBe('token')
      expect(requests[1].headers.get('Content-Type')).toBe('text/markdown')
      expect(new Uint8Array(requests[1].data)).toEqual(new Uint8Array(contents))
      expect(JSON.parse(requests[2].data)).toEqual({ contentSha256: digest, mimeType: 'text/markdown', byteSize: contents.byteLength })
      expect(result).toMatchObject({ status: 'ready', indexStatus: 'ready', version: 1 })
    } finally { restore() }
  })

  it('文件传输失败时不定稿', async () => {
    vi.stubGlobal('crypto', webcrypto)
    const { requests, restore } = wireAdapter(true)
    try {
      await expect(uploadKnowledgeFile('ten_test', metadata, file)).rejects.toThrow()
      expect(requests.map(({ method }) => method)).toEqual(['post', 'put'])
    } finally { restore() }
  })

  it('对象存储直传只使用上传回执给出的请求头', async () => {
    vi.stubGlobal('crypto', webcrypto)
    const fetch = vi.fn().mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetch)
    const { requests, restore } = wireAdapter(false, 'https://storage.example.test/object?signature=abc')
    try {
      await uploadKnowledgeFile('ten_test', metadata, file)
      expect(requests.map(({ method }) => method)).toEqual(['post', 'post'])
      expect(fetch).toHaveBeenCalledExactlyOnceWith(expect.any(URL), {
        method: 'PUT', body: contents,
        headers: { 'X-Upload-Token': 'token', 'Content-Type': 'text/markdown' },
        credentials: 'omit', redirect: 'error',
      })
    } finally { restore() }
  })

  it('mock 同样要求先上传字节，并拒绝错误摘要', async () => {
    vi.stubGlobal('crypto', webcrypto)
    freshApp()
    const { session } = await loginAs('13500000009')
    const tenantId = session.activeMembership!.tenantId
    const { items: [base] } = await listKnowledgeBases(tenantId)
    const fields = { mimeType: 'text/markdown', byteSize: contents.byteLength }
    const receipt = await uploadDocument(tenantId, { ...metadata, knowledgeBaseId: base.knowledgeBaseId, ...fields })
    const finalize = (contentSha256: string) => finalizeDocument(tenantId, receipt.documentId, { ...fields, contentSha256 })
    await expect(finalize(digest)).rejects.toMatchObject({ status: 409 })
    await http.put(receipt.uploadUrl, contents, { headers: receipt.requiredHeaders })
    await expect(finalize('0'.repeat(64))).rejects.toMatchObject({ code: 'CONTENT_HASH_MISMATCH' })
    await expect(finalize(digest)).resolves.toMatchObject({ status: 'queued' })
  })
})
