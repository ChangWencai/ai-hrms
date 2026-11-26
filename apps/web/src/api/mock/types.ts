import type { MockDb, MockSession } from './db'

export class MockProblem extends Error {
  readonly status: number
  readonly code: string
  readonly detail: string
  readonly extra: Record<string, unknown>

  constructor(status: number, code: string, detail: string, extra: Record<string, unknown> = {}) {
    super(detail)
    this.name = 'MockProblem'
    this.status = status
    this.code = code
    this.detail = detail
    this.extra = extra
  }
}

export interface MockContext {
  db: MockDb
  method: string
  path: string
  params: Record<string, string>
  query: URLSearchParams
  body: unknown
  headers: Record<string, string>
  session: MockSession | null
  url: URL
}

export interface MockReply {
  status?: number
  body?: unknown
  headers?: Record<string, string>
}

export type MockHandler = (ctx: MockContext) => MockReply | Promise<MockReply>

export interface MockRoute {
  method: string
  pattern: RegExp
  paramNames: string[]
  handler: MockHandler
}

export interface MatchedRoute {
  route: MockRoute
  params: Record<string, string>
}
