#!/usr/bin/env node
// 校验后端权限码引用一致性：
//   1. 处理器里 require 的权限码必须存在于权限目录（拼错会让所有用户 403）
//   2. 目录里的权限码必须在代码中被引用，或是显式声明的保留码
// 与前端权限码检查互补：前端查"门控码是否存在"，后端查"校验码是否有效"。
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), '../..')
const CATALOG = path.join(ROOT, 'internal/platform/permission/catalog.go')

// 保留码：不通过租户处理器权限校验执行。
const RESERVED = new Set([
  'platform.tenant.read',
  'platform.tenant.manage',
  'platform.usage.read',
  'workflow.template.write',
  // 平台能力码：平台端点由 AuthorizePlatform 中间件校验运营者身份,
  // 租户授权器无法评估 platform.* 码,因此不通过租户处理器校验执行。
  'platform.plan.read',
  'platform.plan.manage',
  'platform.subscription.manage',
  'platform.invoice.read',
  'platform.invoice.manage',
])

const catalogSource = fs.readFileSync(CATALOG, 'utf8')
const constToCode = new Map()
for (const match of catalogSource.matchAll(/(\w+)\s+Code = "([a-z0-9_.]+)"/g)) {
  constToCode.set(match[2], match[1])
}
if (constToCode.size === 0) {
  console.error('未能从权限目录解析出能力码')
  process.exit(1)
}

function walk(dir, files = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) walk(full, files)
    else if (entry.isFile() && entry.name.endsWith('.go') && !entry.name.endsWith('_test.go')) files.push(full)
  }
  return files
}

const goFiles = walk(path.join(ROOT, 'internal'))
const blob = goFiles
  .filter((file) => path.basename(file) !== 'catalog.go')
  .map((file) => fs.readFileSync(file, 'utf8'))
  .join('\n')

const problems = []

const required = new Set()
for (const match of blob.matchAll(/h\.require\(w, r, "([a-z0-9_.]+)"\)/g)) required.add(match[1])
for (const match of blob.matchAll(/authz\.Require\([^)]*"([a-z0-9_.]+)"\)/g)) required.add(match[1])
for (const code of required) {
  if (!constToCode.has(code)) problems.push('处理器校验了目录中不存在的能力码：' + code)
}

const unused = []
for (const [code, constName] of constToCode) {
  if (RESERVED.has(code)) continue
  const stringHit = blob.includes('"' + code + '"')
  const constHit = new RegExp('permission\\.' + constName + '\\b').test(blob)
  if (!stringHit && !constHit) unused.push(code)
}
for (const code of unused) problems.push('能力码在目录中声明但从未被校验或引用：' + code)

console.log('后端权限码检查：目录 ' + constToCode.size + ' 个、处理器校验 ' + required.size + ' 个、保留码 ' + RESERVED.size + ' 个')
if (problems.length > 0) {
  console.error('发现不一致：')
  for (const problem of problems) console.error('  - ' + problem)
  process.exit(1)
}
console.log('后端权限码检查通过')
