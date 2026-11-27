#!/usr/bin/env node
// 校验前端引用的权限能力码都存在于后端权限目录。
//
// 前端 router/nav/页面的 capability 门控使用严格匹配（can() 比较
// capabilityCodes 数组），引用一个后端不存在的码会让该路由与菜单项
// 对所有用户永久不可见，而且不会报错。这类问题只能靠静态比对发现。
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), '../..')
const CATALOG = path.join(ROOT, 'internal/platform/permission/catalog.go')
const WEB_SRC = path.join(ROOT, 'apps/web/src')

const catalog = fs.readFileSync(CATALOG, 'utf8')
const backendCodes = new Set()
for (const match of catalog.matchAll(/Code = "([a-z0-9_.]+)"/g)) backendCodes.add(match[1])
if (backendCodes.size === 0) {
  console.error('未能从权限目录解析出任何能力码：' + CATALOG)
  process.exit(1)
}

function walk(dir, files = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === 'dist') continue
      walk(full, files)
    } else if (entry.isFile() && (entry.name.endsWith('.ts') || entry.name.endsWith('.vue'))) {
      files.push(full)
    }
  }
  return files
}

const references = new Map()
for (const file of walk(WEB_SRC)) {
  const source = fs.readFileSync(file, 'utf8')
  for (const match of source.matchAll(/capability:\s*'([a-z0-9_.]+)'/g)) {
    if (!references.has(match[1])) references.set(match[1], new Set())
    references.get(match[1]).add(path.relative(ROOT, file))
  }
  for (const match of source.matchAll(/requireCapability\(tenant,\s*'([a-z0-9_.]+)'/g)) {
    if (!references.has(match[1])) references.set(match[1], new Set())
    references.get(match[1]).add(path.relative(ROOT, file))
  }
}

const unknown = [...references.keys()].filter((code) => !backendCodes.has(code)).sort()
console.log('前端权限码检查：后端 ' + backendCodes.size + ' 个能力码，前端引用 ' + references.size + ' 个')
if (unknown.length > 0) {
  console.error('前端引用了后端不存在的能力码（会导致对应路由与菜单永久不可见）：')
  for (const code of unknown) {
    console.error('  - ' + code + ' (' + [...references.get(code)].join(', ') + ')')
  }
  process.exit(1)
}
console.log('前端权限码检查通过：未发现未知能力码')
