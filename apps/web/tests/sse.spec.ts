import { describe, expect, it } from 'vitest'
import { parseSseBlock, parseSseBlocks } from '@/utils/sse'

describe('SSE 帧解析', () => {
  it('解析 id、event 与多行 data', () => {
    const payload = parseSseBlock('id: 17\nevent: run.status\ndata: {"status":"running"}\ndata: "x":1')
    expect(payload).toEqual({ id: '17', event: 'run.status', data: '{"status":"running"}\n"x":1' })
  })

  it('忽略心跳注释帧', () => {
    expect(parseSseBlock(': heartbeat')).toBeNull()
    expect(parseSseBlock('event: ping')).toBeNull()
  })

  it('按空行切分并保留不完整尾部', () => {
    const raw = 'id: 1\nevent: a\ndata: {"a":1}\n\nid: 2\nevent: b\ndata: {"b":2}\n\nid: 3\nevent: c\nda'
    const parsed = parseSseBlocks(raw)
    expect(parsed.events).toHaveLength(2)
    expect(parsed.events[1].event).toBe('b')
    expect(parsed.rest).toContain('id: 3')
  })

  it('兼容 CRLF 分隔', () => {
    const parsed = parseSseBlocks('id: 1\r\nevent: message.delta\r\ndata: {"delta":"hi"}\r\n\r\n')
    expect(parsed.events[0].data).toBe('{"delta":"hi"}')
  })
})
