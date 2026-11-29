import { describe, expect, it } from 'vitest'
import type { AxiosAdapter } from 'axios'
import { http } from '@/api/client'
import { extractResume, listCandidateResumes, listResumeParses, reviewResumeParse, uploadCandidateResume } from '@/api/recruitment'

describe('候选人私有简历', () => {
  it('原文件只发送给招聘附件接口，提取请求只发送附件标识', async () => {
    const requests: Parameters<AxiosAdapter>[0][] = []
    const original = http.defaults.adapter
    const bytes = new TextEncoder().encode('姓名：测试员工').buffer
    const file = { name: 'resume.TXT', size: bytes.byteLength, arrayBuffer: async () => bytes } as File
    http.defaults.adapter = async (config) => {
      requests.push(config)
      const data = config.url?.endsWith('/documents') && config.method === 'post'
        ? { documentId: 'cdoc_1', documentType: 'resume' }
        : config.method === 'get' ? { items: [] }
        : { parseId: 'rparse_1', status: config.url?.endsWith('/review') ? 'reviewed' : 'completed' }
      return { data, status: 200, statusText: '', headers: {}, config }
    }
    try {
      await listCandidateResumes('ten_a', 'cand_1')
      const doc = await uploadCandidateResume('ten_a', 'cand_1', file)
      const extracted = await extractResume('ten_a', doc.documentId)
      await listResumeParses('ten_a', doc.documentId)
      await expect(reviewResumeParse('ten_a', extracted.parseId)).resolves.toMatchObject({ status: 'reviewed' })
      expect(requests.map((req) => [req.method, req.url])).toEqual([
        ['get', '/v1/tenants/ten_a/candidates/cand_1/documents'],
        ['post', '/v1/tenants/ten_a/candidates/cand_1/documents'],
        ['post', '/v1/tenants/ten_a/resume-parses'],
        ['get', '/v1/tenants/ten_a/resume-parses'],
        ['post', '/v1/tenants/ten_a/resume-parses/rparse_1/actions/review'],
      ])
      expect(requests[1].headers.get('Content-Type')).toBe('text/plain')
      expect(requests[1].data).toBe(bytes)
      expect(JSON.parse(requests[2].data)).toEqual({ candidateDocumentId: 'cdoc_1' })
      expect(requests[3].params).toEqual({ candidateDocumentId: 'cdoc_1' })
      await expect(uploadCandidateResume('ten_a', 'cand_1', { ...file, name: 'resume.exe' } as File)).rejects.toThrow('请选择 PDF')
      expect(requests).toHaveLength(5)
    } finally { http.defaults.adapter = original }
  })
})
