#!/usr/bin/env node
// 校验接口文档与契约清单一致：
//   1. 契约中每条路由都必须在 API_DESIGN 的资源路由表中出现
//   2. API_DESIGN 中提到的 /xxx 风格路径必须对应真实路由（忽略模板与公共参数）
//
// 背景：路由清单与接口文档是两处独立维护的同一事实，缺少机器校验必然漂移。
// 第 211 轮实测发现 24 条已实现路由未写进文档，其中 8 条是动作端点写法不一致。
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), '../..')
const MANIFEST = path.join(ROOT, 'scripts/contracts/contract-manifest.json')
const DOC = path.join(ROOT, 'docs/ai-native-hr/API_DESIGN.md')

const manifest = JSON.parse(fs.readFileSync(MANIFEST, 'utf8'))
const doc = fs.readFileSync(DOC, 'utf8')
// 文档里路径参数写作 {name}，比较时统一去掉，避免占位符差异造成误报。
const normalizedDoc = doc.replace(/\{[a-zA-Z]+\}/g, '')

const problems = []
const routes = manifest.routes ?? []

for (const route of routes) {
  const relative = route.path.replace('/v1/tenants/{tenantId}', '') || '/'
  const normalized = relative.replace(/\{[a-zA-Z]+\}/g, '')
  if (normalized === '/' || normalized === '') continue
  if (!normalizedDoc.includes(normalized)) {
    problems.push('文档未记录已实现路由：' + route.method + ' ' + route.path)
  }
}

// 反向：文档中形如 `VERB /path` 的条目必须是真实路由
const verbs = new Set(['GET', 'POST', 'PATCH', 'PUT', 'DELETE'])
for (const match of doc.matchAll(/`([A-Z]{3,6})\s+(\/[a-zA-Z0-9/_{}:.-]+)`/g)) {
  const verb = match[1]
  // 文档可能写全路径（含 /v1/tenants/{tenantId}），统一去前缀后再比较。
  const target = match[2]
    .replace('/v1/tenants/{tenantId}', '')
    .replace(/\{[a-zA-Z]+\}/g, '')
    .split(':')[0]
  if (!verbs.has(verb)) continue

  const found = routes.some((route) => {
    const relative = route.path.replace('/v1/tenants/{tenantId}', '') || '/'
    return relative.replace(/\{[a-zA-Z]+\}/g, '').startsWith(target)
  })
  if (!found) problems.push('文档记录了不存在的路由：' + verb + ' ' + match[2])
}

console.log('接口文档一致性：契约路由 ' + routes.length + ' 条')
if (problems.length > 0) {
  console.error('发现不一致：')
  for (const problem of problems.slice(0, 30)) console.error('  - ' + problem)
  if (problems.length > 30) console.error('  ... 共 ' + problems.length + ' 项')
  process.exit(1)
}
console.log('接口文档一致性检查通过')
